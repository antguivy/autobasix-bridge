package cloud

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/autobasix/autobasix-bridge/internal/config"
	"github.com/autobasix/autobasix-bridge/internal/jobs"
	"github.com/autobasix/autobasix-bridge/internal/printer"
)

type Status struct {
	Enabled         bool       `json:"enabled"`
	Paired          bool       `json:"paired"`
	Connected       bool       `json:"connected"`
	APIURL          string     `json:"api_url,omitempty"`
	WorkspaceID     string     `json:"workspace_id,omitempty"`
	BranchID        string     `json:"branch_id,omitempty"`
	PrinterWidth    int        `json:"printer_width"`
	DefaultPrinter  string     `json:"default_printer"`
	LastEventID     string     `json:"last_event_id,omitempty"`
	LastEventAt     *time.Time `json:"last_event_at,omitempty"`
	LastError       string     `json:"last_error,omitempty"`
	EventsProcessed int64      `json:"events_processed"`
}

type PairRequest struct {
	APIURL         string `json:"api_url"`
	PairingCode    string `json:"pairing_code"`
	PrinterWidth   int    `json:"printer_width,omitempty"`
	DefaultPrinter string `json:"default_printer,omitempty"`
	WorkspaceName  string `json:"workspace_name,omitempty"`
}

type PrintFn func(printer.PrintRequest) error

type Relay struct {
	mu           sync.Mutex
	configPath   string
	fullConfig   config.Config
	jobStore     *jobs.Store
	printFn      PrintFn
	apiClient    *http.Client
	streamClient *http.Client

	cancelWorker context.CancelFunc
	wg           sync.WaitGroup

	connected       bool
	lastEventID     string
	lastEventAt     *time.Time
	lastError       string
	eventsProcessed int64
}

func NewRelay(configPath string, cfg config.Config, jobStore *jobs.Store) *Relay {
	if jobStore == nil {
		jobStore = jobs.NewStore("")
	}
	if cfg.Cloud.PrinterWidth != 32 && cfg.Cloud.PrinterWidth != 48 {
		cfg.Cloud.PrinterWidth = 48
	}
	if strings.TrimSpace(cfg.Cloud.DefaultPrinter) == "" {
		cfg.Cloud.DefaultPrinter = "default"
	}

	return &Relay{
		configPath: configPath,
		fullConfig: cfg,
		jobStore:   jobStore,
		printFn:    printer.Print,
		apiClient: &http.Client{
			Timeout: 15 * time.Second,
		},
		streamClient: &http.Client{
			Timeout: 0,
		},
	}
}

func normalizeAPIURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("api_url is required")
	}
	trimmed = strings.TrimRight(trimmed, "/")
	trimmed = strings.TrimSuffix(trimmed, "/api/v1")
	u, err := url.Parse(trimmed)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("invalid api_url: %q", raw)
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// Start launches the SSE worker if cloud credentials are already configured.
func (r *Relay) Start() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.startLocked()
}

// Stop gracefully cancels the background SSE worker and waits for exit.
func (r *Relay) Stop() {
	r.mu.Lock()
	cancel := r.cancelWorker
	r.cancelWorker = nil
	r.connected = false
	r.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	r.wg.Wait()
}

func (r *Relay) startLocked() {
	if r.cancelWorker != nil {
		r.cancelWorker()
		r.cancelWorker = nil
	}
	c := r.fullConfig.Cloud
	if !c.Enabled || c.APIURL == "" || c.AccessToken == "" || c.WorkspaceID == "" {
		r.connected = false
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	r.cancelWorker = cancel
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		r.runLoop(ctx)
	}()
}

// Status returns a sanitized snapshot of the cloud relay state (never exposing AccessToken).
func (r *Relay) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()

	c := r.fullConfig.Cloud
	width := c.PrinterWidth
	if width != 32 && width != 48 {
		width = 48
	}
	defPrinter := c.DefaultPrinter
	if defPrinter == "" {
		defPrinter = "default"
	}

	return Status{
		Enabled:         c.Enabled,
		Paired:          c.AccessToken != "" && c.WorkspaceID != "",
		Connected:       r.connected,
		APIURL:          c.APIURL,
		WorkspaceID:     c.WorkspaceID,
		BranchID:        c.BranchID,
		PrinterWidth:    width,
		DefaultPrinter:  defPrinter,
		LastEventID:     r.lastEventID,
		LastEventAt:     r.lastEventAt,
		LastError:       r.lastError,
		EventsProcessed: r.eventsProcessed,
	}
}

type deviceLoginResponse struct {
	AccessToken string `json:"access_token"`
	WorkspaceID string `json:"workspace_id"`
	BranchID    string `json:"branch_id"`
}

// Pair exchanges a 6-character pairing code for a long-lived Device JWT and starts the SSE relay.
func (r *Relay) Pair(ctx context.Context, req PairRequest) (Status, error) {
	apiURL, err := normalizeAPIURL(req.APIURL)
	if err != nil {
		return Status{}, err
	}
	code := strings.ToUpper(strings.TrimSpace(req.PairingCode))
	if code == "" {
		return Status{}, errors.New("pairing_code is required")
	}

	bodyBytes, _ := json.Marshal(map[string]string{
		"pairing_code": code,
	})
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL+"/api/v1/auth/device-login", bytes.NewReader(bodyBytes))
	if err != nil {
		return Status{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := r.apiClient.Do(httpReq)
	if err != nil {
		return Status{}, fmt.Errorf("failed to reach autobasix-api: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Status{}, fmt.Errorf("device-login failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}

	var loginResp deviceLoginResponse
	if err := json.Unmarshal(respBody, &loginResp); err != nil {
		return Status{}, fmt.Errorf("invalid device-login response: %w", err)
	}
	if loginResp.AccessToken == "" || loginResp.WorkspaceID == "" {
		return Status{}, errors.New("device-login response missing access_token or workspace_id")
	}

	width := req.PrinterWidth
	if width != 32 && width != 48 {
		width = 48
	}
	defPrinter := strings.TrimSpace(req.DefaultPrinter)
	if defPrinter == "" {
		defPrinter = "default"
	}

	// Stop any active worker before mutating cloud config
	r.Stop()

	r.mu.Lock()
	r.fullConfig.Cloud = config.CloudConfig{
		Enabled:        true,
		APIURL:         apiURL,
		AccessToken:    loginResp.AccessToken,
		WorkspaceID:    loginResp.WorkspaceID,
		BranchID:       loginResp.BranchID,
		PrinterWidth:   width,
		DefaultPrinter: defPrinter,
		WorkspaceName:  strings.TrimSpace(req.WorkspaceName),
	}
	r.lastError = ""
	r.lastEventID = ""
	if r.configPath != "" {
		_ = config.SaveTo(r.configPath, r.fullConfig)
	}
	r.startLocked()
	r.mu.Unlock()

	log.Printf("Cloud Relay paired successfully (workspace=%s branch=%s api=%s)", loginResp.WorkspaceID, loginResp.BranchID, apiURL)
	return r.Status(), nil
}

// Unpair clears cloud credentials, stops the SSE worker, and persists config.
func (r *Relay) Unpair() Status {
	r.Stop()

	r.mu.Lock()
	r.fullConfig.Cloud = config.CloudConfig{
		Enabled:        false,
		PrinterWidth:   r.fullConfig.Cloud.PrinterWidth,
		DefaultPrinter: r.fullConfig.Cloud.DefaultPrinter,
	}
	r.connected = false
	r.lastError = ""
	r.lastEventID = ""
	if r.configPath != "" {
		_ = config.SaveTo(r.configPath, r.fullConfig)
	}
	r.mu.Unlock()

	log.Println("Cloud Relay unpaired.")
	return r.Status()
}

func (r *Relay) snapshotCloudConfig() (config.CloudConfig, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.fullConfig.Cloud, r.lastEventID
}

func (r *Relay) setConnected(connected bool, errMsg string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.connected = connected
	r.lastError = errMsg
}

var errUnauthorizedStream = errors.New("unauthorized SSE stream")

func (r *Relay) runLoop(ctx context.Context) {
	backoff := time.Second
	const maxBackoff = 30 * time.Second

	for {
		if ctx.Err() != nil {
			return
		}

		cfg, lastID := r.snapshotCloudConfig()
		if !cfg.Enabled || cfg.AccessToken == "" || cfg.WorkspaceID == "" || cfg.APIURL == "" {
			r.setConnected(false, "")
			return
		}

		connectedAt := time.Now()
		err := r.connectAndStream(ctx, cfg, lastID)
		if ctx.Err() != nil {
			r.setConnected(false, "")
			return
		}

		if errors.Is(err, errUnauthorizedStream) {
			r.setConnected(false, err.Error())
			backoff = 60 * time.Second
		} else {
			errMsg := ""
			if err != nil {
				errMsg = err.Error()
			}
			r.setConnected(false, errMsg)
			if time.Since(connectedAt) > 5*time.Second {
				backoff = time.Second
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}

		if !errors.Is(err, errUnauthorizedStream) {
			backoff *= 2
			if backoff > maxBackoff {
				backoff = maxBackoff
			}
		}
	}
}

func (r *Relay) connectAndStream(ctx context.Context, cfg config.CloudConfig, lastEventID string) error {
	streamURL := fmt.Sprintf("%s/api/v1/sse/stream?workspace_id=%s&events=print:job",
		cfg.APIURL, url.QueryEscape(cfg.WorkspaceID))

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, streamURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.AccessToken)
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Cache-Control", "no-cache")
	if lastEventID != "" {
		req.Header.Set("Last-Event-ID", lastEventID)
	}

	resp, err := r.streamClient.Do(req)
	if err != nil {
		return fmt.Errorf("sse connect error: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return errUnauthorizedStream
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("sse status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	r.setConnected(true, "")
	log.Printf("Cloud Relay connected to SSE stream (workspace=%s)", cfg.WorkspaceID)

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	var (
		eventType string
		eventID   string
		dataBuf   strings.Builder
	)

	dispatch := func() {
		if dataBuf.Len() == 0 {
			eventType = ""
			eventID = ""
			return
		}
		payload := strings.TrimSuffix(dataBuf.String(), "\n")
		dataBuf.Reset()

		if eventID != "" {
			now := time.Now().UTC()
			r.mu.Lock()
			r.lastEventID = eventID
			r.lastEventAt = &now
			r.mu.Unlock()
		}

		if eventType == "print:job" || eventType == "" {
			r.handlePrintJob(ctx, cfg, payload)
		}
		eventType = ""
		eventID = ""
	}

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			dispatch()
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, hasColon := strings.Cut(line, ":")
		if !hasColon {
			continue
		}
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			eventType = value
		case "id":
			eventID = value
		case "data":
			dataBuf.WriteString(value)
			dataBuf.WriteByte('\n')
		}
	}

	if err := scanner.Err(); err != nil && ctx.Err() == nil {
		return fmt.Errorf("sse stream read error: %w", err)
	}
	return errors.New("sse stream closed")
}

type ssePrintJobPayload struct {
	OrderID    string `json:"order_id"`
	BranchID   string `json:"branch_id"`
	JobType    string `json:"job_type"`
	IsTraining bool   `json:"is_training"`
}

func (r *Relay) handlePrintJob(ctx context.Context, cfg config.CloudConfig, rawData string) {
	var ev ssePrintJobPayload
	if err := json.Unmarshal([]byte(rawData), &ev); err != nil {
		log.Printf("Cloud Relay invalid print:job payload: %v", err)
		return
	}
	if ev.OrderID == "" || ev.JobType != "COMANDA" {
		return
	}
	if cfg.BranchID != "" && ev.BranchID != "" && cfg.BranchID != ev.BranchID {
		return
	}

	order, err := r.fetchOrderWithRetry(ctx, cfg, ev.OrderID)
	if err != nil {
		log.Printf("Cloud Relay failed to fetch order %s: %v", ev.OrderID, err)
		return
	}
	tickets, err := r.fetchOrderTickets(ctx, cfg, ev.OrderID)
	if err != nil {
		log.Printf("Cloud Relay failed to fetch tickets for order %s: %v", ev.OrderID, err)
		return
	}

	width := cfg.PrinterWidth
	if width != 32 && width != 48 {
		width = 48
	}
	defTarget := cfg.DefaultPrinter
	if defTarget == "" {
		defTarget = "default"
	}

	if len(tickets) == 0 {
		claim := r.claimPrintJob(ctx, cfg, order.ID, "")
		if !claim.Claimed {
			return
		}
		rawBytes := BuildFallbackComandaTicket(order, width, cfg.WorkspaceName)
		req := printer.PrintRequest{
			JobID:  "comanda:order:" + order.ID,
			Type:   "default",
			Target: defTarget,
			Format: "raw",
			Data:   base64.StdEncoding.EncodeToString(rawBytes),
			Options: &printer.PrintOptions{
				JobName: "Comanda #" + orderDocLabel(order),
			},
		}
		ok := r.dispatchJob(req, defTarget)
		r.confirmPrintJob(ctx, cfg, order.ID, "", claim.ClaimToken, ok)
		if ok {
			r.incrementProcessed()
		}
		return
	}

	firstCreatedAt, _ := time.Parse(time.RFC3339Nano, tickets[0].CreatedAt)

	for _, ticket := range tickets {
		if len(ticket.Items) == 0 {
			continue
		}

		claim := r.claimPrintJob(ctx, cfg, order.ID, ticket.ID)
		if !claim.Claimed {
			continue
		}

		isAddition := ticket.IsAddition
		if !isAddition && !firstCreatedAt.IsZero() && ticket.CreatedAt != "" {
			if tAt, parseErr := time.Parse(time.RFC3339Nano, ticket.CreatedAt); parseErr == nil {
				if tAt.Sub(firstCreatedAt) > 3*time.Second {
					isAddition = true
				}
			}
		}

		rawBytes := BuildDifferentialComandaTicket(order, ticket, width, cfg.WorkspaceName, isAddition)
		printerType, target := resolveZonePrinter(ticket.RoutingZone, defTarget)

		req := printer.PrintRequest{
			JobID:  "comanda:" + ticket.ID,
			Type:   printerType,
			Target: target,
			Format: "raw",
			Data:   base64.StdEncoding.EncodeToString(rawBytes),
			Options: &printer.PrintOptions{
				JobName: fmt.Sprintf("Comanda #%d (%s)", ticket.TicketNumber, orderDocLabel(order)),
			},
		}
		ok := r.dispatchJob(req, defTarget)
		r.confirmPrintJob(ctx, cfg, order.ID, ticket.ID, claim.ClaimToken, ok)
	}

	r.incrementProcessed()
}

func (r *Relay) incrementProcessed() {
	r.mu.Lock()
	r.eventsProcessed++
	r.mu.Unlock()
}

func resolveZonePrinter(zone *RoutingZone, defaultTarget string) (string, string) {
	if zone == nil || strings.TrimSpace(zone.PrinterIP) == "" {
		return "default", defaultTarget
	}
	ip := strings.TrimSpace(zone.PrinterIP)
	switch strings.ToLower(strings.TrimSpace(zone.PrinterType)) {
	case "network":
		if _, _, err := net.SplitHostPort(ip); err != nil && zone.PrinterPort != nil && *zone.PrinterPort > 0 {
			ip = net.JoinHostPort(ip, strconv.Itoa(*zone.PrinterPort))
		}
		return "network", ip
	case "usb", "default":
		return "usb", ip
	default:
		return "default", defaultTarget
	}
}

func (r *Relay) dispatchJob(req printer.PrintRequest, fallbackTarget string) bool {
	rec, dedup, inFlight := r.jobStore.Begin(req)
	if dedup || inFlight {
		return false
	}
	err := r.printFn(req)
	r.jobStore.Complete(rec.ID, err, req)
	if err == nil {
		return true
	}

	log.Printf("Cloud Relay print error (job=%s target=%s): %v", rec.ID, req.Target, err)

	// Contingency fallback: print on default local printer if a remote zone failed
	if req.Type != "default" || req.Target != fallbackTarget {
		fbReq := req
		fbReq.JobID = req.JobID + ":fallback"
		fbReq.Type = "default"
		fbReq.Target = fallbackTarget

		fbRec, fbDedup, fbInFlight := r.jobStore.Begin(fbReq)
		if fbDedup || fbInFlight {
			return false
		}
		fbErr := r.printFn(fbReq)
		r.jobStore.Complete(fbRec.ID, fbErr, fbReq)
		if fbErr != nil {
			log.Printf("Cloud Relay fallback print error (job=%s): %v", fbRec.ID, fbErr)
			return false
		}
		return true
	}
	return false
}

type printClaimResult struct {
	Claimed        bool   `json:"claimed"`
	ClaimToken     string `json:"claim_token"`
	AlreadyPrinted bool   `json:"already_printed"`
}

func (r *Relay) claimPrintJob(ctx context.Context, cfg config.CloudConfig, orderID, ticketID string) printClaimResult {
	payload := map[string]any{
		"job_type":      "COMANDA",
		"force":         false,
		"lease_seconds": 20,
	}
	if ticketID != "" {
		payload["ticket_id"] = ticketID
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return printClaimResult{Claimed: true}
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		cfg.APIURL+"/api/v1/orders/"+url.PathEscape(orderID)+"/print-claim",
		strings.NewReader(string(bodyBytes)),
	)
	if err != nil {
		return printClaimResult{Claimed: true}
	}
	req.Header.Set("Authorization", "Bearer "+cfg.AccessToken)
	req.Header.Set("X-Workspace-ID", cfg.WorkspaceID)
	req.Header.Set("Content-Type", "application/json")

	resp, err := r.apiClient.Do(req)
	if err != nil {
		return printClaimResult{Claimed: true}
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Compatibilidad con servidores antiguos o mocks sin endpoint print-claim
		return printClaimResult{Claimed: true}
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var res printClaimResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return printClaimResult{Claimed: true}
	}
	return res
}

func (r *Relay) confirmPrintJob(ctx context.Context, cfg config.CloudConfig, orderID, ticketID, claimToken string, success bool) {
	if claimToken == "" {
		return
	}
	payload := map[string]any{
		"job_type":    "COMANDA",
		"claim_token": claimToken,
		"success":     success,
	}
	if ticketID != "" {
		payload["ticket_id"] = ticketID
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return
	}
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		cfg.APIURL+"/api/v1/orders/"+url.PathEscape(orderID)+"/print-confirm",
		strings.NewReader(string(bodyBytes)),
	)
	if err != nil {
		return
	}
	req.Header.Set("Authorization", "Bearer "+cfg.AccessToken)
	req.Header.Set("X-Workspace-ID", cfg.WorkspaceID)
	req.Header.Set("Content-Type", "application/json")

	resp, err := r.apiClient.Do(req)
	if err == nil && resp != nil {
		resp.Body.Close()
	}
}

func (r *Relay) fetchJSON(ctx context.Context, cfg config.CloudConfig, path string, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.APIURL+path, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.AccessToken)
	req.Header.Set("X-Workspace-ID", cfg.WorkspaceID)

	resp, err := r.apiClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	if err := json.Unmarshal(body, out); err != nil {
		return resp.StatusCode, err
	}
	return resp.StatusCode, nil
}

func (r *Relay) fetchOrderWithRetry(ctx context.Context, cfg config.CloudConfig, orderID string) (Order, error) {
	var order Order
	var lastErr error
	for attempt := 0; attempt < 3; attempt++ {
		code, err := r.fetchJSON(ctx, cfg, "/api/v1/orders/"+url.PathEscape(orderID), &order)
		if err == nil {
			return order, nil
		}
		lastErr = err
		if code == http.StatusNotFound && attempt < 2 {
			select {
			case <-ctx.Done():
				return Order{}, ctx.Err()
			case <-time.After(time.Duration(250*(attempt+1)) * time.Millisecond):
				continue
			}
		}
		break
	}
	return Order{}, lastErr
}

func (r *Relay) fetchOrderTickets(ctx context.Context, cfg config.CloudConfig, orderID string) ([]FulfillmentTicket, error) {
	var tickets []FulfillmentTicket
	_, err := r.fetchJSON(ctx, cfg, "/api/v1/orders/"+url.PathEscape(orderID)+"/tickets", &tickets)
	return tickets, err
}

package server

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/autobasix/autobasix-bridge/internal/cloud"
	"github.com/autobasix/autobasix-bridge/internal/config"
	"github.com/autobasix/autobasix-bridge/internal/devices"
	"github.com/autobasix/autobasix-bridge/internal/jobs"
	"github.com/autobasix/autobasix-bridge/internal/logger"
	"github.com/autobasix/autobasix-bridge/internal/printer"
	"github.com/autobasix/autobasix-bridge/internal/updater"
	"github.com/autobasix/autobasix-bridge/internal/version"
	"github.com/rs/cors"
)

const maxPrintPayloadBytes = 25 << 20 // 25 MiB (supports multi-page A4 PDFs)

type Server struct {
	port       string
	cfg        config.Config
	jobStore   *jobs.Store
	relay      *cloud.Relay
	registry   *devices.Registry
	updater    *updater.Updater
	startedAt  time.Time
	onShutdown func()
}

func NewServer(port string) *Server {
	js := jobs.NewStore("")
	cfg := config.Config{ListenAddr: "0.0.0.0"}
	return NewServerWithOptions(port, cfg, js, cloud.NewRelay("", cfg, js), devices.NewRegistry(), nil)
}

func NewServerWithOptions(
	port string,
	cfg config.Config,
	jobStore *jobs.Store,
	relay *cloud.Relay,
	registry *devices.Registry,
	up *updater.Updater,
) *Server {
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = "0.0.0.0"
	}
	if jobStore == nil {
		jobStore = jobs.NewStore("")
	}
	if relay == nil {
		relay = cloud.NewRelay("", cfg, jobStore)
	}
	if registry == nil {
		registry = devices.NewRegistry()
	}
	onShutdown := func() {
		time.Sleep(150 * time.Millisecond)
		os.Exit(0)
	}
	if up == nil {
		up = updater.New(
			jobStore,
			updater.WithChannel(cfg.UpdateChannel),
			updater.WithFeedURL(cfg.UpdateURL),
			updater.WithEd25519PublicKeyHex(version.UpdatePublicKeyHex),
			updater.WithRestartHooks(nil, onShutdown),
		)
	}
	return &Server{
		port:       port,
		cfg:        cfg,
		jobStore:   jobStore,
		relay:      relay,
		registry:   registry,
		updater:    up,
		startedAt:  time.Now().UTC(),
		onShutdown: onShutdown,
	}
}

func writeJSON(w http.ResponseWriter, statusCode int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(statusCode)
	_ = json.NewEncoder(w).Encode(payload)
}

func buildCapabilities() map[string]any {
	return map[string]any{
		"formats":      []string{"raw", "pdf"},
		"transports":   []string{"usb", "network", "default"},
		"api_versions": []string{"v1"},
		"os":           runtime.GOOS,
		"arch":         runtime.GOARCH,
		"features":     []string{"idempotency", "job_history", "printer_status", "tcp_probe", "diagnostics", "cloud_relay", "devices", "auto_update"},
	}
}

func isLoopbackRemote(remoteAddr string) bool {
	host := remoteAddr
	if h, _, err := net.SplitHostPort(remoteAddr); err == nil {
		host = h
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	return addr.IsLoopback()
}

func isAllowedOrigin(origin string) bool {
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return false
	}

	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())

	// 1. Production Autobasix origins (HTTPS strictly required)
	if scheme == "https" && (host == "autobasix.com" || strings.HasSuffix(host, ".autobasix.com")) {
		return true
	}

	// 2. Local development origins (localhost, loopback, *.localhost, *.local)
	if scheme == "http" || scheme == "https" {
		if host == "localhost" || host == "127.0.0.1" || host == "::1" ||
			strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
			return true
		}
	}

	// 3. Private LAN IP origins (RFC1918 / RFC4193) for tablets/iPads on local WiFi
	if scheme == "http" {
		if addr, err := netip.ParseAddr(host); err == nil && addr.IsPrivate() {
			return true
		}
	}

	return false
}

// privateNetworkAccessMiddleware sets Access-Control-Allow-Private-Network on
// Chromium Private Network Access (PNA) preflight checks for allowed origins.
func privateNetworkAccessMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions &&
			strings.EqualFold(r.Header.Get("Access-Control-Request-Private-Network"), "true") &&
			isAllowedOrigin(r.Header.Get("Origin")) {
			w.Header().Set("Access-Control-Allow-Private-Network", "true")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAuthIfLAN(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.cfg.RequireTokenOnLAN || isLoopbackRemote(r.RemoteAddr) {
			next.ServeHTTP(w, r)
			return
		}

		token := strings.TrimSpace(r.Header.Get("X-Autobasix-Token"))
		if token == "" {
			authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
			if len(authHeader) > 7 && strings.EqualFold(authHeader[:7], "Bearer ") {
				token = strings.TrimSpace(authHeader[7:])
			}
		}

		if s.cfg.AuthToken == "" || subtle.ConstantTimeCompare([]byte(token), []byte(s.cfg.AuthToken)) != 1 {
			http.Error(w, "Unauthorized: valid LAN pairing token required", http.StatusUnauthorized)
			return
		}

		next.ServeHTTP(w, r)
	}
}

// browserFormCSRFGuard blocks cross-site browser <form> POSTs (e.g. against /shutdown)
// without breaking CLI clients (curl, PowerShell, Go http.Client) that omit Content-Type.
func browserFormCSRFGuard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" && !isAllowedOrigin(origin) {
			http.Error(w, "Forbidden origin", http.StatusForbidden)
			return
		}
		if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
			http.Error(w, "Cross-site browser request blocked", http.StatusForbidden)
			return
		}
		ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
		if strings.HasPrefix(ct, "application/x-www-form-urlencoded") ||
			strings.HasPrefix(ct, "multipart/form-data") ||
			strings.HasPrefix(ct, "text/plain") {
			http.Error(w, "Unsupported Content-Type", http.StatusUnsupportedMediaType)
			return
		}
		next.ServeHTTP(w, r)
	}
}

// antiCSRF ensures the request was made intentionally via code
// by enforcing application/json (which triggers CORS preflight).
func antiCSRF(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost || r.Method == http.MethodPut {
			contentType := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
			if !strings.HasPrefix(contentType, "application/json") {
				http.Error(w, "Content-Type must be application/json", http.StatusUnsupportedMediaType)
				return
			}
		}
		next.ServeHTTP(w, r)
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	registerRoutes := func(prefix string) {
		mux.HandleFunc(prefix+"/status", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"status":               "ok",
				"version":              version.Version,
				"app":                  "Autobasix Print",
				"require_token_on_lan": s.cfg.RequireTokenOnLAN,
				"capabilities":         buildCapabilities(),
				"cloud_relay":          s.relay.Status(),
			})
		})

		mux.HandleFunc(prefix+"/capabilities", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"version":      version.Version,
				"capabilities": buildCapabilities(),
			})
		})

		mux.HandleFunc(prefix+"/auth/token", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			if !isLoopbackRemote(r.RemoteAddr) {
				http.Error(w, "Forbidden", http.StatusForbidden)
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"token":                s.cfg.AuthToken,
				"require_token_on_lan": s.cfg.RequireTokenOnLAN,
			})
		})

		mux.HandleFunc(prefix+"/printers", s.requireAuthIfLAN(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			details, err := printer.GetPrinterDetails()
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			names := make([]string, 0, len(details))
			for _, d := range details {
				names = append(names, d.Name)
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"printers": names,
				"details":  details,
			})
		}))

		mux.HandleFunc(prefix+"/printers/probe", s.requireAuthIfLAN(antiCSRF(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			var req printer.ProbeRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, "Bad request", http.StatusBadRequest)
				return
			}
			res, err := printer.Probe(req)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			writeJSON(w, http.StatusOK, res)
		})))

		mux.HandleFunc(prefix+"/print", s.requireAuthIfLAN(antiCSRF(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}

			r.Body = http.MaxBytesReader(w, r.Body, maxPrintPayloadBytes)
			var req printer.PrintRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				var maxBytesErr *http.MaxBytesError
				if errors.As(err, &maxBytesErr) {
					http.Error(w, "Payload too large", http.StatusRequestEntityTooLarge)
					return
				}
				http.Error(w, "Bad request", http.StatusBadRequest)
				return
			}

			rec, dedup, inFlight := s.jobStore.Begin(req)
			if inFlight {
				writeJSON(w, http.StatusConflict, map[string]any{
					"error":  "duplicate job_id already in flight",
					"job_id": rec.ID,
				})
				return
			}
			if dedup {
				writeJSON(w, http.StatusOK, map[string]any{
					"status":       "printed",
					"format":       rec.Format,
					"job_id":       rec.ID,
					"deduplicated": true,
				})
				return
			}

			err := printer.Print(req)
			s.jobStore.Complete(rec.ID, err, req)
			if err != nil {
				log.Printf("Print error (job=%s type=%s format=%s target=%s): %v", rec.ID, req.Type, req.NormalizedFormat(), req.Target, err)
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}

			writeJSON(w, http.StatusOK, map[string]any{
				"status":       "printed",
				"format":       req.NormalizedFormat(),
				"job_id":       rec.ID,
				"deduplicated": false,
			})
		})))

		mux.HandleFunc(prefix+"/jobs", s.requireAuthIfLAN(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			list, summary := s.jobStore.List()
			writeJSON(w, http.StatusOK, map[string]any{
				"jobs":    list,
				"summary": summary,
			})
		}))

		jobsPrefix := prefix + "/jobs/"
		mux.HandleFunc(jobsPrefix, s.requireAuthIfLAN(antiCSRF(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			if !strings.HasSuffix(r.URL.Path, "/retry") {
				http.NotFound(w, r)
				return
			}
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, jobsPrefix), "/retry")
			id = strings.Trim(id, "/")
			if id == "" {
				http.NotFound(w, r)
				return
			}

			rec, req, err := s.jobStore.BeginRetry(id)
			if err != nil {
				switch {
				case errors.Is(err, jobs.ErrJobNotFound):
					http.Error(w, err.Error(), http.StatusNotFound)
				case errors.Is(err, jobs.ErrJobNotFailed):
					http.Error(w, err.Error(), http.StatusConflict)
				default:
					http.Error(w, err.Error(), http.StatusGone)
				}
				return
			}

			printErr := printer.Print(req)
			updated := s.jobStore.Complete(rec.ID, printErr, req)
			if printErr != nil {
				log.Printf("Retry print error (job=%s attempt=%d): %v", rec.ID, updated.Attempts, printErr)
				http.Error(w, printErr.Error(), http.StatusInternalServerError)
				return
			}

			writeJSON(w, http.StatusOK, map[string]any{
				"status":   "printed",
				"job_id":   updated.ID,
				"attempts": updated.Attempts,
			})
		})))

		mux.HandleFunc(prefix+"/diagnostics", s.requireAuthIfLAN(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			details, err := printer.GetPrinterDetails()
			printersErr := ""
			if err != nil {
				printersErr = err.Error()
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"app":                  "Autobasix Print",
				"version":              version.Version,
				"os":                   runtime.GOOS,
				"arch":                 runtime.GOARCH,
				"pid":                  os.Getpid(),
				"uptime_seconds":       int64(time.Since(s.startedAt).Seconds()),
				"listen_addr":          s.cfg.ListenAddr,
				"port":                 s.port,
				"require_token_on_lan": s.cfg.RequireTokenOnLAN,
				"printers":             details,
				"printers_error":       printersErr,
				"devices":              s.registry.List(r.Context()),
				"jobs_summary":         s.jobStore.Summary(),
				"cloud_relay":          s.relay.Status(),
				"last_update_check":    s.updater.LastCheck(),
				"recent_logs":          logger.Default().Recent(50),
			})
		}))

		mux.HandleFunc(prefix+"/devices", s.requireAuthIfLAN(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			list := s.registry.List(r.Context())
			writeJSON(w, http.StatusOK, map[string]any{
				"devices": list,
				"count":   len(list),
			})
		}))

		mux.HandleFunc(prefix+"/update/check", s.requireAuthIfLAN(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			res, err := s.updater.Check(r.Context())
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			writeJSON(w, http.StatusOK, res)
		}))

		mux.HandleFunc(prefix+"/update/apply", s.requireAuthIfLAN(antiCSRF(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			res, err := s.updater.Apply(r.Context())
			if err != nil {
				switch {
				case errors.Is(err, updater.ErrQueueBusy):
					http.Error(w, err.Error(), http.StatusConflict)
				case errors.Is(err, updater.ErrNoUpdateAvailable):
					http.Error(w, err.Error(), http.StatusConflict)
				case errors.Is(err, updater.ErrManagedByPackage):
					http.Error(w, err.Error(), http.StatusBadRequest)
				default:
					http.Error(w, err.Error(), http.StatusInternalServerError)
				}
				return
			}
			writeJSON(w, http.StatusOK, res)
		})))

		mux.HandleFunc(prefix+"/cloud/status", s.requireAuthIfLAN(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			writeJSON(w, http.StatusOK, s.relay.Status())
		}))

		mux.HandleFunc(prefix+"/cloud/pair", s.requireAuthIfLAN(antiCSRF(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			var req cloud.PairRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, "Bad request", http.StatusBadRequest)
				return
			}
			st, err := s.relay.Pair(r.Context(), req)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			writeJSON(w, http.StatusOK, st)
		})))

		mux.HandleFunc(prefix+"/cloud/unpair", s.requireAuthIfLAN(antiCSRF(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			st := s.relay.Unpair()
			writeJSON(w, http.StatusOK, st)
		})))

		// Endpoint secreto local para apagar gracefulmente la instancia vieja.
		// Útil para los instaladores de Windows (.exe) y Linux (.deb)
		mux.HandleFunc(prefix+"/shutdown", browserFormCSRFGuard(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
				return
			}
			// SOLO permitir shutdown desde la misma máquina por seguridad
			if !isLoopbackRemote(r.RemoteAddr) {
				http.Error(w, "Forbidden", http.StatusForbidden)
				return
			}

			writeJSON(w, http.StatusOK, map[string]string{"status": "shutting down"})
			log.Println("Recibida señal de shutdown, cerrando...")

			if s.onShutdown != nil {
				go s.onShutdown()
			}
		}))
	}

	// Register both unversioned routes (backwards compatibility) and /v1 routes.
	registerRoutes("")
	registerRoutes("/v1")

	c := cors.New(cors.Options{
		AllowOriginFunc:  isAllowedOrigin,
		AllowedMethods:   []string{"GET", "POST", "OPTIONS"},
		AllowedHeaders:   []string{"Content-Type", "Authorization", "X-Requested-With", "X-Autobasix-Token"},
		AllowCredentials: true,
		Debug:            false,
	})

	return privateNetworkAccessMiddleware(c.Handler(mux))
}

func (s *Server) Start() error {
	addr := fmt.Sprintf("%s:%s", s.cfg.ListenAddr, s.port)
	srv := &http.Server{
		Addr:              addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	var ln net.Listener
	var err error
	for attempt := 0; attempt < 6; attempt++ {
		ln, err = net.Listen("tcp", addr)
		if err == nil {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if err != nil {
		return err
	}

	log.Printf("Starting Autobasix Print v%s on %s (lan_token=%v)", version.Version, addr, s.cfg.RequireTokenOnLAN)
	return srv.Serve(ln)
}

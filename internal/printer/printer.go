package printer

import (
	"encoding/base64"
	"fmt"
	"strings"
	"sync"
)

// PrintOptions defines optional job configuration for raw and PDF print jobs.
type PrintOptions struct {
	Copies      int    `json:"copies,omitempty"`
	PaperSize   string `json:"paper_size,omitempty"`  // e.g. "A4", "LETTER", "A5"
	Orientation string `json:"orientation,omitempty"` // "portrait" | "landscape"
	JobName     string `json:"job_name,omitempty"`
}

// PrintRequest represents the JSON payload from the PWA.
type PrintRequest struct {
	JobID   string        `json:"job_id,omitempty"`
	Type    string        `json:"type"`             // "usb", "network", "default"
	Target  string        `json:"target"`           // Printer name (OS) or IP:PORT
	Format  string        `json:"format,omitempty"` // "raw" (default) | "pdf"
	Data    string        `json:"data"`             // Base64 encoded raw bytes or PDF bytes
	Options *PrintOptions `json:"options,omitempty"`
}

// PrinterInfo provides rich metadata about an installed OS printer.
type PrinterInfo struct {
	Name         string `json:"name"`
	IsDefault    bool   `json:"is_default"`
	Status       string `json:"status"`
	StatusDetail string `json:"status_detail,omitempty"`
}

// ProbeRequest asks the bridge to test connectivity/health of a printer target.
type ProbeRequest struct {
	Type        string `json:"type"`
	Target      string `json:"target"`
	CheckEscPos bool   `json:"check_escpos,omitempty"`
}

// ProbeResult describes the reachability and status of a printer target.
type ProbeResult struct {
	Type         string `json:"type"`
	Target       string `json:"target"`
	Reachable    bool   `json:"reachable"`
	Status       string `json:"status"`
	StatusDetail string `json:"status_detail,omitempty"`
	LatencyMs    int64  `json:"latency_ms"`
}

// DecodeData converts the base64 string back to raw bytes.
func (req *PrintRequest) DecodeData() ([]byte, error) {
	return base64.StdEncoding.DecodeString(req.Data)
}

// NormalizedFormat returns the lowercased format defaulting to "raw".
func (req *PrintRequest) NormalizedFormat() string {
	f := strings.ToLower(strings.TrimSpace(req.Format))
	if f == "" {
		return "raw"
	}
	return f
}

// NormalizedOptions returns safe defaults for print job options.
func (req *PrintRequest) NormalizedOptions() PrintOptions {
	opts := PrintOptions{
		Copies:      1,
		PaperSize:   "A4",
		Orientation: "portrait",
		JobName:     "Autobasix Document",
	}
	if req.Options == nil {
		return opts
	}
	if req.Options.Copies > 1 {
		if req.Options.Copies > 50 {
			opts.Copies = 50
		} else {
			opts.Copies = req.Options.Copies
		}
	}
	if p := strings.ToUpper(strings.TrimSpace(req.Options.PaperSize)); p != "" {
		opts.PaperSize = p
	}
	if o := strings.ToLower(strings.TrimSpace(req.Options.Orientation)); o == "landscape" || o == "portrait" {
		opts.Orientation = o
	}
	if j := strings.TrimSpace(req.Options.JobName); j != "" {
		opts.JobName = j
	}
	return opts
}

var (
	targetLocksMu sync.Mutex
	targetLocks   = make(map[string]*sync.Mutex)
)

func lockForTarget(printerType, target string) func() {
	key := strings.ToLower(strings.TrimSpace(printerType)) + "::" + strings.TrimSpace(target)
	targetLocksMu.Lock()
	mu, ok := targetLocks[key]
	if !ok {
		mu = &sync.Mutex{}
		targetLocks[key] = mu
	}
	targetLocksMu.Unlock()

	mu.Lock()
	return mu.Unlock
}

// GetPrinters returns a list of installed printer names on the OS.
func GetPrinters() ([]string, error) {
	return getOSPrinters()
}

// GetPrinterDetails returns installed OS printers including default flag and status.
func GetPrinterDetails() ([]PrinterInfo, error) {
	return getOSPrinterDetails()
}

// Probe checks connectivity and health for a network or OS printer target.
func Probe(req ProbeRequest) (ProbeResult, error) {
	t := strings.ToLower(strings.TrimSpace(req.Type))
	switch t {
	case "network":
		p := &NetworkPrinter{}
		return p.Probe(req.Target, req.CheckEscPos)
	case "usb", "default":
		details, err := getOSPrinterDetails()
		if err != nil {
			return ProbeResult{}, err
		}
		target := strings.TrimSpace(req.Target)
		for _, d := range details {
			if (target == "" || target == "default") && d.IsDefault {
				return ProbeResult{
					Type:         t,
					Target:       d.Name,
					Reachable:    d.Status != "offline" && d.Status != "error",
					Status:       d.Status,
					StatusDetail: d.StatusDetail,
				}, nil
			}
			if d.Name == target {
				return ProbeResult{
					Type:         t,
					Target:       d.Name,
					Reachable:    d.Status != "offline" && d.Status != "error",
					Status:       d.Status,
					StatusDetail: d.StatusDetail,
				}, nil
			}
		}
		return ProbeResult{
			Type:         t,
			Target:       req.Target,
			Reachable:    false,
			Status:       "not_found",
			StatusDetail: "printer not installed in OS spooler",
		}, nil
	default:
		return ProbeResult{}, fmt.Errorf("unsupported printer type: %s", req.Type)
	}
}

// Print routes the job to the correct transport and format implementation,
// serialized per destination printer to prevent concurrent buffer collisions.
func Print(req PrintRequest) error {
	format := req.NormalizedFormat()
	if format != "raw" && format != "pdf" {
		return fmt.Errorf("unsupported print format: %s", req.Format)
	}

	data, err := req.DecodeData()
	if err != nil {
		return fmt.Errorf("invalid base64 data: %w", err)
	}
	if len(data) == 0 {
		return fmt.Errorf("empty print payload")
	}

	opts := req.NormalizedOptions()
	unlock := lockForTarget(req.Type, req.Target)
	defer unlock()

	switch req.Type {
	case "network":
		if format == "pdf" {
			return fmt.Errorf("pdf format requires an OS/spooler printer (type 'usb' or 'default'), not raw TCP 9100")
		}
		p := &NetworkPrinter{}
		for i := 0; i < opts.Copies; i++ {
			if err := p.Print(req.Target, data); err != nil {
				return err
			}
		}
		return nil
	case "usb", "default":
		p := &OSPrinter{}
		if format == "pdf" {
			return p.PrintPDF(req.Target, data, opts)
		}
		for i := 0; i < opts.Copies; i++ {
			if err := p.Print(req.Target, data); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("unsupported printer type: %s", req.Type)
	}
}

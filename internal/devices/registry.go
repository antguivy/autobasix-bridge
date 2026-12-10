package devices

import (
	"context"
	"fmt"
	"sort"
	"sync"

	"github.com/autobasix/autobasix-bridge/internal/printer"
)

// Kind identifies the hardware device category managed by the agent.
type Kind string

const (
	KindPrinter         Kind = "printer"
	KindScale           Kind = "scale"
	KindScanner         Kind = "scanner"
	KindCustomerDisplay Kind = "customer_display"
)

// Descriptor represents a serialized hardware device returned by GET /v1/devices.
type Descriptor struct {
	ID           string         `json:"id"`
	Kind         Kind           `json:"kind"`
	Name         string         `json:"name"`
	Transport    string         `json:"transport"`
	Status       string         `json:"status"`
	StatusDetail string         `json:"status_detail,omitempty"`
	IsDefault    bool           `json:"is_default,omitempty"`
	Metadata     map[string]any `json:"metadata,omitempty"`
}

// Device is the extension point for non-printer hardware (scales, HID scanners, displays).
type Device interface {
	ID() string
	Kind() Kind
	Descriptor(ctx context.Context) Descriptor
	Probe(ctx context.Context) Descriptor
	Close() error
}

// Registry maintains registered hardware devices and dynamically merges OS printers.
type Registry struct {
	mu      sync.RWMutex
	devices map[string]Device
}

func NewRegistry() *Registry {
	return &Registry{
		devices: make(map[string]Device),
	}
}

func (r *Registry) Register(dev Device) error {
	if dev == nil || dev.ID() == "" {
		return fmt.Errorf("device and device ID are required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.devices[dev.ID()] = dev
	return nil
}

func (r *Registry) Unregister(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if dev, ok := r.devices[id]; ok {
		_ = dev.Close()
		delete(r.devices, id)
	}
}

// List returns all registered hardware devices plus discovered OS printers.
func (r *Registry) List(ctx context.Context) []Descriptor {
	out := make([]Descriptor, 0, 8)

	if osPrinters, err := printer.GetPrinterDetails(); err == nil {
		for _, p := range osPrinters {
			status := p.Status
			if status == "" {
				status = "unknown"
			}
			out = append(out, Descriptor{
				ID:           "printer:os:" + p.Name,
				Kind:         KindPrinter,
				Name:         p.Name,
				Transport:    "os_spooler",
				Status:       status,
				StatusDetail: p.StatusDetail,
				IsDefault:    p.IsDefault,
				Metadata: map[string]any{
					"formats": []string{"raw", "pdf"},
				},
			})
		}
	}

	r.mu.RLock()
	custom := make([]Device, 0, len(r.devices))
	for _, d := range r.devices {
		custom = append(custom, d)
	}
	r.mu.RUnlock()

	for _, d := range custom {
		out = append(out, d.Descriptor(ctx))
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Name < out[j].Name
	})

	return out
}

// Probe runs a live health check for a registered device ID or OS printer.
func (r *Registry) Probe(ctx context.Context, id string) (Descriptor, bool) {
	r.mu.RLock()
	dev, ok := r.devices[id]
	r.mu.RUnlock()
	if ok {
		return dev.Probe(ctx), true
	}

	for _, d := range r.List(ctx) {
		if d.ID == id {
			return d, true
		}
	}
	return Descriptor{}, false
}

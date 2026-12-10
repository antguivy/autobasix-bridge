package devices

import (
	"context"
	"testing"
)

type stubScale struct {
	id string
}

func (s *stubScale) ID() string { return s.id }
func (s *stubScale) Kind() Kind { return KindScale }
func (s *stubScale) Descriptor(_ context.Context) Descriptor {
	return Descriptor{
		ID:        s.id,
		Kind:      KindScale,
		Name:      "Balanza Serial CAS PD-II",
		Transport: "serial",
		Status:    "ready",
	}
}
func (s *stubScale) Probe(ctx context.Context) Descriptor { return s.Descriptor(ctx) }
func (s *stubScale) Close() error                         { return nil }

func TestRegistryRegistersAndProbesCustomDevices(t *testing.T) {
	reg := NewRegistry()
	if err := reg.Register(&stubScale{id: "scale:com3"}); err != nil {
		t.Fatalf("Register failed: %v", err)
	}

	ctx := context.Background()
	list := reg.List(ctx)
	found := false
	for _, d := range list {
		if d.ID == "scale:com3" && d.Kind == KindScale {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected custom scale device in Registry.List, got %+v", list)
	}

	probed, ok := reg.Probe(ctx, "scale:com3")
	if !ok || probed.Status != "ready" {
		t.Fatalf("Probe failed: ok=%v probed=%+v", ok, probed)
	}

	reg.Unregister("scale:com3")
	if _, ok := reg.Probe(ctx, "scale:com3"); ok {
		t.Fatalf("expected unregistered device to be removed")
	}
}

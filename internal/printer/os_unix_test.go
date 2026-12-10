//go:build !windows
// +build !windows

package printer

import "testing"

func TestParseLpstatPrinters(t *testing.T) {
	sample := `printer EPSON_TM_T20 is idle.  enabled since Tue 09 Dec 2026 08:00:00 PM -05
printer Kitchen_Printer now printing Kitchen_Printer-42.  enabled since Tue 09 Dec 2026 08:01:00 PM -05
printer HP_Office disabled since Tue 09 Dec 2026 07:50:00 PM -05 -
	Paused
printer Zebra_Label is idle.  enabled since Tue 09 Dec 2026 07:00:00 PM -05 (offline)`

	got := parseLpstatPrinters(sample)
	if len(got) != 4 {
		t.Fatalf("expected 4 parsed printers, got %d", len(got))
	}
	if got[0].Name != "EPSON_TM_T20" || got[0].Status != "ready" {
		t.Fatalf("unexpected entry 0: %+v", got[0])
	}
	if got[1].Name != "Kitchen_Printer" || got[1].Status != "printing" {
		t.Fatalf("unexpected entry 1: %+v", got[1])
	}
	if got[2].Name != "HP_Office" || got[2].Status != "paused" {
		t.Fatalf("unexpected entry 2: %+v", got[2])
	}
	if got[3].Name != "Zebra_Label" || got[3].Status != "offline" {
		t.Fatalf("unexpected entry 3: %+v", got[3])
	}
}

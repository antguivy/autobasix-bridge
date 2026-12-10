package printer

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestPrintRejectsUnsupportedBluetoothTransport(t *testing.T) {
	payload := base64.StdEncoding.EncodeToString([]byte{0x1b, 0x40})
	err := Print(PrintRequest{
		Type:   "bluetooth",
		Target: "00:11:22:33:44:55",
		Data:   payload,
	})
	if err == nil {
		t.Fatal("expected Print to reject bluetooth transport, got nil")
	}
	if !strings.Contains(err.Error(), "unsupported printer type: bluetooth") {
		t.Fatalf("unexpected error message: %v", err)
	}
}

func TestPrintRejectsInvalidBase64(t *testing.T) {
	err := Print(PrintRequest{
		Type:   "usb",
		Target: "default",
		Data:   "!!!not-base64!!!",
	})
	if err == nil {
		t.Fatal("expected Print to reject invalid base64 payload, got nil")
	}
}

func TestPrintRejectsUnsupportedFormat(t *testing.T) {
	payload := base64.StdEncoding.EncodeToString([]byte("hello"))
	err := Print(PrintRequest{
		Type:   "usb",
		Target: "default",
		Format: "docx",
		Data:   payload,
	})
	if err == nil || !strings.Contains(err.Error(), "unsupported print format: docx") {
		t.Fatalf("expected unsupported print format error, got: %v", err)
	}
}

func TestPrintRejectsPdfOverRawTcpNetwork(t *testing.T) {
	payload := base64.StdEncoding.EncodeToString([]byte("%PDF-1.4"))
	err := Print(PrintRequest{
		Type:   "network",
		Target: "192.168.1.50:9100",
		Format: "pdf",
		Data:   payload,
	})
	if err == nil || !strings.Contains(err.Error(), "pdf format requires an OS/spooler printer") {
		t.Fatalf("expected network pdf rejection, got: %v", err)
	}
}

func TestPrintRequestNormalizedOptions(t *testing.T) {
	req := PrintRequest{
		Options: &PrintOptions{
			Copies:      99,
			PaperSize:   " letter ",
			Orientation: "LANDSCAPE",
			JobName:     "  Factura F001  ",
		},
	}
	opts := req.NormalizedOptions()
	if opts.Copies != 50 {
		t.Fatalf("expected clamped copies 50, got %d", opts.Copies)
	}
	if opts.PaperSize != "LETTER" {
		t.Fatalf("expected LETTER, got %s", opts.PaperSize)
	}
	if opts.Orientation != "landscape" {
		t.Fatalf("expected landscape, got %s", opts.Orientation)
	}
	if opts.JobName != "Factura F001" {
		t.Fatalf("expected trimmed JobName, got %q", opts.JobName)
	}
}

package printer

import (
	"encoding/base64"
	"fmt"
)

// PrintRequest represents the JSON payload from the PWA
type PrintRequest struct {
	Type   string `json:"type"`   // "usb", "network", "bluetooth", "default"
	Target string `json:"target"` // Printer name (Windows) or IP address
	Data   string `json:"data"`   // Base64 encoded ESC/POS bytes
}

// DecodeData converts the base64 string back to raw bytes
func (req *PrintRequest) DecodeData() ([]byte, error) {
	return base64.StdEncoding.DecodeString(req.Data)
}

// Printer is the interface for different printing strategies
type Printer interface {
	Print(target string, data []byte) error
}

// GetPrinters returns a list of installed printers on the OS
func GetPrinters() ([]string, error) {
	return getOSPrinters()
}

// Print routes the job to the correct implementation
func Print(req PrintRequest) error {
	data, err := req.DecodeData()
	if err != nil {
		return fmt.Errorf("invalid base64 data: %w", err)
	}

	switch req.Type {
	case "network":
		p := &NetworkPrinter{}
		return p.Print(req.Target, data)
	case "usb", "default":
		p := &OSPrinter{}
		return p.Print(req.Target, data)
	default:
		return fmt.Errorf("unsupported printer type: %s", req.Type)
	}
}

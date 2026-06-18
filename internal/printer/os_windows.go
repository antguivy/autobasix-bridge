//go:build windows
// +build windows

package printer

import (
	"fmt"
	"github.com/alexbrainman/printer"
)

type OSPrinter struct{}

func (o *OSPrinter) Print(target string, data []byte) error {
	var printerName string
	
	if target == "" || target == "default" {
		name, err := printer.Default()
		if err != nil {
			return fmt.Errorf("could not find default printer: %w", err)
		}
		printerName = name
	} else {
		printerName = target
	}

	p, err := printer.Open(printerName)
	if err != nil {
		return fmt.Errorf("failed to open printer %s: %w", printerName, err)
	}
	defer p.Close()

	err = p.StartDocument("Autobasix POS Receipt", "RAW")
	if err != nil {
		return fmt.Errorf("failed to start document: %w", err)
	}
	defer p.EndDocument()

	err = p.StartPage()
	if err != nil {
		return fmt.Errorf("failed to start page: %w", err)
	}
	defer p.EndPage()

	_, err = p.Write(data)
	if err != nil {
		return fmt.Errorf("failed to write raw data: %w", err)
	}

	return nil
}

func getOSPrinters() ([]string, error) {
	names, err := printer.ReadNames()
	if err != nil {
		return nil, err
	}
	return names, nil
}

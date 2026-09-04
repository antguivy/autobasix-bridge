//go:build !windows
// +build !windows

package printer

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
)

type OSPrinter struct{}

func (o *OSPrinter) Print(target string, data []byte) error {
	destination := target
	if destination == "" || destination == "default" {
		printers, _ := getOSPrinters()
		if len(printers) > 0 {
			destination = printers[0]
		}
	}

	args := []string{"-o", "raw"}
	if destination != "" && destination != "default" {
		args = append(args, "-d", destination)
	}

	cmd := exec.Command("lp", args...)
	cmd.Stdin = bytes.NewReader(data)

	out, err := cmd.CombinedOutput()
	if err != nil {
		// Fallback si la orden directa de lp falló por falta de default destination
		if strings.Contains(string(out), "No default destination") {
			printers, _ := getOSPrinters()
			if len(printers) > 0 {
				fallbackCmd := exec.Command("lp", "-o", "raw", "-d", printers[0])
				fallbackCmd.Stdin = bytes.NewReader(data)
				fallbackOut, fallbackErr := fallbackCmd.CombinedOutput()
				if fallbackErr == nil {
					return nil
				}
				return fmt.Errorf("lp print fallback to %s failed: %w, output: %s", printers[0], fallbackErr, string(fallbackOut))
			}
		}
		return fmt.Errorf("lp print failed: %w, output: %s", err, string(out))
	}

	return nil
}

func getOSPrinters() ([]string, error) {
	cmd := exec.Command("lpstat", "-p")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("lpstat failed: %w", err)
	}

	var printers []string
	lines := strings.Split(string(out), "\n")
	for _, line := range lines {
		if strings.HasPrefix(line, "printer ") {
			parts := strings.Split(line, " ")
			if len(parts) > 1 {
				printers = append(printers, parts[1])
			}
		}
	}

	return printers, nil
}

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
	args := []string{"-o", "raw"}
	
	if target != "" && target != "default" {
		args = append(args, "-d", target)
	}

	cmd := exec.Command("lp", args...)
	cmd.Stdin = bytes.NewReader(data)
	
	out, err := cmd.CombinedOutput()
	if err != nil {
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

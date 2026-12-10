//go:build !windows
// +build !windows

package printer

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

const lpCommandTimeout = 30 * time.Second

type OSPrinter struct{}

func resolveUnixDestination(target string) string {
	trimmed := strings.TrimSpace(target)
	if trimmed != "" && trimmed != "default" {
		return trimmed
	}
	details, err := getOSPrinterDetails()
	if err != nil || len(details) == 0 {
		return ""
	}
	for _, d := range details {
		if d.IsDefault {
			return d.Name
		}
	}
	return details[0].Name
}

func runLPWithFallback(argsBuilder func(dest string) []string, target string, stdin []byte) error {
	dest := resolveUnixDestination(target)
	run := func(d string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), lpCommandTimeout)
		defer cancel()
		cmd := exec.CommandContext(ctx, "lp", argsBuilder(d)...)
		if stdin != nil {
			cmd.Stdin = bytes.NewReader(stdin)
		}
		return cmd.CombinedOutput()
	}

	out, err := run(dest)
	if err != nil && strings.Contains(string(out), "No default destination") {
		if printers, pErr := getOSPrinters(); pErr == nil && len(printers) > 0 && printers[0] != dest {
			if fbOut, fbErr := run(printers[0]); fbErr == nil {
				return nil
			} else {
				return fmt.Errorf("lp fallback to %s failed: %w, output: %s", printers[0], fbErr, string(fbOut))
			}
		}
	}
	if err != nil {
		return fmt.Errorf("lp print failed: %w, output: %s", err, string(out))
	}
	return nil
}

func (o *OSPrinter) Print(target string, data []byte) error {
	return runLPWithFallback(func(dest string) []string {
		args := []string{"-o", "raw"}
		if dest != "" && dest != "default" {
			args = append(args, "-d", dest)
		}
		return args
	}, target, data)
}

func (o *OSPrinter) PrintPDF(target string, pdfData []byte, opts PrintOptions) error {
	tmpFile, err := os.CreateTemp("", "autobasix-print-*.pdf")
	if err != nil {
		return fmt.Errorf("could not create temp PDF file: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)

	if _, err := tmpFile.Write(pdfData); err != nil {
		tmpFile.Close()
		return fmt.Errorf("could not write temp PDF file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("could not close temp PDF file: %w", err)
	}

	return runLPWithFallback(func(dest string) []string {
		args := make([]string, 0, 10)
		if dest != "" && dest != "default" {
			args = append(args, "-d", dest)
		}
		if opts.Copies > 1 {
			args = append(args, "-n", fmt.Sprintf("%d", opts.Copies))
		}
		if opts.JobName != "" {
			args = append(args, "-t", opts.JobName)
		}
		if media := mapCupsMedia(opts.PaperSize); media != "" {
			args = append(args, "-o", "media="+media)
		}
		if opts.Orientation == "landscape" {
			args = append(args, "-o", "landscape")
		}
		args = append(args, tmpPath)
		return args
	}, target, nil)
}

func mapCupsMedia(paperSize string) string {
	switch strings.ToUpper(strings.TrimSpace(paperSize)) {
	case "A4":
		return "A4"
	case "A5":
		return "A5"
	case "LETTER":
		return "Letter"
	case "LEGAL":
		return "Legal"
	default:
		return ""
	}
}

func parseLpstatPrinters(output string) []PrinterInfo {
	var entries []PrinterInfo
	lines := strings.Split(output, "\n")
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if !strings.HasPrefix(line, "printer ") {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(line, "printer "))
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		name := fields[0]
		detail := strings.TrimSpace(strings.TrimPrefix(rest, name))
		lower := strings.ToLower(detail)

		status := "unknown"
		switch {
		case strings.Contains(lower, "offline") || strings.Contains(lower, "unplugged"):
			status = "offline"
		case strings.Contains(lower, "disabled") || strings.Contains(lower, "paused"):
			status = "paused"
		case strings.Contains(lower, "error") || strings.Contains(lower, "fault"):
			status = "error"
		case strings.Contains(lower, "now printing"):
			status = "printing"
		case strings.Contains(lower, "is idle"):
			status = "ready"
		}

		entries = append(entries, PrinterInfo{
			Name:         name,
			Status:       status,
			StatusDetail: detail,
		})
	}
	return entries
}

func getOSPrinters() ([]string, error) {
	details, err := getOSPrinterDetails()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(details))
	for _, d := range details {
		names = append(names, d.Name)
	}
	return names, nil
}

func getOSPrinterDetails() ([]PrinterInfo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, "lpstat", "-p")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("lpstat failed: %w", err)
	}

	details := parseLpstatPrinters(string(out))

	defaultPrinter := ""
	defCtx, defCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer defCancel()
	if defOut, defErr := exec.CommandContext(defCtx, "lpstat", "-d").CombinedOutput(); defErr == nil {
		// Format: "system default destination: <name>"
		text := string(defOut)
		if idx := strings.LastIndex(text, ":"); idx != -1 {
			defaultPrinter = strings.TrimSpace(text[idx+1:])
		}
	}

	for i := range details {
		details[i].IsDefault = defaultPrinter != "" && details[i].Name == defaultPrinter
	}
	return details, nil
}

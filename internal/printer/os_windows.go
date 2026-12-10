//go:build windows
// +build windows

package printer

import (
	"fmt"
	"strings"
	"syscall"
	"unsafe"

	"github.com/alexbrainman/printer"
)

var procGetPrinterW = winspool.NewProc("GetPrinterW")

const (
	winPrinterAttrWorkOffline      = 0x00000400
	winPrinterStatusPaused         = 0x00000001
	winPrinterStatusError          = 0x00000002
	winPrinterStatusPaperJam       = 0x00000008
	winPrinterStatusPaperOut       = 0x00000010
	winPrinterStatusOffline        = 0x00000080
	winPrinterStatusPrinting       = 0x00000400
	winPrinterStatusNotAvailable   = 0x00001000
	winPrinterStatusUserInterv     = 0x00100000
)

type printerInfo2W struct {
	pServerName         *uint16
	pPrinterName        *uint16
	pShareName          *uint16
	pPortName           *uint16
	pDriverName         *uint16
	pComment            *uint16
	pLocation           *uint16
	pDevMode            uintptr
	pSepFile            *uint16
	pPrintProcessor     *uint16
	pDatatype           *uint16
	pParameters         *uint16
	pSecurityDescriptor uintptr
	Attributes          uint32
	Priority            uint32
	DefaultPriority     uint32
	StartTime           uint32
	UntilTime           uint32
	Status              uint32
	cJobs               uint32
	AveragePPM          uint32
}

type OSPrinter struct{}

func resolveWindowsPrinterName(target string) (string, error) {
	if target == "" || target == "default" {
		name, err := printer.Default()
		if err != nil {
			return "", fmt.Errorf("could not find default printer: %w", err)
		}
		return name, nil
	}
	return target, nil
}

func (o *OSPrinter) Print(target string, data []byte) error {
	printerName, err := resolveWindowsPrinterName(target)
	if err != nil {
		return err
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

func queryWindowsPrinterStatus(printerName string) (string, string) {
	namePtr, err := syscall.UTF16PtrFromString(printerName)
	if err != nil {
		return "unknown", ""
	}

	var hPrinter uintptr
	r1, _, _ := procOpenPrinterW.Call(uintptr(unsafe.Pointer(namePtr)), uintptr(unsafe.Pointer(&hPrinter)), 0)
	if r1 == 0 || hPrinter == 0 {
		return "unknown", ""
	}
	defer procClosePrinter.Call(hPrinter)

	var needed uint32
	procGetPrinterW.Call(hPrinter, 2, 0, 0, uintptr(unsafe.Pointer(&needed)))
	if needed < uint32(unsafe.Sizeof(printerInfo2W{})) {
		return "unknown", ""
	}

	buf := make([]byte, needed)
	ret, _, _ := procGetPrinterW.Call(hPrinter, 2, uintptr(unsafe.Pointer(&buf[0])), uintptr(needed), uintptr(unsafe.Pointer(&needed)))
	if ret == 0 {
		return "unknown", ""
	}

	info := (*printerInfo2W)(unsafe.Pointer(&buf[0]))
	var reasons []string
	status := "ready"

	if info.Attributes&winPrinterAttrWorkOffline != 0 || info.Status&winPrinterStatusOffline != 0 || info.Status&winPrinterStatusNotAvailable != 0 {
		status = "offline"
		reasons = append(reasons, "offline")
	}
	if info.Status&winPrinterStatusPaperOut != 0 {
		status = "error"
		reasons = append(reasons, "paper out")
	}
	if info.Status&winPrinterStatusPaperJam != 0 {
		status = "error"
		reasons = append(reasons, "paper jam")
	}
	if info.Status&winPrinterStatusError != 0 || info.Status&winPrinterStatusUserInterv != 0 {
		if status == "ready" {
			status = "error"
		}
		reasons = append(reasons, "printer error")
	}
	if info.Status&winPrinterStatusPaused != 0 {
		if status == "ready" {
			status = "paused"
		}
		reasons = append(reasons, "paused")
	}
	if info.Status&winPrinterStatusPrinting != 0 && status == "ready" {
		status = "printing"
	}

	if len(reasons) == 0 && info.cJobs > 0 {
		return status, fmt.Sprintf("%d queued jobs", info.cJobs)
	}
	return status, strings.Join(reasons, ", ")
}

func getOSPrinters() ([]string, error) {
	names, err := printer.ReadNames()
	if err != nil {
		return nil, err
	}
	return names, nil
}

func getOSPrinterDetails() ([]PrinterInfo, error) {
	names, err := getOSPrinters()
	if err != nil {
		return nil, err
	}

	defaultName, _ := printer.Default()
	details := make([]PrinterInfo, 0, len(names))
	for _, name := range names {
		status, detail := queryWindowsPrinterStatus(name)
		details = append(details, PrinterInfo{
			Name:         name,
			IsDefault:    defaultName != "" && name == defaultName,
			Status:       status,
			StatusDetail: detail,
		})
	}
	return details, nil
}

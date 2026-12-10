//go:build windows
// +build windows

package printer

import (
	"fmt"
	"image"
	"math"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"golang.org/x/sys/windows"
)

var (
	gdi32                = windows.NewLazySystemDLL("gdi32.dll")
	winspool             = windows.NewLazySystemDLL("winspool.drv")
	procCreateDCW        = gdi32.NewProc("CreateDCW")
	procDeleteDC         = gdi32.NewProc("DeleteDC")
	procStartDocW        = gdi32.NewProc("StartDocW")
	procEndDoc           = gdi32.NewProc("EndDoc")
	procStartPage        = gdi32.NewProc("StartPage")
	procEndPage          = gdi32.NewProc("EndPage")
	procGetDeviceCaps    = gdi32.NewProc("GetDeviceCaps")
	procSetStretchBltMod = gdi32.NewProc("SetStretchBltMode")
	procStretchDIBits    = gdi32.NewProc("StretchDIBits")

	procOpenPrinterW      = winspool.NewProc("OpenPrinterW")
	procClosePrinter      = winspool.NewProc("ClosePrinter")
	procDocumentPropsW    = winspool.NewProc("DocumentPropertiesW")
)

const (
	horzRes          = 8
	vertRes          = 10
	logPixelsX       = 88
	halftone         = 4
	dibRGBColors     = 0
	srcCopy          = 0x00CC0020
	biRGB            = 0
	dmOutBuffer      = 2
	dmInBuffer       = 8
	dmOrientation    = 0x00000001
	dmPaperSize      = 0x00000002
	dmOrientPortrait = 1
	dmOrientLandsc   = 2
	dmPaperLetter    = 1
	dmPaperLegal     = 5
	dmPaperA4        = 9
	dmPaperA5        = 11
)

type docInfoW struct {
	cbSize       int32
	lpszDocName  *uint16
	lpszOutput   *uint16
	lpszDatatype *uint16
	fwType       uint32
}

type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

type bitmapInfo struct {
	bmiHeader bitmapInfoHeader
	bmiColors [1]uint32
}

var (
	pdfPoolOnce sync.Once
	pdfPool     pdfium.Pool
	pdfPoolErr  error
)

func getPdfPool() (pdfium.Pool, error) {
	pdfPoolOnce.Do(func() {
		pdfPool, pdfPoolErr = webassembly.Init(webassembly.Config{
			MinIdle:  0,
			MaxIdle:  1,
			MaxTotal: 2,
		})
	})
	return pdfPool, pdfPoolErr
}

func (o *OSPrinter) PrintPDF(target string, pdfData []byte, opts PrintOptions) error {
	printerName, err := resolveWindowsPrinterName(target)
	if err != nil {
		return err
	}

	pool, err := getPdfPool()
	if err != nil {
		return fmt.Errorf("failed to initialize PDF renderer: %w", err)
	}

	instance, err := pool.GetInstance(30 * time.Second)
	if err != nil {
		return fmt.Errorf("failed to acquire PDF renderer instance: %w", err)
	}
	defer instance.Close()

	doc, err := instance.OpenDocument(&requests.OpenDocument{
		File: &pdfData,
	})
	if err != nil {
		return fmt.Errorf("failed to open PDF document: %w", err)
	}
	defer instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})

	pageCountResp, err := instance.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	if err != nil {
		return fmt.Errorf("failed to get PDF page count: %w", err)
	}
	if pageCountResp.PageCount == 0 {
		return fmt.Errorf("PDF document has 0 pages")
	}

	hdc, err := createWindowsPrinterDC(printerName, opts)
	if err != nil {
		return err
	}
	defer procDeleteDC.Call(hdc)

	jobNamePtr, err := syscall.UTF16PtrFromString(opts.JobName)
	if err != nil {
		return err
	}
	di := docInfoW{
		cbSize:      int32(unsafe.Sizeof(docInfoW{})),
		lpszDocName: jobNamePtr,
	}

	r1, _, callErr := procStartDocW.Call(hdc, uintptr(unsafe.Pointer(&di)))
	if int32(r1) <= 0 {
		return fmt.Errorf("StartDocW failed: %w", callErr)
	}
	defer procEndDoc.Call(hdc)

	pageW := int(getDeviceCap(hdc, horzRes))
	pageH := int(getDeviceCap(hdc, vertRes))
	dpiX := int(getDeviceCap(hdc, logPixelsX))
	if pageW <= 0 || pageH <= 0 {
		return fmt.Errorf("printer returned invalid printable area (%dx%d)", pageW, pageH)
	}

	renderDPI := dpiX
	if renderDPI < 150 {
		renderDPI = 150
	} else if renderDPI > 300 {
		renderDPI = 300
	}

	procSetStretchBltMod.Call(hdc, halftone)

	type renderedDIB struct {
		bgra []byte
		w    int
		h    int
	}
	var (
		cachedPages     []*renderedDIB
		cachedBytes     int
		maxCacheBytes   = 128 << 20 // 128 MiB on 64-bit
	)
	if runtime.GOARCH == "386" || runtime.GOARCH == "arm" {
		maxCacheBytes = 48 << 20 // Protect 32-bit address space from OOM
	}
	if opts.Copies > 1 {
		cachedPages = make([]*renderedDIB, pageCountResp.PageCount)
	}

	renderPage := func(pageIdx int) (*renderedDIB, error) {
		rendered, err := instance.RenderPageInDPI(&requests.RenderPageInDPI{
			DPI: renderDPI,
			Page: requests.Page{
				ByIndex: &requests.PageByIndex{
					Document: doc.Document,
					Index:    pageIdx,
				},
			},
			ImageFormat: requests.RenderImageFormatRGBA,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to render PDF page %d: %w", pageIdx+1, err)
		}

		rgba, ok := rendered.Result.RenderedImage.(*image.RGBA)
		if !ok || rgba == nil {
			rendered.Cleanup()
			return nil, fmt.Errorf("unexpected rendered image type for page %d", pageIdx+1)
		}

		bgra := rgbaToBGRADIB(rgba)
		srcW := rgba.Bounds().Dx()
		srcH := rgba.Bounds().Dy()
		rendered.Cleanup()

		return &renderedDIB{bgra: bgra, w: srcW, h: srcH}, nil
	}

	for copyIdx := 0; copyIdx < opts.Copies; copyIdx++ {
		for pageIdx := 0; pageIdx < pageCountResp.PageCount; pageIdx++ {
			var page *renderedDIB
			if cachedPages != nil && cachedPages[pageIdx] != nil {
				page = cachedPages[pageIdx]
			} else {
				var err error
				page, err = renderPage(pageIdx)
				if err != nil {
					return err
				}
				if cachedPages != nil && cachedBytes+len(page.bgra) <= maxCacheBytes {
					cachedPages[pageIdx] = page
					cachedBytes += len(page.bgra)
				}
			}

			if err := printDIBPage(hdc, page.bgra, page.w, page.h, pageW, pageH); err != nil {
				return fmt.Errorf("failed to print page %d: %w", pageIdx+1, err)
			}
		}
	}

	return nil
}

func printDIBPage(hdc uintptr, bgra []byte, srcW, srcH, pageW, pageH int) error {
	if srcW <= 0 || srcH <= 0 || len(bgra) == 0 {
		return fmt.Errorf("rendered PDF page has invalid dimensions (%dx%d)", srcW, srcH)
	}

	r1, _, callErr := procStartPage.Call(hdc)
	if int32(r1) <= 0 {
		return fmt.Errorf("StartPage failed: %w", callErr)
	}
	defer procEndPage.Call(hdc)

	scale := math.Min(float64(pageW)/float64(srcW), float64(pageH)/float64(srcH))
	dstW := int(math.Round(float64(srcW) * scale))
	dstH := int(math.Round(float64(srcH) * scale))
	dstX := (pageW - dstW) / 2
	dstY := (pageH - dstH) / 2

	bmi := bitmapInfo{
		bmiHeader: bitmapInfoHeader{
			biSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
			biWidth:       int32(srcW),
			biHeight:      -int32(srcH), // top-down DIB
			biPlanes:      1,
			biBitCount:    32,
			biCompression: biRGB,
			biSizeImage:   uint32(len(bgra)),
		},
	}

	ret, _, stretchErr := procStretchDIBits.Call(
		hdc,
		uintptr(dstX),
		uintptr(dstY),
		uintptr(dstW),
		uintptr(dstH),
		0,
		0,
		uintptr(srcW),
		uintptr(srcH),
		uintptr(unsafe.Pointer(&bgra[0])),
		uintptr(unsafe.Pointer(&bmi)),
		dibRGBColors,
		srcCopy,
	)
	if int32(ret) <= 0 {
		return fmt.Errorf("StretchDIBits failed: %w", stretchErr)
	}
	return nil
}

func rgbaToBGRADIB(rgba *image.RGBA) []byte {
	w := rgba.Bounds().Dx()
	h := rgba.Bounds().Dy()
	out := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		srcRow := y * rgba.Stride
		dstRow := y * w * 4
		for x := 0; x < w; x++ {
			si := srcRow + x*4
			di := dstRow + x*4
			out[di+0] = rgba.Pix[si+2] // B
			out[di+1] = rgba.Pix[si+1] // G
			out[di+2] = rgba.Pix[si+0] // R
			out[di+3] = rgba.Pix[si+3] // A
		}
	}
	return out
}

func getDeviceCap(hdc uintptr, index int) int32 {
	r1, _, _ := procGetDeviceCaps.Call(hdc, uintptr(index))
	return int32(r1)
}

func createWindowsPrinterDC(printerName string, opts PrintOptions) (uintptr, error) {
	driverPtr, _ := syscall.UTF16PtrFromString("WINSPOOL")
	devicePtr, err := syscall.UTF16PtrFromString(printerName)
	if err != nil {
		return 0, err
	}

	devModeBuf := buildConfiguredDevMode(devicePtr, opts)
	var devModePtr uintptr
	if len(devModeBuf) > 0 {
		devModePtr = uintptr(unsafe.Pointer(&devModeBuf[0]))
	}

	hdc, _, callErr := procCreateDCW.Call(
		uintptr(unsafe.Pointer(driverPtr)),
		uintptr(unsafe.Pointer(devicePtr)),
		0,
		devModePtr,
	)
	if hdc == 0 {
		return 0, fmt.Errorf("CreateDCW failed for printer %s: %w", printerName, callErr)
	}
	return hdc, nil
}

// buildConfiguredDevMode attempts to retrieve the printer's DEVMODEW and apply
// PaperSize and Orientation safely. Falls back to nil on unsupported drivers.
func buildConfiguredDevMode(devicePtr *uint16, opts PrintOptions) []byte {
	var hPrinter uintptr
	r1, _, _ := procOpenPrinterW.Call(uintptr(unsafe.Pointer(devicePtr)), uintptr(unsafe.Pointer(&hPrinter)), 0)
	if r1 == 0 || hPrinter == 0 {
		return nil
	}
	defer procClosePrinter.Call(hPrinter)

	size, _, _ := procDocumentPropsW.Call(0, hPrinter, uintptr(unsafe.Pointer(devicePtr)), 0, 0, 0)
	if int32(size) <= 80 {
		return nil
	}

	buf := make([]byte, int(size))
	ret, _, _ := procDocumentPropsW.Call(
		0,
		hPrinter,
		uintptr(unsafe.Pointer(devicePtr)),
		uintptr(unsafe.Pointer(&buf[0])),
		0,
		dmOutBuffer,
	)
	if int32(ret) != 1 {
		return nil
	}

	// Standard DEVMODEW offsets (unchanged across 32/64-bit Windows):
	// dmFields @ offset 72 (uint32), dmOrientation @ offset 76 (int16), dmPaperSize @ offset 78 (int16)
	fieldsPtr := (*uint32)(unsafe.Pointer(&buf[72]))
	orientPtr := (*int16)(unsafe.Pointer(&buf[76]))
	paperPtr := (*int16)(unsafe.Pointer(&buf[78]))

	if opts.Orientation == "landscape" {
		*fieldsPtr |= dmOrientation
		*orientPtr = dmOrientLandsc
	} else if opts.Orientation == "portrait" {
		*fieldsPtr |= dmOrientation
		*orientPtr = dmOrientPortrait
	}

	switch opts.PaperSize {
	case "A4":
		*fieldsPtr |= dmPaperSize
		*paperPtr = dmPaperA4
	case "LETTER":
		*fieldsPtr |= dmPaperSize
		*paperPtr = dmPaperLetter
	case "LEGAL":
		*fieldsPtr |= dmPaperSize
		*paperPtr = dmPaperLegal
	case "A5":
		*fieldsPtr |= dmPaperSize
		*paperPtr = dmPaperA5
	}

	procDocumentPropsW.Call(
		0,
		hPrinter,
		uintptr(unsafe.Pointer(devicePtr)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&buf[0])),
		dmInBuffer|dmOutBuffer,
	)
	return buf
}

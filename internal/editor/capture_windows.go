package editor

import (
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"unsafe"

	"github.com/auron-labs/mygo/ui"
	"golang.org/x/sys/windows"
)

// The window to capture is the one in front when the key is pressed, so the
// key works while any app is in front.
const (
	captureSupported = true
	captureGlobal    = true
)

// Ctrl+Shift+I opens developer tools in browsers, and a system-wide key takes
// it from every app.
var captureKey = shortcut{key: ui.KeyI, mods: ui.Cmd | ui.Shift | ui.Alt}

var (
	user32                     = windows.NewLazySystemDLL("user32.dll")
	gdi32                      = windows.NewLazySystemDLL("gdi32.dll")
	procGetDpiForWindow        = user32.NewProc("GetDpiForWindow")
	procGetDC                  = user32.NewProc("GetDC")
	procReleaseDC              = user32.NewProc("ReleaseDC")
	procCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject           = gdi32.NewProc("SelectObject")
	procBitBlt                 = gdi32.NewProc("BitBlt")
	procGetDIBits              = gdi32.NewProc("GetDIBits")
	procDeleteObject           = gdi32.NewProc("DeleteObject")
	procDeleteDC               = gdi32.NewProc("DeleteDC")
)

// runScreenCapture writes the window in front, without its shadow, as a PNG
// and returns the scale of its display.
func runScreenCapture(path string) (float64, error) {
	hwnd := windows.GetForegroundWindow()
	if hwnd == 0 {
		return 0, errors.New("no window is in front to capture")
	}
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(hwnd, &pid); err == nil && pid == windows.GetCurrentProcessId() {
		return 0, errOwnWindow
	}
	// The extended frame leaves out the invisible resize border and shadow
	// that GetWindowRect includes. The app is per-monitor DPI aware, so it
	// is in physical pixels.
	const dwmwaExtendedFrameBounds = 9
	var r windows.Rect
	if err := windows.DwmGetWindowAttribute(hwnd, dwmwaExtendedFrameBounds, unsafe.Pointer(&r), uint32(unsafe.Sizeof(r))); err != nil { //nolint:gosec // G103: Win32 fills r
		return 0, fmt.Errorf("window bounds: %w", err)
	}
	w, h := r.Right-r.Left, r.Bottom-r.Top
	if w <= 0 || h <= 0 {
		return 0, errors.New("the window in front has no area to capture")
	}
	img, err := grabScreen(r.Left, r.Top, w, h)
	if err != nil {
		return 0, err
	}
	f, err := os.Create(path) //nolint:gosec // G304: the temporary file the caller made
	if err != nil {
		return 0, fmt.Errorf("write screen capture: %w", err)
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		return 0, fmt.Errorf("write screen capture: %w", err)
	}
	if err := f.Close(); err != nil {
		return 0, fmt.Errorf("write screen capture: %w", err)
	}
	scale := 1.0
	if procGetDpiForWindow.Find() == nil {
		if dpi, _, _ := procGetDpiForWindow.Call(uintptr(hwnd)); dpi > 0 {
			scale = float64(dpi) / 96
		}
	}
	return scale, nil
}

type bitmapInfo struct {
	size                   uint32
	width, height          int32
	planes, bitCount       uint16
	compression, sizeImage uint32
	xPelsPerM, yPelsPerM   int32
	clrUsed, clrImportant  uint32
	colors                 [1]uint32
}

// grabScreen copies a rectangle of the screen, which shows the window in
// front as it is drawn, menus and tooltips over it included.
func grabScreen(x, y, w, h int32) (*image.RGBA, error) {
	screen, _, _ := procGetDC.Call(0)
	if screen == 0 {
		return nil, errors.New("screen capture: no screen to read")
	}
	defer procReleaseDC.Call(0, screen) //nolint:errcheck // nothing to do if releasing fails
	mem, _, err := procCreateCompatibleDC.Call(screen)
	if mem == 0 {
		return nil, fmt.Errorf("screen capture: %w", err)
	}
	defer procDeleteDC.Call(mem)                                                   //nolint:errcheck // nothing to do if deleting fails
	bmp, _, err := procCreateCompatibleBitmap.Call(screen, uintptr(w), uintptr(h)) //nolint:gosec // G115: w and h are positive
	if bmp == 0 {
		return nil, fmt.Errorf("screen capture: %w", err)
	}
	defer procDeleteObject.Call(bmp) //nolint:errcheck // nothing to do if deleting fails
	old, _, _ := procSelectObject.Call(mem, bmp)
	const srcCopy, captureBlt = 0x00CC0020, 0x40000000 // captureBlt includes layered windows
	// x and y are negative left of or above the main display; Win32 reads
	// them back as 32-bit ints.
	copied, _, err := procBitBlt.Call(mem, 0, 0, uintptr(w), uintptr(h), screen, uintptr(x), uintptr(y), srcCopy|captureBlt) //nolint:gosec // G115: see above
	_, _, _ = procSelectObject.Call(mem, old)                                                                                // GetDIBits needs the bitmap out of the DC
	if copied == 0 {
		return nil, fmt.Errorf("screen capture: %w", err)
	}
	// 32-bit BGRA rows, top row first (negative height), with no padding.
	bi := bitmapInfo{width: w, height: -h, planes: 1, bitCount: 32}
	bi.size = uint32(unsafe.Offsetof(bi.colors))
	img := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
	//nolint:gosec // G103: Win32 fills img.Pix and reads bi
	if lines, _, err := procGetDIBits.Call(mem, bmp, 0, uintptr(h), uintptr(unsafe.Pointer(&img.Pix[0])), uintptr(unsafe.Pointer(&bi)), 0); lines == 0 {
		return nil, fmt.Errorf("screen capture: %w", err)
	}
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+2], img.Pix[i+3] = img.Pix[i+2], img.Pix[i], 255
	}
	return img, nil
}

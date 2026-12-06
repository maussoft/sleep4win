//go:build windows

package ui

import (
	"time"
	"unsafe"

	"github.com/maussoft/sleep4win/internal/load"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

// drawGraph draws the load of a kind over the last minutes: the values as
// a line, the threshold as a line across, and the time that the average
// is over as a lighter band at the right.
func (v *view) drawGraph(k int, d *win.DRAWITEMSTRUCT) {
	a := v.a
	kind := load.Kind(k)
	hdc := uintptr(d.Hdc)
	rc := d.RcItem
	w, h := int(rc.Right-rc.Left), int(rc.Bottom-rc.Top)
	if w < 4 || h < 4 {
		return
	}
	fillRect(hdc, rc, colors.field)

	now := time.Now()
	span := time.Duration(a.cfg.SpanMinutes) * time.Minute
	window := max(10*time.Minute, 2*span)
	x := func(t time.Time) int32 {
		return rc.Right - 1 - int32(float64(now.Sub(t))/float64(window)*float64(w-2))
	}

	// The band of the average.
	band := win.RECT{Left: max(x(now.Add(-span)), rc.Left+1), Top: rc.Top + 1, Right: rc.Right - 1, Bottom: rc.Bottom - 1}
	fillRect(hdc, band, mix(colors.field, colors.accent, 0.08))

	// The scale: percentages to 100, rates to what is shown, at least
	// twice the threshold.
	limit := a.cfg.Thresholds()[kind]
	top := 100.0
	if kind == load.Network || kind == load.Disk {
		top = max(limit*2, 1000)
		for _, s := range a.hist.Samples() {
			if now.Sub(s.Time) <= window {
				top = max(top, s.Values[kind]*1.1)
			}
		}
	}
	y := func(val float64) int32 {
		return rc.Bottom - 2 - int32(min(val/top, 1)*float64(h-4))
	}

	// The threshold.
	if limit > 0 {
		pen := createPen(colors.amber, ui.DpiX(1))
		old, _, _ := procSelectObject.Call(hdc, pen)
		ly := y(limit)
		for lx := rc.Left + 1; lx < rc.Right-1; lx += int32(ui.DpiX(6)) {
			procMoveToEx.Call(hdc, uintptr(lx), uintptr(ly), 0)
			procLineTo.Call(hdc, uintptr(min(lx+int32(ui.DpiX(3)), rc.Right-1)), uintptr(ly))
		}
		procSelectObject.Call(hdc, old)
		deleteObject(pen)
	}

	// The values: one line per stretch without a gap.
	pen := createPen(colors.accent, ui.DpiX(2))
	old, _, _ := procSelectObject.Call(hdc, pen)
	var pts []win.POINT
	flush := func() {
		if len(pts) > 1 {
			procPolyline.Call(hdc, uintptr(unsafe.Pointer(&pts[0])), uintptr(len(pts)))
		}
		pts = pts[:0]
	}
	var prev time.Time
	for _, s := range a.hist.Samples() {
		if now.Sub(s.Time) > window {
			continue
		}
		val := s.Values[kind]
		if val < 0 || (!prev.IsZero() && s.Time.Sub(prev) > 15*time.Second) {
			flush()
		}
		if val >= 0 {
			pts = append(pts, win.POINT{X: x(s.Time), Y: y(val)})
			prev = s.Time
		}
	}
	flush()
	procSelectObject.Call(hdc, old)
	deleteObject(pen)

	// The scale of a rate, in the corner.
	if kind == load.Network || kind == load.Disk {
		label := load.Format(kind, top)
		procSetBkMode.Call(hdc, 1)
		procSetTextColor.Call(hdc, uintptr(colors.dim))
		r := win.RECT{Left: rc.Left + int32(ui.DpiX(4)), Top: rc.Top + 1, Right: rc.Right, Bottom: rc.Bottom}
		withFont(hdc, v.font, func() { drawText(hdc, label, &r, dtSingleLine) })
	}
	// A frame.
	frame := colors.line
	for _, r := range []win.RECT{
		{Left: rc.Left, Top: rc.Top, Right: rc.Right, Bottom: rc.Top + 1},
		{Left: rc.Left, Top: rc.Bottom - 1, Right: rc.Right, Bottom: rc.Bottom},
		{Left: rc.Left, Top: rc.Top, Right: rc.Left + 1, Bottom: rc.Bottom},
		{Left: rc.Right - 1, Top: rc.Top, Right: rc.Right, Bottom: rc.Bottom},
	} {
		fillRect(hdc, r, frame)
	}
}

func createPen(color uint32, width int) uintptr {
	p, _, _ := procCreatePen.Call(0, uintptr(width), uintptr(color)) // PS_SOLID
	return p
}

// mix mixes two colours (COLORREF): f of b in a.
func mix(a, b uint32, f float64) uint32 {
	c := func(shift uint) uint32 {
		x, y := float64(a>>shift&0xff), float64(b>>shift&0xff)
		return uint32(x+(y-x)*f) & 0xff << shift
	}
	return c(0) | c(8) | c(16)
}

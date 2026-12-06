//go:build windows

package ui

import (
	"strings"

	"github.com/maussoft/sleep4win/internal/power"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

// The tab Waking: what woke the computer lately, the devices that may
// wake it and the timers that will.

type wakePage struct {
	hdrWakes *ui.Static
	txtWakes *ui.Static
	wakes    *ui.ListView
	wakeKeys []string

	hdrDevices *ui.Static
	txtDevices *ui.Static
	devices    *ui.ListView
	devHint    *ui.Static
	btnDisarm  *ui.Button
	txtDisarm  *ui.Static
	devKeys    []string

	hdrTimers *ui.Static
	txtTimers *ui.Static
	timers    *ui.ListView
	timHint   *ui.Static
	btnShow   *ui.Button
	btnPlan   *ui.Button
	txtPlan   *ui.Static
	timKeys   []string
}

func (v *view) buildWake() {
	const p = tabWake
	w := &v.wake
	w.hdrWakes = v.heading(p, "Last wakes")
	w.txtWakes = v.text(p, "from the log of Windows", lookDim, co.SS_ENDELLIPSIS)
	w.wakes = v.list(p, "When", "What")

	w.hdrDevices = v.heading(p, "Devices that may wake the computer")
	w.txtDevices = v.text(p, "a key press, a mouse move or a packet on the network then wakes it", lookDim, co.SS_ENDELLIPSIS)
	w.devices = v.list(p, "Device")
	w.devHint = v.text(p, "", lookField|lookDim, co.SS_CENTER)
	w.btnDisarm = v.button(p, "&Don't let it wake…")
	w.txtDisarm = v.text(p, "needs the rights of an administrator; Device Manager can switch it on again", lookDim, co.SS_ENDELLIPSIS)

	w.hdrTimers = v.heading(p, "Wake timers")
	w.txtTimers = v.text(p, "set by scheduled tasks and services, such as Windows Update", lookDim, co.SS_ENDELLIPSIS)
	w.timers = v.list(p, "Expires", "Set by", "Why")
	w.timHint = v.text(p, "", lookField|lookDim, co.SS_CENTER)
	w.btnShow = v.button(p, "S&how…")
	w.btnPlan = v.button(p, "&Change…")
	w.txtPlan = v.text(p, "", lookDim, co.SS_ENDELLIPSIS)
}

func (v *view) layoutWake(x, y, wd, bottom int) {
	dx, dy := ui.DpiX, ui.DpiY
	w := &v.wake
	gap, rowH, btnH, small := dx(8), dy(20), dy(28), dx(88)
	fixed := 3*(rowH+dy(6)) + 2*(dy(6)+btnH) + 2*dy(14)
	rest := max(bottom-y-fixed, dy(240))
	wakesH, devH := rest*36/100, rest*28/100
	timH := rest - wakesH - devH

	heading := func(h, t *ui.Static) {
		hw := v.textWidth(h, v.headingFont)
		move(h.Hwnd(), x, y, hw, rowH)
		move(t.Hwnd(), x+hw+gap, y, wd-hw-gap, rowH)
		y += rowH + dy(6)
	}
	heading(w.hdrWakes, w.txtWakes)
	move(w.wakes.Hwnd(), x, y, wd, wakesH)
	v.spread(w.wakes, wd, -150, 0)
	y += wakesH + dy(14)

	heading(w.hdrDevices, w.txtDevices)
	move(w.devices.Hwnd(), x, y, wd, devH)
	move(w.devHint.Hwnd(), x, y, wd, devH)
	v.spread(w.devices, wd, 0)
	y += devH + dy(6)
	bw := dx(150)
	move(w.btnDisarm.Hwnd(), x, y, bw, btnH)
	move(w.txtDisarm.Hwnd(), x+bw+gap, y+dy(6), wd-bw-gap, dy(18))
	y += btnH + dy(14)

	heading(w.hdrTimers, w.txtTimers)
	move(w.timers.Hwnd(), x, y, wd, timH)
	move(w.timHint.Hwnd(), x, y, wd, timH)
	v.spread(w.timers, wd, -170, 30, 0)
	y += timH + dy(6)
	bx := x
	for _, b := range []*ui.Button{w.btnShow, w.btnPlan} {
		if shown(b.Hwnd()) {
			move(b.Hwnd(), bx, y, small, btnH)
			bx += small + gap
		}
	}
	move(w.txtPlan.Hwnd(), bx, y+dy(6), x+wd-bx, dy(18))
}

func (v *view) eventsWake() {
	a := v.a
	w := &v.wake
	w.devices.On().LvnItemChanged(func(*win.NMLISTVIEW) { v.selectedWake() })
	w.btnDisarm.On().BnClicked(func() {
		i := selectedIndex(w.devices)
		if i < 0 || i >= len(a.devices) {
			return
		}
		dev := a.devices[i]
		text := "Stop \"" + dev + "\" from waking the computer?"
		if l := strings.ToLower(dev); strings.Contains(l, "keyboard") || strings.Contains(l, "mouse") {
			text += "\n\nA key press or a mouse move will then not wake it; the power button still does."
		}
		if a.msgBox(text, co.MB_OKCANCEL|co.MB_ICONQUESTION) == co.ID_OK {
			a.setDeviceWake(dev, false)
		}
	})
	w.btnShow.On().BnClicked(a.showRequests)
	w.btnPlan.On().BnClicked(func() {
		v.showTab(tabPlan)
		v.selectSetting("waketimers")
	})
}

func (v *view) fillWake() {
	a := v.a
	w := &v.wake
	var wkeys []string
	var wrows [][]string
	for _, e := range v.allEntries() {
		if e.Kind != power.EntryWake && e.Kind != power.EntryResume {
			continue
		}
		if e.Kind == power.EntryWake && e.Detail == "Resumed" {
			continue // the Power-Troubleshooter event of the same wake tells more
		}
		wkeys = append(wkeys, e.Time.String()+e.Detail)
		wrows = append(wrows, []string{e.Time.Local().Format("Mon 2 Jan 15:04"), e.Detail})
		if len(wrows) == 50 {
			break
		}
	}
	v.fill(w.wakes, &w.wakeKeys, wkeys, wrows, nil)

	drows := make([][]string, len(a.devices))
	for i, d := range a.devices {
		drows[i] = []string{d}
	}
	v.fill(w.devices, &w.devKeys, a.devices, drows, nil)

	var tkeys []string
	var trows [][]string
	for _, t := range a.report.Timers {
		task := t.Task()
		if task == "" {
			task = t.Reason
		}
		owner := t.Setter()
		tkeys = append(tkeys, t.Owner+t.Reason)
		trows = append(trows, []string{t.Expires, owner, task})
	}
	v.fill(w.timers, &w.timKeys, tkeys, trows, nil)

	s, _ := power.Find("waketimers")
	val := a.values["waketimers"]
	text := ""
	if val.Err == nil && a.values != nil {
		text = "\"Allow wake timers\" is " + strings.ToLower(s.Format(val.AC))
		if a.status.HasBattery {
			text += " plugged in, " + strings.ToLower(s.Format(val.DC)) + " on battery"
		}
	}
	setText(w.txtPlan.Hwnd(), text)
	v.selectedWake()
}

// hintsWake shows the hints in the place of the lists while they have
// nothing to show.
func (v *view) hintsWake() {
	a := v.a
	w := &v.wake
	page := v.tab == tabWake
	devHint := ""
	switch {
	case a.devErr != nil:
		devHint = "Could not ask Windows: " + a.devErr.Error()
	case len(a.devices) == 0:
		devHint = "No device may wake the computer, only the power button and wake timers."
	}
	show(w.devHint.Hwnd(), page && devHint != "")
	show(w.devices.Hwnd(), page && devHint == "")
	setText(w.devHint.Hwnd(), "\n"+devHint)

	timHint := ""
	switch {
	case a.demo != nil && len(a.report.Timers) == 0:
		timHint = "No wake timers are set."
	case !a.reportKnown && !a.elevated:
		timHint = "Only an administrator can see the wake timers. Show asks Windows for those rights once."
	case a.report.TimersErr != "":
		timHint = "Could not read the wake timers: " + a.report.TimersErr
	case len(a.report.Timers) == 0:
		timHint = "No wake timers are set."
	}
	show(w.timHint.Hwnd(), page && timHint != "")
	show(w.timers.Hwnd(), page && timHint == "")
	setText(w.timHint.Hwnd(), "\n"+timHint)
	show(w.btnShow.Hwnd(), page && !a.elevated && a.demo == nil && !a.reportKnown)
	show(w.btnPlan.Hwnd(), page)
}

func (v *view) selectedWake() {
	if v.filling {
		return
	}
	i := selectedIndex(v.wake.devices)
	v.wake.btnDisarm.Hwnd().EnableWindow(i >= 0 && i < len(v.a.devices) && v.a.demo == nil)
}

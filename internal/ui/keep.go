//go:build windows

package ui

import (
	"strconv"
	"strings"
	"time"

	"github.com/maussoft/sleep4win/internal/config"
	"github.com/maussoft/sleep4win/internal/load"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
)

// The tab Keep awake: for a time, while the computer is busy, and while
// programs run. The load of the last minutes is drawn next to each
// threshold.

const (
	graphID    = 300 // + the kind
	graphCount = int(load.Kinds)
)

var keepTimes = []struct {
	label string
	d     time.Duration
}{
	{"&30 minutes", 30 * time.Minute}, {"&1 hour", time.Hour}, {"&2 hours", 2 * time.Hour}, {"&4 hours", 4 * time.Hour}, {"&Until I stop", 0},
}

type keepPage struct {
	hdrNow     *ui.Static
	btnTimes   []*ui.Button
	btnStop    *ui.Button
	chkDisplay check
	txtNow     *ui.Static

	hdrBusy   *ui.Static
	chkBusy   check
	names     [load.Kinds]*ui.Static
	edits     [load.Kinds]*ui.Edit
	units     [load.Kinds]*ui.Static
	values    [load.Kinds]*ui.Static
	graphs    [load.Kinds]*ui.Static
	lblSpan   *ui.Static
	editSpan  *ui.Edit
	lblSpan2  *ui.Static
	chkBusyD  check
	chkNoBatt check
	txtBusy   *ui.Static

	hdrProgs  *ui.Static
	editProgs *ui.Edit
	txtProgs  *ui.Static

	setting bool // the texts are being set, not typed
}

func (v *view) buildKeep() {
	const p = tabKeep
	k := &v.keep
	k.hdrNow = v.heading(p, "Keep awake now")
	for _, t := range keepTimes {
		k.btnTimes = append(k.btnTimes, v.button(p, t.label))
	}
	k.btnStop = v.button(p, "&Stop")
	k.chkDisplay = v.check(p, "Keep the display on too")
	k.txtNow = v.text(p, "", lookDim, co.SS_ENDELLIPSIS)

	k.hdrBusy = v.heading(p, "While the computer is busy")
	k.chkBusy = v.check(p, "Keep Windows awake while the average load is above a threshold (empty or 0 is off)")
	for kind := range load.Kinds {
		k.names[kind] = v.text(p, load.Names[kind], 0, 0)
		k.edits[kind] = v.edit(p, 60, co.ES_RIGHT)
		k.units[kind] = v.text(p, load.Unit[kind], lookDim, 0)
		k.values[kind] = v.text(p, "", 0, co.SS_RIGHT)
		k.graphs[kind] = v.drawn(p, uint16(graphID+int(kind)))
	}
	k.lblSpan = v.text(p, "Average over", 0, 0)
	k.editSpan = v.edit(p, 60, co.ES_RIGHT|co.ES_NUMBER)
	k.lblSpan2 = v.text(p, "minutes", lookDim, 0)
	k.chkBusyD = v.check(p, "Keep the display on too while busy")
	k.chkNoBatt = v.check(p, "Not on battery")
	k.txtBusy = v.text(p, "", lookDim, co.SS_ENDELLIPSIS)

	k.hdrProgs = v.heading(p, "While these programs run")
	k.editProgs = v.edit(p, 400, 0)
	k.txtProgs = v.text(p, "file names, separated by commas, such as ollama.exe, llama-server.exe, python.exe", lookDim, co.SS_ENDELLIPSIS)
}

// createKeep runs when the controls exist.
func (v *view) createKeep() {
	k := &v.keep
	for kind := range load.Kinds {
		k.edits[kind].LimitText(8)
	}
	k.editSpan.LimitText(2)
	v.fillKeepEdits()
}

func (v *view) layoutKeep(x, y, w, bottom int) {
	dx, dy := ui.DpiX, ui.DpiY
	k := &v.keep
	gap, rowH, btnH := dx(8), dy(20), dy(28)

	move(k.hdrNow.Hwnd(), x, y, w, rowH)
	y += rowH + dy(8)
	bx := x
	for _, b := range append(append([]*ui.Button{}, k.btnTimes...), k.btnStop) {
		bw := dx(92)
		move(b.Hwnd(), bx, y, bw, btnH)
		bx += bw + gap
	}
	y += btnH + dy(8)
	k.chkDisplay.place(x, y, dx(240))
	move(k.txtNow.Hwnd(), x+dx(250), y+dy(3), w-dx(250), dy(18))
	y += dy(24) + dy(18)

	move(k.hdrBusy.Hwnd(), x, y, w, rowH)
	y += rowH + dy(8)
	k.chkBusy.place(x, y, w)
	y += dy(30)
	nameW, editW, unitW, valueW := dx(120), dx(64), dx(56), dx(100)
	graphX := x + nameW + editW + unitW + valueW + 3*gap
	// The graphs take what is left of the height, up to a size.
	fixed := dy(30) + dy(26) + dy(26) + dy(18) + rowH + dy(8) + dy(24) + dy(22)
	graphH := min(max((bottom-y-fixed)/int(load.Kinds)-dy(8), dy(34)), dy(72))
	for kind := range load.Kinds {
		mid := y + graphH/2 - dy(11)
		move(k.names[kind].Hwnd(), x+dx(22), mid+dy(3), nameW-dx(22), dy(18))
		move(k.edits[kind].Hwnd(), x+nameW, mid, editW, dy(23))
		move(k.units[kind].Hwnd(), x+nameW+editW+gap, mid+dy(3), unitW, dy(18))
		move(k.values[kind].Hwnd(), x+nameW+editW+unitW+gap, mid+dy(3), valueW, dy(18))
		move(k.graphs[kind].Hwnd(), graphX, y, x+w-graphX, graphH)
		y += graphH + dy(8)
	}
	y += dy(4)
	move(k.lblSpan.Hwnd(), x+dx(22), y+dy(3), nameW-dx(22), dy(18))
	move(k.editSpan.Hwnd(), x+nameW, y, editW, dy(23))
	move(k.lblSpan2.Hwnd(), x+nameW+editW+gap, y+dy(3), dx(200), dy(18))
	y += dy(30)
	k.chkBusyD.place(x+dx(22), y, dx(280))
	k.chkNoBatt.place(x+dx(310), y, dx(200))
	y += dy(26)
	move(k.txtBusy.Hwnd(), x+dx(22), y, w-dx(22), dy(18))
	y += dy(32)

	move(k.hdrProgs.Hwnd(), x, y, w, rowH)
	y += rowH + dy(8)
	move(k.editProgs.Hwnd(), x, y, w, dy(23))
	y += dy(28)
	move(k.txtProgs.Hwnd(), x, y, w, dy(18))
}

func (v *view) eventsKeep() {
	a := v.a
	k := &v.keep
	for i, b := range k.btnTimes {
		d := keepTimes[i].d
		b.On().BnClicked(func() { a.keepFor(d) })
	}
	k.btnStop.On().BnClicked(a.stopKeeping)
	k.chkDisplay.onToggle(a.setManualDisplay)
	k.chkBusy.onToggle(func(on bool) {
		a.cfg.Busy = on
		a.saveSettings()
		a.tick()
		v.fillKeep()
	})
	k.chkBusyD.onToggle(func(on bool) {
		a.cfg.BusyDisplay = on
		a.saveSettings()
		a.tick()
	})
	k.chkNoBatt.onToggle(func(on bool) {
		a.cfg.NotOnBattery = on
		a.saveSettings()
		a.tick()
	})
	for kind := range load.Kinds {
		e := k.edits[kind]
		e.On().EnChange(func() {
			if k.setting {
				return
			}
			if t, err := load.ParseUnit(kind, e.Text()); err == nil {
				th := a.cfg.Thresholds()
				th[kind] = t
				a.cfg.SetThresholds(th)
				a.saveSettings()
				v.redrawGraphs()
			}
		})
		e.On().EnKillFocus(v.fillKeepEdits) // what was not a number is undone
	}
	k.editSpan.On().EnChange(func() {
		if k.setting {
			return
		}
		if n, err := strconv.Atoi(strings.TrimSpace(k.editSpan.Text())); err == nil && n >= 1 && n <= config.MaxSpan {
			a.cfg.SpanMinutes = n
			a.saveSettings()
			v.redrawGraphs()
		}
	})
	k.editSpan.On().EnKillFocus(v.fillKeepEdits)
	k.editProgs.On().EnKillFocus(func() {
		progs := config.CleanPrograms(strings.Split(k.editProgs.Text(), ","))
		if strings.Join(progs, ",") != strings.Join(a.cfg.Programs, ",") {
			a.cfg.Programs = progs
			a.saveSettings()
			a.running = nil
			a.ticks = 0 // look at the programs now
			a.tick()
		}
		v.fillKeepEdits()
	})
}

// fillKeepEdits puts the settings in the edit boxes.
func (v *view) fillKeepEdits() {
	a := v.a
	k := &v.keep
	k.setting = true
	defer func() { k.setting = false }()
	th := a.cfg.Thresholds()
	for kind := range load.Kinds {
		text := ""
		if th[kind] > 0 {
			text = load.FormatUnit(kind, th[kind])
		}
		setText(k.edits[kind].Hwnd(), text)
	}
	setText(k.editSpan.Hwnd(), itoa(a.cfg.SpanMinutes))
	setText(k.editProgs.Hwnd(), strings.Join(a.cfg.Programs, ", "))
}

func (v *view) fillKeep() {
	a := v.a
	k := &v.keep
	k.chkDisplay.set(a.manual.Display)
	k.chkBusy.set(a.cfg.Busy)
	k.chkBusyD.set(a.cfg.BusyDisplay)
	k.chkNoBatt.set(a.cfg.NotOnBattery)
	for kind := range load.Kinds {
		k.edits[kind].Hwnd().EnableWindow(a.cfg.Busy)
	}
	v.tickKeep()
}

// tickKeep shows what changes every second: the state, the values and
// the graphs.
func (v *view) tickKeep() {
	a := v.a
	k := &v.keep
	now := time.Now()
	keeping := a.manual.Active(now)
	k.btnStop.Hwnd().EnableWindow(keeping)
	text := "Windows sleeps as set"
	switch {
	case keeping && !a.manual.Until.IsZero():
		text = "Kept awake until " + a.manual.Until.Format("15:04") + ", " + clockLeft(a.manual.Until.Sub(now)) + " left"
	case keeping:
		text = "Kept awake until you stop it, or quit sleep4win"
	case a.decision.Reason != "":
		text = "Kept awake: " + a.decision.Reason
	}
	setText(k.txtNow.Hwnd(), text)

	span := time.Duration(a.cfg.SpanMinutes) * time.Minute
	last, _ := a.hist.Last()
	for kind := range load.Kinds {
		value := "—"
		if len(a.hist.Samples()) > 0 {
			value = load.Format(kind, last.Values[kind])
			if last.Values[kind] < 0 {
				value = "—"
			}
		}
		setText(k.values[kind].Hwnd(), value)
	}
	busy := ""
	switch {
	case !a.cfg.Busy:
		busy = "Off"
	case a.cfg.NotOnBattery && !a.status.OnAC:
		busy = "Off on battery"
	case a.decision.Reason != "" && !a.decision.Manual:
		busy = "Busy now: " + a.decision.Reason
	default:
		var avgs []string
		for kind := range load.Kinds {
			if avg, ok := a.hist.Average(kind, span, now); ok {
				avgs = append(avgs, load.Short[kind]+" "+load.Format(kind, avg))
			}
		}
		if len(avgs) == 0 {
			busy = "Measuring; the average needs most of " + itoa(a.cfg.SpanMinutes) + " minute(s) of measurements"
		} else {
			busy = "Not busy. Averages: " + strings.Join(avgs, ", ")
		}
	}
	setText(k.txtBusy.Hwnd(), busy)
	v.redrawGraphs()
}

func clockLeft(d time.Duration) string {
	s := int(d.Round(time.Second) / time.Second)
	return strings.TrimPrefix(itoa(s/3600)+":", "0:") + pad2(s%3600/60, s >= 3600) + ":" + pad2(s%60, true)
}

func pad2(n int, pad bool) string {
	if pad && n < 10 {
		return "0" + itoa(n)
	}
	return itoa(n)
}

func (v *view) redrawGraphs() {
	if v.tab != tabKeep {
		return
	}
	for _, g := range v.keep.graphs {
		procInvalidateRect.Call(uintptr(g.Hwnd()), 0, 0)
	}
}

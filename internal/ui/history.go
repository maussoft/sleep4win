//go:build windows

package ui

import (
	"slices"
	"strings"

	"github.com/maussoft/sleep4win/internal/power"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
)

// The tab History: sleeping, waking, starting and stopping from the log of
// Windows, with what sleep4win saw itself while it ran: the display going
// off, programs that started or stopped asking to keep Windows awake, and
// its own keeping awake.

type historyPage struct {
	hdr        *ui.Static
	txt        *ui.Static
	list       *ui.ListView
	btnRefresh *ui.Button
	btnCopy    *ui.Button
	txtStatus  *ui.Static
	keys       []string
	rows       [][]string
}

func (v *view) buildHistory() {
	const p = tabHistory
	h := &v.history
	h.hdr = v.heading(p, "Sleeping and waking")
	h.txt = v.text(p, "", lookDim, co.SS_ENDELLIPSIS)
	h.list = v.list(p, "When", "What", "Details")
	h.btnRefresh = v.button(p, "&Refresh")
	h.btnCopy = v.button(p, "&Copy")
	h.txtStatus = v.text(p, "", lookDim, co.SS_ENDELLIPSIS)
}

func (v *view) layoutHistory(x, y, w, bottom int) {
	dx, dy := ui.DpiX, ui.DpiY
	h := &v.history
	gap, rowH, btnH, small := dx(8), dy(20), dy(28), dx(88)
	hw := v.textWidth(h.hdr, v.headingFont)
	move(h.hdr.Hwnd(), x, y, hw, rowH)
	move(h.txt.Hwnd(), x+hw+gap, y, w-hw-gap, rowH)
	y += rowH + dy(6)
	listH := max(bottom-y-btnH-dy(6), dy(120))
	move(h.list.Hwnd(), x, y, w, listH)
	v.spread(h.list, w, -150, -130, 0)
	y += listH + dy(6)
	move(h.btnRefresh.Hwnd(), x, y, small, btnH)
	move(h.btnCopy.Hwnd(), x+small+gap, y, small, btnH)
	bx := x + 2*(small+gap)
	move(h.txtStatus.Hwnd(), bx, y+dy(6), x+w-bx, dy(18))
}

func (v *view) eventsHistory() {
	a := v.a
	h := &v.history
	h.btnRefresh.On().BnClicked(a.readHistory)
	h.btnCopy.On().BnClicked(func() {
		var b strings.Builder
		for _, r := range h.rows {
			b.WriteString(strings.Join(r, "\t") + "\r\n")
		}
		copyText(a.wnd.Hwnd(), b.String())
	})
}

// allEntries are the events of the log and the notes, newest first.
func (v *view) allEntries() []power.Entry {
	a := v.a
	all := slices.Concat(a.logEvents, a.notes)
	slices.SortStableFunc(all, func(x, y power.Entry) int { return y.Time.Compare(x.Time) })
	return all
}

func (v *view) fillHistory() {
	a := v.a
	h := &v.history
	v.historyChanged = false
	all := v.allEntries()
	keys := make([]string, len(all))
	h.rows = make([][]string, len(all))
	for i, e := range all {
		keys[i] = e.Time.String() + "|" + e.Detail
		h.rows[i] = []string{e.Time.Local().Format("Mon 2 Jan 15:04:05"), power.EntryNames[e.Kind], e.Detail}
	}
	v.fill(h.list, &h.keys, keys, h.rows, func(i int) int {
		switch all[i].Kind {
		case power.EntryCrash:
			return dotRed
		case power.EntryWake, power.EntryResume, power.EntryStart:
			return dotGreen
		case power.EntryNote:
			return dotAmber
		}
		return dotGrey
	})
	setText(h.txt.Hwnd(), "the log of Windows of the last "+itoa(a.cfg.HistoryDays)+" days, and what sleep4win saw while it ran")
	status := ""
	switch {
	case a.eventsErr != nil:
		status = "Could not read the log of Windows: " + a.eventsErr.Error()
	case !a.eventsRead.IsZero():
		status = "Read at " + a.eventsRead.Format("15:04")
	}
	setText(h.txtStatus.Hwnd(), status)
}

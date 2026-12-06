//go:build windows

package ui

import (
	"strings"
	"time"

	"github.com/maussoft/sleep4win/internal/power"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

// The tab Now: when the display goes off and when Windows sleeps, what
// keeps it awake, and what is remarkable about the settings.

type nowPage struct {
	lblDisplay, bigDisplay, whyDisplay *ui.Static
	lblSleep, bigSleep, whySleep       *ui.Static
	info                               *ui.Static

	hdrRequests  *ui.Static
	txtRequests  *ui.Static
	requests     *ui.ListView
	hint         *ui.Static // in the place of the list while it shows nothing
	btnShow      *ui.Button
	btnIgnore    *ui.Button
	btnRefresh   *ui.Button
	txtIgnore    *ui.Static
	rows         []power.Request
	keys         []string
	hdrFindings  *ui.Static
	findings     *ui.ListView
	btnFix       *ui.Button
	txtFix       *ui.Static
	findingKeys  []string
	shownFinding []power.Finding
}

func (v *view) buildNow() {
	const p = tabNow
	n := &v.now
	n.lblDisplay = v.heading(p, "Display")
	n.bigDisplay = v.big(p)
	n.whyDisplay = v.text(p, "", lookDim, co.SS_ENDELLIPSIS)
	n.lblSleep = v.heading(p, "Sleep")
	n.bigSleep = v.big(p)
	n.whySleep = v.text(p, "", lookDim, co.SS_ENDELLIPSIS)
	n.info = v.text(p, "", lookDim, co.SS_ENDELLIPSIS)

	n.hdrRequests = v.heading(p, "What keeps Windows awake")
	n.txtRequests = v.text(p, "programs, services and drivers that ask Windows to stay awake or keep the display on", lookDim, co.SS_ENDELLIPSIS)
	n.requests = v.list(p, "Keeps", "Who", "Why")
	n.hint = v.text(p, "", lookField|lookDim, co.SS_CENTER)
	n.btnShow = v.button(p, "&Show…")
	n.btnRefresh = v.button(p, "&Refresh")
	n.btnIgnore = v.button(p, "&Ignore…")
	n.txtIgnore = v.text(p, "", lookDim, co.SS_ENDELLIPSIS)

	n.hdrFindings = v.heading(p, "Findings")
	n.findings = v.list(p, "About the settings and the state of this computer")
	n.btnFix = v.button(p, "&Fix")
	n.txtFix = v.text(p, "", lookDim, co.SS_ENDELLIPSIS)
}

func (v *view) layoutNow(x, y, w, bottom int) {
	dx, dy := ui.DpiX, ui.DpiY
	n := &v.now
	gap, rowH, btnH, small := dx(8), dy(20), dy(28), dx(88)
	labelW := dx(110)
	bigH := dy(30)

	move(n.lblDisplay.Hwnd(), x, y+dy(8), labelW, rowH)
	move(n.bigDisplay.Hwnd(), x+labelW, y, w-labelW, bigH)
	move(n.whyDisplay.Hwnd(), x+labelW, y+bigH, w-labelW, dy(18))
	y += bigH + dy(26)
	move(n.lblSleep.Hwnd(), x, y+dy(8), labelW, rowH)
	move(n.bigSleep.Hwnd(), x+labelW, y, w-labelW, bigH)
	move(n.whySleep.Hwnd(), x+labelW, y+bigH, w-labelW, dy(18))
	y += bigH + dy(26)
	move(n.info.Hwnd(), x+labelW, y, w-labelW, dy(18))
	y += dy(32)

	// The two lists share what is left; the findings need less.
	fixed := 2*(rowH+dy(6)) + 2*(dy(6)+btnH) + dy(14)
	rest := max(bottom-y-fixed, dy(160))
	reqH := rest * 55 / 100
	findH := rest - reqH

	hw := v.textWidth(n.hdrRequests, v.headingFont)
	move(n.hdrRequests.Hwnd(), x, y, hw, rowH)
	move(n.txtRequests.Hwnd(), x+hw+gap, y, w-hw-gap, rowH)
	y += rowH + dy(6)
	move(n.requests.Hwnd(), x, y, w, reqH)
	v.spread(n.requests, w, -110, 32, 0)
	move(n.hint.Hwnd(), x, y, w, reqH)
	y += reqH + dy(6)
	bx := x
	for _, b := range []*ui.Button{n.btnShow, n.btnRefresh, n.btnIgnore} {
		if shown(b.Hwnd()) {
			move(b.Hwnd(), bx, y, small, btnH)
			bx += small + gap
		}
	}
	move(n.txtIgnore.Hwnd(), bx, y+dy(6), x+w-bx, dy(18))
	y += btnH + dy(14)

	move(n.hdrFindings.Hwnd(), x, y, w, rowH)
	y += rowH + dy(6)
	move(n.findings.Hwnd(), x, y, w, findH)
	v.spread(n.findings, w, 0)
	y += findH + dy(6)
	move(n.btnFix.Hwnd(), x, y, dx(160), btnH)
	move(n.txtFix.Hwnd(), x+dx(160)+gap, y+dy(6), w-dx(160)-gap, dy(18))
}

func (v *view) eventsNow() {
	a := v.a
	n := &v.now
	n.btnShow.On().BnClicked(a.showRequests)
	n.btnRefresh.On().BnClicked(func() {
		if a.elevated || a.demo != nil {
			a.readRequests()
		} else {
			a.showRequests()
		}
	})
	n.btnIgnore.On().BnClicked(func() {
		if i := selectedIndex(n.requests); i >= 0 && i < len(n.rows) {
			a.ignoreRequests(n.rows[i])
		}
	})
	n.requests.On().LvnItemChanged(func(*win.NMLISTVIEW) { v.selectedNow() })
	n.findings.On().LvnItemChanged(func(*win.NMLISTVIEW) { v.selectedNow() })
	n.btnFix.On().BnClicked(func() {
		if i := selectedIndex(n.findings); i >= 0 && i < len(n.shownFinding) && n.shownFinding[i].Fix != nil {
			a.fix(n.shownFinding[i].Fix)
		}
	})
}

// countdown shows a countdown in its two lines.
func countdown(big, why *ui.Static, c power.Countdown, off string, a *App, display bool) {
	text, reason := "", ""
	switch {
	case c.Never:
		text = "Never " + off
		reason = "the timeout is Never"
	case c.Held:
		text = "Kept on"
		if !display {
			text = "Kept awake"
		}
		reason = "by " + c.Why
	case display && a.display == 0:
		text = "Off"
		reason = "after " + power.FormatSeconds(uint32(c.Timeout/time.Second)) + " without input, " + c.Why
	case c.Left <= 0:
		text = strings.ToUpper(off[:1]) + off[1:] + " any moment"
		reason = "after " + power.FormatSeconds(uint32(c.Timeout/time.Second)) + " without input, " + c.Why + "; a program may reset the countdown without asking to keep it"
	default:
		text = strings.ToUpper(off[:1]) + off[1:] + " " + c.Text()
		reason = "after " + power.FormatSeconds(uint32(c.Timeout/time.Second)) + " without input, " + c.Why
	}
	setText(big.Hwnd(), text)
	setText(why.Hwnd(), reason)
}

// tickNow shows what changes every second.
func (v *view) tickNow() {
	a := v.a
	n := &v.now
	countdown(n.bigDisplay, n.whyDisplay, a.est.Display, "off", a, true)
	countdown(n.bigSleep, n.whySleep, a.est.Sleep, "sleeps", a, false)
	var parts []string
	switch {
	case a.status.HasBattery && a.status.OnAC:
		parts = append(parts, "Plugged in")
	case a.status.HasBattery:
		bat := "On battery"
		if a.status.BatteryPercent >= 0 {
			bat += " (" + itoa(a.status.BatteryPercent) + "%)"
		}
		parts = append(parts, bat)
	}
	if a.plan.Name != "" {
		parts = append(parts, "plan "+a.plan.Name)
	}
	if power.ModernStandby(a.states) {
		parts = append(parts, "Modern Standby")
	} else if len(a.states) > 0 {
		parts = append(parts, "sleep is S3")
	}
	parts = append(parts, "no input for "+power.Clock(int(a.status.Idle/time.Second)))
	if a.locked {
		parts = append(parts, "locked")
	}
	if !a.attended {
		parts = append(parts, "woken without anybody there")
	}
	setText(n.info.Hwnd(), strings.Join(parts, dotSep))
}

// requestRows are the requests as the list shows them: the ones of
// sleep4win first, then those that keep the computer awake, then the
// others.
func (v *view) requestRows() []power.Request {
	a := v.a
	var own, keep, other []power.Request
	for _, r := range a.report.Requests {
		switch {
		case isOwn(r):
			own = append(own, r)
		case r.What == "SYSTEM" || r.What == "AWAYMODE" || r.What == "EXECUTION":
			keep = append(keep, r)
		default:
			other = append(other, r)
		}
	}
	return append(append(own, keep...), other...)
}

var whatNames = map[string]string{
	"DISPLAY": "Display on", "SYSTEM": "Awake", "AWAYMODE": "Away mode", "EXECUTION": "Running",
	"PERFBOOST": "Performance", "ACTIVELOCKSCREEN": "Lock screen",
}

func (v *view) fillNow() {
	a := v.a
	n := &v.now
	v.tickNow()

	n.rows = v.requestRows()
	keys := make([]string, len(n.rows))
	rows := make([][]string, len(n.rows))
	for i, r := range n.rows {
		keys[i] = r.What + "|" + r.Type + "|" + r.Name
		what := whatNames[r.What]
		if what == "" {
			what = r.What
		}
		who := r.Short()
		if r.Type == "SERVICE" {
			who += " (service)"
		} else if r.Type == "DRIVER" {
			who += " (driver)"
		}
		rows[i] = []string{what, who, r.Reason}
	}
	v.fill(n.requests, &n.keys, keys, rows, func(i int) int {
		r := n.rows[i]
		switch {
		case isOwn(r):
			return dotAmber
		case r.What == "SYSTEM" || r.What == "AWAYMODE" || r.What == "EXECUTION":
			return dotRed
		}
		return dotGrey
	})

	n.shownFinding = a.findings
	fkeys := make([]string, len(a.findings))
	frows := make([][]string, len(a.findings))
	for i, f := range a.findings {
		fkeys[i], frows[i] = f.Text, []string{f.Text}
	}
	v.fill(n.findings, &n.findingKeys, fkeys, frows, func(i int) int {
		if a.findings[i].Level == power.Warn {
			return dotAmber
		}
		return dotGrey
	})
	v.selectedNow()
}

// hintsNow shows the hint in the place of the list of requests while it
// cannot show them, and the buttons that fit.
func (v *view) hintsNow() {
	a := v.a
	n := &v.now
	hint := ""
	switch {
	case a.demo != nil:
	case !a.reportKnown && a.report.RequestsErr != "" && a.reportTime.IsZero() && a.elevated:
		hint = "Could not read the power requests: " + a.report.RequestsErr
	case !a.reportKnown && !a.elevated:
		hint = "Only an administrator can see which program or driver keeps Windows awake.\n" +
			"Show asks Windows for those rights once. To see it all the time, start sleep4win as administrator (Settings in the menu of its icon)."
		if a.status.SystemRequired && a.decision.Reason == "" {
			hint = "Something keeps Windows awake now.\n\n" + hint
		}
	case len(n.rows) == 0:
		hint = "Nothing asks Windows to stay awake or to keep the display on."
	}
	page := v.tab == tabNow
	show(n.hint.Hwnd(), page && hint != "")
	show(n.requests.Hwnd(), page && hint == "")
	setText(n.hint.Hwnd(), "\n"+hint)
	show(n.btnShow.Hwnd(), page && !a.elevated && a.demo == nil && !a.reportKnown)
	show(n.btnRefresh.Hwnd(), page && (a.elevated || a.reportKnown || a.demo != nil))
	show(n.btnIgnore.Hwnd(), page && a.reportKnown)
	if page {
		v.selectedNow()
	}
}

// selectedNow enables the buttons that have something to work on.
func (v *view) selectedNow() {
	if v.filling {
		return
	}
	a := v.a
	n := &v.now
	i := selectedIndex(n.requests)
	canIgnore := i >= 0 && i < len(n.rows) && !isOwn(n.rows[i]) && n.rows[i].Keeps()
	n.btnIgnore.Hwnd().EnableWindow(canIgnore)
	text := ""
	if a.reportKnown {
		var ignored []string
		for _, o := range a.report.Overrides {
			ignored = append(ignored, o.Name)
		}
		if canIgnore {
			text = "lets Windows ignore " + n.rows[i].OverrideName() + " when it asks to stay awake"
		}
		if len(ignored) > 0 {
			if text != "" {
				text += dotSep
			}
			text += "ignored now: " + strings.Join(ignored, ", ")
		}
	}
	setText(n.txtIgnore.Hwnd(), text)

	f := selectedIndex(n.findings)
	var fix *power.Fix
	if f >= 0 && f < len(n.shownFinding) {
		fix = n.shownFinding[f].Fix
	}
	n.btnFix.Hwnd().EnableWindow(fix != nil)
	label, note := "&Fix", ""
	if fix != nil {
		label = menuText(fix.Label)
		if s, ok := power.Find(fix.Key); ok {
			note = "changes \"" + s.Name + "\" of the plan " + a.plan.Name
		}
	} else if len(n.shownFinding) > 0 {
		note = "select a finding; some can be fixed with one click"
	}
	setText(n.btnFix.Hwnd(), label)
	setText(n.txtFix.Hwnd(), note)
}

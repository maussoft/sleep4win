//go:build windows

package ui

import (
	"github.com/maussoft/sleep4win/internal/power"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

// The tab Power plan: the settings that matter for sleep, of all the
// pages of the Power Options of Windows and of the ones it hides, in one
// list, each for plugged in and on battery.

type planPage struct {
	lblPlan  *ui.Static
	cmbPlan  *ui.ComboBox
	txtPlan  *ui.Static
	list     *ui.ListView
	keys     []string
	rows     []power.Setting
	hdrSet   *ui.Static
	help     *ui.Static
	lblAC    *ui.Static
	cmbAC    *ui.ComboBox
	lblDC    *ui.Static
	cmbDC    *ui.ComboBox
	btnApply *ui.Button
	valsAC   []uint32
	valsDC   []uint32
	plans    []string // the GUIDs in the combo box
	setting  bool
}

func (v *view) buildPlan() {
	const p = tabPlan
	pl := &v.plan
	pl.lblPlan = v.text(p, "Power plan", 0, 0)
	pl.cmbPlan = v.combo(p, 260)
	pl.txtPlan = v.text(p, "the settings below are of this plan", lookDim, co.SS_ENDELLIPSIS)
	pl.list = v.list(p, "Setting", "Plugged in", "On battery", "")
	pl.hdrSet = v.heading(p, "")
	pl.help = v.text(p, "", lookDim, 0)
	pl.lblAC = v.text(p, "Plugged in", 0, 0)
	pl.cmbAC = v.combo(p, 220)
	pl.lblDC = v.text(p, "On battery", 0, 0)
	pl.cmbDC = v.combo(p, 220)
	pl.btnApply = v.button(p, "&Apply")
}

func (v *view) layoutPlan(x, y, w, bottom int) {
	dx, dy := ui.DpiX, ui.DpiY
	pl := &v.plan
	gap, btnH := dx(8), dy(28)
	labelW := dx(110)
	move(pl.lblPlan.Hwnd(), x, y+dy(4), labelW, dy(18))
	move(pl.cmbPlan.Hwnd(), x+labelW, y, dx(260), dy(300))
	move(pl.txtPlan.Hwnd(), x+labelW+dx(270), y+dy(4), w-labelW-dx(270), dy(18))
	y += dy(36)

	below := dy(20) + dy(6) + dy(54) + dy(8) + btnH
	listH := max(bottom-y-below-dy(14), dy(150))
	move(pl.list.Hwnd(), x, y, w, listH)
	v.spread(pl.list, w, 0, -150, -150, -70)
	y += listH + dy(14)
	move(pl.hdrSet.Hwnd(), x, y, w, dy(20))
	y += dy(26)
	move(pl.help.Hwnd(), x, y, w, dy(54))
	y += dy(54) + dy(8)
	move(pl.lblAC.Hwnd(), x, y+dy(5), dx(80), dy(18))
	move(pl.cmbAC.Hwnd(), x+dx(80), y+dy(1), dx(220), dy(300))
	cx := x + dx(80) + dx(220) + dx(24)
	move(pl.lblDC.Hwnd(), cx, y+dy(5), dx(80), dy(18))
	move(pl.cmbDC.Hwnd(), cx+dx(80), y+dy(1), dx(220), dy(300))
	move(pl.btnApply.Hwnd(), cx+dx(80)+dx(220)+gap*2, y, dx(88), btnH)
}

func (v *view) eventsPlan() {
	a := v.a
	pl := &v.plan
	pl.list.On().LvnItemChanged(func(*win.NMLISTVIEW) { v.selectedPlan() })
	pl.cmbPlan.On().CbnSelChange(func() {
		if pl.setting {
			return
		}
		if i := pl.cmbPlan.SelectedIndex(); i >= 0 && i < len(pl.plans) && pl.plans[i] != a.plan.GUID {
			a.setPlan(pl.plans[i])
		}
	})
	enable := func() { v.enableApply() }
	pl.cmbAC.On().CbnSelChange(enable)
	pl.cmbDC.On().CbnSelChange(enable)
	pl.btnApply.On().BnClicked(func() {
		s, ok := v.selectedSetting()
		if !ok {
			return
		}
		ac, dc, ok := v.chosenValues()
		if ok {
			a.changeSetting(s, ac, dc)
		}
	})
}

func (v *view) fillPlan() {
	a := v.a
	pl := &v.plan
	pl.setting = true
	names := make([]string, len(a.plans))
	pl.plans = pl.plans[:0]
	sel := -1
	for i, p := range a.plans {
		names[i] = p.Name
		pl.plans = append(pl.plans, p.GUID)
		if p.GUID == a.plan.GUID {
			sel = i
		}
	}
	if old := pl.cmbPlan.AllItems(); len(old) != len(names) || !equalStrings(old, names) {
		pl.cmbPlan.DeleteAllItems()
		pl.cmbPlan.AddItem(names...)
	}
	if sel >= 0 && pl.cmbPlan.SelectedIndex() != sel {
		pl.cmbPlan.SelectIndex(sel)
	}
	pl.setting = false

	pl.rows = pl.rows[:0]
	var keys []string
	var rows [][]string
	group := ""
	for _, s := range power.Settings {
		val, ok := a.values[s.Key]
		if !ok || val.Err != nil {
			continue // not on this computer
		}
		if s.Group != group {
			group = s.Group
		}
		pl.rows = append(pl.rows, s)
		keys = append(keys, s.Key)
		note := ""
		if s.Hidden {
			note = "hidden"
		}
		rows = append(rows, []string{s.Name, s.Format(val.AC), s.Format(val.DC), note})
	}
	v.fill(pl.list, &pl.keys, keys, rows, nil)
	v.selectedPlan()
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (v *view) selectedSetting() (power.Setting, bool) {
	i := selectedIndex(v.plan.list)
	if i < 0 || i >= len(v.plan.rows) {
		return power.Setting{}, false
	}
	return v.plan.rows[i], true
}

// selectSetting selects the row of a setting.
func (v *view) selectSetting(key string) {
	for i, s := range v.plan.rows {
		if s.Key == key {
			v.plan.list.Item(i).Select(true).Focus().EnsureVisible()
			v.plan.list.Focus()
			return
		}
	}
}

// selectedPlan shows the setting that is selected, with its values to
// choose from.
func (v *view) selectedPlan() {
	if v.filling {
		return
	}
	a := v.a
	pl := &v.plan
	s, ok := v.selectedSetting()
	for _, c := range []control{pl.lblAC, pl.cmbAC, pl.lblDC, pl.cmbDC, pl.btnApply} {
		c.Hwnd().EnableWindow(ok)
	}
	if !ok {
		setText(pl.hdrSet.Hwnd(), "")
		setText(pl.help.Hwnd(), "Select a setting to see what it does and to change it. The hidden ones are not in the Power Options of Windows.")
		pl.cmbAC.DeleteAllItems()
		pl.cmbDC.DeleteAllItems()
		return
	}
	setText(pl.hdrSet.Hwnd(), s.Name)
	help := s.Help
	if help == "" {
		help = s.Group + "."
	}
	setText(pl.help.Hwnd(), help)
	val := a.values[s.Key]
	fillValues := func(c *ui.ComboBox, current uint32, vals *[]uint32) {
		*vals = s.Values(current)
		texts := make([]string, len(*vals))
		sel := 0
		for i, x := range *vals {
			texts[i] = s.Format(x)
			if x == current {
				sel = i
			}
		}
		if !equalStrings(c.AllItems(), texts) {
			c.DeleteAllItems()
			c.AddItem(texts...)
		}
		c.SelectIndex(sel)
	}
	pl.setting = true
	fillValues(pl.cmbAC, val.AC, &pl.valsAC)
	fillValues(pl.cmbDC, val.DC, &pl.valsDC)
	pl.setting = false
	v.enableApply()
}

// chosenValues are the values in the combo boxes.
func (v *view) chosenValues() (ac, dc uint32, ok bool) {
	pl := &v.plan
	i, j := pl.cmbAC.SelectedIndex(), pl.cmbDC.SelectedIndex()
	if i < 0 || i >= len(pl.valsAC) || j < 0 || j >= len(pl.valsDC) {
		return 0, 0, false
	}
	return pl.valsAC[i], pl.valsDC[j], true
}

func (v *view) enableApply() {
	s, ok := v.selectedSetting()
	ac, dc, ok2 := v.chosenValues()
	val := v.a.values[s.Key]
	v.plan.btnApply.Hwnd().EnableWindow(ok && ok2 && (ac != val.AC || dc != val.DC))
}

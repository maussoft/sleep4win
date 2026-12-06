//go:build windows

package ui

import (
	"math"
	"slices"
	"strconv"
	"unsafe"

	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
)

func itoa(n int) string { return strconv.Itoa(n) }

// The tabs of the window.
const (
	tabNow = iota
	tabKeep
	tabWake
	tabHistory
	tabPlan
	tabCount

	tabsID = 60 // the control of the tabs
)

var tabNames = []string{"Now", "Keep awake", "Waking", "History", "Power plan"}

// control is anything in the window.
type control interface{ Hwnd() win.HWND }

// view is what is in the window: tabs, each with its page, and a line at
// the bottom with the state in short. Each tab is in a file of its own:
// now.go, keep.go, waking.go, history.go and plan.go.
type view struct {
	a *App

	tabs   tabStrip
	tab    int                 // the tab that shows
	pages  [tabCount][]control // the controls of each tab
	status *ui.Static

	looks looks
	marks []mark

	font        uintptr // of the controls; not ours
	headingFont uintptr
	bigFont     uintptr
	headings    []*ui.Static
	bigs        []*ui.Static
	dots        win.HIMAGELIST // red, amber, green and grey dots for the lists

	pageTop, statusTop int

	dirty          bool // what was read changed: show again
	historyChanged bool
	filling        bool

	now     nowPage
	keep    keepPage
	wake    wakePage
	history historyPage
	plan    planPage
}

// The dots of the lists.
const (
	dotRed = iota
	dotAmber
	dotGreen
	dotGrey
)

type mark struct {
	c control
	l look
}

func (v *view) build(a *App) {
	v.a = a
	v.tab = min(max(a.cfg.Tab, 0), tabCount-1)
	v.buildNow()
	v.buildKeep()
	v.buildWake()
	v.buildHistory()
	v.buildPlan()
	v.status = ui.NewStatic(a.wnd, ui.OptsStatic().Text("").Position(0, 0).Size(ui.Dpi(100, 20)).
		CtrlStyle(co.SS_NOPREFIX|co.SS_ENDELLIPSIS))
	v.marks = append(v.marks, mark{v.status, lookDim})
}

// The place and size of everything is set by layout: here the controls
// are only made.

// text makes a line of text on a tab.
func (v *view) text(page int, t string, l look, style co.SS) *ui.Static {
	s := ui.NewStatic(v.a.wnd, ui.OptsStatic().Text(t).Position(0, 0).Size(ui.Dpi(100, 20)).CtrlStyle(co.SS_NOPREFIX|style))
	v.pages[page] = append(v.pages[page], s)
	if l != 0 {
		v.marks = append(v.marks, mark{s, l})
	}
	return s
}

// heading makes the name of a part of a tab.
func (v *view) heading(page int, t string) *ui.Static {
	s := v.text(page, t, 0, 0)
	v.headings = append(v.headings, s)
	return s
}

// big makes a large line of text, for the countdowns.
func (v *view) big(page int) *ui.Static {
	s := v.text(page, "", 0, co.SS_ENDELLIPSIS)
	v.bigs = append(v.bigs, s)
	return s
}

func (v *view) button(page int, t string) *ui.Button {
	b := ui.NewButton(v.a.wnd, ui.OptsButton().Text(t).Position(0, 0).Width(ui.DpiX(88)).Height(ui.DpiY(28)))
	v.pages[page] = append(v.pages[page], b)
	return b
}

// check makes a check box with its text as a separate line, which can be
// clicked too: a themed check box draws its text black, also in dark mode.
type check struct {
	box   *ui.CheckBox
	label *ui.Static
}

func (v *view) check(page int, t string) check {
	c := check{
		box:   ui.NewCheckBox(v.a.wnd, ui.OptsCheckBox().Position(0, 0).Size(ui.Dpi(18, 20))),
		label: v.text(page, t, 0, co.SS_NOTIFY),
	}
	v.pages[page] = append(v.pages[page], c.box)
	return c
}

// place puts a check box and its text at a place, the text as wide as w.
func (c check) place(x, y, w int) {
	move(c.box.Hwnd(), x, y+ui.DpiY(1), ui.DpiX(18), ui.DpiY(20))
	move(c.label.Hwnd(), x+ui.DpiX(22), y+ui.DpiY(3), w-ui.DpiX(22), ui.DpiY(18))
}

// onToggle runs fn with the new state when the box or its text is clicked.
func (c check) onToggle(fn func(on bool)) {
	c.box.On().BnClicked(func() { fn(c.box.IsChecked()) })
	c.label.On().StnClicked(func() {
		if enabled(c.box.Hwnd()) {
			c.box.SetCheck(!c.box.IsChecked())
			fn(c.box.IsChecked())
		}
	})
}

func (c check) set(on bool) {
	if c.box.IsChecked() != on {
		c.box.SetCheck(on)
	}
}

func (v *view) edit(page int, width int, style co.ES) *ui.Edit {
	e := ui.NewEdit(v.a.wnd, ui.OptsEdit().Position(0, 0).Width(ui.DpiX(width)).CtrlStyle(co.ES_AUTOHSCROLL|style))
	v.pages[page] = append(v.pages[page], e)
	return e
}

func (v *view) combo(page int, width int, texts ...string) *ui.ComboBox {
	c := ui.NewComboBox(v.a.wnd, ui.OptsComboBox().Position(0, 0).Width(ui.DpiX(width)).Texts(texts...))
	v.pages[page] = append(v.pages[page], c)
	return c
}

func (v *view) list(page int, columns ...string) *ui.ListView {
	opts := ui.OptsListView().Position(0, 0).Size(ui.Dpi(400, 100)).
		CtrlStyle(co.LVS_REPORT | co.LVS_SHOWSELALWAYS | co.LVS_SINGLESEL | co.LVS_NOSORTHEADER | co.LVS_SHAREIMAGELISTS).
		CtrlExStyle(co.LVS_EX_FULLROWSELECT | co.LVS_EX_DOUBLEBUFFER | co.LVS_EX_LABELTIP)
	for _, name := range columns {
		opts.Column(name, ui.DpiX(120))
	}
	l := ui.NewListView(v.a.wnd, opts)
	v.pages[page] = append(v.pages[page], l)
	return l
}

// drawn makes a place that the window draws itself, such as a graph.
// The id tells WM_DRAWITEM which it is.
func (v *view) drawn(page int, id uint16) *ui.Static {
	s := ui.NewStatic(v.a.wnd, ui.OptsStatic().Position(0, 0).Size(ui.Dpi(100, 40)).CtrlId(id).CtrlStyle(co.SS_OWNERDRAW))
	v.pages[page] = append(v.pages[page], s)
	return s
}

// create runs when the controls exist.
func (v *view) create() {
	h := v.a.wnd.Hwnd()
	font, _ := v.status.Hwnd().SendMessage(co.WM_GETFONT, 0, 0)
	v.font = uintptr(font)
	if v.headingFont = fontLike(1, 1, 600, ""); v.headingFont != 0 {
		for _, s := range v.headings {
			s.Hwnd().SendMessage(co.WM_SETFONT, win.WPARAM(v.headingFont), 1)
		}
	}
	if v.bigFont = fontLike(8, 5, 600, ""); v.bigFont != 0 {
		for _, s := range v.bigs {
			s.Hwnd().SendMessage(co.WM_SETFONT, win.WPARAM(v.bigFont), 1)
		}
	}
	for _, m := range v.marks {
		v.looks.set(m.c.Hwnd(), m.l)
	}
	v.tabs.create(h, tabsID, v.font, v.tab, tabNames...)
	v.loadDots()
	themeWindow(h)
	if !darkMode {
		for _, l := range v.lists() {
			themeListView(l.Hwnd())
		}
	}
	v.createKeep()
	v.showPage()
}

func (v *view) lists() []*ui.ListView {
	return []*ui.ListView{v.now.requests, v.now.findings, v.wake.devices, v.wake.timers, v.wake.wakes, v.history.list, v.plan.list}
}

// loadDots makes the dots before the rows of some lists.
func (v *view) loadDots() {
	size := int(win.GetSystemMetrics(co.SM_CXSMICON))
	list, err := win.ImageListCreate(size, size, co.ILC_COLOR32, 4, 0)
	if err != nil {
		return
	}
	for _, color := range []uint32{colors.red, colors.amber, colors.green, colors.grey} {
		icon := makeIcon(size, dotPicture(size, color))
		list.AddIcon(icon)
		destroyIcon(icon)
	}
	for _, l := range []*ui.ListView{v.now.requests, v.now.findings, v.history.list} {
		// The lists share the image list, which the view destroys.
		l.Hwnd().SendMessage(co.LVM_SETIMAGELIST, win.WPARAM(co.LVSIL_SMALL), win.LPARAM(list))
	}
	if v.dots != 0 {
		v.dots.Destroy()
	}
	v.dots = list
}

// themed runs when Windows goes from light to dark, or back.
func (v *view) themed() {
	v.loadDots()
	v.now.keys, v.now.findingKeys, v.history.keys = nil, nil, nil // the dots are other ones
	themeWindow(v.a.wnd.Hwnd())
	v.show()
}

func (v *view) destroy() {
	v.tabs.destroyed()
	deleteObject(v.headingFont)
	deleteObject(v.bigFont)
	v.headingFont, v.bigFont = 0, 0
	if v.dots != 0 {
		v.dots.Destroy()
		v.dots = 0
	}
}

// showTab goes to a tab.
func (v *view) showTab(tab int) {
	if tab == v.tab {
		return
	}
	v.tab = tab
	v.a.cfg.Tab = tab
	v.tabs.selectTab(tab)
	switch tab {
	case tabHistory:
		if v.a.eventsRead.IsZero() {
			v.a.readHistory()
		}
	case tabWake:
		v.a.readSlow()
	}
	v.show()
	v.showPage()
}

// showPage shows the controls of the tab that is chosen and hides the
// others.
func (v *view) showPage() {
	for page, controls := range v.pages {
		for _, c := range controls {
			show(c.Hwnd(), page == v.tab)
		}
	}
	v.showHints()
	v.layout()
	redrawAll(v.a.wnd.Hwnd())
}

// layout places the controls in the window.
func (v *view) layout() {
	rc, err := v.a.wnd.Hwnd().GetClientRect()
	if err != nil || v.status == nil || v.status.Hwnd() == 0 || v.tabs.hwnd == 0 {
		return
	}
	dx, dy := ui.DpiX, ui.DpiY
	w, h := int(rc.Right), int(rc.Bottom)
	top := dy(8)
	v.pageTop = top + v.tabs.place(0, top, w)
	v.statusTop = h - dy(32)
	move(v.status.Hwnd(), dx(14), v.statusTop+dy(8), w-dx(28), dy(18))
	x, y, cw, bottom := dx(14), v.pageTop+dy(14), w-dx(28), v.statusTop-dy(14)
	switch v.tab {
	case tabNow:
		v.layoutNow(x, y, cw, bottom)
	case tabKeep:
		v.layoutKeep(x, y, cw, bottom)
	case tabWake:
		v.layoutWake(x, y, cw, bottom)
	case tabHistory:
		v.layoutHistory(x, y, cw, bottom)
	case tabPlan:
		v.layoutPlan(x, y, cw, bottom)
	}
}

// erase draws what is behind the controls.
func (v *view) erase(hdc uintptr) {
	rc, err := v.a.wnd.Hwnd().GetClientRect()
	if err != nil {
		return
	}
	fillRect(hdc, rc, colors.dialog)
	if v.statusTop > v.pageTop {
		top := int32(v.statusTop)
		fillRect(hdc, win.RECT{Top: top, Right: rc.Right, Bottom: top + 1}, colors.line)
	}
}

// spread sizes the columns of a list. A width above zero is a part of
// the list in hundredths, one below zero is in pixels, and the column
// with zero takes what the others leave.
func (v *view) spread(list *ui.ListView, listW int, widths ...int) {
	room := listW - ui.DpiX(26) // for the vertical scrollbar
	rest, flex := room, -1
	for i, w := range widths {
		switch {
		case w > 0:
			w = room * w / 100
		case w < 0:
			w = ui.DpiX(-w)
		default:
			flex = i
			continue
		}
		list.Col(i).SetWidth(w)
		rest -= w
	}
	if flex >= 0 {
		list.Col(flex).SetWidth(max(rest, ui.DpiX(90)))
	}
}

// textWidth is the width of the text of a line, with a little to spare.
func (v *view) textWidth(s *ui.Static, font uintptr) int {
	text, _ := s.Hwnd().GetWindowText()
	return measure(font, text) + ui.DpiX(4)
}

func (v *view) events() {
	on := v.a.wnd.On()
	on.WmNotify(tabsID, co.NM(co.TCN_SELCHANGE), func(_ unsafe.Pointer) uintptr {
		v.showTab(v.tabs.selected())
		return 0
	})
	v.eventsNow()
	v.eventsKeep()
	v.eventsWake()
	v.eventsHistory()
	v.eventsPlan()
}

// tick runs every second while the window shows: what changes all the
// time.
func (v *view) tick() {
	if v.dirty {
		v.show()
		return
	}
	setText(v.status.Hwnd(), v.statusText())
	switch v.tab {
	case tabNow:
		v.tickNow()
	case tabKeep:
		v.tickKeep()
	case tabHistory:
		if v.historyChanged {
			v.fillHistory()
		}
	}
}

// show shows everything again.
func (v *view) show() {
	if v.a.hwnd.Load() == 0 {
		return
	}
	v.dirty = false
	v.fillNow()
	v.fillKeep()
	v.fillWake()
	v.fillHistory()
	v.fillPlan()
	setText(v.status.Hwnd(), v.statusText())
	v.showHints()
	v.layout()
}

// statusText is the line at the bottom of the window.
func (v *view) statusText() string {
	a := v.a
	text := a.statusLine()
	if why := a.whyLine(); why != "" {
		text += dotSep + why
	}
	if a.opts.Demo {
		text = "Demo, nothing here is real" + dotSep + text
	}
	return text
}

// showHints shows a text in the place of a list while it has nothing to
// show, and hides what the state does not need.
func (v *view) showHints() {
	v.hintsNow()
	v.hintsWake()
}

// fill shows rows in a list. The keys tell the rows apart: while they
// stay the same only the texts that changed are written, so that the list
// does not flicker and keeps its selection. With icon, a row gets the dot
// with that number before it.
func (v *view) fill(list *ui.ListView, shown *[]string, keys []string, rows [][]string, icon func(row int) int) {
	v.filling = true
	defer func() { v.filling = false }()
	if slices.Equal(*shown, keys) {
		for i, row := range rows {
			item := list.Item(i)
			for col, text := range row {
				if item.Text(col) != text {
					item.SetText(col, text)
				}
			}
		}
		return
	}
	at := selectedIndex(list)
	if at >= 0 && at < len(*shown) {
		if i := slices.Index(keys, (*shown)[at]); i >= 0 {
			at = i
		} else {
			at = -1
		}
	}
	list.SetRedraw(false)
	list.DeleteAllItems()
	for i, row := range rows {
		item := list.AddItem(row...)
		if icon != nil {
			lvi := win.LVITEM{Mask: co.LVIF_IMAGE, IItem: int32(i), IImage: int32(icon(i))}
			list.Hwnd().SendMessage(co.LVM_SETITEM, 0, win.LPARAM(unsafe.Pointer(&lvi)))
		}
		if i == at {
			item.Select(true).Focus()
		}
	}
	list.SetRedraw(true)
	*shown = slices.Clone(keys)
}

func selectedIndex(list *ui.ListView) int {
	if list.Hwnd() == 0 {
		return -1
	}
	if items := list.SelectedItems(); len(items) == 1 {
		return items[0].Index()
	}
	return -1
}

// rowHeight is how high a row of a list is.
func rowHeight(list *ui.ListView) int {
	if list.ItemCount() > 0 {
		if rc := list.Item(0).ItemRect(co.LVIR_BOUNDS); rc.Bottom > rc.Top {
			return int(rc.Bottom - rc.Top)
		}
	}
	return ui.DpiY(19)
}

// headerHeight is how high the names of the columns of a list are.
func headerHeight(list *ui.ListView) int {
	if header := listHeader(list.Hwnd()); header != 0 {
		if rc, err := header.GetWindowRect(); err == nil && rc.Bottom > rc.Top {
			return int(rc.Bottom - rc.Top)
		}
	}
	return ui.DpiY(24)
}

// listHeight is the height of a list with a number of rows.
func listHeight(list *ui.ListView, rows int) int {
	return headerHeight(list) + rows*rowHeight(list) + ui.DpiY(6)
}

// drawItem draws what the window draws itself.
func (v *view) drawItem(d *win.DRAWITEMSTRUCT) {
	if id := int(d.CtlID); id >= graphID && id < graphID+graphCount {
		v.drawGraph(id-graphID, d)
	}
}

// dotPicture is a round dot in a colour, for makeIcon.
func dotPicture(size int, color uint32) []byte {
	r, g, b := byte(color), byte(color>>8), byte(color>>16)
	pix := make([]byte, size*size*4)
	c := float64(size-1) / 2
	rad := float64(size) * 0.28
	for y := range size {
		for x := range size {
			dx, dy := float64(x)-c, float64(y)-c
			d := rad - math.Sqrt(dx*dx+dy*dy) + 0.5
			if d <= 0 {
				continue
			}
			alpha := min(d, 1)
			i := (y*size + x) * 4
			a := byte(alpha * 255)
			// Premultiplied BGRA.
			pix[i] = byte(float64(b) * alpha)
			pix[i+1] = byte(float64(g) * alpha)
			pix[i+2] = byte(float64(r) * alpha)
			pix[i+3] = a
		}
	}
	return pix
}

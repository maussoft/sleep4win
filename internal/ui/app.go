//go:build windows

package ui

import (
	"errors"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/maussoft/sleep4win/internal/admin"
	"github.com/maussoft/sleep4win/internal/awake"
	"github.com/maussoft/sleep4win/internal/config"
	"github.com/maussoft/sleep4win/internal/load"
	"github.com/maussoft/sleep4win/internal/power"
	"github.com/maussoft/sleep4win/internal/startup"
	"github.com/rodrigocfd/windigo/co"
	"github.com/rodrigocfd/windigo/ui"
	"github.com/rodrigocfd/windigo/win"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	appName = "sleep4win"
	repoURL = "https://github.com/maussoft/sleep4win"
	author  = "Maussoft B.V."

	// The class of the window is how a second sleep4win finds the first.
	className     = "sleep4win"
	demoClassName = "sleep4win-demo"
	// showMessage is the message that asks the first to show its window.
	showMessage = "sleep4win.show"

	// The icons, RT_GROUP_ICON in winres/winres.json.
	iconApp   = 1 // a blue moon: the program, and "Windows will sleep on time"
	iconKept  = 2 // an amber moon: sleep4win keeps Windows awake
	iconHeld  = 3 // a red moon: something else keeps Windows awake
	iconNever = 4 // a grey moon: Windows never sleeps by itself

	wmTray = co.WM_APP + 1 // from the tray icon
	wmRun  = co.WM_APP + 2 // run what post queued

	timerTick = 1 // every second: measure, decide, show
	timerTray = 2 // try again to add the tray icon

	tickTime = 1000 // milliseconds

	sampleTicks   = 2  // measure the load every this many ticks
	programTicks  = 5  // look at the programs that run
	requestTicks  = 5  // read the power requests, as administrator
	settingsTicks = 30 // read the settings of the plan again
)

// Messages and their arguments that windigo has no names for.
const (
	pbtApmSuspend          = 0x0004
	pbtApmResumeSuspend    = 0x0007
	pbtApmResumeAutomatic  = 0x0012
	pbtPowerSettingChange  = 0x8013
	wtsSessionLock         = 0x7
	wtsSessionUnlock       = 0x8
	guidConsoleDisplay     = "{6fe69556-704a-47a0-8f24-c28d936fda47}"
	guidActivePowerScheme  = "{31f9f286-5084-42fe-b720-2b0264993763}"
	deviceNotifyWindowHndl = 0
)

// Options are the command line arguments.
type Options struct {
	// Autostart tells that Windows started the program when the user
	// signed in: only the icon is shown.
	Autostart bool
	// Restarted tells that the program started itself again, as
	// administrator: the old one may still be closing.
	Restarted bool
	// Demo shows made-up data and changes nothing.
	Demo bool
}

// App is the program: the window with its tray icon.
type App struct {
	wnd     *ui.Main
	version string
	opts    Options
	cfg     *config.Settings
	cfgDir  string
	demo    *demo

	// What other goroutines need to reach the window.
	hwnd    atomic.Uintptr
	queueMu sync.Mutex
	queue   []func()

	tray    tray
	view    view
	showMsg co.WM
	notify  []uintptr // power setting notifications

	// What was read of Windows.
	elevated bool
	status   power.Status
	plan     power.Plan
	plans    []power.Plan
	values   map[string]power.Value
	states   []power.SleepState
	devices  []string
	devErr   error

	// What only an administrator can read; known tells whether it was.
	report      admin.Report
	reportKnown bool
	reportTime  time.Time
	reading     bool // a read of the requests runs

	// The history: the events of the log of Windows and what sleep4win
	// saw itself while it ran.
	logEvents  []power.Entry
	eventsErr  error
	eventsRead time.Time
	notes      []power.Entry

	// The load and the decision.
	sampler  *load.Sampler
	hist     load.History
	running  []string
	manual   awake.Manual
	keep     power.KeepAwake
	decision awake.Decision
	keepErr  error
	est      power.Estimate
	findings []power.Finding

	locked   bool
	woke     time.Time // the last wake, zero when not since sleep4win runs
	attended bool      // there was input since that wake
	display  int       // 0 off, 1 on, 2 dimmed, -1 not known

	ticks      int
	autostart  int // 0 not known, 1 off, 2 on: the scheduled task as administrator
	quitting   bool
	menuOpen   bool
	modalCount int
}

// Run shows the window and the tray icon. It returns the exit code when
// the user quits.
func Run(version string, opts Options) int {
	a := &App{version: version, opts: opts, display: -1, attended: true}
	a.hist.Keep = time.Duration(config.MaxSpan+1) * time.Minute
	initTheme()
	if opts.Demo {
		a.cfg = config.Default()
		a.cfg.Programs = []string{"ollama.exe"}
		a.demo = newDemo()
	} else {
		a.cfgDir, _ = config.Dir()
		var first bool
		a.cfg, first = config.Load(a.cfgDir)
		if first {
			a.saveSettings()
		}
		a.elevated = power.Elevated()
		a.sampler = load.NewSampler()
	}

	class, cmdShow := className, co.SW_SHOWNORMAL
	if opts.Demo {
		class = demoClassName
	}
	if opts.Autostart {
		cmdShow = co.SW_HIDE
	}
	o := ui.OptsMain().
		Title(a.title()).
		ClassName(class).
		Size(ui.Dpi(900, 680)).
		Style(co.WS_CAPTION | co.WS_SYSMENU | co.WS_CLIPCHILDREN | co.WS_BORDER |
			co.WS_MINIMIZEBOX | co.WS_MAXIMIZEBOX | co.WS_SIZEBOX).
		CmdShow(cmdShow)
	// A build without the resources has no icon; windigo would panic.
	if r, _, _ := procFindResourceW.Call(0, iconApp, 14); r != 0 { // RT_GROUP_ICON
		o.ClassIconId(iconApp)
	}
	a.wnd = ui.NewMain(o)
	a.view.build(a)
	a.events()
	return a.wnd.RunAsMain()
}

func (a *App) title() string {
	switch {
	case a.opts.Demo:
		return appName + " (demo)"
	case a.elevated:
		return appName + " (administrator)"
	}
	return appName
}

// ShowRunning looks for a sleep4win that runs already, and with show asks
// it to show its window. It reports whether there is one.
func ShowRunning(show bool) bool {
	h, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(utf16Ptr(className))), 0)
	if h == 0 {
		return false
	}
	if show {
		var pid uint32
		procGetWindowThreadProcessId.Call(h, uintptr(unsafe.Pointer(&pid)))
		procAllowSetForegroundWindow.Call(uintptr(pid))
		if msg, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(utf16Ptr(showMessage)))); msg != 0 {
			procPostMessageW.Call(h, msg, 0, 0)
		}
	}
	return true
}

// post runs a function on the thread of the window, later.
func (a *App) post(fn func()) {
	a.queueMu.Lock()
	a.queue = append(a.queue, fn)
	a.queueMu.Unlock()
	if h := win.HWND(a.hwnd.Load()); h != 0 {
		h.PostMessage(wmRun, 0, 0)
	}
}

func (a *App) runQueue() {
	for {
		a.queueMu.Lock()
		if len(a.queue) == 0 {
			a.queueMu.Unlock()
			return
		}
		fn := a.queue[0]
		a.queue = a.queue[1:]
		a.queueMu.Unlock()
		fn()
	}
}

func (a *App) events() {
	on := a.wnd.On()
	on.WmCreate(func(_ ui.WmCreate) int {
		h := a.wnd.Hwnd()
		a.hwnd.Store(uintptr(h))
		if a.showMsg != 0 {
			// A sleep4win without the rights of an administrator may ask
			// one that has them: Windows has to let its message through.
			procChangeWindowMessageFilterEx.Call(uintptr(h), uintptr(a.showMsg), 1, 0) // MSGFLT_ALLOW
		}
		a.view.create()
		a.restorePlacement()
		a.view.layout()
		a.tray.load(h)
		if !a.opts.Demo {
			procWTSRegisterSessionNotification.Call(uintptr(h), 0) // NOTIFY_FOR_THIS_SESSION
			for _, g := range []string{guidConsoleDisplay, guidActivePowerScheme} {
				guid, _ := windows.GUIDFromString(g)
				if r, _, _ := procRegisterPowerSettingNotification.Call(uintptr(h), uintptr(unsafe.Pointer(&guid)), deviceNotifyWindowHndl); r != 0 {
					a.notify = append(a.notify, r)
				}
			}
		}
		a.readPlan()
		a.readSlow()
		a.tick()
		h.SetTimer(timerTick, tickTime)
		a.wnd.UiThread(func() {
			a.runQueue()
			if !a.opts.Autostart {
				a.showWindow()
			}
		})
		return 0
	})
	on.Wm(wmRun, func(ui.Wm) uintptr {
		a.runQueue()
		return 0
	})
	on.Wm(wmTray, func(p ui.Wm) uintptr {
		switch uint32(p.LParam) & 0xffff {
		case wmLButtonUp, ninBalloonClick:
			a.showWindow()
		case wmRButtonUp, wmContextMenu:
			pt, _ := win.GetCursorPos()
			a.menu(pt)
		}
		return 0
	})
	if msg, err := win.RegisterWindowMessage(showMessage); err == nil && !a.opts.Demo {
		a.showMsg = msg
		on.Wm(msg, func(ui.Wm) uintptr {
			a.showWindow()
			return 0
		})
	}
	// Explorer started again, and its taskbar lost the icons.
	if created, err := win.RegisterWindowMessage("TaskbarCreated"); err == nil {
		on.Wm(created, func(ui.Wm) uintptr {
			a.tray.added = false
			a.showTray()
			return 0
		})
	}
	on.WmTimer(timerTick, a.tick)
	on.WmTimer(timerTray, func() {
		a.wnd.Hwnd().KillTimer(timerTray)
		a.showTray()
	})

	on.Wm(co.WM_POWERBROADCAST, func(p ui.Wm) uintptr {
		a.power(uint32(p.WParam), uintptr(p.LParam))
		return 1
	})
	on.Wm(co.WM_WTSSESSION_CHANGE, func(p ui.Wm) uintptr {
		switch p.WParam {
		case wtsSessionLock:
			a.locked = true
		case wtsSessionUnlock:
			a.locked = false
			a.attended = true
		}
		return 0
	})

	// The close button hides the window: the icon stays.
	on.WmClose(func() {
		if a.opts.Demo || !a.tray.added {
			a.quit()
			return
		}
		a.wnd.Hwnd().ShowWindow(co.SW_HIDE)
		if !a.cfg.TrayHint {
			a.cfg.TrayHint = true
			a.saveSettings()
			a.tray.balloon(appName+" keeps running", "Its icon, a moon, is in the notification area. Quit is in the menu of the icon.")
		}
	})
	on.Wm(co.WM_QUERYENDSESSION, func(ui.Wm) uintptr { return 1 })
	on.Wm(co.WM_ENDSESSION, func(p ui.Wm) uintptr {
		if p.WParam != 0 {
			a.quit()
		}
		return 0
	})
	on.WmSize(func(p ui.WmSize) {
		if p.Request() != co.SIZE_REQ_MINIMIZED {
			a.view.layout()
		}
	})
	on.WmGetMinMaxInfo(func(p ui.WmGetMinMaxInfo) {
		p.Info().PtMinTrackSize = win.POINT{X: int32(ui.DpiX(720)), Y: int32(ui.DpiY(560))}
	})
	on.WmEraseBkgnd(func(p ui.WmEraseBkgnd) int {
		a.view.erase(uintptr(p.Hdc()))
		return 1
	})
	on.WmCtlColorStatic(func(p ui.WmCtlColor) win.HBRUSH { return a.view.looks.brush(p, &colors) })
	on.WmCtlColorBtn(func(p ui.WmCtlColor) win.HBRUSH { return a.view.looks.brush(p, &colors) })
	// Edit boxes and the lists of combo boxes: the colours of a field.
	field := func(p ui.WmCtlColor) win.HBRUSH {
		procSetTextColor.Call(uintptr(p.Hdc()), uintptr(colors.text))
		procSetBkColor.Call(uintptr(p.Hdc()), uintptr(colors.field))
		return win.HBRUSH(solidBrush(colors.field))
	}
	on.WmCtlColorEdit(field)
	on.WmCtlColorListBox(field)
	on.WmDrawItem(func(p ui.WmDrawItem) { a.view.drawItem(p.DrawItemStruct()) })
	for _, msg := range []co.WM{wmSettingChange, co.WM_SYSCOLORCHANGE, co.WM_THEMECHANGED} {
		on.Wm(msg, func(p ui.Wm) uintptr {
			if loadTheme() {
				a.view.themed()
			}
			return a.wnd.Hwnd().DefWindowProc(p.Msg, p.WParam, p.LParam)
		})
	}
	// Enter and Esc as the dialog manager sends them: they do nothing.
	on.WmCommandAccelMenu(uint16(co.ID_OK), func() {})
	on.WmCommandAccelMenu(uint16(co.ID_CANCEL), func() {})

	on.WmDestroy(func() {
		h := a.wnd.Hwnd()
		h.KillTimer(timerTick)
		a.keep.Clear()
		if a.sampler != nil {
			a.sampler.Close()
		}
		for _, n := range a.notify {
			procUnregisterPowerSettingNotification.Call(n)
		}
		if !a.opts.Demo {
			procWTSUnRegisterSessionNotification.Call(uintptr(h))
		}
		a.tray.remove()
		a.view.destroy()
		a.hwnd.Store(0)
	})
	a.view.events()
}

// power handles WM_POWERBROADCAST.
func (a *App) power(event uint32, lParam uintptr) {
	now := time.Now()
	switch event {
	case pbtApmSuspend:
		a.note(power.EntrySleep, "Windows goes to sleep")
		a.hist.Clear() // what was busy before is no reason to stay awake after
	case pbtApmResumeAutomatic:
		// Always sent on a wake; when nobody is there the unattended
		// timeout applies until there is input.
		a.woke, a.attended = now, false
		a.note(power.EntryWake, "Windows woke up")
		a.hist.Clear()
		a.eventsRead = time.Time{} // the log has the wake source now
	case pbtApmResumeSuspend:
		a.attended = true // sent when the wake was by the user
	case pbtPowerSettingChange:
		if lParam == 0 {
			return
		}
		type setting struct {
			guid windows.GUID
			size uint32
			data [16]byte
		}
		// lParam points to the setting (the cast keeps go vet quiet).
		s := *(**setting)(unsafe.Pointer(&lParam))
		switch "{" + strings.ToLower(strings.Trim(s.guid.String(), "{}")) + "}" {
		case guidConsoleDisplay:
			state := int(s.data[0])
			if a.display >= 0 && state != a.display {
				a.note(power.EntryNote, []string{"The display went off", "The display went on", "The display dimmed"}[min(state, 2)])
			}
			a.display = state
		case guidActivePowerScheme:
			a.readPlan()
		}
	}
}

// note adds what sleep4win saw to the history.
func (a *App) note(kind power.EntryKind, text string) {
	a.notes = append(a.notes, power.Entry{Time: time.Now(), Kind: kind, Detail: text})
	if len(a.notes) > 2000 {
		a.notes = a.notes[len(a.notes)-1000:]
	}
	a.view.historyChanged = true
}

// quit ends the program; Windows may sleep again.
func (a *App) quit() {
	if a.quitting {
		return
	}
	a.quitting = true
	a.savePlacement()
	a.saveSettings()
	a.wnd.Hwnd().DestroyWindow()
}

// showWindow shows the window and puts it in front.
func (a *App) showWindow() {
	h := a.wnd.Hwnd()
	if h.IsIconic() {
		h.ShowWindow(co.SW_RESTORE)
	} else if !h.IsWindowVisible() {
		h.ShowWindow(co.SW_SHOW)
	}
	h.SetForegroundWindow()
	a.view.show()
}

// visible reports whether the user can see the window.
func (a *App) visible() bool {
	h := a.wnd.Hwnd()
	return h.IsWindowVisible() && !h.IsIconic()
}

func (a *App) saveSettings() {
	if a.opts.Demo {
		return
	}
	if err := a.cfg.Save(a.cfgDir); err != nil && !a.quitting && a.wnd != nil {
		a.msgBox("Could not save the settings.\n\n"+err.Error(), co.MB_ICONEXCLAMATION)
	}
}

func (a *App) restorePlacement() {
	c := a.cfg
	if c.WindowW < 200 || c.WindowH < 150 {
		return
	}
	rc := win.RECT{Left: int32(c.WindowX), Top: int32(c.WindowY), Right: int32(c.WindowX + c.WindowW), Bottom: int32(c.WindowY + c.WindowH)}
	if win.MonitorFromRect(&rc, co.MONITOR_DEFAULTTONULL) == 0 {
		return
	}
	a.wnd.Hwnd().SetWindowPos(0, win.POINT{X: rc.Left, Y: rc.Top},
		win.SIZE{Cx: rc.Right - rc.Left, Cy: rc.Bottom - rc.Top}, co.SWP_NOZORDER|co.SWP_NOACTIVATE)
}

func (a *App) savePlacement() {
	wp, err := a.wnd.Hwnd().GetWindowPlacement()
	if err != nil {
		return
	}
	if rc := wp.RcNormalPosition; rc.Right-rc.Left >= 200 && rc.Bottom-rc.Top >= 150 {
		a.cfg.WindowX, a.cfg.WindowY = int(rc.Left), int(rc.Top)
		a.cfg.WindowW, a.cfg.WindowH = int(rc.Right-rc.Left), int(rc.Bottom-rc.Top)
	}
}

// msgBox shows a message box and returns the button that closed it.
func (a *App) msgBox(text string, flags co.MB) co.ID {
	a.modalCount++
	defer func() { a.modalCount-- }()
	ret, _ := a.wnd.Hwnd().MessageBox(text, appName, flags|co.MB_SETFOREGROUND)
	return ret
}

// --- reading Windows ---

// readPlan reads the active plan and its settings, which is fast.
func (a *App) readPlan() {
	if a.demo != nil {
		a.plan, a.plans, a.values = a.demo.plan, a.demo.plans, a.demo.values
		return
	}
	plan, err := power.ActivePlan()
	if err != nil {
		return
	}
	a.plan = plan
	a.plans = power.Plans()
	a.values = power.ReadAll(plan.GUID)
	a.diagnose()
}

// readSlow reads what takes a moment, in the background: the sleep
// states, the devices that may wake the computer and the history.
func (a *App) readSlow() {
	if a.demo != nil {
		a.states, a.devices = a.demo.states, a.demo.devices
		a.logEvents, a.eventsRead = a.demo.events, time.Now()
		a.report, a.reportKnown, a.reportTime = a.demo.report, true, time.Now()
		a.diagnose()
		return
	}
	go func() {
		states, _ := power.SleepStates()
		devices, devErr := power.WakeDevices()
		a.post(func() {
			a.states, a.devices, a.devErr = states, devices, devErr
			a.diagnose()
			a.view.dirty = true
		})
	}()
	a.readHistory()
	if a.elevated {
		a.readRequests()
	}
}

// readHistory reads the log of Windows in the background.
func (a *App) readHistory() {
	if a.demo != nil {
		return
	}
	a.eventsRead = time.Now()
	days := a.cfg.HistoryDays
	go func() {
		events, err := power.History(days)
		a.post(func() {
			a.logEvents, a.eventsErr = events, err
			a.view.historyChanged = true
		})
	}()
}

// readRequests reads the power requests in the background, which needs
// an administrator: only when sleep4win is one.
func (a *App) readRequests() {
	if a.reading || a.demo != nil {
		return
	}
	a.reading = true
	// The overrides and timers change rarely: every minute is enough.
	full := time.Since(a.reportTime) > time.Minute
	go func() {
		r := admin.Report{}
		var err error
		r.Requests, err = power.Requests()
		if err != nil {
			r.RequestsErr = err.Error()
		}
		if full {
			r.Overrides, err = power.Overrides()
			if err != nil {
				r.OverridesErr = err.Error()
			}
			r.Timers, err = power.WakeTimers()
			if err != nil {
				r.TimersErr = err.Error()
			}
		}
		a.post(func() {
			a.reading = false
			if !full {
				r.Overrides, r.OverridesErr = a.report.Overrides, a.report.OverridesErr
				r.Timers, r.TimersErr = a.report.Timers, a.report.TimersErr
			}
			a.setReport(r, full)
		})
	}()
}

// setReport takes what an administrator read, and notes the requests that
// started and ended.
func (a *App) setReport(r admin.Report, full bool) {
	if r.RequestsErr == "" && a.reportKnown {
		for _, c := range power.Diff(a.report.Requests, r.Requests) {
			if isOwn(c.Request) {
				continue // sleep4win notes its own decisions
			}
			a.note(power.EntryNote, c.Describe())
		}
	}
	a.report = r
	a.reportKnown = r.RequestsErr == ""
	if full || a.reportTime.IsZero() {
		a.reportTime = time.Now()
	}
	a.diagnose()
	a.view.dirty = true
}

// isOwn reports whether a request is of sleep4win itself.
func isOwn(r power.Request) bool {
	return r.Type == "PROCESS" && strings.EqualFold(r.Short(), appName+".exe")
}

// showRequests reads the requests through the helper, after asking
// Windows for the rights of an administrator.
func (a *App) showRequests() {
	if a.demo != nil {
		return
	}
	if a.elevated {
		a.readRequests()
		return
	}
	restore := waitCursor()
	r, err := admin.Collect()
	restore()
	if err != nil {
		if !errors.Is(err, admin.ErrCancelled) {
			a.msgBox("Could not read the power requests.\n\n"+err.Error(), co.MB_ICONEXCLAMATION)
		}
		return
	}
	a.setReport(r, true)
	a.view.show()
}

func (a *App) diagnose() {
	f := power.Facts{
		Values: a.values, OnAC: a.status.OnAC, HasBattery: a.status.HasBattery,
		States: a.states, Devices: a.devices,
		Requests: a.report.Requests, RequestsKnown: a.reportKnown,
		Timers: a.report.Timers, TimersKnown: a.reportKnown && a.report.TimersErr == "",
	}
	a.findings = power.Diagnose(f)
}

// value returns a setting of the active plan for the power source in
// use.
func (a *App) value(key string) uint32 {
	v, ok := a.values[key]
	if !ok || v.Err != nil {
		if key == "systemrequired" || key == "displayrequired" {
			return 1 // the default
		}
		return 0
	}
	if a.status.OnAC {
		return v.AC
	}
	return v.DC
}

// --- every second ---

func (a *App) tick() {
	a.ticks++
	now := time.Now()
	if a.demo != nil {
		a.demo.tick(a, now)
	} else {
		a.status = power.ReadStatus()
		if a.ticks%sampleTicks == 0 || a.ticks == 1 {
			a.hist.Add(a.sampler.Sample(now))
		}
		if len(a.cfg.Programs) > 0 && (a.ticks%programTicks == 0 || a.ticks == 1) {
			a.running = awake.Running()
		}
		if a.elevated && a.ticks%requestTicks == 0 {
			a.readRequests()
		}
		if a.ticks%settingsTicks == 0 {
			a.readPlan()
		}
		if time.Since(a.eventsRead) > 10*time.Minute && a.visible() && a.view.tab == tabHistory {
			a.readHistory()
		}
	}
	if !a.woke.IsZero() && a.status.Idle < now.Sub(a.woke) {
		a.attended = true // input since the wake
	}
	a.decide(now)
	a.estimate(now)
	a.showTray()
	if a.visible() {
		a.view.tick()
	}
}

// decide decides whether sleep4win keeps Windows awake, and asks Windows
// for it.
func (a *App) decide(now time.Time) {
	span := time.Duration(a.cfg.SpanMinutes) * time.Minute
	in := awake.Input{
		Now: now, Manual: a.manual,
		Auto: a.cfg.Busy, NotOnBattery: a.cfg.NotOnBattery, OnAC: a.status.OnAC, BusyDisplay: a.cfg.BusyDisplay,
		Busy: a.hist.Check(a.cfg.Thresholds(), span, now), Programs: a.cfg.Programs, Running: a.running,
	}
	if a.manual.On && !a.manual.Active(now) {
		a.manual = awake.Manual{} // its time is up
		a.note(power.EntryNote, "The time to keep Windows awake is up")
	}
	d := awake.Decide(in)
	old := a.decision
	a.decision = d
	if a.demo == nil {
		a.keepErr = a.keep.Set(d.Reason, d.Display)
	}
	switch {
	case d.Reason == "" && old.Reason != "":
		a.note(power.EntryNote, "sleep4win no longer keeps Windows awake")
		if a.cfg.Notify && !old.Manual {
			a.tray.balloon("Windows may sleep again", "The computer is no longer busy.")
		}
	case d.Reason != "" && (old.Reason == "" || d.Manual != old.Manual || firstWord(d.Reason) != firstWord(old.Reason)):
		a.note(power.EntryNote, "sleep4win keeps Windows awake: "+d.Reason)
		if a.cfg.Notify && !d.Manual {
			a.tray.balloon("Keeping Windows awake", d.Reason)
		}
	}
}

func firstWord(s string) string {
	if i := strings.IndexAny(s, " ,"); i > 0 {
		return s[:i]
	}
	return s
}

// estimate estimates when the display goes off and when Windows sleeps.
func (a *App) estimate(now time.Time) {
	st := power.State{
		Now: now, Idle: a.status.Idle, OnAC: a.status.OnAC, Locked: a.locked, Modern: power.ModernStandby(a.states),
		Woke: a.woke, Attended: a.attended,
		Display: a.value(power.KeyDisplay), DisplayLocked: a.value(power.KeyLocked),
		Sleep: a.value(power.KeySleep), Unattended: a.value(power.KeyUnattended),
		Holding: a.decision.Reason, HoldingDisplay: a.decision.Display,
		SystemRequired: a.status.SystemRequired || a.status.AwayMode, DisplayRequired: a.status.DisplayRequired,
		SystemRequiredAllowed: a.value("systemrequired") != 0, DisplayRequiredAllowed: a.value("displayrequired") != 0,
	}
	if a.reportKnown {
		for _, r := range a.report.Requests {
			if !isOwn(r) {
				st.Requests = append(st.Requests, r)
			}
		}
		st.RequestsKnown = true
	}
	a.est = st.Estimate()
}

// showTray shows the state in the icon and its tooltip.
func (a *App) showTray() {
	h := win.HWND(a.hwnd.Load())
	if h == 0 {
		return
	}
	s := a.est.Sleep
	state := traySleeps
	switch {
	case a.decision.Reason != "":
		state = trayKept
	case s.Held:
		state = trayHeld
	case s.Never:
		state = trayNever
	}
	if !a.tray.show(state, a.tipText()) {
		h.SetTimer(timerTray, 2000) // the taskbar is not there yet
	}
}

// statusLine is the state in one line: "Display off in 4:05 · Sleep in
// 14:05".
func (a *App) statusLine() string {
	d, s := a.est.Display, a.est.Sleep
	display := "Display off " + d.Text()
	if d.Held {
		display = "Display kept on"
	} else if d.Never {
		display = "Display never off"
	} else if a.display == 0 {
		display = "Display off"
	}
	sleep := "Sleep " + s.Text()
	switch {
	case a.decision.Reason != "":
		sleep = "Kept awake"
	case s.Held:
		sleep = "Sleep blocked"
	case s.Never:
		sleep = "Never sleeps"
	}
	return display + dotSep + sleep
}

// whyLine tells what keeps Windows awake, "" when nothing does.
func (a *App) whyLine() string {
	switch {
	case a.decision.Reason != "":
		return "By sleep4win: " + a.decision.Reason
	case a.est.Sleep.Held:
		return "By " + a.est.Sleep.Why
	}
	return ""
}

func (a *App) tipText() string {
	tip := appName + "\n" + a.statusLine()
	if why := a.whyLine(); why != "" {
		tip += "\n" + why
	}
	return tip
}

const dotSep = "  ·  "

// --- what the user does ---

// keepFor keeps Windows awake for a time, or with zero until it is
// stopped.
func (a *App) keepFor(d time.Duration) {
	a.manual = awake.Manual{On: true, Display: a.manual.Display}
	if d > 0 {
		a.manual.Until = time.Now().Add(d)
	}
	a.tick()
	a.view.show()
}

func (a *App) stopKeeping() {
	a.manual = awake.Manual{Display: a.manual.Display}
	a.tick()
	a.view.show()
}

func (a *App) setManualDisplay(on bool) {
	a.manual.Display = on
	a.tick()
	a.view.show()
}

// changeSetting changes a setting of the active plan; with the rights of
// an administrator when Windows wants them.
func (a *App) changeSetting(s power.Setting, ac, dc uint32) {
	if a.demo != nil {
		a.demo.values[s.Key] = power.Value{AC: ac, DC: dc}
		a.readPlan()
		a.diagnose()
		a.view.show()
		return
	}
	err := power.Write(a.plan.GUID, s, ac, dc)
	if power.IsAccessDenied(err) {
		err = admin.Do("set", a.plan.GUID, s.Key, itoa(int(ac)), itoa(int(dc)))
	}
	if err != nil && !errors.Is(err, admin.ErrCancelled) {
		a.msgBox("Could not change \""+s.Name+"\".\n\n"+err.Error(), co.MB_ICONEXCLAMATION)
	}
	a.readPlan()
	a.view.show()
}

// fix applies the fix of a finding.
func (a *App) fix(f *power.Fix) {
	s, ok := power.Find(f.Key)
	if !ok {
		return
	}
	v := a.values[f.Key]
	ac, dc := v.AC, v.DC
	switch {
	case f.Both:
		ac, dc = f.AC, f.DC
	case a.status.OnAC:
		ac = f.AC
	default:
		dc = f.DC
	}
	a.changeSetting(s, ac, dc)
}

// ignoreRequests makes Windows ignore the requests of the one that made a
// request, after asking.
func (a *App) ignoreRequests(r power.Request) {
	name := r.OverrideName()
	what := []string{}
	for _, x := range a.report.Requests {
		if x.Type == r.Type && x.OverrideName() == name && x.Keeps() && !slices.Contains(what, x.What) {
			what = append(what, x.What)
		}
	}
	if len(what) == 0 {
		what = []string{r.What}
	}
	text := "Let Windows ignore it when " + name + " asks to keep the computer awake or the display on (" + strings.Join(what, ", ") + ")?\n\n" +
		"This is powercfg /requestsoverride " + r.Type + " \"" + name + "\" " + strings.Join(what, " ") + ". It lasts until you take it back here."
	if r.Type == "DRIVER" && strings.Contains(strings.ToLower(r.Reason), "audio") {
		text += "\n\nFor an audio driver this also lets Windows sleep while music plays."
	}
	if a.msgBox(text, co.MB_OKCANCEL|co.MB_ICONQUESTION) != co.ID_OK {
		return
	}
	a.setOverride(r.Type, name, what...)
}

// setOverride sets or, without requests, removes an override.
func (a *App) setOverride(typ, name string, what ...string) {
	if a.demo != nil {
		return
	}
	err := admin.Do("override", append([]string{typ, name}, what...)...)
	if err != nil && !errors.Is(err, admin.ErrCancelled) {
		a.msgBox("Could not change it.\n\n"+err.Error(), co.MB_ICONEXCLAMATION)
		return
	}
	if err == nil {
		a.showRequests()
	}
}

// setDeviceWake lets a device wake the computer, or not.
func (a *App) setDeviceWake(device string, on bool) {
	if a.demo != nil {
		return
	}
	err := admin.Do("wake", map[bool]string{true: "on", false: "off"}[on], device)
	if err != nil && !errors.Is(err, admin.ErrCancelled) {
		a.msgBox("Could not change \""+device+"\".\n\n"+err.Error(), co.MB_ICONEXCLAMATION)
	}
	a.readSlow()
}

func (a *App) setPlan(guid string) {
	if a.demo != nil {
		return
	}
	if err := power.SetActivePlan(guid); err != nil {
		a.msgBox("Could not switch the power plan.\n\n"+err.Error(), co.MB_ICONEXCLAMATION)
	}
	a.readPlan()
	a.view.show()
}

// restartElevated starts sleep4win again as administrator, and quits.
func (a *App) restartElevated() {
	exe, err := os.Executable()
	if err == nil {
		err = windows.ShellExecute(0, windows.StringToUTF16Ptr("runas"), windows.StringToUTF16Ptr(exe),
			windows.StringToUTF16Ptr("--restarted"), nil, windows.SW_SHOWNORMAL)
	}
	switch {
	case err == nil:
		a.quit()
	case !errors.Is(err, windows.ERROR_CANCELLED):
		a.msgBox("Could not start as administrator.\n\n"+err.Error(), co.MB_ICONEXCLAMATION)
	}
}

// --- the start with Windows ---

// The ordinary start is in the Run key of the user: the installer writes
// it, so that uninstalling removes it, and the setting decides whether a
// start by Windows stays. A portable copy writes it itself. The start as
// administrator is a scheduled task, see the startup package.
const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func autostartCommand() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return `"` + exe + `" ` + startup.Flag
}

// startsAtSignIn reports whether sleep4win starts when the user signs in.
func (a *App) startsAtSignIn() bool {
	if a.opts.Demo || installed() {
		return a.cfg.Autostart
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(appName)
	return err == nil && strings.EqualFold(v, autostartCommand())
}

func (a *App) setStartsAtSignIn(on bool) {
	a.cfg.Autostart = on
	a.saveSettings()
	if a.opts.Demo || installed() {
		return
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err == nil {
		defer k.Close()
		if on {
			err = k.SetStringValue(appName, autostartCommand())
		} else if e := k.DeleteValue(appName); e != nil && e != registry.ErrNotExist {
			err = e
		}
	}
	if err != nil {
		a.msgBox("Could not change the start with Windows.\n\n"+err.Error(), co.MB_ICONEXCLAMATION)
	}
}

// startsElevated reports whether the scheduled task starts sleep4win as
// administrator. Asking Windows takes a moment, so the answer is kept.
func (a *App) startsElevated() bool {
	if a.autostart == 0 {
		a.autostart = 1
		if !a.opts.Demo && startup.Enabled() {
			a.autostart = 2
		}
	}
	return a.autostart == 2
}

func (a *App) setStartsElevated(on bool) {
	if a.opts.Demo {
		return
	}
	if on && !installed() {
		exe, _ := os.Executable()
		text := "Windows will start this copy of " + appName + " with the rights of an administrator when you sign in:\n\n" + exe +
			"\n\nKeep it in a folder that only administrators can change. Somebody who can replace the file would get those rights."
		if a.msgBox(text, co.MB_OKCANCEL|co.MB_ICONEXCLAMATION) != co.ID_OK {
			return
		}
	}
	verb := "off"
	if on {
		verb = "on"
		if !a.cfg.Autostart {
			a.setStartsAtSignIn(true)
		}
	}
	if err := admin.Do("task", verb); err != nil {
		if !errors.Is(err, admin.ErrCancelled) {
			a.msgBox("Could not change the start as administrator.\n\n"+err.Error(), co.MB_ICONEXCLAMATION)
		}
	}
	a.autostart = 0
}

// --- the menu of the icon ---

const (
	cmdOpen uint16 = 100 + iota
	cmdKeep30
	cmdKeep1h
	cmdKeep2h
	cmdKeep4h
	cmdKeepOn
	cmdKeepStop
	cmdKeepDisplay
	cmdBusy
	cmdNotify
	cmdAutostart
	cmdElevatedStart
	cmdRestartElevated
	cmdUpdate
	cmdAbout
	cmdQuit

	cmdPlan uint16 = 1000 // + the index of the plan
)

// menu shows the menu of the tray icon.
func (a *App) menu(pos win.POINT) {
	if a.modalCount > 0 {
		a.showWindow()
		return
	}
	if a.menuOpen {
		return
	}
	keeping := a.manual.Active(time.Now())
	keepItems := []menuItem{
		{id: cmdKeep30, text: "For &30 minutes", enabled: true},
		{id: cmdKeep1h, text: "For &1 hour", enabled: true},
		{id: cmdKeep2h, text: "For &2 hours", enabled: true},
		{id: cmdKeep4h, text: "For &4 hours", enabled: true},
		{id: cmdKeepOn, text: "&Until I stop it", enabled: true},
		{},
		{id: cmdKeepDisplay, text: "Keep the &display on too", enabled: true, checked: a.manual.Display},
	}
	if keeping {
		keepItems = append(keepItems, menuItem{}, menuItem{id: cmdKeepStop, text: "&Stop: " + a.decision.Reason, enabled: true})
	}
	var planItems []menuItem
	for i, p := range a.plans {
		planItems = append(planItems, menuItem{id: cmdPlan + uint16(i), text: menuText(p.Name), enabled: true, checked: p.GUID == a.plan.GUID})
	}
	items := []menuItem{
		{id: cmdOpen, text: "&Open " + appName, enabled: true, bold: true},
		{},
		{text: menuText(a.statusLine())},
	}
	if why := a.whyLine(); why != "" {
		items = append(items, menuItem{text: menuText(clip(why, 80))})
	}
	items = append(items,
		menuItem{},
		menuItem{text: "&Keep awake", enabled: true, sub: keepItems, checked: keeping},
		menuItem{id: cmdBusy, text: "Stay awake while &busy", enabled: true, checked: a.cfg.Busy},
	)
	if len(planItems) > 0 {
		items = append(items, menuItem{text: "&Power plan", enabled: true, sub: planItems})
	}
	settings := []menuItem{
		{id: cmdNotify, text: "Show a &notification when kept awake", enabled: true, checked: a.cfg.Notify},
		{id: cmdAutostart, text: "&Start when I sign in", enabled: true, checked: a.startsAtSignIn()},
		{id: cmdElevatedStart, text: "Start as &administrator, to see what keeps Windows awake", enabled: true, checked: a.startsElevated()},
	}
	if !a.elevated && !a.opts.Demo {
		settings = append(settings, menuItem{}, menuItem{id: cmdRestartElevated, text: "&Restart as administrator now", enabled: true})
	}
	items = append(items,
		menuItem{},
		menuItem{text: "&Settings", enabled: true, sub: settings},
		menuItem{id: cmdUpdate, text: "&Check for updates...", enabled: true},
		menuItem{id: cmdAbout, text: "A&bout " + appName, enabled: true},
		menuItem{},
		menuItem{id: cmdQuit, text: "&Quit", enabled: true},
	)
	a.menuOpen = true
	id := popupMenu(a.wnd.Hwnd(), items, pos, false)
	a.menuOpen = false
	a.command(id)
}

func (a *App) command(id uint16) {
	slog.Debug("menu", "id", id)
	switch {
	case id >= cmdPlan && int(id-cmdPlan) < len(a.plans):
		a.setPlan(a.plans[id-cmdPlan].GUID)
	case id == cmdOpen:
		a.showWindow()
	case id == cmdKeep30:
		a.keepFor(30 * time.Minute)
	case id == cmdKeep1h:
		a.keepFor(time.Hour)
	case id == cmdKeep2h:
		a.keepFor(2 * time.Hour)
	case id == cmdKeep4h:
		a.keepFor(4 * time.Hour)
	case id == cmdKeepOn:
		a.keepFor(0)
	case id == cmdKeepStop:
		a.stopKeeping()
	case id == cmdKeepDisplay:
		a.setManualDisplay(!a.manual.Display)
	case id == cmdBusy:
		a.cfg.Busy = !a.cfg.Busy
		a.saveSettings()
		a.tick()
		a.view.show()
	case id == cmdNotify:
		a.cfg.Notify = !a.cfg.Notify
		a.saveSettings()
	case id == cmdAutostart:
		a.setStartsAtSignIn(!a.startsAtSignIn())
	case id == cmdElevatedStart:
		a.setStartsElevated(!a.startsElevated())
	case id == cmdRestartElevated:
		a.restartElevated()
	case id == cmdUpdate:
		a.showWindow()
		a.checkForUpdates()
	case id == cmdAbout:
		a.showWindow()
		a.showAbout()
	case id == cmdQuit:
		a.quit()
	}
}

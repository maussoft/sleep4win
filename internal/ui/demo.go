//go:build windows

package ui

import (
	"math"
	"time"

	"github.com/maussoft/sleep4win/internal/admin"
	"github.com/maussoft/sleep4win/internal/load"
	"github.com/maussoft/sleep4win/internal/power"
)

// demo is made-up data for --demo: a desktop that a language model keeps
// busy on its graphics card, with a browser that plays a video and a
// sound driver that keeps an audio stream open. Nothing of the computer
// is read or changed.
type demo struct {
	start   time.Time
	plan    power.Plan
	plans   []power.Plan
	values  map[string]power.Value
	states  []power.SleepState
	devices []string
	events  []power.Entry
	report  admin.Report
}

func newDemo() *demo {
	now := time.Now()
	d := &demo{start: now}
	d.plans = []power.Plan{
		{GUID: "381b4222-f694-41f0-9685-ff5bb260df2e", Name: "Balanced"},
		{GUID: "8c5e7fda-e8bf-4a96-9a85-a6e23a8c635c", Name: "High performance"},
		{GUID: "a1841308-3541-4fab-bc81-f71556f20b4a", Name: "Power saver"},
	}
	d.plan = d.plans[0]
	d.values = map[string]power.Value{
		power.KeyDisplay: {AC: 600, DC: 300}, power.KeyLocked: {AC: 60, DC: 60},
		power.KeySleep: {AC: 1800, DC: 900}, power.KeyHibernate: {AC: 0, DC: 10800},
		power.KeyUnattended: {AC: 120, DC: 120}, "diskoff": {AC: 1200, DC: 600},
		"waketimers": {AC: 1, DC: 2}, "password": {AC: 1, DC: 1},
		"systemrequired": {AC: 1, DC: 1}, "displayrequired": {AC: 1, DC: 1},
		"remoteopens": {AC: 1, DC: 1}, "mediasharing": {AC: 0, DC: 0}, "awaymode": {AC: 0, DC: 0},
		"usbsuspend": {AC: 1, DC: 1}, "hybrid": {AC: 1, DC: 0},
		"powerbutton": {AC: 1, DC: 1}, "sleepbutton": {AC: 1, DC: 1},
	}
	d.states = []power.SleepState{
		{Name: "Standby (S3)", Available: true}, {Name: "Hibernate", Available: true},
		{Name: "Hybrid Sleep", Available: true}, {Name: "Fast Startup", Available: true},
	}
	d.devices = []string{"HID Keyboard Device", "HID-compliant mouse", "Intel(R) Ethernet Connection (17) I219-V"}
	day := func(days int, h, m int) time.Time {
		t := now.AddDate(0, 0, -days)
		return time.Date(t.Year(), t.Month(), t.Day(), h, m, 0, 0, time.Local)
	}
	d.events = []power.Entry{
		{Time: day(0, 7, 58), Kind: power.EntryWake, Detail: "Woken by HID Keyboard Device, after 9 hours 12 minutes asleep"},
		{Time: day(1, 22, 41), Kind: power.EntryWake, Detail: "Woken by an alarm; timer of NT TASK\\Microsoft\\Windows\\UpdateOrchestrator\\Schedule Wake To Work"},
		{Time: day(1, 22, 43), Kind: power.EntrySleep, Detail: "Going to sleep (S3), reason: System Idle"},
		{Time: day(1, 19, 2), Kind: power.EntrySleep, Detail: "Going to sleep (S3), reason: the power button or the lid"},
		{Time: day(1, 8, 3), Kind: power.EntryWake, Detail: "Woken by Intel(R) Ethernet Connection (17) I219-V, after 10 hours 1 minute asleep"},
		{Time: day(2, 22, 2), Kind: power.EntrySleep, Detail: "Going to sleep (S3), reason: System Idle"},
		{Time: day(3, 3, 0), Kind: power.EntryStop, Detail: "TrustedInstaller.exe asked Windows to restart: Operating System: Upgrade (Planned)"},
		{Time: day(3, 3, 2), Kind: power.EntryStart, Detail: "Windows started"},
	}
	d.report = admin.Report{
		Requests: []power.Request{
			{What: "SYSTEM", Type: "PROCESS", Name: `\Device\HarddiskVolume3\Users\me\AppData\Local\Programs\sleep4win\sleep4win.exe`, Reason: "sleep4win: GPU 86%, above 20%"},
			{What: "DISPLAY", Type: "PROCESS", Name: `\Device\HarddiskVolume3\Program Files\Mozilla Firefox\firefox.exe`, Reason: "video-playing"},
			{What: "SYSTEM", Type: "DRIVER", Name: `Realtek High Definition Audio (HDAUDIO\FUNC_01&VEN_10EC&DEV_0897)`, Reason: "An audio stream is currently in use."},
		},
		Timers: []power.WakeTimer{{
			Owner:   `Timer set by [SERVICE] \Device\HarddiskVolume3\Windows\System32\svchost.exe (SystemEventsBroker) expires at 3:00:00 on ` + now.AddDate(0, 0, 1).Format("2-1-2006") + ".",
			Expires: "3:00:00 on " + now.AddDate(0, 0, 1).Format("2-1-2006"),
			Reason:  `Windows will execute 'NT TASK\Microsoft\Windows\UpdateOrchestrator\Schedule Wake To Work' scheduled task that requested waking the computer.`,
		}},
	}
	return d
}

// tick makes up the state of a moment.
func (d *demo) tick(a *App, now time.Time) {
	since := now.Sub(d.start).Seconds()
	a.status = power.Status{Idle: time.Duration(84+int(since)) * time.Second, OnAC: true, BatteryPercent: -1,
		SystemRequired: true, DisplayRequired: true}
	if len(a.hist.Samples()) == 0 {
		// Ten minutes of history, so that the graphs show something.
		for t := now.Add(-10 * time.Minute); t.Before(now); t = t.Add(2 * time.Second) {
			a.hist.Add(d.sample(t))
		}
	}
	if a.ticks%sampleTicks == 0 {
		a.hist.Add(d.sample(now))
	}
	a.running = nil // the load is the reason in the demo
}

// sample is a made-up measurement: a model that answers on the graphics
// card, a download now and then, a quiet disk.
func (d *demo) sample(t time.Time) load.Sample {
	s := float64(t.Unix())
	wave := func(period, phase float64) float64 { return (math.Sin(s/period+phase) + 1) / 2 }
	return load.Sample{Time: t, Values: [load.Kinds]float64{
		6 + 10*wave(9, 0)*wave(41, 2) + 8*wave(67, 1),
		68 + 18*wave(37, 2) + 8*wave(5, 1),
		load.FromUnit(load.Network, 0.2+3*wave(97, 0)*wave(17, 3)),
		load.FromUnit(load.Disk, 0.5+2*wave(53, 1)*wave(7, 2)),
	}}
}

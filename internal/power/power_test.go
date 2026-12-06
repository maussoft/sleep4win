package power

import (
	"strings"
	"testing"
	"time"
)

const requestsOut = "DISPLAY:\r\n[PROCESS] \\Device\\HarddiskVolume3\\Program Files\\Google\\Chrome\\Application\\chrome.exe\r\nVideo Wake Lock\r\n\r\n" +
	"SYSTEM:\r\n[DRIVER] Realtek High Definition Audio (HDAUDIO\\FUNC_01&VEN_10EC&DEV_0236\\4&1a2b3c&0&0001)\r\nAn audio stream is currently in use.\r\n" +
	"[SERVICE] \\Device\\HarddiskVolume3\\Windows\\System32\\svchost.exe (wuauserv)\r\n\r\n" +
	"AWAYMODE:\r\nNone.\r\n\r\nEXECUTION:\r\nKeine.\r\n\r\nPERFBOOST:\r\nNone.\r\n\r\nACTIVELOCKSCREEN:\r\nNone.\r\n"

func TestParseRequests(t *testing.T) {
	reqs := ParseRequests(requestsOut)
	if len(reqs) != 3 {
		t.Fatalf("got %d requests: %+v", len(reqs), reqs)
	}
	if r := reqs[0]; r.What != "DISPLAY" || r.Type != "PROCESS" || r.Short() != "chrome.exe" || r.Reason != "Video Wake Lock" || r.OverrideName() != "chrome.exe" {
		t.Errorf("display request: %+v", r)
	}
	if r := reqs[1]; r.What != "SYSTEM" || r.Short() != "Realtek High Definition Audio" || r.Reason != "An audio stream is currently in use." {
		t.Errorf("driver request: %+v short %q", r, r.Short())
	}
	if r := reqs[2]; r.Short() != "wuauserv" || r.Reason != "" {
		t.Errorf("service request: %+v short %q", r, r.Short())
	}
}

func TestParseOverrides(t *testing.T) {
	out := "[SERVICE]\r\n\r\n[PROCESS]\r\nchrome.exe DISPLAY SYSTEM\r\nmy app.exe SYSTEM\r\n\r\n[DRIVER]\r\nRealtek High Definition Audio SYSTEM\r\n"
	o := ParseOverrides(out)
	if len(o) != 3 || o[0].Name != "chrome.exe" || len(o[0].Requests) != 2 || o[1].Name != "my app.exe" || o[2].Type != "DRIVER" || o[2].Name != "Realtek High Definition Audio" {
		t.Fatalf("overrides: %+v", o)
	}
}

func TestParseWakeTimers(t *testing.T) {
	out := "Timer set by [SERVICE] \\Device\\HarddiskVolume2\\Windows\\System32\\svchost.exe (SystemEventsBroker) expires at 3:00:00 AM on 12/7/2026.\r\n" +
		"  Reason: Windows will execute 'NT TASK\\Microsoft\\Windows\\UpdateOrchestrator\\Schedule Wake To Work' scheduled task that requested waking the computer.\r\n"
	timers := ParseWakeTimers(out)
	if len(timers) != 1 {
		t.Fatalf("timers: %+v", timers)
	}
	if timers[0].Expires != "3:00:00 AM on 12/7/2026" {
		t.Errorf("expires %q", timers[0].Expires)
	}
	if timers[0].Task() != `NT TASK\Microsoft\Windows\UpdateOrchestrator\Schedule Wake To Work` {
		t.Errorf("task %q", timers[0].Task())
	}
	if timers[0].Setter() != "SystemEventsBroker (service)" {
		t.Errorf("setter %q", timers[0].Setter())
	}
	if len(ParseWakeTimers("There are no active wake timers in the system.\r\n")) != 0 {
		t.Error("no timers expected")
	}
}

func TestParseDevices(t *testing.T) {
	d := ParseDevices("HID Keyboard Device\r\nIntel(R) Ethernet Connection I219-V\r\n\r\n")
	if len(d) != 2 || d[1] != "Intel(R) Ethernet Connection I219-V" {
		t.Fatalf("devices: %q", d)
	}
	if len(ParseDevices("NONE\r\n")) != 0 {
		t.Error("NONE is no device")
	}
}

func TestParseSleepStates(t *testing.T) {
	out := `The following sleep states are available on this system:
    Standby (S0 Low Power Idle) Network Connected
    Hibernate
    Fast Startup

The following sleep states are not available on this system:
    Standby (S1)
        The system firmware does not support this standby state.
        This standby state is disabled when S0 low power idle is supported.

    Standby (S3)
        The system firmware does not support this standby state.
`
	states := ParseSleepStates(out)
	if len(states) != 5 {
		t.Fatalf("states: %+v", states)
	}
	if !states[0].Available || states[3].Available || !strings.Contains(states[3].Why, "S0 low power idle") {
		t.Errorf("states: %+v", states)
	}
	if !ModernStandby(states) {
		t.Error("modern standby not seen")
	}
}

func TestParseEvents(t *testing.T) {
	out := []byte(`<Event xmlns='http://schemas.microsoft.com/win/2004/08/events/event'><System><Provider Name='Microsoft-Windows-Power-Troubleshooter' Guid='{cdc05e28-c449-49c6-b9d2-88cf761644df}'/><EventID>1</EventID><TimeCreated SystemTime='2026-12-05T07:00:03.5Z'/></System><EventData><Data Name='SleepTime'>2026-12-04T23:00:00.0000000Z</Data><Data Name='WakeTime'>2026-12-05T07:00:00.0000000Z</Data><Data Name='WakeSourceType'>5</Data><Data Name='WakeSourceText'>Intel(R) Ethernet Connection I219-V</Data></EventData><RenderingInfo Culture='en-US'><Message>The system has returned from a low power state.</Message></RenderingInfo></Event>
<Event xmlns='http://schemas.microsoft.com/win/2004/08/events/event'><System><Provider Name='Microsoft-Windows-Kernel-Power'/><EventID>42</EventID><TimeCreated SystemTime='2026-12-04T23:00:00.1Z'/></System><EventData><Data Name='TargetState'>4</Data><Data Name='EffectiveState'>4</Data><Data Name='Reason'>7</Data></EventData><RenderingInfo Culture='en-US'><Message>The system is entering sleep.&#13;&#10;&#13;&#10;Sleep Reason: System Idle</Message></RenderingInfo></Event>
<Event xmlns='http://schemas.microsoft.com/win/2004/08/events/event'><System><Provider Name='User32'/><EventID>1074</EventID><TimeCreated SystemTime='2026-12-03T10:00:00Z'/></System><UserData><RenderingInfo xmlns='x'/></UserData><EventData><Data Name='param1'>C:\Windows\system32\winlogon.exe (PC)</Data><Data Name='param3'>Operating System: Upgrade (Planned)</Data><Data Name='param5'>restart</Data></EventData></Event>`)
	events, err := ParseEvents(out)
	if err != nil || len(events) != 3 {
		t.Fatalf("events: %v %+v", err, events)
	}
	wake, ok := Describe(events[0])
	if !ok || wake.Kind != EntryWake || wake.Detail != "Woken by Intel(R) Ethernet Connection I219-V, after 8 hours asleep" {
		t.Errorf("wake: %+v", wake)
	}
	sleep, ok := Describe(events[1])
	if !ok || sleep.Kind != EntrySleep || sleep.Detail != "Going to sleep (S3), reason: System Idle" {
		t.Errorf("sleep: %+v", sleep)
	}
	stop, ok := Describe(events[2])
	if !ok || stop.Detail != "winlogon.exe asked Windows to restart: Operating System: Upgrade (Planned)" {
		t.Errorf("stop: %+v", stop)
	}
}

func TestEstimate(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	s := State{Now: now, Idle: 4 * time.Minute, Display: 600, Sleep: 1800, Unattended: 120,
		Attended: true, Woke: now.Add(-time.Hour), SystemRequiredAllowed: true, DisplayRequiredAllowed: true}
	e := s.Estimate()
	if e.Display.Left != 6*time.Minute || e.Sleep.Left != 26*time.Minute {
		t.Fatalf("estimate: %+v", e)
	}
	if e.Display.Text() != "in 6:00" {
		t.Errorf("text %q", e.Display.Text())
	}

	// Woken by a timer, nobody there: the unattended timeout counts from the wake.
	u := s
	u.Attended, u.Woke, u.Idle = false, now.Add(-30*time.Second), 8*time.Hour
	if e := u.Estimate(); e.Sleep.Left != 90*time.Second || !strings.Contains(e.Sleep.Why, "unattended") {
		t.Errorf("unattended: %+v", e.Sleep)
	}

	// Held by a driver that only an administrator can name.
	h := s
	h.SystemRequired, h.DisplayRequired = true, true
	if e := h.Estimate(); !e.Display.Held || e.Display.Why != "a program or driver" {
		t.Errorf("display held: %+v", e.Display)
	}
	if e := h.Estimate(); !e.Sleep.Held || !strings.Contains(e.Sleep.Why, "administrator") {
		t.Errorf("held: %+v", e.Sleep)
	}
	h.RequestsKnown = true
	h.Requests = ParseRequests(requestsOut)
	if e := h.Estimate(); !strings.HasPrefix(e.Sleep.Why, "Realtek High Definition Audio (An audio stream") || e.Display.Why != "chrome.exe (Video Wake Lock)" {
		t.Errorf("held by: %q, %q", e.Sleep.Why, e.Display.Why)
	}
	h.Requests = nil // known, and nothing: the execution state is of sleep4win
	if e := h.Estimate(); e.Sleep.Held || e.Display.Held {
		t.Errorf("nothing holds: %+v", e)
	}
	h.Requests = ParseRequests(requestsOut)
	h.Holding = "GPU 90%, above 30%"
	if e := h.Estimate(); !strings.HasPrefix(e.Sleep.Why, "sleep4win") {
		t.Errorf("held by sleep4win: %q", e.Sleep.Why)
	}
	h.SystemRequiredAllowed = false
	if e := h.Estimate(); e.Sleep.Held {
		t.Error("requests are not allowed, yet held")
	}

	// Locked: the lock screen timeout.
	l := s
	l.Locked, l.DisplayLocked = true, 60
	if e := l.Estimate(); e.Display.Left != -3*time.Minute || e.Display.Text() != "now" {
		t.Errorf("locked: %+v", e.Display)
	}
	n := s
	n.Sleep = 0
	if e := n.Estimate(); !e.Sleep.Never || e.Sleep.Text() != "never" {
		t.Errorf("never: %+v", e.Sleep)
	}
}

func TestDiff(t *testing.T) {
	a := ParseRequests(requestsOut)
	b := a[1:]
	ch := Diff(a, b)
	if len(ch) != 1 || ch[0].Started || ch[0].Describe() != "process chrome.exe no longer asks to keep the display on: Video Wake Lock" {
		t.Fatalf("diff: %+v %q", ch, ch[0].Describe())
	}
}

func TestSettings(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range Settings {
		if seen[s.Key] || len(s.GUID) != 36 || len(s.Subgroup) != 36 {
			t.Errorf("setting %q", s.Key)
		}
		seen[s.Key] = true
	}
	s, _ := Find(KeySleep)
	if s.Format(5400) != "1 hour 30 minutes" || s.Format(0) != "Never" {
		t.Errorf("format: %q", s.Format(5400))
	}
	if v := s.Values(1500); v[8] != 1500 || len(v) != len(s.Presets)+1 {
		t.Errorf("values: %v", v)
	}
	if Clock(3723) != "1:02:03" || Clock(65) != "1:05" {
		t.Error("clock")
	}
}

func TestDiagnose(t *testing.T) {
	f := Facts{
		OnAC: true,
		Values: map[string]Value{
			KeySleep: {AC: 1800, DC: 900}, KeyDisplay: {AC: 600, DC: 300}, KeyUnattended: {AC: 120, DC: 120},
			"waketimers": {AC: 1, DC: 1}, "systemrequired": {AC: 1, DC: 1}, "mediasharing": {AC: 1, DC: 0},
		},
		Requests: ParseRequests(requestsOut), RequestsKnown: true,
		Timers:      ParseWakeTimers("Timer set by [SERVICE] x expires at 3:00 AM.\r\n  Reason: Windows will execute 'NT TASK\\Microsoft\\Windows\\UpdateOrchestrator\\Reboot' scheduled task.\r\n"),
		TimersKnown: true,
		Devices:     []string{"HID Keyboard Device", "Intel(R) Ethernet Connection I219-V"},
	}
	found := Diagnose(f)
	text := ""
	for _, fd := range found {
		text += fd.Text + "\n"
	}
	for _, want := range []string{"Prevent idling", "A wake timer will wake the computer: Reboot.", "audio stream", "after 2 minutes", "Ethernet"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in\n%s", want, text)
		}
	}
	if found[0].Level != Warn || found[len(found)-1].Level != Info {
		t.Error("warnings come first")
	}
	f.Values["systemrequired"] = Value{}
	if !strings.Contains(Diagnose(f)[0].Text, "may not keep") {
		t.Error("system required off not found")
	}
}

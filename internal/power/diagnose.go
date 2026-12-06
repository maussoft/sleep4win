package power

import (
	"fmt"
	"strconv"
	"strings"
)

func itoa(n int) string { return strconv.Itoa(n) }

// Level of a finding.
type Level int

const (
	Info Level = iota
	Warn
)

// Finding is something about the settings or the state of the computer
// that explains why it does or does not sleep.
type Finding struct {
	Level Level
	Text  string
	Fix   *Fix // a change of a setting that solves it, or nil
}

// Fix sets a setting of the active plan to a value, for the power source
// that is in use or for both.
type Fix struct {
	Label string // what the button says
	Key   string
	AC    uint32
	DC    uint32
	Both  bool // set AC and DC; otherwise only the one of OnAC
}

// Facts are what Diagnose looks at.
type Facts struct {
	Values        map[string]Value
	OnAC          bool
	HasBattery    bool
	States        []SleepState
	Requests      []Request
	RequestsKnown bool
	Timers        []WakeTimer
	TimersKnown   bool
	Devices       []string
}

// value returns the value of a setting for the power source in use.
func (f Facts) value(key string) (uint32, bool) {
	v, ok := f.Values[key]
	if !ok || v.Err != nil {
		return 0, false
	}
	if f.OnAC {
		return v.AC, true
	}
	return v.DC, true
}

func (f Facts) source() string {
	if f.OnAC {
		if f.HasBattery {
			return "plugged in"
		}
		return ""
	}
	return "on battery"
}

// Diagnose explains the settings and the state, most important first.
func Diagnose(f Facts) []Finding {
	var warn, info []Finding
	add := func(l Level, fix *Fix, format string, args ...any) {
		fd := Finding{Level: l, Text: fmt.Sprintf(format, args...), Fix: fix}
		if l == Warn {
			warn = append(warn, fd)
		} else {
			info = append(info, fd)
		}
	}
	when := ""
	if s := f.source(); s != "" {
		when = " " + s
	}

	sleep, haveSleep := f.value(KeySleep)
	display, haveDisplay := f.value(KeyDisplay)
	if haveSleep && sleep == 0 {
		add(Info, nil, "Windows never sleeps by itself%s: \"Sleep after\" is Never.", when)
	}
	if haveSleep && haveDisplay && sleep != 0 && (display == 0 || display > sleep) {
		add(Info, nil, "Windows sleeps after %s%s, before the display goes off. Both happen then.", FormatSeconds(sleep), when)
	}
	if v, ok := f.value("systemrequired"); ok && v == 0 {
		add(Warn, &Fix{Label: "Allow", Key: "systemrequired", AC: 1, DC: 1, Both: true},
			"Programs may not keep the computer awake: Windows sleeps on time, also during a download or a presentation, and sleep4win cannot keep it awake either.")
	}
	if u, ok := f.value(KeyUnattended); ok && u != 0 && u < 600 && (sleep == 0 || u < sleep) {
		add(Info, &Fix{Label: "Make it 30 minutes", Key: KeyUnattended, AC: 1800, DC: 1800, Both: true},
			"When a timer or the network wakes the computer and nobody touches it, Windows sleeps again after %s. A backup or an update that woke it may not finish in that time.", FormatSeconds(u))
	}
	if v, ok := f.value("mediasharing"); ok && v == 1 {
		add(Warn, &Fix{Label: "Allow sleep", Key: "mediasharing", AC: 0, DC: 0, Both: true},
			"\"When sharing media\" is \"Prevent idling to sleep\": a media server that streams keeps the computer awake.")
	}
	if v, ok := f.value("remoteopens"); ok && v == 0 {
		add(Info, &Fix{Label: "Allow sleep", Key: "remoteopens", AC: 1, DC: 1, Both: true},
			"A shared folder that another computer has a file open in keeps this computer awake (\"Sleep while files are open over the network\" is off).")
	}

	// Wake timers.
	if v, ok := f.value("waketimers"); ok && v != 0 {
		if f.TimersKnown && len(f.Timers) > 0 {
			names := make([]string, 0, len(f.Timers))
			for _, t := range f.Timers {
				name := t.Task()
				if name == "" {
					name = t.Owner
				}
				if i := strings.LastIndex(name, `\`); i >= 0 {
					name = name[i+1:]
				}
				names = append(names, name)
			}
			text := "A wake timer will wake the computer: %s."
			if len(names) > 1 {
				text = itoa(len(names)) + " wake timers will wake the computer: %s."
			}
			add(Warn, &Fix{Label: "Turn off wake timers", Key: "waketimers", AC: 0, DC: 0, Both: true}, text, strings.Join(names, ", "))
		} else if v == 1 {
			add(Info, &Fix{Label: "Important ones only", Key: "waketimers", AC: 2, DC: 2, Both: true},
				"Wake timers are on: scheduled tasks, such as those of Windows Update, may wake the computer at night.")
		}
	}
	for _, d := range f.Devices {
		lower := strings.ToLower(d)
		if strings.Contains(lower, "ethernet") || strings.Contains(lower, "network") || strings.Contains(lower, "wi-fi") || strings.Contains(lower, "wireless") || strings.Contains(lower, "realtek pcie") {
			add(Info, nil, "The network adapter \"%s\" may wake the computer. Traffic on the network can then wake it; see Waking.", d)
		}
	}

	// What keeps it awake now.
	if f.RequestsKnown {
		for _, r := range f.Requests {
			switch {
			case r.What == "SYSTEM" && r.Type == "DRIVER" && strings.Contains(strings.ToLower(r.Reason), "audio"):
				add(Warn, nil, "The driver \"%s\" keeps the computer awake because an audio stream is open, also when nothing plays. A program that keeps the microphone or the speakers open does this. Its requests can be ignored, see Now.", r.Short())
			case r.What == "SYSTEM" && r.Type == "DRIVER" && strings.Contains(r.Name, "Legacy Kernel Caller"):
				add(Warn, nil, "\"Legacy Kernel Caller\" keeps the computer awake: an old driver, often of a TV tuner or a sound card, or a program that shares media.")
			case r.What == "AWAYMODE":
				add(Warn, nil, "%s asks for away mode: the computer looks asleep, with the display and the sound off, but it is not.", r.Short())
			}
		}
	}

	// The sleep states.
	if ModernStandby(f.States) {
		text := "This computer has Modern Standby: it sleeps like a phone, stays connected and wakes often for a moment."
		if f.HasBattery {
			text += " On battery Windows ignores the requests of programs 5 minutes after the sleep timeout, also those of sleep4win."
		}
		add(Info, nil, "%s", text)
	}
	hibernate := false
	for _, s := range f.States {
		if s.Available && strings.HasPrefix(strings.ToLower(s.Name), "hibernat") {
			hibernate = true
		}
	}
	if h, ok := f.value(KeyHibernate); ok && hibernate && h == 0 && f.HasBattery && !f.OnAC {
		add(Info, &Fix{Label: "After 3 hours", Key: KeyHibernate, AC: 10800, DC: 10800}, "On battery the computer never hibernates, so a long sleep drains the battery.")
	}
	return append(warn, info...)
}

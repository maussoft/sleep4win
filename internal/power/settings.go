// Package power reads and changes what Windows does about sleep: the
// settings of the power plan, the power requests of programs and drivers,
// the devices that may wake the computer and the events in the log of
// Windows about sleeping and waking. Much of this is only in powercfg,
// whose output is parsed here.
//
// What is in files without _windows works on any platform and is tested
// there; the calls into Windows are in power_windows.go.
package power

import (
	"fmt"
	"strconv"
	"strings"
)

// Setting is a setting of a power plan, as powercfg /q shows it: a GUID
// in a subgroup with a GUID. Each plan has a value for when the computer
// is plugged in (AC) and one for on battery (DC).
type Setting struct {
	Key      string // short name, for the settings file and the command line
	Name     string // as the window shows it
	Group    string // the heading it is under in the window
	Subgroup string
	GUID     string
	Kind     Kind
	Choices  []string // for KindChoice: the value is the index
	Help     string   // one or two sentences: what it does and why it matters
	Hidden   bool     // not in the Power Options of Windows unless unhidden
	// Presets for a time: the values the menu of the window offers, in
	// seconds. 0 is never.
	Presets []uint32
}

// Kind is how the value of a setting is shown.
type Kind int

const (
	KindSeconds Kind = iota // a time in seconds; 0 is never
	KindMinutes             // a time in minutes; 0 is never
	KindChoice              // one of Choices
	KindOnOff               // 0 off, 1 on
)

// Subgroups.
const (
	SubNone       = "fea3413e-7e05-4911-9a71-700331f1c294"
	SubDisk       = "0012ee47-9041-4b5d-9b77-535fba8b1442"
	SubSleep      = "238c9fa8-0aad-41ed-83f4-97be242c8f20"
	SubVideo      = "7516b95f-f776-4464-8c53-06167f40cc99"
	SubButtons    = "4f971e89-eebd-4455-a8de-9e59040e7347"
	SubUSB        = "2a737441-1930-4402-8d77-b2bebba308a3"
	SubMultimedia = "9596fb26-9850-41fd-ac3e-f7c3c00afd4b"
)

// The settings that the estimates need.
const (
	KeyDisplay    = "display"
	KeySleep      = "sleep"
	KeyHibernate  = "hibernate"
	KeyUnattended = "unattended"
	KeyLocked     = "displaylocked"
)

var timePresets = []uint32{0, 60, 120, 180, 300, 600, 900, 1200, 1800, 2700, 3600, 7200, 10800, 18000}

var buttonChoices = []string{"Do nothing", "Sleep", "Hibernate", "Shut down", "Turn off the display"}

// Settings are the settings that matter for sleep, in the order of the
// window. Most are in the Power Options of Windows somewhere; the hidden
// ones are the reason many computers do not sleep as set.
var Settings = []Setting{
	{Key: KeyDisplay, Name: "Turn off the display after", Group: "Timeouts", Subgroup: SubVideo, GUID: "3c0bc021-c8a8-4e07-a973-6b14cbcb2b7e",
		Kind: KindSeconds, Presets: timePresets,
		Help: "Time without input after which the screen goes off. Programs that play video keep it on."},
	{Key: KeyLocked, Name: "Turn off the display when locked after", Group: "Timeouts", Subgroup: SubVideo, GUID: "8ec4b3a5-6868-48c2-be75-4f3044be88a7",
		Kind: KindSeconds, Presets: timePresets, Hidden: true,
		Help: "On the lock screen this time applies instead, 1 minute by default: the reason why a screen goes off soon after locking."},
	{Key: KeySleep, Name: "Sleep after", Group: "Timeouts", Subgroup: SubSleep, GUID: "29f6c1db-86da-48c5-9fdb-f2b67b1f44da",
		Kind: KindSeconds, Presets: timePresets,
		Help: "Time without input after which Windows sleeps, unless a program, a service or a driver asks it to stay awake."},
	{Key: KeyHibernate, Name: "Hibernate after", Group: "Timeouts", Subgroup: SubSleep, GUID: "9d7815a6-7ee4-497e-8888-515a05f02364",
		Kind: KindSeconds, Presets: timePresets,
		Help: "Time asleep after which Windows wakes for a moment to hibernate, which uses no power. Needs hibernation to be on."},
	{Key: KeyUnattended, Name: "Sleep again after an unattended wake", Group: "Timeouts", Subgroup: SubSleep, GUID: "7bc4a2f9-d8fc-4469-b07b-33eb785aaca0",
		Kind: KindSeconds, Presets: []uint32{0, 120, 300, 600, 1800, 3600}, Hidden: true,
		Help: "When a timer or the network woke the computer and nobody touches it, Windows sleeps again after this time, not after \"Sleep after\". The default is 2 minutes, which is often too short for an update or a backup to finish."},
	{Key: "diskoff", Name: "Turn off hard disks after", Group: "Timeouts", Subgroup: SubDisk, GUID: "6738e2c4-e8a5-4a42-b16a-e040e769756e",
		Kind: KindSeconds, Presets: timePresets,
		Help: "Spins down hard disks without activity. It does not matter for SSDs."},

	{Key: "waketimers", Name: "Allow wake timers", Group: "What may wake the computer", Subgroup: SubSleep, GUID: "bd3b718a-0680-4d9d-8ab2-e1d2b4ac806d",
		Kind: KindChoice, Choices: []string{"Off", "On", "Important ones only"},
		Help: "Scheduled tasks and Windows Update can set a timer that wakes the computer, often at night. \"Important ones only\" still lets updates wake it."},
	{Key: "standbynet", Name: "Network connection in standby", Group: "What may wake the computer", Subgroup: SubNone, GUID: "f15576e8-98b7-4186-b944-eafa664402d9",
		Kind: KindChoice, Choices: []string{"Off", "On", "Managed by Windows"},
		Help: "Only for Modern Standby: whether the network stays connected while the computer sleeps, so that mail and updates can arrive and wake it."},
	{Key: "password", Name: "Require a password on wakeup", Group: "What may wake the computer", Subgroup: SubNone, GUID: "0e796bdb-100d-47d6-a2d5-f7d2daa51f51",
		Kind: KindOnOff},

	{Key: "systemrequired", Name: "Programs may keep the computer awake", Group: "What may keep it awake", Subgroup: SubSleep, GUID: "a4b195f5-8225-47d8-8012-9d41369786e2",
		Kind: KindOnOff, Hidden: true,
		Help: "When off, Windows ignores every program and driver that asks it to stay awake, also sleep4win. Leave it on, and ignore single programs instead."},
	{Key: "displayrequired", Name: "Programs may keep the display on", Group: "What may keep it awake", Subgroup: SubVideo, GUID: "a9ceb8da-cd46-44fb-a98b-02af69de4623",
		Kind: KindOnOff, Hidden: true,
		Help: "When off, the display goes off on time also while a video plays."},
	{Key: "remoteopens", Name: "Sleep while files are open over the network", Group: "What may keep it awake", Subgroup: SubSleep, GUID: "d4c1d4c8-d5cc-43d3-b83e-fc51215cb04d",
		Kind: KindOnOff, Hidden: true,
		Help: "When off, a shared folder that another computer has a file open in keeps this computer awake."},
	{Key: "mediasharing", Name: "When sharing media", Group: "What may keep it awake", Subgroup: SubMultimedia, GUID: "03680956-93bc-4294-bba6-4e0f09bb717f",
		Kind: KindChoice, Choices: []string{"Allow the computer to sleep", "Prevent idling to sleep", "Allow away mode"},
		Help: "A media server, such as the sharing of Windows Media Player, keeps the computer awake while it streams unless this allows sleep."},
	{Key: "awaymode", Name: "Allow away mode", Group: "What may keep it awake", Subgroup: SubSleep, GUID: "25dfa149-5dd1-4736-b5ab-e8a37b5b8187",
		Kind: KindOnOff, Hidden: true,
		Help: "Away mode looks like sleep (display and sound off) while the computer stays on, for recording TV. It is a common reason why a computer seems to sleep but does not."},
	{Key: "usbsuspend", Name: "USB selective suspend", Group: "What may keep it awake", Subgroup: SubUSB, GUID: "48e6b7a6-50f5-4782-a5d4-53bb8f07e226",
		Kind: KindOnOff,
		Help: "Lets idle USB devices sleep. Some devices misbehave with it on; off costs a little power."},

	{Key: "hybrid", Name: "Hybrid sleep", Group: "How it sleeps", Subgroup: SubSleep, GUID: "94ac6d29-73ce-41a6-809f-6363ba21b47e",
		Kind: KindOnOff,
		Help: "Writes memory to disk when going to sleep, as for hibernation, so that nothing is lost when the power fails. Sleeping takes longer."},
	{Key: "lid", Name: "Closing the lid", Group: "How it sleeps", Subgroup: SubButtons, GUID: "5ca83367-6e45-459f-a27b-476b1d01c936",
		Kind: KindChoice, Choices: buttonChoices[:4]},
	{Key: "powerbutton", Name: "Power button", Group: "How it sleeps", Subgroup: SubButtons, GUID: "7648efa3-dd9c-4e3e-b566-50f929386280",
		Kind: KindChoice, Choices: buttonChoices},
	{Key: "sleepbutton", Name: "Sleep button", Group: "How it sleeps", Subgroup: SubButtons, GUID: "96996bc0-ad50-47ec-923b-6f41874dd9eb",
		Kind: KindChoice, Choices: buttonChoices},
}

// Find returns the setting with a key.
func Find(key string) (Setting, bool) {
	for _, s := range Settings {
		if s.Key == key {
			return s, true
		}
	}
	return Setting{}, false
}

// Format shows a value of a setting: "10 minutes", "Never", "On".
func (s Setting) Format(v uint32) string {
	switch s.Kind {
	case KindSeconds:
		return FormatSeconds(v)
	case KindMinutes:
		return FormatSeconds(v * 60)
	case KindChoice:
		if int(v) < len(s.Choices) {
			return s.Choices[v]
		}
		return strconv.FormatUint(uint64(v), 10)
	case KindOnOff:
		switch v {
		case 0:
			return "Off"
		case 1:
			return "On"
		}
	}
	return strconv.FormatUint(uint64(v), 10)
}

// Values are the values that the window offers for a setting, with the
// current one among them.
func (s Setting) Values(current uint32) []uint32 {
	var out []uint32
	switch s.Kind {
	case KindSeconds, KindMinutes:
		out = append(out, s.Presets...)
	case KindChoice:
		for i := range s.Choices {
			out = append(out, uint32(i))
		}
	case KindOnOff:
		out = []uint32{0, 1}
	}
	for i, v := range out {
		if v == current {
			return out
		}
		if v > current && s.Kind != KindChoice && s.Kind != KindOnOff && current != 0 {
			return append(out[:i], append([]uint32{current}, out[i:]...)...)
		}
	}
	return append(out, current)
}

// FormatSeconds shows a timeout: "Never", "45 seconds", "1 minute",
// "1 hour 30 minutes".
func FormatSeconds(v uint32) string {
	if v == 0 || v == 0xFFFFFFFF {
		return "Never"
	}
	h, m, sec := v/3600, v%3600/60, v%60
	var parts []string
	plural := func(n uint32, unit string) string {
		if n == 1 {
			return "1 " + unit
		}
		return fmt.Sprintf("%d %ss", n, unit)
	}
	if h > 0 {
		parts = append(parts, plural(h, "hour"))
	}
	if m > 0 {
		parts = append(parts, plural(m, "minute"))
	}
	if sec > 0 {
		parts = append(parts, plural(sec, "second"))
	}
	return strings.Join(parts, " ")
}

// Clock shows a short time span as a countdown: "4:05", "1:02:03".
func Clock(sec int) string {
	if sec < 0 {
		sec = 0
	}
	h, m, s := sec/3600, sec%3600/60, sec%60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

// Value is the AC and DC value of a setting in the active plan.
type Value struct {
	AC, DC uint32
	Err    error // could not be read: the setting does not exist on this computer
}

// Plan is a power plan.
type Plan struct {
	GUID string
	Name string
}

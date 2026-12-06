package power

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Event is an event of the log of Windows, as wevtutil qe /f:RenderedXml
// gives it.
type Event struct {
	Provider string
	ID       int
	Time     time.Time
	Data     map[string]string
	Message  string // in the language of Windows
}

type xmlEvent struct {
	System struct {
		Provider struct {
			Name string `xml:"Name,attr"`
		} `xml:"Provider"`
		EventID     string `xml:"EventID"`
		TimeCreated struct {
			SystemTime string `xml:"SystemTime,attr"`
		} `xml:"TimeCreated"`
	} `xml:"System"`
	EventData struct {
		Data []struct {
			Name  string `xml:"Name,attr"`
			Value string `xml:",chardata"`
		} `xml:"Data"`
	} `xml:"EventData"`
	UserData struct {
		Inner []byte `xml:",innerxml"`
	} `xml:"UserData"`
	RenderingInfo struct {
		Message string `xml:"Message"`
	} `xml:"RenderingInfo"`
}

// ParseEvents reads the output of wevtutil qe: events one after another,
// without an element around them.
func ParseEvents(out []byte) ([]Event, error) {
	dec := xml.NewDecoder(bytes.NewReader(out))
	var list []Event
	for {
		tok, err := dec.Token()
		if err != nil {
			break // io.EOF, or the rest is not XML: keep what was read
		}
		start, ok := tok.(xml.StartElement)
		if !ok || start.Name.Local != "Event" {
			continue
		}
		var x xmlEvent
		if err := dec.DecodeElement(&x, &start); err != nil {
			return list, err
		}
		e := Event{Provider: x.System.Provider.Name, Data: map[string]string{}, Message: strings.TrimSpace(x.RenderingInfo.Message)}
		e.ID, _ = strconv.Atoi(strings.TrimSpace(x.System.EventID))
		e.Time, _ = time.Parse(time.RFC3339Nano, x.System.TimeCreated.SystemTime)
		for _, d := range x.EventData.Data {
			e.Data[d.Name] = strings.TrimSpace(d.Value)
		}
		if len(x.UserData.Inner) > 0 {
			userData(x.UserData.Inner, e.Data)
		}
		list = append(list, e)
	}
	return list, nil
}

// userData reads the elements of UserData, which some events have instead
// of EventData (User32 1074 for one), into data: the innermost elements
// with their text, by name.
func userData(inner []byte, data map[string]string) {
	dec := xml.NewDecoder(bytes.NewReader(inner))
	var name string
	var text strings.Builder
	for {
		tok, err := dec.Token()
		if err != nil {
			return
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name = t.Name.Local
			text.Reset()
		case xml.CharData:
			text.Write(t)
		case xml.EndElement:
			if name == t.Name.Local {
				if v := strings.TrimSpace(text.String()); v != "" {
					data[name] = v
				}
			}
			name = ""
		}
	}
}

// Providers of the events that tell about sleeping and waking.
const (
	KernelPower       = "Microsoft-Windows-Kernel-Power"
	PowerTroubleshoot = "Microsoft-Windows-Power-Troubleshooter"
	KernelGeneral     = "Microsoft-Windows-Kernel-General"
	User32            = "User32"
)

// EventQuery is the XPath query of wevtutil for the events of a number of
// days that History knows.
func EventQuery(days int) string {
	ms := days * 24 * 3600 * 1000
	return fmt.Sprintf("*[System[("+
		"(Provider[@Name='%s'] and (EventID=42 or EventID=107 or EventID=506 or EventID=507 or EventID=41 or EventID=187 or EventID=105)) or "+
		"(Provider[@Name='%s'] and EventID=1) or "+
		"(Provider[@Name='%s'] and (EventID=12 or EventID=13)) or "+
		"(Provider[@Name='%s'] and EventID=1074)"+
		") and TimeCreated[timediff(@SystemTime) <= %d]]]", KernelPower, PowerTroubleshoot, KernelGeneral, User32, ms)
}

// Kind of an entry of the history.
type EntryKind int

const (
	EntrySleep   EntryKind = iota // went to sleep or hibernated
	EntryWake                     // woke up
	EntryStandby                  // the screen went off into Modern Standby
	EntryResume                   // came out of Modern Standby
	EntryStart                    // Windows started
	EntryStop                     // Windows shut down or restarted
	EntryCrash                    // Windows stopped without shutting down
	EntryPower                    // AC or battery
	EntryRequest                  // a program asked Windows to sleep or shut down
	EntryNote                     // something sleep4win saw itself
)

// EntryNames are the kinds as the window shows them.
var EntryNames = map[EntryKind]string{
	EntrySleep: "Sleep", EntryWake: "Wake", EntryStandby: "Standby", EntryResume: "Out of standby",
	EntryStart: "Start", EntryStop: "Shut down", EntryCrash: "Unexpected stop", EntryPower: "Power",
	EntryRequest: "Requested", EntryNote: "sleep4win",
}

// Entry is a line of the history of sleeping and waking.
type Entry struct {
	Time   time.Time
	Kind   EntryKind
	Detail string
}

// Kernel-Power 42: why the computer went to sleep. Microsoft does not
// document the codes; these are the ones that are known, and for others
// the message of the event tells.
var sleepReasons = map[string]string{
	"0": "the power button or the lid",
	"2": "a low battery",
	"4": "a program (Application API)",
	"6": "the time to hibernate after sleep",
	"7": "the idle timeout (System Idle)",
}

// SYSTEM_POWER_STATE, the target states of Kernel-Power 42 and 107.
var sleepStates = map[string]string{
	"2": "sleep (S1)", "3": "sleep (S2)", "4": "sleep (S3)", "5": "hibernate", "6": "shut down",
}

// POWER_ACTION, in Kernel-Power 187.
var powerActions = map[string]string{
	"2": "sleep", "3": "hibernate", "4": "shut down", "5": "restart", "6": "power off", "8": "turn off the display",
}

// Describe turns an event into an entry of the history. It reports false
// for an event that History does not use.
func Describe(e Event) (Entry, bool) {
	en := Entry{Time: e.Time}
	d := e.Data
	switch {
	case e.Provider == KernelPower && e.ID == 42:
		en.Kind = EntrySleep
		state := sleepStates[d["TargetState"]]
		if state == "" {
			state = "sleep"
		}
		en.Detail = "Going to " + state
		if eff := sleepStates[d["EffectiveState"]]; eff != "" && d["EffectiveState"] != d["TargetState"] {
			en.Detail += " (" + eff + " in effect)"
		}
		if r := messageLine(e.Message, "Reason"); r != "" {
			en.Detail += ", reason: " + r
		} else if r, ok := sleepReasons[d["Reason"]]; ok {
			en.Detail += ", because of " + r
		}
	case e.Provider == KernelPower && e.ID == 107:
		en.Kind, en.Detail = EntryWake, "Resumed"
	case e.Provider == PowerTroubleshoot && e.ID == 1:
		en.Kind = EntryWake
		src := d["WakeSourceText"]
		if src == "" {
			src = messageLine(e.Message, "Wake Source")
		}
		if src == "" || strings.EqualFold(src, "unknown") {
			src = "unknown, often a device that Windows does not name"
		}
		en.Detail = "Woken by " + src
		if from, err1 := time.Parse(time.RFC3339Nano, d["SleepTime"]); err1 == nil {
			if to, err2 := time.Parse(time.RFC3339Nano, d["WakeTime"]); err2 == nil && to.After(from) {
				en.Detail += ", after " + Duration(to.Sub(from)) + " asleep"
			}
		}
		if owner := d["WakeTimerOwner"]; owner != "" {
			en.Detail += "; timer of " + owner
			if ctx := d["WakeTimerContext"]; ctx != "" {
				en.Detail += " (" + ctx + ")"
			}
		}
	case e.Provider == KernelPower && e.ID == 506:
		en.Kind = EntryStandby
		en.Detail = "The screen went off and Windows entered Modern Standby"
		if r := messageLine(e.Message, "Reason"); r != "" {
			en.Detail += ", reason: " + r
		}
	case e.Provider == KernelPower && e.ID == 507:
		en.Kind = EntryResume
		en.Detail = "Out of Modern Standby"
		if r := messageLine(e.Message, "Reason"); r != "" {
			en.Detail += ", reason: " + r
		}
	case e.Provider == KernelPower && e.ID == 41:
		en.Kind, en.Detail = EntryCrash, "Windows stopped without shutting down: a crash, a hang, or the power was cut"
	case e.Provider == KernelPower && e.ID == 187:
		en.Kind = EntryRequest
		what := powerActions[d["SystemAction"]]
		if what == "" {
			what = "change its power state"
		}
		who := "A program"
		if p := d["ApiCallerName"]; p != "" {
			who = p
		}
		en.Detail = who + " asked Windows to " + what
	case e.Provider == KernelPower && e.ID == 105:
		en.Kind = EntryPower
		switch d["AcOnline"] {
		case "true":
			en.Detail = "Plugged in"
		case "false":
			en.Detail = "On battery"
		default:
			return en, false
		}
	case e.Provider == KernelGeneral && e.ID == 12:
		en.Kind, en.Detail = EntryStart, "Windows started"
	case e.Provider == KernelGeneral && e.ID == 13:
		en.Kind, en.Detail = EntryStop, "Windows shut down"
	case e.Provider == User32 && e.ID == 1074:
		en.Kind = EntryStop
		proc := d["param1"]
		if i := strings.LastIndexAny(proc, `\/`); i >= 0 {
			proc = proc[i+1:]
		}
		if i := strings.Index(proc, " ("); i > 0 {
			proc = proc[:i]
		}
		what := strings.ToLower(d["param5"])
		if what == "" {
			what = "shut down or restart"
		}
		en.Detail = fmt.Sprintf("%s asked Windows to %s", proc, what)
		if r := d["param3"]; r != "" {
			en.Detail += ": " + r
		}
	default:
		return en, false
	}
	return en, true
}

// messageLine finds the value of a line "Name: value" in a message.
func messageLine(msg, name string) string {
	for _, line := range strings.Split(msg, "\n") {
		line = strings.TrimSpace(line)
		if i := strings.Index(line, ":"); i > 0 && strings.Contains(line[:i+1], name) {
			if v := strings.TrimSpace(line[i+1:]); v != "" {
				return v
			}
		}
	}
	return ""
}

// Duration shows a span of time roughly: "45 seconds", "12 minutes",
// "3 hours 5 minutes", "2 days 4 hours".
func Duration(d time.Duration) string {
	s := int(d.Seconds())
	switch {
	case s < 60:
		return plural(s, "second")
	case s < 3600:
		return plural(s/60, "minute")
	case s < 86400:
		out := plural(s/3600, "hour")
		if m := s % 3600 / 60; m > 0 {
			out += " " + plural(m, "minute")
		}
		return out
	default:
		out := plural(s/86400, "day")
		if h := s % 86400 / 3600; h > 0 {
			out += " " + plural(h, "hour")
		}
		return out
	}
}

func plural(n int, unit string) string {
	if n == 1 {
		return "1 " + unit
	}
	return strconv.Itoa(n) + " " + unit + "s"
}

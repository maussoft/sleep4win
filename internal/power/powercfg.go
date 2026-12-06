package power

import (
	"bufio"
	"path/filepath"
	"regexp"
	"strings"
)

// Request is a power request: a program, service or driver that asks
// Windows to keep the display on or to stay awake, as powercfg /requests
// lists them.
type Request struct {
	What   string // DISPLAY, SYSTEM, AWAYMODE, EXECUTION, PERFBOOST, ACTIVELOCKSCREEN
	Type   string // PROCESS, SERVICE, DRIVER, or another word in brackets
	Name   string // the path of the program, the name of the service, or the device
	Reason string // what the program told, such as "Video Wake Lock"
}

// Short returns a name to show: the file name of a program, the device of
// a driver without the instance path.
func (r Request) Short() string {
	name := r.Name
	switch r.Type {
	case "PROCESS":
		if i := strings.LastIndexAny(name, `\/`); i >= 0 {
			name = name[i+1:]
		}
	case "DRIVER":
		// "Realtek High Definition Audio (HDAUDIO\FUNC_01&...)"
		if i := strings.LastIndex(name, " ("); i > 0 && strings.HasSuffix(name, ")") {
			name = name[:i]
		}
	case "SERVICE":
		// "\Device\...\svchost.exe (wuauserv)"
		if i := strings.LastIndex(name, " ("); i > 0 && strings.HasSuffix(name, ")") {
			name = name[i+2 : len(name)-1]
		}
	}
	return name
}

// OverrideName is the name that powercfg /requestsoverride takes for the
// one that made the request: the file name of a program, the name of a
// service, the device name of a driver.
func (r Request) OverrideName() string {
	if r.Type == "PROCESS" {
		return filepath.Base(strings.ReplaceAll(r.Name, `\`, "/"))
	}
	return r.Short()
}

// Keeps reports whether a request stops the computer from sleeping by
// itself, or the display from going off.
func (r Request) Keeps() bool {
	switch r.What {
	case "SYSTEM", "DISPLAY", "AWAYMODE", "EXECUTION":
		return true
	}
	return false
}

var sectionLine = regexp.MustCompile(`^([A-Z]+):\s*$`)
var entryLine = regexp.MustCompile(`^\[([A-Za-z]+)\]\s*(.*)$`)

// ParseRequests reads the output of powercfg /requests. The section names
// and the words in brackets are the same in every language of Windows;
// "None." is not, and is skipped because it has no brackets.
func ParseRequests(out string) []Request {
	var list []Request
	section := ""
	var cur *Request
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if m := sectionLine.FindStringSubmatch(line); m != nil {
			section, cur = m[1], nil
			continue
		}
		if line == "" {
			cur = nil
			continue
		}
		if m := entryLine.FindStringSubmatch(line); m != nil && section != "" {
			list = append(list, Request{What: section, Type: strings.ToUpper(m[1]), Name: strings.TrimSpace(m[2])})
			cur = &list[len(list)-1]
			continue
		}
		if cur != nil {
			if cur.Reason != "" {
				cur.Reason += " "
			}
			cur.Reason += line
		}
	}
	return list
}

// Override is a program, service or driver whose requests Windows
// ignores: powercfg /requestsoverride.
type Override struct {
	Type     string // PROCESS, SERVICE, DRIVER
	Name     string
	Requests []string // DISPLAY, SYSTEM, AWAYMODE, EXECUTION
}

var requestWords = map[string]bool{"DISPLAY": true, "SYSTEM": true, "AWAYMODE": true, "EXECUTION": true, "PERFBOOST": true, "ACTIVELOCKSCREEN": true}

// ParseOverrides reads the output of powercfg /requestsoverride without
// arguments: a [TYPE] line, then a line per name with the requests after
// it.
func ParseOverrides(out string) []Override {
	var list []Override
	typ := ""
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if m := entryLine.FindStringSubmatch(line); m != nil && m[2] == "" {
			typ = strings.ToUpper(m[1])
			continue
		}
		if line == "" || typ == "" {
			continue
		}
		fields := strings.Fields(line)
		n := len(fields)
		for n > 0 && requestWords[strings.ToUpper(fields[n-1])] {
			n--
		}
		if n == 0 || n == len(fields) {
			continue // a line of text, not a name with requests
		}
		o := Override{Type: typ, Name: strings.Join(fields[:n], " ")}
		for _, f := range fields[n:] {
			o.Requests = append(o.Requests, strings.ToUpper(f))
		}
		list = append(list, o)
	}
	return list
}

// WakeTimer is a timer that will wake the computer: powercfg /waketimers.
type WakeTimer struct {
	Owner   string // the line that tells who set it and when it expires
	Reason  string
	Expires string // the time as powercfg wrote it, "" when not found
}

var expiresAt = regexp.MustCompile(`(?i)\bexpires at (.+?)\.?$`)
var reasonTask = regexp.MustCompile(`'([^']+)'`)

// ParseWakeTimers reads the output of powercfg /waketimers. A timer is a
// line that is not indented; the indented lines after it tell why.
func ParseWakeTimers(out string) []WakeTimer {
	var list []WakeTimer
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		raw := sc.Text()
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		indented := raw[0] == ' ' || raw[0] == '\t'
		switch {
		case !indented && strings.Contains(line, "["):
			t := WakeTimer{Owner: line}
			if m := expiresAt.FindStringSubmatch(line); m != nil {
				t.Expires = m[1]
			}
			list = append(list, t)
		case indented && len(list) > 0:
			t := &list[len(list)-1]
			if i := strings.Index(line, ":"); i >= 0 && i < 20 && t.Reason == "" {
				line = strings.TrimSpace(line[i+1:]) // "Reason: ..."
			}
			if t.Reason != "" {
				t.Reason += " "
			}
			t.Reason += line
		}
	}
	return list
}

var setBy = regexp.MustCompile(`\[([A-Za-z]+)\]\s*(.*?)(?:\s+expires at|$)`)

// Setter returns who set the timer, as a short name: "SystemEventsBroker
// (service)", "chrome.exe".
func (t WakeTimer) Setter() string {
	m := setBy.FindStringSubmatch(t.Owner)
	if m == nil {
		return t.Owner
	}
	r := Request{Type: strings.ToUpper(m[1]), Name: strings.TrimSpace(m[2])}
	switch r.Type {
	case "SERVICE":
		return r.Short() + " (service)"
	case "DRIVER":
		return r.Short() + " (driver)"
	}
	return r.Short()
}

// Task returns the scheduled task that a reason names, if it does.
func (t WakeTimer) Task() string {
	if m := reasonTask.FindStringSubmatch(t.Reason); m != nil {
		return m[1]
	}
	return ""
}

// ParseDevices reads the output of powercfg /devicequery: a device per
// line. "NONE" (in English; other languages differ, but then there is no
// device either) is no device.
func ParseDevices(out string) []string {
	var list []string
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.EqualFold(line, "NONE") {
			continue
		}
		list = append(list, line)
	}
	return list
}

// SleepState is a state that powercfg /a lists.
type SleepState struct {
	Name      string // "Standby (S3)", "Standby (S0 Low Power Idle)", "Hibernate"
	Available bool
	Why       string // why it is not available
}

// ParseSleepStates reads the output of powercfg /a: a line that is not
// indented starts the available states, the next such line the ones that
// are not available. A state is indented once, why it is not available
// more.
func ParseSleepStates(out string) []SleepState {
	var list []SleepState
	headings := 0
	stateIndent := -1
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		raw := strings.TrimRight(sc.Text(), " \r")
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		indent := len(raw) - len(strings.TrimLeft(raw, " \t"))
		if indent == 0 {
			headings++
			stateIndent = -1
			continue
		}
		if headings == 0 {
			continue
		}
		if stateIndent < 0 || indent <= stateIndent {
			stateIndent = indent
			list = append(list, SleepState{Name: line, Available: headings == 1})
			continue
		}
		s := &list[len(list)-1]
		if s.Why != "" {
			s.Why += " "
		}
		s.Why += line
	}
	return list
}

// ModernStandby reports whether the states are those of a computer with
// Modern Standby (S0 Low Power Idle), which sleeps differently: it stays
// connected and wakes often, and the classic S3 sleep is gone.
func ModernStandby(states []SleepState) bool {
	for _, s := range states {
		if s.Available && strings.Contains(s.Name, "S0") {
			return true
		}
	}
	return false
}

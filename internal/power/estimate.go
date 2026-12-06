package power

import (
	"slices"
	"strings"
	"time"
)

// State is what sleep4win knows of the computer at a moment, for the
// estimate of when the display goes off and when Windows sleeps.
type State struct {
	Now      time.Time
	Idle     time.Duration // since the last keyboard or mouse input
	OnAC     bool
	Locked   bool // the session is locked: the display timeout of the lock screen applies
	Modern   bool // Modern Standby: the "sleep" is standby with the display off
	Woke     time.Time
	Attended bool // there was input since the last wake

	// The timeouts of the active plan for the current power source, in
	// seconds: 0 is never.
	Display, DisplayLocked, Sleep, Unattended uint32

	// Holding is why sleep4win itself keeps Windows awake ("" when it
	// does not), and HoldingDisplay whether it keeps the display on too.
	Holding        string
	HoldingDisplay bool

	// Requests are the power requests of others, when they are known:
	// only an administrator can read them. RequestsKnown tells; then they
	// decide, and not the execution state.
	Requests      []Request
	RequestsKnown bool

	// SystemRequired and DisplayRequired come from the execution state of
	// Windows: something asks for it, also when the requests are not
	// known. They include the requests of sleep4win.
	SystemRequired, DisplayRequired bool

	// SystemRequiredAllowed is the setting "Programs may keep the
	// computer awake"; when off, Windows ignores all requests.
	SystemRequiredAllowed  bool
	DisplayRequiredAllowed bool
}

// Countdown is the estimate for the display or for sleep.
type Countdown struct {
	Never   bool          // the timeout is never
	Held    bool          // something keeps it on; Why tells what
	Left    time.Duration // when neither: the time until it happens
	Timeout time.Duration // the timeout that applies
	Why     string        // what keeps it, or which timeout applies
}

// Text shows a countdown in a few words: "in 4:05", "never", "held".
func (c Countdown) Text() string {
	switch {
	case c.Never:
		return "never"
	case c.Held:
		return "kept on"
	case c.Left <= 0:
		return "now"
	}
	return "in " + Clock(int(c.Left.Round(time.Second)/time.Second))
}

// Estimate is when the display goes off and when Windows sleeps.
type Estimate struct {
	Display, Sleep Countdown
}

// holders returns the requests of a kind, as names to show.
func holders(reqs []Request, what ...string) []string {
	var names []string
	for _, r := range reqs {
		if !slices.Contains(what, r.What) {
			continue
		}
		name := r.Short()
		if r.Reason != "" {
			name += " (" + r.Reason + ")"
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// Estimate estimates the countdowns. The display counts from the last
// input; so does sleep, except after a wake without input (by a timer or
// the network), when the unattended timeout counts from the wake.
//
// Windows has no way to ask how long its own timers have left (the
// TimeRemaining of CallNtPowerInformation is not reliable), and a program
// can reset them without a lasting request, as a video player does every
// few seconds. So this is an estimate, which the window says.
func (s State) Estimate() Estimate {
	var e Estimate

	// The display.
	timeout, why := s.Display, "\"Turn off the display after\""
	if s.Locked && s.DisplayLocked != 0 {
		timeout, why = s.DisplayLocked, "the lock screen timeout"
	}
	d := &e.Display
	d.Timeout = time.Duration(timeout) * time.Second
	d.Why = why
	switch {
	case timeout == 0:
		d.Never = true
	case s.HoldingDisplay:
		d.Held, d.Why = true, "sleep4win: "+s.Holding
	case s.RequestsKnown && s.DisplayRequiredAllowed && len(holders(s.Requests, "DISPLAY")) > 0:
		d.Held, d.Why = true, strings.Join(holders(s.Requests, "DISPLAY"), ", ")
	case !s.RequestsKnown && s.DisplayRequired && s.DisplayRequiredAllowed:
		d.Held, d.Why = true, "a program or driver"
	default:
		d.Left = d.Timeout - s.Idle
	}

	// Sleep.
	sl := &e.Sleep
	idle := s.Idle
	timeout, why = s.Sleep, "\"Sleep after\""
	if !s.Attended && !s.Woke.IsZero() && s.Unattended != 0 {
		// Woken by a timer or the network: Windows sleeps again after the
		// unattended timeout, unless that is longer than the normal one.
		if timeout == 0 || s.Unattended < timeout {
			timeout, why = s.Unattended, "the unattended wake timeout"
		}
		idle = min(idle, s.Now.Sub(s.Woke))
	}
	sl.Timeout = time.Duration(timeout) * time.Second
	sl.Why = why
	switch {
	case timeout == 0:
		sl.Never = true
	case !s.SystemRequiredAllowed:
		sl.Left = sl.Timeout - idle // nothing can hold it
	case s.Holding != "":
		sl.Held, sl.Why = true, "sleep4win: "+s.Holding
	case s.RequestsKnown && len(holders(s.Requests, "SYSTEM", "EXECUTION", "AWAYMODE")) > 0:
		sl.Held = true
		sl.Why = strings.Join(holders(s.Requests, "SYSTEM", "EXECUTION", "AWAYMODE"), ", ")
	case !s.RequestsKnown && s.SystemRequired:
		sl.Held = true
		sl.Why = "a program or driver (run as administrator to see which)"
	default:
		sl.Left = sl.Timeout - idle
	}
	return e
}

// RequestChange is a power request that started or ended.
type RequestChange struct {
	Request Request
	Started bool
}

// Diff tells which requests started and ended between two lists.
func Diff(old, cur []Request) []RequestChange {
	key := func(r Request) string { return r.What + "|" + r.Type + "|" + r.Name + "|" + r.Reason }
	was := map[string]bool{}
	for _, r := range old {
		was[key(r)] = true
	}
	is := map[string]bool{}
	var out []RequestChange
	for _, r := range cur {
		k := key(r)
		is[k] = true
		if !was[k] {
			out = append(out, RequestChange{r, true})
		}
	}
	for _, r := range old {
		if !is[key(r)] {
			out = append(out, RequestChange{r, false})
		}
	}
	return out
}

// Describe tells a change of the requests as the history shows it.
func (c RequestChange) Describe() string {
	what := map[string]string{
		"DISPLAY": "keep the display on", "SYSTEM": "keep Windows awake", "AWAYMODE": "keep Windows in away mode",
		"EXECUTION": "keep running", "PERFBOOST": "boost performance", "ACTIVELOCKSCREEN": "keep the lock screen on",
	}[c.Request.What]
	if what == "" {
		what = strings.ToLower(c.Request.What)
	}
	name := c.Request.Short()
	if c.Request.Type != "" {
		name = strings.ToLower(c.Request.Type) + " " + name
	}
	text := ""
	if c.Started {
		text = name + " asks to " + what
	} else {
		text = name + " no longer asks to " + what
	}
	if c.Request.Reason != "" {
		text += ": " + c.Request.Reason
	}
	return text
}

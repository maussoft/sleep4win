// Package awake decides whether sleep4win keeps Windows awake, and why:
// because the user asked for a time, because the computer is busy, or
// because a program runs that it should not sleep for.
package awake

import (
	"slices"
	"strings"
	"time"

	"github.com/maussoft/sleep4win/internal/load"
)

// Manual is what the user asked for in the menu.
type Manual struct {
	On      bool
	Until   time.Time // zero: until the user stops it
	Display bool      // keep the display on too
}

// Active reports whether the manual keeping is on at a moment.
func (m Manual) Active(now time.Time) bool {
	return m.On && (m.Until.IsZero() || now.Before(m.Until))
}

// Input is what Decide decides on.
type Input struct {
	Now    time.Time
	Manual Manual
	Paused time.Time // the automatic keeping is paused until then

	Auto         bool // the load and the programs may keep Windows awake
	NotOnBattery bool
	OnAC         bool
	BusyDisplay  bool

	Busy     []load.Busy // what is above its threshold
	Programs []string    // the programs to stay awake for
	Running  []string    // the file names of the programs that run
}

// Decision is what Decide found: Reason is "" when Windows may sleep.
type Decision struct {
	Reason  string
	Display bool
	Manual  bool // it is the user's own choice, not a trigger
}

// Decide decides. The manual choice goes first; then the programs, which
// are a clear reason; then the load.
func Decide(in Input) Decision {
	if in.Manual.Active(in.Now) {
		reason := "kept awake until you stop it"
		if !in.Manual.Until.IsZero() {
			reason = "kept awake until " + in.Manual.Until.Local().Format("15:04")
		}
		return Decision{Reason: reason, Display: in.Manual.Display, Manual: true}
	}
	if !in.Auto || in.Now.Before(in.Paused) || (in.NotOnBattery && !in.OnAC) {
		return Decision{}
	}
	if names := Matching(in.Programs, in.Running); len(names) > 0 {
		return Decision{Reason: strings.Join(names, ", ") + " is running", Display: in.BusyDisplay}
	}
	if len(in.Busy) > 0 {
		return Decision{Reason: in.Busy[0].String(), Display: in.BusyDisplay}
	}
	return Decision{}
}

// Matching returns the programs of the list that run, in the order of the
// list, as the list writes them.
func Matching(programs, running []string) []string {
	var out []string
	for _, p := range programs {
		if slices.ContainsFunc(running, func(r string) bool { return strings.EqualFold(p, r) }) {
			out = append(out, p)
		}
	}
	return out
}

// Package admin does what needs the rights of an administrator. sleep4win
// runs without them; for such a thing it starts itself again with
// "--admin <verb> <arguments>" and Windows asks the user. When it runs as
// administrator already it does the thing itself.
//
// The verbs:
//
//	report <file>                  writes the requests, overrides and wake timers as JSON
//	override <TYPE> <name> [REQ…]  ignores requests of a program, service or driver; none stops ignoring
//	wake on|off <device>           lets a device wake the computer, or not
//	set <plan> <key> <ac> <dc>     changes a setting of a power plan
//	task on|off                    starts sleep4win as administrator when the user signs in, or not
package admin

import (
	"encoding/json"
	"errors"
	"os"

	"github.com/maussoft/sleep4win/internal/power"
)

// Flag is the argument that starts the helper.
const Flag = "--admin"

// Report is what an administrator can read and others cannot.
type Report struct {
	Requests     []power.Request   `json:"requests"`
	RequestsErr  string            `json:"requestsErr,omitempty"`
	Overrides    []power.Override  `json:"overrides"`
	OverridesErr string            `json:"overridesErr,omitempty"`
	Timers       []power.WakeTimer `json:"timers"`
	TimersErr    string            `json:"timersErr,omitempty"`
}

// WriteReport writes a report to a file.
func WriteReport(path string, r Report) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// ReadReport reads it.
func ReadReport(path string) (Report, error) {
	var r Report
	data, err := os.ReadFile(path)
	if err != nil {
		return r, err
	}
	return r, json.Unmarshal(data, &r)
}

// ErrCancelled is when the user said no to Windows.
var ErrCancelled = errors.New("cancelled")

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

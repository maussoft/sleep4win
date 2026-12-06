package awake

import (
	"testing"
	"time"

	"github.com/maussoft/sleep4win/internal/load"
)

func TestDecide(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.Local)
	busy := []load.Busy{{Kind: load.GPU, Average: 90, Limit: 20}}
	in := Input{Now: now, Auto: true, OnAC: true, Busy: busy}
	if d := Decide(in); d.Reason != "GPU 90%, above 20%" || d.Manual {
		t.Errorf("busy: %+v", d)
	}
	in.Programs, in.Running = []string{"ollama.exe"}, []string{"System", "Ollama.exe"}
	if d := Decide(in); d.Reason != "ollama.exe is running" {
		t.Errorf("program: %+v", d)
	}
	in.Manual = Manual{On: true, Until: now.Add(time.Hour), Display: true}
	if d := Decide(in); d.Reason != "kept awake until 13:00" || !d.Display || !d.Manual {
		t.Errorf("manual: %+v", d)
	}
	in.Now = now.Add(2 * time.Hour) // the manual time is over
	if d := Decide(in); d.Manual {
		t.Errorf("expired: %+v", d)
	}
	in.Paused = now.Add(3 * time.Hour)
	if d := Decide(in); d.Reason != "" {
		t.Errorf("paused: %+v", d)
	}
	in.Paused = time.Time{}
	in.NotOnBattery, in.OnAC = true, false
	if d := Decide(in); d.Reason != "" {
		t.Errorf("on battery: %+v", d)
	}
}

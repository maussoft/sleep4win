// Package config keeps the settings of sleep4win in
// %APPDATA%\sleep4win\settings.json.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/maussoft/sleep4win/internal/load"
)

// Settings is everything that is remembered between runs.
type Settings struct {
	// Busy keeps Windows awake while the load is above the thresholds.
	Busy bool `json:"busy"`
	// The thresholds; 0 is off. Percent for cpu and gpu, bytes per second
	// for network and disk.
	CPU     float64 `json:"cpu"`
	GPU     float64 `json:"gpu"`
	Network float64 `json:"network"`
	Disk    float64 `json:"disk"`
	// SpanMinutes is the time the load is averaged over.
	SpanMinutes int `json:"spanMinutes"`
	// Programs keep Windows awake while one of them runs: file names
	// such as "ollama.exe".
	Programs []string `json:"programs"`
	// NotOnBattery: the load and the programs do not keep a laptop awake
	// on battery.
	NotOnBattery bool `json:"notOnBattery"`
	// BusyDisplay keeps the display on too while busy.
	BusyDisplay bool `json:"busyDisplay"`

	// Notify shows a notification when sleep4win starts or stops keeping
	// Windows awake by itself.
	Notify bool `json:"notify"`
	// Autostart starts sleep4win when the user signs in.
	Autostart bool `json:"autostart"`
	// HistoryDays is how far back the history goes.
	HistoryDays int `json:"historyDays"`

	// The window.
	Tab      int  `json:"tab"`
	WindowX  int  `json:"windowX"`
	WindowY  int  `json:"windowY"`
	WindowW  int  `json:"windowW"`
	WindowH  int  `json:"windowH"`
	TrayHint bool `json:"trayHint"` // told that the icon stays when the window closes
}

// Default returns the settings of a first run.
func Default() *Settings {
	return &Settings{
		Busy:        true,
		CPU:         30,
		GPU:         20,
		Network:     load.FromUnit(load.Network, 1), // 1 Mbit/s
		SpanMinutes: 2,
		Autostart:   true,
		HistoryDays: 7,
	}
}

// Thresholds returns the thresholds as the load package takes them.
func (s *Settings) Thresholds() load.Thresholds {
	return load.Thresholds{s.CPU, s.GPU, s.Network, s.Disk}
}

// SetThresholds changes them.
func (s *Settings) SetThresholds(t load.Thresholds) {
	s.CPU, s.GPU, s.Network, s.Disk = t[load.CPU], t[load.GPU], t[load.Network], t[load.Disk]
}

// Limits.
const (
	MaxSpan        = 60
	MaxHistoryDays = 90
)

// Dir returns the folder of the settings file.
func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "sleep4win"), nil
}

// Load reads the settings; without a readable file it returns the
// defaults. First reports that there is no settings file yet.
func Load(dir string) (s *Settings, first bool) {
	s = Default()
	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		return s, os.IsNotExist(err)
	}
	if json.Unmarshal(data, s) != nil {
		return Default(), false
	}
	s.normalize()
	return s, false
}

func (s *Settings) normalize() {
	s.SpanMinutes = max(1, min(s.SpanMinutes, MaxSpan))
	s.HistoryDays = max(1, min(s.HistoryDays, MaxHistoryDays))
	s.CPU = max(0, min(s.CPU, 100))
	s.GPU = max(0, min(s.GPU, 100))
	s.Network = max(0, s.Network)
	s.Disk = max(0, s.Disk)
	s.Programs = CleanPrograms(s.Programs)
}

// CleanPrograms makes a list of programs out of what the user typed: file
// names, one per entry, without duplicates. A path becomes its file name
// and ".exe" is added when there is no extension.
func CleanPrograms(list []string) []string {
	var out []string
	for _, p := range list {
		p = strings.Trim(strings.TrimSpace(p), `"`)
		if i := strings.LastIndexAny(p, `\/`); i >= 0 {
			p = p[i+1:]
		}
		if p == "" {
			continue
		}
		if filepath.Ext(p) == "" {
			p += ".exe"
		}
		if !slices.ContainsFunc(out, func(q string) bool { return strings.EqualFold(p, q) }) {
			out = append(out, p)
		}
	}
	return out
}

// Save writes the settings.
func (s *Settings) Save(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "settings.json.tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "settings.json"))
}

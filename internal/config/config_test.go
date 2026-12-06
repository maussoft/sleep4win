package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestLoadSave(t *testing.T) {
	dir := t.TempDir()
	s, first := Load(dir)
	if !first || !s.Busy || s.CPU != 30 {
		t.Fatalf("defaults: %+v first=%v", s, first)
	}
	s.GPU = 55
	s.Programs = []string{"ollama.exe"}
	if err := s.Save(dir); err != nil {
		t.Fatal(err)
	}
	got, first := Load(dir)
	if first || got.GPU != 55 || !slices.Equal(got.Programs, []string{"ollama.exe"}) {
		t.Fatalf("loaded: %+v", got)
	}
}

func TestLoadClamps(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"cpu":400,"spanMinutes":0,"historyDays":1000,"programs":["C:\\x\\Ollama.exe","ollama.EXE","llama-server"," "]}`), 0o600)
	s, _ := Load(dir)
	if s.CPU != 100 || s.SpanMinutes != 1 || s.HistoryDays != MaxHistoryDays {
		t.Errorf("clamped: %+v", s)
	}
	if !slices.Equal(s.Programs, []string{"Ollama.exe", "llama-server.exe"}) {
		t.Errorf("programs: %q", s.Programs)
	}
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{`), 0o600)
	if s, first := Load(dir); first || s.CPU != 30 {
		t.Errorf("broken file: %+v", s)
	}
}

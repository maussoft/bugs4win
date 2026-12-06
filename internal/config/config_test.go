package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadSave(t *testing.T) {
	dir := t.TempDir()
	s, first := Load(dir)
	if !first || !s.Autostart {
		t.Fatalf("first Load = %+v, %v", s, first)
	}
	s.LastApp = "note4win"
	if err := s.Save(dir); err != nil {
		t.Fatal(err)
	}
	got, first := Load(dir)
	if first || *got != *s {
		t.Errorf("Load = %+v, %v; want %+v", got, first, s)
	}
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte("{"), 0o600)
	if got, _ := Load(dir); *got != *Default() {
		t.Errorf("broken file: %+v", got)
	}
}

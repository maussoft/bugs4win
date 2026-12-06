// Package config keeps the settings of bugs4win in
// %APPDATA%\bugs4win\settings.json.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Settings is everything that is remembered between runs.
type Settings struct {
	// Autostart starts bugs4win when the user signs in.
	Autostart bool `json:"autostart"`
	// LastApp is the program of the last report, the first choice of the
	// next one.
	LastApp string `json:"lastApp,omitempty"`
}

// Default returns the settings of a first run.
func Default() *Settings {
	return &Settings{Autostart: true}
}

// Dir returns the folder of the settings file.
func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "bugs4win"), nil
}

// Load reads the settings; without a readable file it returns the defaults.
// First reports that there is no settings file yet.
func Load(dir string) (s *Settings, first bool) {
	s = Default()
	data, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		return s, os.IsNotExist(err)
	}
	if json.Unmarshal(data, s) != nil {
		return Default(), false
	}
	return s, false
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

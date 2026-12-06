// Package token keeps the GitHub sign-in in %APPDATA%\bugs4win\signin.dat,
// encrypted with DPAPI for the Windows user, so that only that user on that
// computer can read it. Signing out deletes the file. Session refreshes the
// token before it expires.
package token

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// SignIn is a stored sign-in.
type SignIn struct {
	Token string `json:"token"`
	Login string `json:"login"`
	// For tokens that expire: the refresh token and the times. Zero times
	// mean never.
	Refresh       string    `json:"refresh,omitempty"`
	Expiry        time.Time `json:"expiry,omitzero"`
	RefreshExpiry time.Time `json:"refreshExpiry,omitzero"`
}

const fileName = "signin.dat"

// Load reads the sign-in from dir; ok is false when there is none.
func Load(dir string) (s SignIn, ok bool) {
	data, err := os.ReadFile(filepath.Join(dir, fileName))
	if err != nil {
		return SignIn{}, false
	}
	plain, err := unprotect(data)
	if err != nil {
		return SignIn{}, false
	}
	defer clear(plain)
	if json.Unmarshal(plain, &s) != nil || s.Token == "" {
		return SignIn{}, false
	}
	return s, true
}

// Save writes the sign-in into dir.
func Save(dir string, s SignIn) error {
	plain, err := json.Marshal(s)
	if err != nil {
		return err
	}
	defer clear(plain)
	data, err := protect(plain)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp := filepath.Join(dir, fileName+".tmp")
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, fileName))
}

// Delete removes the sign-in.
func Delete(dir string) error {
	err := os.Remove(filepath.Join(dir, fileName))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

//go:build !windows

package token

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestSaveLoadDelete(t *testing.T) {
	protect = func(b []byte) ([]byte, error) { return append([]byte("X"), b...), nil }
	unprotect = func(b []byte) ([]byte, error) { return bytes.Clone(b[1:]), nil }
	dir := t.TempDir()
	if _, ok := Load(dir); ok {
		t.Fatal("Load without a file succeeded")
	}
	if err := Save(dir, SignIn{Token: "tok", Login: "octo"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, fileName))
	if data[0] != 'X' {
		t.Error("the file was not protected")
	}
	if s, ok := Load(dir); !ok || s.Token != "tok" || s.Login != "octo" {
		t.Errorf("Load = %+v, %v", s, ok)
	}
	if err := Delete(dir); err != nil {
		t.Fatal(err)
	}
	if err := Delete(dir); err != nil {
		t.Errorf("second Delete: %v", err)
	}
	if _, ok := Load(dir); ok {
		t.Error("Load after Delete succeeded")
	}
}

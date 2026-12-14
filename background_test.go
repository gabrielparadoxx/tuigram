package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTakingOver(t *testing.T) {
	dir := t.TempDir()
	held, err := takeLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := takeOver(dir); !errors.Is(err, errRunning) {
		t.Fatal("took the lock from a terminal:", err)
	}
	control, err := obey(dir, func() {
		go func() { time.Sleep(200 * time.Millisecond); held.Close() }() // it needs a moment
	})
	if err != nil {
		t.Fatal(err)
	}
	defer control.Close()
	lock, err := takeOver(dir)
	if err != nil {
		t.Fatal("the background part should make room:", err)
	}
	lock.Close()
}

func TestNotLoggedInInTheBackground(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "conf"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(dir, "data"))
	if err := runBackground(t.Context()); !errors.Is(err, errLoggedOut) {
		t.Error(err)
	}
}

func TestUnit(t *testing.T) {
	text := unit(`/opt/my "apps"/100%/tuigram`)
	if !strings.Contains(text, `ExecStart="/opt/my \"apps\"/100%%/tuigram" -background`) {
		t.Error(text)
	}
	verify, err := exec.LookPath("systemd-analyze")
	if err != nil {
		t.Skip("no systemd")
	}
	path := filepath.Join(t.TempDir(), "tuigram.service")
	if err := os.WriteFile(path, []byte(unit("/usr/bin/true")), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(verify, "--user", "verify", path).CombinedOutput(); err != nil || len(out) > 0 {
		t.Errorf("%v %s", err, out)
	}
}

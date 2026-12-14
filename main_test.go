package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSettingsSurvive(t *testing.T) {
	dir := t.TempDir()
	real, link := filepath.Join(dir, "real.toml"), filepath.Join(dir, "config.toml")
	os.WriteFile(real, []byte("api_id = 5\napi_hash = \"x\"\n"), 0o600)
	os.Symlink(real, link)
	in := &prompter{in: bufio.NewReader(strings.NewReader(""))}
	c, isNew, err := loadConfig(t.Context(), link, in)
	if err != nil || isNew || c.CacheMB != nil {
		t.Fatal(c.CacheMB, isNew, err)
	}
	off := 0
	c.SaveTo, c.CacheMB = "/some/where", &off
	if err := saveConfig(link, c); err != nil {
		t.Fatal(err)
	}
	got, _, err := loadConfig(t.Context(), link, in)
	if err != nil || got.APIID != 5 || got.APIHash != "x" || got.SaveTo != "/some/where" || got.CacheMB == nil || *got.CacheMB != 0 {
		t.Errorf("%+v %v", got, err)
	}
	if info, _ := os.Lstat(link); info.Mode()&os.ModeSymlink == 0 {
		t.Error("replaced the link")
	}
	if info, _ := os.Stat(real); info.Mode().Perm() != 0o600 {
		t.Error("readable by others", info.Mode())
	}
}

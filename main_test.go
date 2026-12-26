package main

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"tuigram/internal/telegram"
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
	off, some := 0, 64
	c.SaveTo, c.CacheMB, c.MemoryMB, c.Accent, c.Language, c.RightToLeft = "/some/where", &off, &some, "#89b4fa", "fr", "words"
	c.Proxy, c.Keys, c.SyncDrafts = "socks5://localhost:9050", map[string]string{"ctrl+k": "ctrl+p"}, new(bool)
	if err := saveConfig(link, c); err != nil {
		t.Fatal(err)
	}
	got, _, err := loadConfig(t.Context(), link, in)
	if err != nil || got.APIID != 5 || got.APIHash != "x" || got.SaveTo != "/some/where" || got.Accent != "#89b4fa" || got.Language != "fr" || got.RightToLeft != "words" || got.CacheMB == nil || *got.CacheMB != 0 || got.MemoryMB == nil || *got.MemoryMB != 64 {
		t.Errorf("%+v %v", got, err)
	}
	if got.Proxy != c.Proxy || got.Keys["ctrl+k"] != "ctrl+p" || got.SyncDrafts == nil || *got.SyncDrafts {
		t.Errorf("%+v", got)
	}
	if info, _ := os.Lstat(link); info.Mode()&os.ModeSymlink == 0 {
		t.Error("replaced the link")
	}
	if info, _ := os.Stat(real); info.Mode().Perm() != 0o600 {
		t.Error("readable by others", info.Mode())
	}
}

func TestBuiltInAPI(t *testing.T) {
	defer func(id, hash string) { apiID, apiHash = id, hash }(apiID, apiHash)
	path := filepath.Join(t.TempDir(), "config.toml")
	none := &prompter{in: bufio.NewReader(strings.NewReader(""))}

	for _, bad := range [][2]string{{"", ""}, {"7", ""}, {"", "built"}, {"YOUR_ID", "YOUR_HASH"}, {"-7", "built"}} {
		apiID, apiHash = bad[0], bad[1]
		if _, _, err := loadConfig(t.Context(), path, none); err == nil {
			t.Errorf("%q: should have asked", bad)
		}
	}

	apiID, apiHash = "7", "built"
	c, isNew, err := loadConfig(t.Context(), path, none)
	if err != nil || isNew {
		t.Fatal("asked although it's built in:", isNew, err)
	}
	if id, hash, ok := c.api(); id != 7 || hash != "built" || !ok {
		t.Error(id, hash, ok)
	}
	// Saved settings must not keep it, or an update couldn't replace it.
	c.Accent = "blue"
	if err := saveConfig(path, c); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "api_") || !strings.Contains(string(b), "blue") {
		t.Errorf("%s", b)
	}

	// Half of the user's own is never mixed with half of ours.
	for text, want := range map[string]int{"api_id = 5\napi_hash = \"own\"\n": 5, "api_id = 5\n": 7, "api_hash = \"own\"\n": 7} {
		os.WriteFile(path, []byte(text), 0o600)
		c, _, err := loadConfig(t.Context(), path, none)
		id, hash, _ := c.api()
		if err != nil || id != want || (hash == "own") != (want == 5) {
			t.Errorf("%q: %d %q %v", text, id, hash, err)
		}
	}
}

// What a release needs, see CONTRIBUTING.md.
func TestReadyForRelease(t *testing.T) {
	spec, err := os.ReadFile("packaging/tuigram.spec")
	if err != nil {
		t.Fatal(err)
	}
	version := ""
	for line := range strings.Lines(string(spec)) {
		if v, ok := strings.CutPrefix(line, "Version:"); ok {
			version = strings.TrimSpace(v)
		}
	}
	if version != telegram.Version {
		t.Errorf("the spec file has version %q, the program %q", version, telegram.Version)
	}
	if s := strings.ToLower(string(spec)); strings.Contains(s, "apiid") || strings.Contains(s, "api_id") {
		t.Error("everyone uses their own api_id, so the spec file must not have one")
	}

	want, err := exec.Command("go", "run", "packaging/licenses.go").Output()
	if err != nil {
		t.Fatal("collecting the licenses:", err)
	}
	if got, _ := os.ReadFile("THIRD-PARTY-LICENSES"); string(got) != string(want) {
		t.Error("THIRD-PARTY-LICENSES is old: go run packaging/licenses.go > THIRD-PARTY-LICENSES")
	}
}

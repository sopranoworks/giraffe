package gconfig

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDir_XDGThenHome(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", "/x")
	if got := Dir(); got != "/x/giraffe" {
		t.Fatalf("Dir() = %q", got)
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "/h")
	if got := Dir(); got != "/h/.config/giraffe" {
		t.Fatalf("Dir() = %q", got)
	}
}

func TestLoad_LogIsOnUnlessOff(t *testing.T) {
	dir := t.TempDir()
	if !Load(dir).Log || !Load("").Log {
		t.Fatal("log must default to on")
	}
	for text, want := range map[string]bool{"log = off\n": false, "# c\nlog=OFF # x\n": false, "log = on\n": true, "other = off\n": true} {
		if err := os.WriteFile(filepath.Join(dir, "config"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := Load(dir).Log; got != want {
			t.Errorf("config %q: Log = %v, want %v", text, got, want)
		}
	}
}

// TestLoad_MapBytes: the map's budget is 6,000 bytes
// unless map_bytes says otherwise, and is held between the least a map
// needs and what an agent takes from a hook whole.
func TestLoad_MapBytes(t *testing.T) {
	dir := t.TempDir()
	if got := Load(dir).MapBytes; got != DefaultMapBytes || DefaultMapBytes != 6000 {
		t.Fatalf("default MapBytes = %d", got)
	}
	for text, want := range map[string]int{"map_bytes = 4000\n": 4000, "map_bytes=12\n": MinMapBytes, "map_bytes = 99999\n": MaxMapBytes, "map_bytes = many\n": DefaultMapBytes} {
		if err := os.WriteFile(filepath.Join(dir, "config"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := Load(dir).MapBytes; got != want {
			t.Errorf("config %q: MapBytes = %d, want %d", text, got, want)
		}
	}
}

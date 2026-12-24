package config

import (
	"path/filepath"
	"strings"
	"testing"
)

// A directory in place of the file is a read error, not a missing file, and the
// error says it came from config.
func TestDirectoryIsAnError(t *testing.T) {
	_, err := Load(t.TempDir())
	if err == nil || !strings.HasPrefix(err.Error(), "config: ") {
		t.Errorf("got %v", err)
	}
}

// A leading tilde expands to the home directory, with a single slash.
func TestTildeExpands(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	conf, err := Load(write(t, "trees:\n  - ~/a\n  - /b\n  - x~/c\nmemory: ~/m\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(conf.trees) != 3 ||
		conf.trees[0] != filepath.Join(home, "a") ||
		conf.trees[1] != "/b" || conf.trees[2] != "x~/c" {
		t.Errorf("trees: %q", conf.trees)
	}
	if conf.memory != filepath.Join(home, "m") {
		t.Errorf("memory: %q", conf.memory)
	}
}

// Names are trimmed, kept if set and defaulted if blank.
func TestOwnerAndAgentNames(t *testing.T) {
	conf, err := Load(write(t, "owner: ' elm '\nagent: oak\n"))
	if err != nil {
		t.Fatal(err)
	}
	if conf.owner != "elm" || conf.agent != "oak" {
		t.Errorf("got %q %q", conf.owner, conf.agent)
	}
	conf, err = Load(write(t, "owner: '  '\nagent: ''\n"))
	if err != nil {
		t.Fatal(err)
	}
	if conf.owner != "the owner" || conf.agent != "the agent" {
		t.Errorf("blank: %q %q", conf.owner, conf.agent)
	}
	conf, err = Load(write(t, "memory: m\n"))
	if err != nil || conf.owner != "the owner" || conf.agent != "the agent" {
		t.Errorf("unset: %+v %v", conf, err)
	}
}

// A bad closing time is named as closed[i].to.
func TestBadToIsNamed(t *testing.T) {
	_, err := Load(write(t, "closed:\n"+
		"  - from: 2026-03-02T10:00:00-07:00\n    to: later\n"))
	if err == nil || !strings.Contains(err.Error(), "closed[0].to") {
		t.Errorf("got %v", err)
	}
}

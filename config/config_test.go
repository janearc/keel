package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/janearc/keel/windows"
)

func write(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMissingFileIsDefaults(t *testing.T) {
	conf, err := Load(filepath.Join(t.TempDir(), "none.yml"))
	if err != nil || len(conf.closed) != 0 {
		t.Errorf("got %+v %v", conf, err)
	}
}

func TestCommentedOutFileIsDefaults(t *testing.T) {
	conf, err := Load(write(t, "# nothing set\n# closed:\n#   - from: x\n"))
	if err != nil || len(conf.closed) != 0 {
		t.Errorf("got %+v %v", conf, err)
	}
}

func TestClosedSpans(t *testing.T) {
	conf, err := Load(
		write(
			t,
			"closed:\n  - from: 2026-03-02T10:00:00-07:00\n    to: 2026-03-03T09:00:00-07:00\n",
		),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(conf.closed) != 1 {
		t.Fatalf("got %+v", conf)
	}
	want := time.Date(2026, 3, 2, 17, 0, 0, 0, time.UTC)
	if !windows.InClosed(want, conf.closed) ||
		windows.InClosed(want.Add(-time.Nanosecond), conf.closed) {
		t.Errorf("from is not %v: %+v", want, conf.closed)
	}
}

func TestErrorsNameTheField(t *testing.T) {
	_, err := Load(
		write(
			t,
			"closed:\n  - from: yesterday\n    to: 2026-03-03T09:00:00-07:00\n",
		),
	)
	if err == nil || !strings.Contains(err.Error(), "closed[0].from") {
		t.Errorf("got %v", err)
	}
	_, err = Load(
		write(
			t,
			"closed:\n  - from: 2026-03-03T09:00:00-07:00\n    to: 2026-03-02T10:00:00-07:00\n",
		),
	)
	if err == nil ||
		!strings.Contains(err.Error(), "ends before it starts") {
		t.Errorf("got %v", err)
	}
	_, err = Load(write(t, "closed: [\n"))
	if err == nil {
		t.Error("broken yaml should error")
	}
}

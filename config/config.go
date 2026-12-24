// Package config reads data/keel/config.yml, the settings that belong to the
// owner and should not be in the code. Every setting is optional, and a
// missing file means the defaults.
package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/janearc/keel/windows"
)

// yamlFile is the layout of config.yml.
type yamlFile struct {
	// Closed lists time spans that are never written into windows. There
	// are none by default.
	//ninja:vow gate yaml reads this field; it is the wire
	Closed []span `yaml:"closed"`
	// Trees lists the git working trees that `keel receipt` searches for
	// commits signed by a session. Paths are absolute. A tree that does not
	// exist is reported and skipped.
	//ninja:vow gate yaml reads this field; it is the wire
	Trees []string `yaml:"trees"`
	// Agent is the name of the agent whose record this is, used in keel's
	// output. It defaults to "the agent".
	//ninja:vow gate yaml reads this field; it is the wire
	Agent string `yaml:"agent"`
	// Owner is the name of the person who owns the machine, used in keel's
	// output. It defaults to "the owner".
	//ninja:vow gate yaml reads this field; it is the wire
	Owner string `yaml:"owner"`
	// Memory is the session's auto-memory directory, used by the handshake.
	// It is set here because the record belongs to one session, whatever
	// directory keel runs from.
	//ninja:vow gate yaml reads this field; it is the wire
	Memory string `yaml:"memory"`
}

// span is one closed time span, as RFC 3339 times with offsets.
type span struct {
	//ninja:vow gate yaml reads this field; it is the wire
	From string `yaml:"from"`
	//ninja:vow gate yaml reads this field; it is the wire
	To string `yaml:"to"`
}

// Config is the parsed file.
type Config struct {
	closed []windows.Period
	trees  []string
	memory string
	owner  string
	agent  string
}

// Closed returns the time spans that are never written into windows.
func (conf Config) Closed() []windows.Period { return conf.closed }

// Trees returns the working trees `keel receipt` searches, with ~/ expanded.
func (conf Config) Trees() []string { return conf.trees }

// Memory returns the auto-memory directory, or "" if unset.
func (conf Config) Memory() string { return conf.memory }

// Owner returns the owner's name, or "the owner" if unset.
func (conf Config) Owner() string { return conf.owner }

// Agent returns the agent's name, or "the agent" if unset.
func (conf Config) Agent() string { return conf.agent }

// Load reads path. A missing file gives the defaults and no error. An invalid
// file is an error, and for a bad closed span the error names the field.
func Load(path string) (Config, error) {
	var conf Config
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		conf.owner, conf.agent = "the owner", "the agent"
		return conf, nil
	}
	if err != nil {
		return conf, fmt.Errorf("config: %w", err)
	}
	var file yamlFile
	if err := yaml.Unmarshal(raw, &file); err != nil {
		return conf, fmt.Errorf("config: %s: %w", path, err)
	}
	for _, tree := range file.Trees {
		conf.trees = append(conf.trees, expandHome(tree))
	}
	conf.memory = expandHome(file.Memory)
	conf.owner = nameOr(file.Owner, "the owner")
	conf.agent = nameOr(file.Agent, "the agent")
	closed, err := parseClosed(path, file.Closed)
	conf.closed = closed
	return conf, err
}

// expandHome replaces a leading "~/" with the home directory and leaves other
// paths unchanged.
func expandHome(path string) string {
	if strings.HasPrefix(path, "~/") {
		home, _ := os.UserHomeDir()
		return home + path[1:]
	}
	return path
}

// nameOr returns name with surrounding space trimmed, or fallback if that
// leaves nothing.
func nameOr(name, fallback string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return fallback
	}
	return name
}

// parseClosed parses each closed span as a pair of RFC 3339 times. On a bad
// span, it returns the periods before it and an error naming that span.
func parseClosed(path string, spans []span) ([]windows.Period, error) {
	var closed []windows.Period
	for index, one := range spans {
		from, err := time.Parse(time.RFC3339, one.From)
		if err != nil {
			return closed, fmt.Errorf(
				"config: %s: closed[%d].from %q: want RFC "+
					"3339, like 2026-03-02T10:00:00-07:00",
				path,
				index,
				one.From,
			)
		}
		to, err := time.Parse(time.RFC3339, one.To)
		if err != nil {
			return closed, fmt.Errorf(
				"config: %s: closed[%d].to %q: want RFC "+
					"3339, like 2026-03-03T09:00:00-07:00",
				path,
				index,
				one.To,
			)
		}
		period, err := windows.NewPeriod(from, to)
		if err != nil {
			return closed, fmt.Errorf("config: %s: closed[%d] %v",
				path, index, err)
		}
		closed = append(closed, period)
	}
	return closed, nil
}

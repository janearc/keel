package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/janearc/keel/internal/disk"
	"github.com/janearc/keel/selectors"
	"github.com/janearc/puzzlemouth/config"
)

// keel's config belongs to the owner. It lists the things every wake must
// include in full, in order. They are called musts.
//
// It is read with puzzlemouth's config package. There is no setting to turn
// musts off: wake reads the file every time and says so if it cannot.

// mustTimeout is how long a must's command may run before wake gives up on it
// and says it did not print. It is a variable so tests need not wait.
var mustTimeout = 10 * time.Second

// mustLinger is how long wake waits for a must's output to close after its
// shell has exited, in case a child process still holds it open.
const mustLinger = time.Second

// mustsName is the file that receives the full musts when they do not fit on
// the page.
const mustsName = "musts.md"

// keelConfig returns the config path: KEEL_CONFIG, or ~/.config/keel/config.
func keelConfig() string {
	if file := os.Getenv("KEEL_CONFIG"); file != "" {
		return file
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(userHome, ".config", "keel", "config")
}

// keelFile is everything keel's config may contain: the musts, each a name
// followed by :: and the command that prints it.
type keelFile struct {
	Musts []must `config:"must,1,tail" help:"what every wake prints whole"`
}

// must is one thing every wake includes: a name and a command.
type must struct {
	name    string
	command string
}

// SetLine parses a must from its config line.
func (one *must) SetLine(line config.Line) error {
	one.name, one.command = line.Words()[0], line.Tail()
	return nil
}

// readMusts returns the musts in the config, in order. It returns none if there
// is no config, and an error if the config does not parse.
func readMusts(file string) ([]must, error) {
	raw, err := os.ReadFile(file)
	if os.IsNotExist(err) || file == "" {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	schema, err := config.NewSchema[keelFile]()
	if err != nil {
		return nil, err
	}
	var read keelFile
	if err := schema.Read(file, raw, &read); err != nil {
		return nil, err
	}
	return read.Musts, nil
}

// runMust runs a must's command in a shell and returns its output, or a line
// saying why it printed nothing.
func runMust(one must) string {
	// A must can run any command, so a dry run skips it.
	if disk.IsDry() {
		return fmt.Sprintf("(a dry run: would run `%s`)", one.command)
	}
	ctx, cancel := context.WithTimeout(context.Background(), mustTimeout)
	defer cancel()
	var out, errs bytes.Buffer
	cmd := exec.CommandContext(ctx, "sh", "-c", one.command)
	cmd.Stdout, cmd.Stderr = &out, &errs
	cmd.WaitDelay = mustLinger
	err := cmd.Run()
	text := strings.TrimRight(out.String(), "\n")
	// Once the command has printed and its shell has exited successfully, a
	// child still holding the output open is not an error.
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil
	}
	if err == nil && strings.TrimSpace(text) != "" {
		return text
	}
	why := strings.TrimSpace(errs.String())
	switch {
	case ctx.Err() != nil:
		why = fmt.Sprintf("it took more than %s", mustTimeout)
	case err != nil:
		why = strings.TrimSpace(err.Error() + ": " + why)
	}
	if why == "" {
		why = "it printed nothing"
	}
	return fmt.Sprintf(mustFailed, one.command, why)
}

// mustFailed replaces a must on the page when its command did not print.
const mustFailed = "(this did not print: `%s`: %s. it is one of the things " +
	"she has every session read before it works; ask her before going " +
	"on without it.)"

// mustsText returns all the musts in full, each under its name. If the config
// cannot be read, it returns a notice with every error.
func mustsText(file string) string {
	musts, err := readMusts(file)
	if err != nil {
		return fmt.Sprintf(mustsBounced, file, err)
	}
	var parts []string
	for _, one := range musts {
		parts = append(parts, "# must: "+one.name+"\n\n"+runMust(one))
	}
	return strings.Join(parts, "\n\n")
}

// mustsBounced replaces the musts on the page when the config cannot be read.
const mustsBounced = "# musts: her keel config did not read\n\n%s could " +
	"not be read, so the things every wake must carry are not here:\n%v\n" +
	"tell her."

// wakeMusts returns the musts section of the wake page. It includes them in
// full if the page stays within the cap. Otherwise it writes them to
// handoffs/musts.md (if keep is set) and puts a pointer on the page, so that
// nothing is cut and the hello file and the handoff keep their room.
func wakeMusts(home *paths, head, tail string, keep bool) string {
	text := mustsText(keelConfig())
	if text == "" {
		return ""
	}
	whole := "\n\n" + text
	if selectors.Len(head)+selectors.Len(whole)+
		selectors.Len(tail) <= hookCap {
		return whole
	}
	file := filepath.Join(home.handoffs, mustsName)
	if keep {
		if err := atomic(file, []byte(text+"\n")); err != nil {
			return fmt.Sprintf(mustsUnwritten, err)
		}
	}
	return fmt.Sprintf(mustsPointer, file, len(text)/1024+1)
}

// mustsPointer replaces the musts on the page when they do not fit.
const mustsPointer = "\n\n# musts: read %s whole, with the Read tool, " +
	"before anything else (%d KB). it is what she has every session read " +
	"at every wake, and it did not fit on this page."

// mustsUnwritten replaces the musts when they do not fit and cannot be written
// to a file.
const mustsUnwritten = "\n\n# musts: they did not fit on this page, and " +
	"could not be written to a file (%v). tell her."

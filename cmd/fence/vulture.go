package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/janearc/keel/fence"
)

// vultureUsage is printed when a vulture command is used incorrectly.
const vultureUsage = `fence vulture: grants to read other agents' transcripts

  fence vulture grant (--sessions ID,ID | --search "WORDS") REASON
      Ask the owner to approve one read. Quote the search, or only its
      first word is used.

  fence vulture use (--sessions ID,ID | --search "WORDS")
      Spend a grant for exactly that read. Exits 0 if one was spent, and 1
      with the reason if not.

  fence vulture grants
      List read grants and their state.

grant and use need CLAUDE_CODE_SESSION_ID, which the harness sets. --session
does not replace it. Read grants are kept in data/vulture, apart from write
grants.`

// vulture runs the vulture commands. Read grants are signed by the owner in
// the vulture namespace and kept in their own directory.
func vulture(opts options, args []string, stdout, stderr io.Writer,
	now time.Time) int {
	if len(args) == 0 || opts.session != "unknown" ||
		opts.readGrants == "" {
		fmt.Fprintln(stderr, vultureUsage)
		return 1
	}
	session := os.Getenv("CLAUDE_CODE_SESSION_ID")
	if session == "" && args[0] != "grants" {
		fmt.Fprintln(stderr, "fence vulture: no session: "+
			"CLAUDE_CODE_SESSION_ID is not set, and a read grant "+
			"binds to the session that asked, so with none it "+
			"binds to nobody")
		return 1
	}
	switch args[0] {
	case "grant":
		return vultureGrant(opts, session, args[1:], stdout, stderr,
			now)
	case "use":
		return vultureUse(opts, session, stdout, stderr, now)
	case "grants":
		return vultureList(opts, stdout, now)
	}
	fmt.Fprintln(stderr, vultureUsage)
	return 1
}

// vultureWhat returns the literal named by the flags, or an error if they do
// not name one.
func vultureWhat(opts options) (string, error) {
	var sessions []string
	if opts.sessions != "" {
		sessions = strings.Split(opts.sessions, ",")
	}
	return fence.Literal(sessions, opts.search)
}

// vultureGrant records a read request, then asks the owner to sign it in the
// vulture namespace.
func vultureGrant(opts options, session string, args []string, stdout,
	stderr io.Writer, now time.Time) int {
	what, err := vultureWhat(opts)
	if err != nil || len(args) == 0 {
		fmt.Fprintf(stderr, "fence vulture grant: %v\n%s\n",
			orReason(err), vultureUsage)
		return 1
	}
	keyFile := opts.signer
	if keyFile == "" {
		keyFile, err = fence.ReadKey(opts.signers, os.TempDir())
	}
	if err != nil {
		fmt.Fprintf(stderr, "fence vulture: no key to sign with: %v. "+
			"her allowed_signers line needs vulture in its "+
			"namespaces.\n", err)
		return 1
	}
	asked, err := fence.NewReadGrant(what, session,
		strings.Join(args, " "), now, opts.minutes)
	if err == nil {
		err = asked.Save(opts.readGrants)
	}
	if err != nil {
		fmt.Fprintf(stderr, "fence vulture: cannot write the "+
			"request: %v\n", err)
		return 1
	}
	return vultureSign(opts, asked, keyFile, stdout, stderr, now)
}

// orReason returns err's text. A nil err means the reason was missing, and it
// says so.
func orReason(err error) string {
	if err != nil {
		return err.Error()
	}
	return "a reason, in words, after the flags"
}

// vultureSign asks the ssh agent to sign a read request and reports the
// result. A request that is not signed is renamed to .asked.
func vultureSign(opts options, asked fence.ReadGrant, keyFile string,
	stdout, stderr io.Writer, now time.Time) int {
	asking := call{Session: asked.Session()}
	until := asked.Until().Format("15:04 MST")
	logLine(opts.log, now, asking, "vulture asked  "+asked.What()+
		"  until "+until+"  reason "+asked.Reason()+"  ("+
		asked.Name()+")")
	fmt.Fprintf(stdout, "asking her to sign one read, %s, until %s: %s\n",
		asked.What(), until, asked.Reason())
	if err := asked.Sign(keyFile, opts.agent); err != nil {
		os.Rename(asked.File(),
			strings.TrimSuffix(asked.File(), ".grant")+".asked")
		logLine(opts.log, now, asking, "vulture not granted  ("+
			asked.Name()+"): "+err.Error())
		fmt.Fprintf(stderr, "fence vulture: not granted: %v. the "+
			"request stays on the record as %s.asked\n", err,
			asked.Name())
		return 1
	}
	logLine(opts.log, now, asking, "vulture granted  "+asked.What()+
		"  until "+until+"  ("+asked.Name()+")")
	fmt.Fprintf(stdout, "granted: one read, %s, until %s (%s)\n",
		asked.What(), until, asked.Name())
	return 0
}

// vultureUse spends one verified, unexpired grant for exactly this read and
// session. Only exit 0 means the read is allowed.
func vultureUse(opts options, session string, stdout, stderr io.Writer,
	now time.Time) int {
	what, err := vultureWhat(opts)
	if err != nil {
		fmt.Fprintf(stderr, "fence vulture use: %v\n%s\n", err,
			vultureUsage)
		return 1
	}
	user := call{Session: session}
	unverified := ""
	for _, candidate := range fence.OpenReads(opts.readGrants) {
		if !candidate.Covers(what, session, now) {
			continue
		}
		if candidate.Verify(opts.signers) != nil {
			unverified = candidate.Name()
			continue
		}
		note := fmt.Sprintf("by session %s at %s", short(session),
			now.Format(time.RFC3339))
		if candidate.Use(note) != nil {
			continue // probably spent by a concurrent use
		}
		logLine(opts.log, now, user, "vulture used  "+what+"  ("+
			candidate.Name()+")")
		fmt.Fprintf(stdout, "granted: %s (%s)\n", what,
			candidate.Name())
		return 0
	}
	logLine(opts.log, now, user, "vulture refused  "+what)
	if unverified != "" {
		fmt.Fprintf(stderr, "fence vulture: the grant %s names %s "+
			"for session %s, but its signature does not verify "+
			"in the vulture namespace against %s.\n", unverified,
			what, short(session), opts.signers)
		return 1
	}
	fmt.Fprintf(stderr, "fence vulture: no open grant from her names "+
		"%s for session %s. fence vulture grant asks for one.\n",
		what, short(session))
	return 1
}

// vultureList prints every read grant on record with its state.
func vultureList(opts options, out io.Writer, now time.Time) int {
	files, _ := filepath.Glob(filepath.Join(opts.readGrants, "*.*"))
	listed := 0
	for _, file := range files {
		if strings.HasSuffix(file, ".sig") {
			continue
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		text := strings.SplitN(string(raw), "\nused: ", 2)[0] + "\n"
		parsed, err := fence.ParseReadGrant(text)
		if err != nil {
			fmt.Fprintf(out, "%s: not a read grant\n",
				filepath.Base(file))
			continue
		}
		listed++
		fmt.Fprintf(out, "%s  %s  session %s  %s\n  %s\n",
			parsed.Asked().Format("2006-01-02 15:04 MST"),
			parsed.What(), short(parsed.Session()), parsed.Reason(),
			readState(file, string(raw), parsed.Until(), now))
	}
	if listed == 0 {
		fmt.Fprintln(out, "no read grants asked for yet")
	}
	return 0
}

// readState describes what happened to a read grant, based on its file name
// and text.
func readState(file, raw string, until, now time.Time) string {
	switch {
	case strings.HasSuffix(file, ".used"):
		_, note, found := strings.Cut(raw, "\nused: ")
		if !found {
			return "used, with no note"
		}
		return "used " + strings.TrimSpace(note)
	case !strings.HasSuffix(file, ".grant"):
		return "asked, not granted"
	}
	if _, err := os.Stat(file + ".sig"); err != nil {
		return "signing in progress, or interrupted"
	}
	if now.After(until) {
		return "expired unused"
	}
	return "open until " + until.Format("15:04 MST")
}

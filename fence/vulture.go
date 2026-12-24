package fence

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// vultureNamespace is the signature namespace for read grants. Keeping it
// separate means a signature for a write grant cannot authorize a read, and
// the reverse.
const vultureNamespace = "vulture"

// ReadGrant is a request to read transcripts other than the agent's own, which
// the owner approves by signing it. It names either sessions or a search, and
// is good once, for the session that asked, within a time limit.
type ReadGrant struct {
	what    string // "sessions: a,b" or "search: words"
	session string
	reason  string
	asked   time.Time
	until   time.Time
	nonce   string
	file    string // the .grant file; its signature is file + ".sig"
}

// Literal returns the canonical form of what a read grant names, so that a
// request and a use always write it the same way. Session ids are sorted and
// deduplicated; a search has its whitespace collapsed. It returns an error
// unless exactly one of sessions or search is given.
func Literal(sessions []string, search string) (string, error) {
	search = strings.Join(strings.Fields(search), " ")
	seen := map[string]bool{}
	var ids []string
	for _, id := range sessions {
		id = strings.TrimSpace(id)
		if id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	switch {
	case len(ids) > 0 && search != "":
		return "", fmt.Errorf("a read grant names sessions or a " +
			"search, not both")
	case len(ids) > 0:
		return "sessions: " + strings.Join(ids, ","), nil
	case search != "":
		return "search: " + search, nil
	}
	return "", fmt.Errorf("a read grant names sessions or a search")
}

// NewReadGrant builds a request from the asking session to read what a literal
// names, expiring minutes from now.
func NewReadGrant(what, session, reason string, now time.Time,
	minutes int) (ReadGrant, error) {
	nonce := make([]byte, 6)
	if _, err := rand.Read(nonce); err != nil {
		return ReadGrant{}, err
	}
	return ReadGrant{
		what:    what,
		session: session,
		reason:  strings.Join(strings.Fields(reason), " "),
		asked:   now,
		until:   now.Add(time.Duration(minutes) * time.Minute),
		nonce:   hex.EncodeToString(nonce),
	}, nil
}

// What returns the literal the grant names.
func (grant ReadGrant) What() string { return grant.what }

// Session returns the session that asked, the only one that may use the grant.
func (grant ReadGrant) Session() string { return grant.session }

// Reason returns why the agent asked, in its own words.
func (grant ReadGrant) Reason() string { return grant.reason }

// Asked returns when the grant was requested.
func (grant ReadGrant) Asked() time.Time { return grant.asked }

// Until returns when the grant expires.
func (grant ReadGrant) Until() time.Time { return grant.until }

// File returns the path of the .grant file.
func (grant ReadGrant) File() string { return grant.file }

// Name returns the grant's file name without its suffix.
func (grant ReadGrant) Name() string {
	return grant.asked.UTC().Format("20060102-150405") + "-" + grant.nonce
}

// text returns the message the owner signs.
func (grant ReadGrant) text() string {
	return fmt.Sprintf(
		"vulture grant\n%s\nsession: %s\nreason: %s\n"+
			"asked: %s\nuntil: %s\nnonce: %s\n",
		grant.what,
		grant.session,
		grant.reason,
		grant.asked.Format(time.RFC3339),
		grant.until.Format(time.RFC3339),
		grant.nonce,
	)
}

// ParseReadGrant parses a read grant's text.
func ParseReadGrant(text string) (ReadGrant, error) {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) != 7 || lines[0] != "vulture grant" {
		return ReadGrant{}, fmt.Errorf("not a read grant")
	}
	grant := ReadGrant{what: lines[1]}
	if !strings.HasPrefix(grant.what, "sessions: ") &&
		!strings.HasPrefix(grant.what, "search: ") {
		return ReadGrant{}, fmt.Errorf("a read grant names sessions " +
			"or a search")
	}
	for _, line := range lines[2:] {
		if err := grant.readLine(line); err != nil {
			return ReadGrant{}, err
		}
	}
	if grant.until.IsZero() || grant.nonce == "" {
		return ReadGrant{}, fmt.Errorf("a read grant needs until " +
			"and nonce")
	}
	return grant, nil
}

// readLine parses one "key: value" line into the read grant.
func (grant *ReadGrant) readLine(line string) error {
	key, value, ok := strings.Cut(line, ": ")
	if !ok {
		key, ok = strings.CutSuffix(line, ":")
		if !ok {
			return fmt.Errorf("bad line %q", line)
		}
	}
	var err error
	switch key {
	case "session":
		grant.session = value
	case "reason":
		grant.reason = value
	case "asked":
		grant.asked, err = time.Parse(time.RFC3339, value)
	case "until":
		grant.until, err = time.Parse(time.RFC3339, value)
	case "nonce":
		grant.nonce = value
	default:
		return fmt.Errorf("unknown line %q", line)
	}
	if err != nil {
		return fmt.Errorf("%s: %v", key, err)
	}
	return nil
}

// Save writes the request to dir, so it is on record before anyone is asked to
// sign it.
func (grant *ReadGrant) Save(dir string) error {
	var err error
	grant.file, err = saveRequest(dir, grant.Name(), grant.text())
	return err
}

// Sign has ssh-keygen sign the request in the vulture namespace. With
// 1Password's agent, this prompts the owner.
func (grant ReadGrant) Sign(keyFile, authSock string) error {
	return signIn(vultureNamespace, grant.file, keyFile, authSock)
}

// Verify checks the request's signature in the vulture namespace.
func (grant ReadGrant) Verify(signersFile string) error {
	return verifyIn(vultureNamespace, grant.file, signersFile)
}

// ReadKey writes the public key that signs read grants, taken from
// allowed_signers, to a file in dir for matching against the agent, and
// returns its path.
func ReadKey(signersFile, dir string) (string, error) {
	return publicKeyIn(vultureNamespace, signersFile, dir)
}

// OpenReads returns the read grants in dir that have a signature file and have
// not been used, newest first. It does not verify signatures or check expiry.
func OpenReads(dir string) []ReadGrant {
	files, _ := filepath.Glob(filepath.Join(dir, "*.grant"))
	var grants []ReadGrant
	for _, file := range files {
		if _, err := os.Stat(file + ".sig"); err != nil {
			continue
		}
		raw, readErr := os.ReadFile(file)
		if readErr != nil {
			continue
		}
		grant, err := ParseReadGrant(string(raw))
		if err != nil {
			continue
		}
		grant.file = file
		grants = append(grants, grant)
	}
	sort.Slice(grants, func(i, other int) bool {
		return grants[i].asked.After(grants[other].asked)
	})
	return grants
}

// Covers reports whether the grant allows a read: the same literal, from the
// session that asked, before it expires.
func (grant ReadGrant) Covers(what, session string, now time.Time) bool {
	return grant.what == what && grant.session == session &&
		!now.After(grant.until)
}

// Use spends the grant by renaming it to .used and appending the note. The
// rename is what spends it, so if two uses race, one fails.
func (grant ReadGrant) Use(note string) error {
	return spend(grant.file, note)
}

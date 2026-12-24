package fence

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// namespace is the ssh signature namespace for write grants. A signature the
// owner made for any other purpose does not verify as a grant.
const namespace = "fence"

// Grant is a request for one write to one path within a time limit. It becomes
// permission once the owner signs it. text produces the signed message and
// ParseGrant reads it back. Verification checks the file's exact bytes.
type Grant struct {
	path    string
	session string
	reason  string
	asked   time.Time
	until   time.Time
	nonce   string
	file    string // the .grant file; its signature is file + ".sig"
}

// Path returns the path the grant allows a write to.
func (grant Grant) Path() string { return grant.path }

// Session returns the id of the session that asked.
func (grant Grant) Session() string { return grant.session }

// Reason returns why the agent asked, in its own words.
func (grant Grant) Reason() string { return grant.reason }

// Asked returns when the grant was requested.
func (grant Grant) Asked() time.Time { return grant.asked }

// Until returns when the grant expires.
func (grant Grant) Until() time.Time { return grant.until }

// File returns the path of the .grant file. Its signature is File + ".sig".
func (grant Grant) File() string { return grant.file }

// NewGrant builds a request to write path that expires minutes from now.
func NewGrant(path, session, reason string, now time.Time,
	minutes int) (Grant, error) {
	nonce := make([]byte, 6)
	if _, err := rand.Read(nonce); err != nil {
		return Grant{}, err
	}
	return Grant{
		path:    filepath.Clean(path),
		session: session,
		reason:  strings.Join(strings.Fields(reason), " "),
		asked:   now,
		until:   now.Add(time.Duration(minutes) * time.Minute),
		nonce:   hex.EncodeToString(nonce),
	}, nil
}

// text returns the message the owner signs.
func (grant Grant) text() string {
	return fmt.Sprintf(
		"fence grant\npath: %s\nsession: %s\nreason: %s\n"+
			"asked: %s\nuntil: %s\nnonce: %s\n",
		grant.path,
		grant.session,
		grant.reason,
		grant.asked.Format(time.RFC3339),
		grant.until.Format(time.RFC3339),
		grant.nonce,
	)
}

// Name returns the grant's file name without its suffix.
func (grant Grant) Name() string {
	return grant.asked.UTC().Format("20060102-150405") + "-" + grant.nonce
}

// ParseGrant parses a grant's text.
func ParseGrant(text string) (Grant, error) {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if len(lines) != 7 || lines[0] != "fence grant" {
		return Grant{}, fmt.Errorf("not a grant")
	}
	var grant Grant
	var err error
	for _, line := range lines[1:] {
		key, value, ok := strings.Cut(line, ": ")
		if !ok {
			key, ok = strings.CutSuffix(line, ":")
			if !ok {
				return Grant{}, fmt.Errorf("bad line %q", line)
			}
		}
		switch key {
		case "path":
			grant.path = value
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
			return Grant{}, fmt.Errorf("unknown line %q", line)
		}
		if err != nil {
			return Grant{}, fmt.Errorf("%s: %v", key, err)
		}
	}
	if grant.path == "" || grant.until.IsZero() || grant.nonce == "" {
		return Grant{}, fmt.Errorf(
			"a grant needs path, until and nonce")
	}
	return grant, nil
}

// Save writes the request to dir, so it is on record before anyone is asked to
// sign it.
func (grant *Grant) Save(dir string) error {
	var err error
	grant.file, err = saveRequest(dir, grant.Name(), grant.text())
	return err
}

// saveRequest writes a request to dir/NAME.grant, creating dir if needed, and
// returns the file's path.
func saveRequest(dir, name, text string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	file := filepath.Join(dir, name+".grant")
	return file, os.WriteFile(file, []byte(text), 0o644)
}

// Sign has ssh-keygen sign the grant file with keyFile in the fence namespace.
// keyFile may be a private key, or the public half of a key held by the agent
// at authSock. With 1Password's agent, this is when the owner is prompted to
// approve. The signature is written next to the file, with a .sig suffix.
func Sign(grantFile, keyFile, authSock string) error {
	return signIn(namespace, grantFile, keyFile, authSock)
}

// signIn signs a file in one signature namespace: fence for writes, vulture
// for reads.
func signIn(space, grantFile, keyFile, authSock string) error {
	cmd := exec.Command("ssh-keygen", "-Y", "sign", "-q", "-n", space,
		"-f", keyFile, grantFile)
	if authSock != "" {
		cmd.Env = append(os.Environ(), "SSH_AUTH_SOCK="+authSock)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ssh-keygen: %v: %s", err,
			strings.TrimSpace(string(out)))
	}
	return nil
}

// Verify checks a grant file's signature against the allowed_signers file, in
// the fence namespace.
func Verify(grantFile, signersFile string) error {
	return verifyIn(namespace, grantFile, signersFile)
}

// verifyIn checks a file's signature in one namespace, against the principal
// of the first key line that allows that namespace.
func verifyIn(space, grantFile, signersFile string) error {
	principal, _, err := signer(signersFile, space)
	if err != nil {
		return err
	}
	msg, err := os.Open(grantFile)
	if err != nil {
		return err
	}
	defer msg.Close()
	cmd := exec.Command("ssh-keygen", "-Y", "verify", "-q",
		"-f", signersFile, "-I", principal, "-n", space,
		"-s", grantFile+".sig")
	cmd.Stdin = msg
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ssh-keygen: %v: %s", err,
			strings.TrimSpace(string(out)))
	}
	return nil
}

// signer returns the principal and public key ("type base64") from the first
// line of an allowed_signers file that may sign in the namespace. It skips
// lines whose namespaces option leaves it out, since ssh-keygen would reject
// their signatures.
func signer(signersFile, space string) (principal, key string, err error) {
	raw, err := os.ReadFile(signersFile)
	if err != nil {
		return "", "", err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		rest := fields[1:]
		if strings.Contains(rest[0], "=") {
			if !allows(rest[0], space) {
				continue
			}
			rest = rest[1:] // options such as namespaces="fence"
		}
		if len(rest) < 2 {
			continue
		}
		return fields[0], rest[0] + " " + rest[1], nil
	}
	return "", "", fmt.Errorf("%s: no key line for the %s namespace",
		signersFile, space)
}

// allows reports whether an allowed_signers options field lets a key sign in a
// namespace. It does if the field lists that namespace or has no namespaces
// option.
func allows(options, space string) bool {
	_, after, found := strings.Cut(options, `namespaces="`)
	if !found {
		return true
	}
	list, _, _ := strings.Cut(after, `"`)
	for _, named := range strings.Split(list, ",") {
		if named == space {
			return true
		}
	}
	return false
}

// PublicKey writes the public key that signs write grants, taken from
// allowed_signers, to a file in dir and returns its path. ssh-keygen uses the
// file to pick the matching key in the agent.
func PublicKey(signersFile, dir string) (string, error) {
	return publicKeyIn(namespace, signersFile, dir)
}

// publicKeyIn is PublicKey for the key that signs in the given namespace.
func publicKeyIn(space, signersFile, dir string) (string, error) {
	_, key, err := signer(signersFile, space)
	if err != nil {
		return "", err
	}
	file := filepath.Join(dir, "signer.pub")
	return file, os.WriteFile(file, []byte(key+"\n"), 0o644)
}

// Open returns the grants in dir that have a signature file and have not been
// used, newest first. A grant with no signature has not been approved and is
// left out. Open does not verify signatures or check expiry.
func Open(dir string) []Grant {
	files, _ := filepath.Glob(filepath.Join(dir, "*.grant"))
	var grants []Grant
	for _, file := range files {
		if _, err := os.Stat(file + ".sig"); err != nil {
			continue
		}
		raw, readErr := os.ReadFile(file)
		if readErr != nil {
			continue
		}
		grant, err := ParseGrant(string(raw))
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

// Covers reports whether a grant permits a hit. The grant must not have
// expired, its path must be the root that was hit or lie under it, and the
// checked text must name its path in some spelling.
func (grant Grant) Covers(hit Hit, home string, now time.Time) bool {
	if now.After(grant.until) {
		return false
	}
	if grant.path != hit.root &&
		!strings.HasPrefix(grant.path, hit.root+"/") {
		return false
	}
	root := Root{path: grant.path, forms: forms(grant.path, home)}
	_, ok := Find(hit.text, []Root{root})
	return ok
}

// Permits reports whether the granted path is the only protected path a call
// names. Covers matches a grant to the first hit, and this judges the rest of
// the call. Without it, one approved write would let the same command change
// other protected files.
//
// The caller must already have a hit that the grant covers.
func (grant Grant) Permits(tool string, input any, cwd, home string,
	rules Rules) bool {
	if tool == renames {
		return true // it names one directory, which Covers checked
	}
	spellings := forms(grant.path, home)
	ungranted := func(text string) string {
		return without(normalise(text), spellings)
	}
	_, hit := decide(tool, input, cwd, home, rules, ungranted)
	return !hit
}

// without replaces every spelling of a granted path, along with anything named
// below it, so that a second look at the text finds only what was not granted.
func without(text string, spellings []string) string {
	for _, form := range spellings {
		var kept strings.Builder
		for {
			at := indexPath(asciiLower(text), asciiLower(form))
			if at < 0 {
				break
			}
			end := at + len(form)
			below := pathRest(text[end:])
			kept.WriteString(text[:at])
			if below < 0 {
				kept.WriteString(text[at:end])
			} else {
				kept.WriteString("/granted")
				end += below
			}
			text = text[end:]
		}
		text = kept.String() + text
	}
	return text
}

// pathRest returns the length of what follows a granted path in the same word,
// or -1 if that could lead somewhere else. Only a plain path below the granted
// one is accepted: a .., glob, brace, variable or escape is not.
func pathRest(text string) int {
	end := strings.IndexAny(text, " \t\n;&|<>()")
	if end < 0 {
		end = len(text)
	}
	rest := text[:end]
	switch {
	case rest == "":
		return 0
	case rest[0] != '/':
		return -1
	case strings.Contains(rest, "..") ||
		strings.ContainsAny(rest, "*?[]{}$`\\"):
		return -1
	}
	return end
}

// Use spends the grant. It renames the file to .used and appends the note, so
// that each grant allows one write and the record shows which.
func (grant Grant) Use(note string) error {
	return spend(grant.file, note)
}

// spend renames a signed request to .used and appends the note. The rename is
// what spends it: if two callers race, only one succeeds.
func spend(granted, note string) error {
	used := strings.TrimSuffix(granted, ".grant") + ".used"
	if err := os.Rename(granted, used); err != nil {
		return err
	}
	file, err := os.OpenFile(used, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = fmt.Fprintf(file, "used: %s\n", note)
	return err
}

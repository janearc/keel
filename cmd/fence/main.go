// fence is a PreToolUse hook. It reads the tool call the harness is about to
// make and refuses it if the call names a path the agent is not allowed to
// touch, starting with the owner's dotfiles. The protected paths, called
// roots, are listed in a file the owner controls under ~/.config.
//
// A protected path can still be written once with the owner's signature.
// fence grant asks the owner, through 1Password's ssh agent, to sign a
// request for one path for a few minutes. The hook verifies the grant,
// spends it and logs the write.
//
// As a hook, exit 0 lets the call through and exit 2 refuses it, and the
// harness passes the line on stderr back to the agent. If the roots file
// cannot be read, every call the hook receives is refused.
//
// Exit 1 means fence could not parse the call or its own arguments, and
// nothing was refused. Refusals of a protected path or of a session id change
// are logged. A refusal for an unreadable roots file is not.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/janearc/keel/fence"
	"github.com/janearc/keel/homes"
)

var (
	// home is the directory whose data/fence holds fence's files. It is
	// the last resort after KEEL_VORRH and the vorrh containing this
	// binary, and is empty unless set with -X main.home.
	home = ""
	// build and built are set by game: the commit this binary was built
	// from and that commit's time.
	build = "dev"
	built = ""
)

const usage = `fence: stop agents from writing to files you want left alone

fence runs as a PreToolUse hook. It reads a tool call as JSON on stdin, then
exits 0 to allow it or 2 to refuse it, with the reason on stderr.

Protected paths are listed in ~/.config/fence/roots, one per line. If that
file is missing, every call is refused. The owner can sign a grant to let one
write through.

  fence                     judge the call on stdin
  fence grant PATH REASON   ask the owner to approve one write to PATH
  fence grants              list grants and their state
  fence vulture ...         manage grants to read transcripts
  fence --show              print the protected paths and allowed commands
  fence --age               show which commit this was built from, and when

Flags can go before or after the command:
  --roots FILE       the roots file
  --signers FILE     the allowed signers
  --grants DIR       where write grants are kept
  --read-grants DIR  where read grants are kept
  --log FILE         the log
  --signer FILE      sign with this key file, not the ssh agent
  --agent SOCKET     the ssh agent to sign with
  --session ID       the session asking for the grant
  --minutes N        how long a grant lasts, from 1 to 60
  --sessions ID,ID   for a read grant: the sessions to read
  --search "WORDS"   for a read grant: the search, in quotes`

// call holds the fields fence needs from the JSON the harness writes to stdin.
type call struct {
	//ninja:vow gate json reads this field; it is the wire
	Session string `json:"session_id"`
	//ninja:vow gate json reads this field; it is the wire
	Agent string `json:"agent_id"` // set inside a subagent
	//ninja:vow gate json reads this field; it is the wire
	Tool string `json:"tool_name"`
	//ninja:vow gate json reads this field; it is the wire
	Input json.RawMessage `json:"tool_input"`
	//ninja:vow gate json reads this field; it is the wire
	Cwd string `json:"cwd"`
}

// options holds every location fence reads or writes, plus the grant
// parameters. The defaults come from the user's home and the record's
// directory, and flags override them so that tests or the owner can.
type options struct {
	roots, signers, grants, log string
	signer, session, agent      string
	readGrants, sessions        string
	search                      string
	minutes                     int
	show                        bool
}

// main runs the hook with the process's arguments and streams and exits with
// its code.
func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, time.Now()))
}

// run is main with its inputs and outputs passed in, so tests can call it.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer,
	now time.Time) int {
	opts, homeErr := defaults()
	verb, rest, err := parse(args, &opts)
	if err != nil {
		fmt.Fprintf(stderr, "fence: %v\n%s\n", err, usage)
		return 1
	}
	switch verb {
	case "age":
		fmt.Fprintln(stdout, age())
		return 0
	case "grant":
		return grant(opts, rest, stdout, stderr, now)
	case "grants":
		return listGrants(opts, stdout, now)
	case "vulture":
		return vulture(opts, rest, stdout, stderr, now)
	case "":
		return hook(opts, homeErr, stdin, stdout, stderr, now)
	}
	fmt.Fprintf(stderr, "fence: no verb %q\n%s\n", verb, usage)
	return 1
}

// defaults returns the options before any flags: the user's files from
// ~/.config/fence, and grants and the log under data/ in the record's home.
func defaults() (options, error) {
	opts := options{minutes: 10, session: "unknown"}
	userHome, err := os.UserHomeDir()
	if err == nil {
		dir := filepath.Join(userHome, ".config", "fence")
		opts.roots = filepath.Join(dir, "roots")
		opts.signers = filepath.Join(dir, "allowed_signers")
		opts.agent = onePasswordAgent(userHome)
	}
	if root := recordHome(); root != "" {
		opts.grants = filepath.Join(root, "data", "fence", "grants")
		opts.readGrants = filepath.Join(root, "data", "vulture",
			"grants")
		opts.log = filepath.Join(root, "data", "fence", "fence.log")
	}
	return opts, err
}

// parse reads the flags and the verb. A flag that takes a value consumes the
// next word. The first bare word is the verb, and later bare words are its
// arguments.
func parse(args []string, opts *options) (verb string, rest []string,
	err error) {
	for i := 0; i < len(args); i++ {
		flag := args[i]
		switch {
		case flag == "--show":
			opts.show = true
			continue
		case flag == "--age":
			verb = "age"
			continue
		case !strings.HasPrefix(flag, "--"):
			if verb == "" {
				verb = flag
			} else {
				rest = append(rest, flag)
			}
			continue
		}
		if !knownFlag(flag) {
			return "", nil, fmt.Errorf("unknown flag %s", flag)
		}
		if i+1 >= len(args) {
			return "", nil, fmt.Errorf("%s needs a value", flag)
		}
		i++
		if err := setFlag(opts, flag, args[i]); err != nil {
			return "", nil, err
		}
	}
	return verb, rest, nil
}

// knownFlag reports whether flag is one that takes a value.
func knownFlag(flag string) bool {
	known := " --roots --signers --grants --log --signer " +
		"--session --agent --minutes --read-grants --sessions " +
		"--search "
	return strings.Contains(known, " "+flag+" ")
}

// setFlag stores one flag's value in opts.
func setFlag(opts *options, flag, value string) error {
	switch flag {
	case "--roots":
		opts.roots = value
	case "--signers":
		opts.signers = value
	case "--grants":
		opts.grants = value
	case "--log":
		opts.log = value
	case "--signer":
		opts.signer = value
	case "--session":
		opts.session = value
	case "--agent":
		opts.agent = value
	case "--read-grants":
		opts.readGrants = value
	case "--sessions":
		opts.sessions = value
	case "--search":
		opts.search = value
	case "--minutes":
		minutes, err := strconv.Atoi(value)
		opts.minutes = minutes
		if err != nil || minutes < 1 || minutes > 60 {
			return fmt.Errorf("--minutes wants 1 to 60")
		}
	}
	return nil
}

// hook judges one call read from stdin and returns the exit code.
func hook(opts options, homeErr error, stdin io.Reader, stdout,
	stderr io.Writer, now time.Time) int {
	if opts.roots == "" {
		fmt.Fprintf(stderr, "fence: home directory unknown (%v) "+
			"and no --roots: refusing the call\n", homeErr)
		return 2
	}
	userHome, _ := os.UserHomeDir()
	rules, err := fence.Read(opts.roots, userHome)
	if err != nil {
		fmt.Fprintf(stderr, "fence: the roots file cannot be read "+
			"(%v): refusing every protected call until it can. "+
			"the fence readme says how it is made.\n",
			err)
		return 2
	}
	if opts.show {
		showRules(stdout, rules)
		return 0
	}
	req, input, err := readCall(stdin)
	if err != nil {
		fmt.Fprintf(stderr, "fence: cannot read the call on stdin: "+
			"%v. nothing refused\n", err)
		return 1
	}
	if fence.SetsSession(req.Tool, input) {
		fmt.Fprintln(stderr, "fence: refused "+req.Tool+": it sets "+
			"the session id, which is the harness's to say and "+
			"not an agent's: CLAUDE_CODE_SESSION_ID under Claude "+
			"Code, CRUSH_SESSION_ID under crush. no grant opens "+
			"this.")
		logLine(opts.log, now, req, "refused "+req.Tool+"  sets "+
			"the session id")
		return 2
	}
	hit, ok := fence.Decide(req.Tool, input, req.Cwd, userHome,
		rules)
	if !ok {
		return 0
	}
	permits := func(given fence.Grant) bool {
		return given.Permits(req.Tool, input, req.Cwd, userHome, rules)
	}
	if useGrant(opts, req, hit, userHome, permits, now) {
		return 0
	}
	return refuse(opts, req, hit, stderr, now)
}

// readCall decodes the call from stdin, including its input.
func readCall(stdin io.Reader) (call, any, error) {
	var req call
	if err := json.NewDecoder(stdin).Decode(&req); err != nil {
		return req, nil, err
	}
	var input any
	json.Unmarshal(req.Input, &input)
	return req, input, nil
}

// useGrant spends a signed grant that covers the hit and logs the call as
// allowed. It returns false if there is no such grant.
func useGrant(opts options, req call, hit fence.Hit, userHome string,
	permits func(fence.Grant) bool, now time.Time) bool {
	given, ok := granted(opts, hit, userHome, permits, now)
	if !ok {
		return false
	}
	who := short(req.Session)
	note := fmt.Sprintf("%s by session %s%s at %s: %s", req.Tool,
		who, agentNote(req),
		now.Format(time.RFC3339), hit.Snippet())
	if err := given.Use(note); err != nil {
		return false
	}
	logLine(opts.log, now, req, "allowed by grant "+given.Name()+
		"  root "+hit.Root()+"  "+hit.Snippet())
	return true
}

// refuse explains the refusal on stderr, logs it, and returns the exit code
// that blocks the call.
func refuse(opts options, req call, hit fence.Hit, stderr io.Writer,
	now time.Time) int {
	fmt.Fprintf(stderr, "fence: refused %s: it names %s (as %s), which is "+
		"not an agent's to touch. the roots are in %s. one write can "+
		"be asked for: fence grant PATH REASON.\n",
		req.Tool, hit.Root(), hit.Form(), opts.roots)
	if err := logLine(opts.log, now, req, "refused "+req.Tool+"  root "+
		hit.Root()+"  as "+hit.Form()+"  "+hit.Snippet()); err != nil {
		fmt.Fprintf(stderr, "fence: not logged: %v\n", err)
	}
	return 2
}

// granted returns a grant that covers the hit, permits the whole call and has
// a signature that verifies against allowed_signers.
func granted(opts options, hit fence.Hit, userHome string,
	permits func(fence.Grant) bool, now time.Time) (*fence.Grant, bool) {
	if opts.grants == "" || opts.signers == "" {
		return nil, false
	}
	for _, candidate := range fence.Open(opts.grants) {
		if !candidate.Covers(hit, userHome, now) ||
			!permits(candidate) {
			continue
		}
		err := fence.Verify(candidate.File(), opts.signers)
		if err != nil {
			continue
		}
		return &candidate, true
	}
	return nil, false
}

// grant records the request and then asks the owner to sign it through the ssh
// agent. The signing prompt is where the owner approves or declines. Either
// way, the record shows what was asked.
func grant(opts options, args []string, stdout, stderr io.Writer,
	now time.Time) int {
	if len(args) < 2 {
		fmt.Fprintln(stderr, "fence grant PATH REASON: the path, then "+
			"why, in words")
		return 1
	}
	if opts.grants == "" {
		fmt.Fprintln(stderr, "fence: no grants directory: "+
			"say --grants D")
		return 1
	}
	userHome, _ := os.UserHomeDir()
	path := grantPath(args[0], userHome)
	rules, err := fence.Read(opts.roots, userHome)
	if err != nil {
		fmt.Fprintf(stderr, "fence: no roots: %v\n", err)
		return 1
	}
	if _, fenced := fence.Find(path, rules.Roots()); !fenced {
		fmt.Fprintf(stderr, "fence: %s is not fenced; "+
			"nothing to grant\n", path)
		return 1
	}
	keyFile, ok := signingKey(opts, stderr)
	if !ok {
		return 1
	}
	asked, err := fence.NewGrant(path, opts.session,
		strings.Join(args[1:], " "), now, opts.minutes)
	if err == nil {
		err = asked.Save(opts.grants)
	}
	if err != nil {
		fmt.Fprintf(stderr, "fence: cannot write the request: %v\n",
			err)
		return 1
	}
	return askToSign(opts, asked, keyFile, stdout, stderr, now)
}

// grantPath makes the requested path absolute, expanding a leading ~/.
func grantPath(arg, userHome string) string {
	path := arg
	if strings.HasPrefix(path, "~/") {
		path = userHome + path[1:]
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return path
}

// signingKey returns the key file to sign with: --signer, or else the owner's
// public key from allowed_signers, written to a temporary file so the agent
// can match it. It returns false, after printing why, if it has neither.
func signingKey(opts options, stderr io.Writer) (string, bool) {
	if opts.signer != "" {
		return opts.signer, true
	}
	keyFile, err := fence.PublicKey(opts.signers, os.TempDir())
	if err != nil {
		fmt.Fprintf(stderr, "fence: no allowed_signers: %v. "+
			"she makes it; fence/README.md says how.\n", err)
		return "", false
	}
	return keyFile, true
}

// askToSign logs the request, asks the ssh agent to sign it, and reports the
// result. A request that is not signed is renamed to .asked.
func askToSign(opts options, asked fence.Grant, keyFile string, stdout,
	stderr io.Writer, now time.Time) int {
	asking := call{Session: opts.session}
	until := asked.Until().Format("15:04 MST")
	logLine(opts.log, now, asking, "asked  path "+asked.Path()+"  until "+
		until+"  reason "+asked.Reason()+"  ("+asked.Name()+")")
	fmt.Fprintf(stdout, "asking her to sign one write to %s until %s: %s\n",
		asked.Path(), until, asked.Reason())
	if err := fence.Sign(asked.File(), keyFile, opts.agent); err != nil {
		os.Rename(asked.File(),
			strings.TrimSuffix(asked.File(), ".grant")+".asked")
		logLine(opts.log, now, asking, "not granted  ("+asked.Name()+
			"): "+err.Error())
		fmt.Fprintf(stderr, "fence: not granted: %v. the request "+
			"stays on the record as %s.asked\n", err, asked.Name())
		return 1
	}
	logLine(opts.log, now, asking, "granted  path "+asked.Path()+
		"  until "+until+"  ("+asked.Name()+")")
	fmt.Fprintf(stdout, "granted: one write to %s until %s (%s)\n",
		asked.Path(), until, asked.Name())
	return 0
}

// listGrants prints every write grant on record with its state.
func listGrants(opts options, out io.Writer, now time.Time) int {
	if opts.grants == "" {
		fmt.Fprintln(out, "no grants directory: no vorrh and "+
			"no --grants")
		return 1
	}
	files, _ := filepath.Glob(filepath.Join(opts.grants, "*.*"))
	if len(files) == 0 {
		fmt.Fprintln(out, "no grants asked for yet")
		return 0
	}
	for _, file := range files {
		if strings.HasSuffix(file, ".sig") {
			continue
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		parsed, err := fence.ParseGrant(strings.SplitN(string(raw),
			"used: ", 2)[0])
		if err != nil {
			fmt.Fprintf(out, "%s: not a grant\n",
				filepath.Base(file))
			continue
		}
		fmt.Fprintf(out, "%s  %s  session %s  %s\n  %s\n",
			parsed.Asked().Format("2006-01-02 15:04 MST"),
			parsed.Path(), parsed.Session(), parsed.Reason(),
			grantState(file, string(raw), parsed, now))
	}
	return 0
}

// grantState describes what happened to a grant, based on its file name and
// text.
func grantState(file, raw string, parsed fence.Grant, now time.Time) string {
	switch {
	case strings.HasSuffix(file, ".used"):
		parts := strings.SplitN(raw, "used: ", 2)
		if len(parts) < 2 {
			return "used, with no note: the use was not " +
				"written down"
		}
		return "used: " + strings.TrimSpace(parts[1])
	case !strings.HasSuffix(file, ".grant"):
		return "asked, not granted"
	}
	if _, err := os.Stat(file + ".sig"); err != nil {
		return "signing in progress, or interrupted"
	}
	if now.After(parsed.Until()) {
		return "expired unused"
	}
	return "open until " + parsed.Until().Format("15:04 MST")
}

// onePasswordAgent returns the path of 1Password's ssh agent socket, so that
// signing prompts the owner. It returns "" if there is none, which leaves the
// environment's agent in use.
func onePasswordAgent(userHome string) string {
	sock := filepath.Join(userHome, "Library", "Group Containers",
		"2BUA8C4S2C.com.1password", "t", "agent.sock")
	if info, err := os.Stat(sock); err == nil &&
		info.Mode()&os.ModeSocket != 0 {
		return sock
	}
	return ""
}

// age returns the text for --age.
func age() string {
	switch {
	case built == "" && build == "dev":
		return "fence, built from a tree by go rather than by game: " +
			"no commit and no commit time in it"
	case built == "":
		return fmt.Sprintf("fence %s, with no commit time in it", build)
	}
	at, err := time.Parse(time.RFC3339, built)
	if err != nil {
		return fmt.Sprintf("fence %s, committed at %s", build, built)
	}
	ago := time.Since(at).Round(time.Minute)
	return fmt.Sprintf("fence %s, committed %s ago", build, ago)
}

// recordHome returns the directory that holds data/fence: KEEL_VORRH, the
// vorrh whose bin/ contains this binary, or home, in that order. It never
// falls back to the user's home directory, where a test could find a real
// vorrh.
func recordHome() string {
	exe, _ := os.Executable()
	return recordHomeFrom(exe)
}

// recordHomeFrom is recordHome for a binary at exe.
func recordHomeFrom(exe string) string {
	if root := os.Getenv("KEEL_VORRH"); root != "" {
		return root
	}
	if root := homes.Beside(exe); root != "" {
		return root
	}
	return home
}

// showRules prints every root in all the spellings fence matches, followed by
// the allowed commands. The owner can see what is protected without crafting a
// test call.
func showRules(out io.Writer, rules fence.Rules) {
	for i, root := range rules.Roots() {
		label := ""
		if i == 0 {
			label = "  (the roots file itself)"
		}
		fmt.Fprintf(out, "%s%s\n", root.Path(), label)
		for _, form := range root.Forms()[1:] {
			fmt.Fprintf(out, "    %s\n", form)
		}
	}
	for _, allow := range rules.Allow() {
		fmt.Fprintf(out, "allow %s   (one simple command, "+
			"no operators)\n", allow)
	}
}

// short returns the first eight characters of a session id, or "none".
func short(session string) string {
	if session == "" {
		return "none"
	}
	if len(session) > 8 {
		return session[:8]
	}
	return session
}

// agentNote names the subagent a call came from, if any.
func agentNote(req call) string {
	if req.Agent == "" {
		return ""
	}
	return "  agent " + req.Agent
}

// logLine appends one line to the log: time, session, subagent if any, and
// what happened. It creates the file with mode 0600, for the owner to read.
//
// It returns an error if there is no log file or it cannot be written. Only
// refuse reports that error; other callers ignore it.
func logLine(file string, now time.Time, req call, what string) error {
	if file == "" {
		return fmt.Errorf("no log file: no vorrh " +
			"and no --log")
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	handle, err := os.OpenFile(
		file,
		os.O_APPEND|os.O_CREATE|os.O_WRONLY,
		0o600,
	)
	if err != nil {
		return err
	}
	defer handle.Close()
	_, err = fmt.Fprintf(
		handle,
		"%s  session %s%s  %s\n",
		now.Format(
			time.RFC3339,
		),
		short(req.Session),
		agentNote(req),
		what,
	)
	return err
}

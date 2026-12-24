package main

import (
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/janearc/keel/digest"
	"github.com/janearc/keel/internal/disk"
	"github.com/janearc/keel/transcript"
)

// keel digest turns a transcript into something two people can read. Output
// goes to digests/NAME in the vorrh. NAME is --name if given, else the calling
// agent's name, else the first 8 characters of the session id. The agent is
// labeled NAME in the text unless --voice says otherwise.

// digestOpts holds the flags shared by the digest subcommands.
type digestOpts struct {
	name, voice, asker, session, day, out string
	chars                                 int
	rest                                  []string
}

// digestWho works out the session, the agent's name and the labels for both
// sides.
func digestWho(home *paths, opts digestOpts) (session, name string,
	names digest.Names, err error) {
	session = opts.session
	if session == "" {
		if err := home.need(); err != nil {
			return "", "", names, err
		}
		session = home.session
	}
	name = opts.name
	if name == "" {
		if agent, ok := callerAgent(); ok {
			name = agent.Name()
		} else {
			name = short(session, 8)
		}
	}
	voice, asker := opts.voice, opts.asker
	if voice == "" {
		voice = name
	}
	if asker == "" {
		asker = ownerOf(home)
	}
	return session, name, digest.NewNames(voice, asker), nil
}

// cutSpan reads the start and end of a cut. With --day, they are hh:mm times
// in the owner's time zone, and an end that is not after the start means the
// next day. Without it, they are full times in the form receipt accepts.
func cutSpan(opts digestOpts) (from, to time.Time, err error) {
	if opts.day != "" && len(opts.rest) == 2 {
		from, err = stampOf(opts.day + " " + opts.rest[0])
		if err != nil {
			return from, to, err
		}
		to, err = stampOf(opts.day + " " + opts.rest[1])
		if err != nil {
			return from, to, err
		}
		if !to.After(from) {
			to = to.Add(24 * time.Hour)
		}
		return from, to, nil
	}
	return receiptArgs(opts.rest)
}

// digestRun implements digest: cutall, index, cut, stats, outline and seams.
func digestRun(home *paths, out io.Writer, words []string,
	opts digestOpts, now time.Time) error {
	if len(words) == 0 {
		return fmt.Errorf("keel digest cutall | index | cut from to " +
			"| stats file | outline | seams")
	}
	sub := words[0]
	theVorrh, err := needVorrh()
	if err != nil {
		return err
	}
	_, name, names, err := digestWho(home, opts)
	if err != nil {
		return err
	}
	dir := filepath.Join(theVorrh.Root(), "digests", name)
	job := digestJob{out: out, opts: opts, names: names, dir: dir,
		windows: filepath.Join(dir, "windows"), now: now}
	if sub != "index" && sub != "stats" {
		if job.path, err = digestPath(home, opts.session); err != nil {
			return err
		}
	}
	switch sub {
	case "cutall":
		return job.cutAll()
	case "index":
		return digest.Index(job.windows, now)
	case "cut":
		return job.cut()
	case "stats":
		return job.stats()
	case "outline":
		return job.outline()
	case "seams":
		return job.seams()
	}
	return fmt.Errorf("keel digest: no verb %q", sub)
}

// digestJob holds what a digest subcommand works with: the output, flags,
// labels, transcript path, the agent's digest and windows directories, and
// the current time.
type digestJob struct {
	out          io.Writer
	opts         digestOpts
	names        digest.Names
	path         string
	dir, windows string
	now          time.Time
}

// cutAll writes every window of the transcript to its own file, lists them and
// builds the index.
func (job digestJob) cutAll() error {
	rows, err := digest.CutAll(job.path, job.windows, job.names, job.now)
	if err != nil {
		return err
	}
	for _, window := range rows {
		fmt.Fprintf(job.out, "  %-24s %5d turns  %8s words  ~%8s "+
			"tokens\n", window.File, window.Turns,
			commas(window.HersWords+window.VoiceWords),
			commas(window.Tokens))
	}
	fmt.Fprintf(job.out, "%d windows cut into %s\n", len(rows),
		job.windows)
	// The index is built from the files just written, and a dry run writes
	// none.
	if disk.IsDry() {
		disk.Would("write %s", filepath.Join(job.windows, "index.md"))
		return nil
	}
	return digest.Index(job.windows, job.now)
}

// cut writes one span of the transcript to a file.
func (job digestJob) cut() error {
	from, to, err := cutSpan(job.opts)
	if err != nil {
		return err
	}
	file := job.opts.out
	if file == "" {
		start := from.In(local()).Format("2006-01-02-1504")
		end := to.In(local()).Format("1504")
		name := start + "-to-" + end + ".md"
		file = filepath.Join(job.dir, "cuts", name)
	}
	count, err := digest.Cut(job.path, file, from, to, job.names, job.now)
	if err != nil {
		return err
	}
	fmt.Fprintf(job.out, "wrote %s  %d turns\n", file, count)
	return nil
}

// stats counts the words and estimated tokens in one file.
func (job digestJob) stats() error {
	opts, names := job.opts, job.names
	if len(opts.rest) != 1 {
		return fmt.Errorf("keel digest stats file")
	}
	stats, err := digest.Weigh(opts.rest[0], names)
	if err != nil {
		return err
	}
	fmt.Fprintf(job.out, "%s\n  words          %s in all, %s %s, "+
		"%s %s\n  approx tokens  %s\n"+
		"  window cost    %.2f%% of a million\n",
		opts.rest[0], commas(stats.Words()), commas(stats.Hers()),
		names.Asker(), commas(stats.Voice()), names.Voice(),
		commas(stats.Tokens()), stats.Share())
	return nil
}

// outline writes an outline of the owner's turns and the actions taken on disk.
func (job digestJob) outline() error {
	file := filepath.Join(job.dir, "outline.md")
	hers, acts, err := digest.Outline(job.path, file, job.names,
		job.opts.chars, job.now)
	if err != nil {
		return err
	}
	fmt.Fprintf(job.out, "wrote %s  %d of %s's turns  %d actions on "+
		"disk\n", file, hers, job.names.Asker(), acts)
	return nil
}

// seams writes the transcript's seams as JSON, and counts those that have a
// line from the owner and those that have a summary.
func (job digestJob) seams() error {
	seams, err := digest.Seams(job.path)
	if err != nil {
		return err
	}
	file := filepath.Join(job.dir, "seams.json")
	if err := digest.WriteSeams(seams, file); err != nil {
		return err
	}
	her, sum := 0, 0
	for _, seam := range seams {
		if seam.HerLine != "" {
			her++
		}
		if seam.Summary != "" {
			sum++
		}
	}
	fmt.Fprintf(job.out, "wrote %s: %d seams, %d with her line, %d "+
		"with a summary\n", file, len(seams), her, sum)
	return nil
}

// digestPath returns the transcript to digest: the session named by --session,
// or else the record's own.
func digestPath(home *paths, named string) (string, error) {
	if named != "" {
		return transcript.Find(named)
	}
	return home.find()
}

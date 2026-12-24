package transcript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// attachmentUser returns a user record with the given uuid, parent, timestamp
// and text.
func attachmentUser(uuid, parent, stamp, text string) string {
	return `{"parentUuid":"` + parent + `","type":"user","message":{"role":"user","content":"` + text + `"},"uuid":"` + uuid + `","timestamp":"` + stamp + `","sessionId":"s"}` + "\n"
}

const (
	attachmentA = "00000000-0000-0000-0000-00000000000a"
	attachmentB = "00000000-0000-0000-0000-00000000000b"
	attachmentC = "00000000-0000-0000-0000-00000000000c"
	lateStamp   = "2026-03-02T17:00:00.000Z"
	queuedStamp = "2026-03-02T09:00:00.000Z"
)

// withAttachment returns two user records with a harness attachment between
// them. The keys are in the harness's order: the attachment object, then the
// record's type, uuid and timestamp.
func withAttachment() string {
	attachment := `{"parentUuid":"` + attachmentA + `","isSidechain":false,"attachment":{"type":"queued_command","prompt":"<task-notification>","timestamp":"` + queuedStamp + `"},"type":"attachment","uuid":"` + attachmentB + `","timestamp":"` + queuedStamp + `","sessionId":"s"}` + "\n"
	return attachmentUser(attachmentA, "", lateStamp, "parse the header") +
		attachment +
		attachmentUser(attachmentC, attachmentB, lateStamp, "next")
}

// withEarlyUser returns three user records, with the middle one timestamped
// hours before the first.
func withEarlyUser() string {
	return attachmentUser(attachmentA, "", lateStamp, "parse the header") +
		attachmentUser(attachmentB, attachmentA, queuedStamp, "stamped earlier") +
		attachmentUser(attachmentC, attachmentB, lateStamp, "next")
}

// A harness attachment has its own timestamp, which can be hours before the
// record above it, and does not count as a jump. The same timestamp on a user
// record does.
func TestJumpsSkipAttachments(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	os.WriteFile(path, []byte(withAttachment()), 0o600)
	tr, err := Scan(path)
	if err != nil {
		t.Fatal(err)
	}
	if jumps := tr.Jumps(time.Hour); len(jumps) != 0 {
		t.Errorf(
			"an attachment's stamp is its own, not a jump: %+v",
			jumps,
		)
	}
	if cuts := tr.Cuts(); len(cuts) != 0 {
		t.Errorf(
			"the attachment is still a link in the chain: %+v",
			cuts,
		)
	}
	// The same timestamp on a user record is a jump.
	os.WriteFile(path, []byte(withEarlyUser()), 0o600)
	tr, _ = Scan(path)
	if jumps := tr.Jumps(time.Hour); len(jumps) != 1 || jumps[0].line != 2 {
		t.Errorf(
			"a user record stamped eight hours early is a jump: %+v",
			jumps,
		)
	}
}

// A letter before the path that lowercases to more bytes must not shift the
// match or cause a panic.
func TestMentionsMultibyte(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.jsonl")
	record := `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"echo İİİİİİİİİİ; printf x >> /srv/owner/.config/parser/rules"}}]},"uuid":"00000000-0000-0000-0000-00000000000a","timestamp":"2026-03-02T16:00:00.000Z"}` + "\n"
	os.WriteFile(path, []byte(record), 0o600)
	got, err := Mentions(path, []string{"/srv/owner/.config/parser/rules"})
	if err != nil || len(got) != 1 || got[0].tool != "Bash" ||
		!strings.Contains(
			got[0].snippet,
			">> /srv/owner/.config/parser/rules",
		) {
		t.Errorf("multibyte: %v %+v", err, got)
	}
}

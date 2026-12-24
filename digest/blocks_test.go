package digest

import (
	"slices"
	"testing"
)

// A turn's text ends with a note of its images, only if it had any. A turn
// with no text and no images is not an owner turn.
func TestWithImages(t *testing.T) {
	for _, each := range []struct {
		text   string
		images int
		want   string
	}{
		{"hi", 0, "hi"},
		{"hi", 1, "hi\n[1 image]"},
		{"", 2, "[2 images]"},
		{"a\nb", 0, "a\nb"},
	} {
		if got := withImages(each.text, each.images); got != each.want {
			t.Errorf("%q, %d: %q, want %q", each.text, each.images, got,
				each.want)
		}
	}
	if who, text, ok := userText("", 0, false); ok {
		t.Errorf("nothing said is %s's: %q", who, text)
	}
}

// textBlock returns a text content block containing said.
func textBlock(said string) string {
	return `{"type":"text","text":"` + said + `"}`
}

// imageBlock is an image content block with data, which vulture counts.
const imageBlock = `{"type":"image","source":{"type":"base64",` +
	`"media_type":"image/png","data":"QQ=="}}`

// herMinute is the minute at which herRecord is timestamped.
const herMinute = 1

// herRecord returns a user record with the given message content.
func herRecord(content string) string {
	return `{"type":"user","timestamp":"` + mxTS(herMinute) + `","uuid":"` +
		mxID(herMinute) + `","message":{"role":"user","content":` +
		content + `}}`
}

// Checks the turn that results from each shape of owner content, read through
// vulture as the digest reads it: text blocks are joined, images are counted
// after them, and a plain string is the text. A list with no text or image, or
// only a tool use, is not an owner turn.
func TestHerContentIsHerTurn(t *testing.T) {
	for content, want := range map[string][]string{
		"[" + textBlock("hi") + "]":                       {"hi"},
		"[" + textBlock("hi") + "," + imageBlock + "]":    {"hi\n[1 image]"},
		"[" + imageBlock + "," + imageBlock + "]":         {"[2 images]"},
		"[" + textBlock("a") + "," + textBlock("b") + "]": {"a\nb"},
		`"text"`: {"text"},
		`[]`:     nil,
		`[{"type":"tool_use","id":"t1","name":"x","input":{}}]`: nil,
	} {
		var said []string
		for _, each := range readQueued(t, herRecord(content)) {
			if each.who != names.asker {
				t.Errorf("%s: said by %s", content, each.who)
			}
			said = append(said, each.text)
		}
		if !slices.Equal(said, want) {
			t.Errorf("%s: %q, want %q", content, said, want)
		}
	}
}

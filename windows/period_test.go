package windows

import (
	"strings"
	"testing"
	"time"
)

// NewPeriod rejects a period that ends before it starts. One that ends at or
// after its start is kept as given.
func TestNewPeriod(t *testing.T) {
	from := time.Date(2026, 10, 8, 9, 0, 0, 0, time.UTC)
	if _, err := NewPeriod(from, from.Add(-time.Second)); err == nil ||
		!strings.Contains(err.Error(), "ends before it starts") {
		t.Errorf("reversed: %v", err)
	}
	for _, to := range []time.Time{from, from.Add(time.Hour)} {
		period, err := NewPeriod(from, to)
		if err != nil || !period.from.Equal(from) || !period.to.Equal(to) {
			t.Errorf("%v to %v: %+v %v", from, to, period, err)
		}
	}
}

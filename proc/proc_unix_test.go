//go:build unix

package proc

import (
	"testing"
	"time"
)

func TestElapsed(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"00:07": 7 * time.Second, "12:34": 12*time.Minute + 34*time.Second,
		"03:00:01": 3*time.Hour + time.Second, "2-01:00:00": 49 * time.Hour,
	} {
		if got, ok := elapsed(in); !ok || got != want {
			t.Errorf("%s: %v %v, want %v", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "7", "a:b", "1:2:3:4"} {
		if _, ok := elapsed(in); ok {
			t.Errorf("%q was read as a time", in)
		}
	}
}

package ui

import (
	"slices"
	"testing"
	"time"

	"alma-herdr/i18n"
)

type sleepStore struct {
	*DemoStore
	after []time.Duration
}

func (s *sleepStore) SetSleepAfter(idle time.Duration) { s.after = append(s.after, idle) }

func TestIdleTimeIsPickedAndKept(t *testing.T) {
	store, dir := &sleepStore{DemoStore: NewDemoStore()}, t.TempDir()
	a, sess := openTestSession(t, Options{Backend: store, DataDir: dir})
	click(t, sess, "More")
	click(t, sess, "Put idle agents to sleep")
	click(t, sess, "Off")
	if err := a.prefs.save(); err != nil {
		t.Fatal(err)
	}
	a, sess = openTestSession(t, Options{Backend: store, DataDir: dir})
	click(t, sess, "More")
	click(t, sess, "Put idle agents to sleep")
	click(t, sess, "2 h")
	if want := []time.Duration{30 * time.Minute, 0, 0, 2 * time.Hour}; !slices.Equal(store.after, want) {
		t.Fatalf("SetSleepAfter was given %v, want %v", store.after, want)
	}
	if got := a.prefs.sleepMinutes(); got != 120 {
		t.Fatalf("%d minutes are kept", got)
	}
}

func TestIdleTimesInChinese(t *testing.T) {
	i18n.Use(i18n.Chinese)
	defer i18n.Use(i18n.English)
	for minutes, want := range map[int]string{0: "关闭", 15: "15 分钟", 60: "1 小时"} {
		if got := sleepLabel(minutes); got != want {
			t.Errorf("%d: %q, want %q", minutes, got, want)
		}
	}
}

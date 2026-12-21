package app

import (
	"testing"
	"time"
)

func TestDaemonIdleTimeoutParsing(t *testing.T) {
	cases := []struct {
		env  string
		want time.Duration
	}{
		{"", 10 * time.Minute},
		{"0", 0},
		{"5", 5 * time.Minute},
		{"0.05", 3 * time.Second},
		{"bogus", 10 * time.Minute},
		{"-3", 10 * time.Minute},
	}
	for _, tc := range cases {
		t.Setenv("SUITEPROJECTS_DAEMON_IDLE_MINUTES", tc.env)
		if got := DaemonIdleTimeout(); got != tc.want {
			t.Errorf("env %q: got %v, want %v", tc.env, got, tc.want)
		}
	}
}

func TestShouldStopForIdle(t *testing.T) {
	now := time.Now()
	last := now.Add(-time.Minute).UnixNano()
	if shouldStopForIdle(last, now, 0) {
		t.Error("idle=0 must never stop")
	}
	if shouldStopForIdle(last, now, 10*time.Minute) {
		t.Error("1m idle < 10m limit must not stop")
	}
	if !shouldStopForIdle(last, now, 30*time.Second) {
		t.Error("1m idle >= 30s limit must stop")
	}
	if shouldStopForIdle(now.UnixNano(), now, time.Second) {
		t.Error("just-active must not stop")
	}
}

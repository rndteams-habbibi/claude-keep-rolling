package rolling

import (
	"testing"
	"time"
)

func TestParseSettingsDelayDefaultsToOneMinute(t *testing.T) {
	settings, err := ParseSettings(nil)
	if err != nil {
		t.Fatal(err)
	}
	lo, hi := settings.DelayBounds("any")
	if lo != time.Minute || hi != time.Minute {
		t.Fatalf("default delay = %s..%s, want 1m..1m", lo, hi)
	}
	if got := settings.PickDelay("any", func(int64) int64 { t.Fatal("no randomness for a fixed delay"); return 0 }); got != time.Minute {
		t.Fatalf("PickDelay = %s", got)
	}
}

func TestParseSettingsDelayRangeAndOverrides(t *testing.T) {
	settings, err := ParseSettings([]byte(`
delay_min_minutes: 1
delay_max_minutes: 10
account_delays:
  acct-a.json: {min: 2, max: 4}
  acct-b.json: {max: 3}
`))
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string][2]time.Duration{
		"other":       {time.Minute, 10 * time.Minute},
		"acct-a.json": {2 * time.Minute, 4 * time.Minute},
		"acct-b.json": {time.Minute, 3 * time.Minute},
	}
	for id, want := range cases {
		lo, hi := settings.DelayBounds(id)
		if lo != want[0] || hi != want[1] {
			t.Errorf("%s: bounds %s..%s, want %s..%s", id, lo, hi, want[0], want[1])
		}
	}
	if got := settings.PickDelay("other", func(n int64) int64 { return 0 }); got != time.Minute {
		t.Errorf("lowest pick = %s, want 1m", got)
	}
	if got := settings.PickDelay("other", func(n int64) int64 { return n - 1 }); got != 10*time.Minute {
		t.Errorf("highest pick = %s, want 10m", got)
	}
	for i := 0; i < 500; i++ {
		got := settings.PickDelay("other", nil)
		if got < time.Minute || got > 10*time.Minute {
			t.Fatalf("random pick %s out of range", got)
		}
	}
}

func TestParseSettingsRejectsBadDelays(t *testing.T) {
	for _, raw := range []string{
		"delay_min_minutes: 5\ndelay_max_minutes: 2\n",
		"delay_min_minutes: -1\n",
		"delay_max_minutes: 500\n",
		"account_delays:\n  a: {min: 999}\n",
	} {
		if _, err := ParseSettings([]byte(raw)); err == nil {
			t.Errorf("expected an error for %q", raw)
		}
	}
}

func TestNextPingUsesDelay(t *testing.T) {
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	reset := at.Add(3 * time.Hour)
	delay := 7*time.Minute + 13*time.Second
	if got := NextPing(Outcome{At: at, OK: true, Limits: fiveHour(reset), Delay: delay}); !got.Equal(reset.Add(delay)) {
		t.Fatalf("NextPing = %s, want %s", got, reset.Add(delay))
	}
	// No reset header: fall back to five hours plus the delay.
	if got := NextPing(Outcome{At: at, OK: true, Delay: delay}); !got.Equal(at.Add(5*time.Hour + delay)) {
		t.Fatalf("NextPing without reset = %s", got)
	}
	// Clock skew still retries shortly.
	if got := NextPing(Outcome{At: at, OK: true, Limits: fiveHour(at.Add(-time.Second)), Delay: delay}); !got.Equal(at.Add(SkewRetry)) {
		t.Fatalf("NextPing on skew = %s", got)
	}
	// Weekly-only accounts are unaffected by the delay.
	weekly := Limits{Weekly: true, WeeklyReset: at.Add(48 * time.Hour)}
	if got := NextPing(Outcome{At: at, OK: true, Limits: weekly, Delay: delay}); !got.Equal(at.Add(48*time.Hour + ResetBuffer)) {
		t.Fatalf("NextPing weekly-only = %s", got)
	}
}

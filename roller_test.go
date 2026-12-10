package main

import (
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/265866/claude-keep-rolling/internal/rolling"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func TestClaimDue(t *testing.T) {
	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	r := newRoller()
	r.states["on-time"] = &accountState{NextPingAt: now}
	r.states["later"] = &accountState{NextPingAt: now.Add(time.Minute)}
	r.states["busy"] = &accountState{Pinging: true}
	r.states["removed"] = &accountState{}
	accounts := []pluginapi.HostAuthFileEntry{
		{ID: "new"},
		{ID: "on-time"},
		{ID: "later"},
		{ID: "busy"},
		{ID: "disabled", Disabled: true},
		{ID: "unselected"},
	}
	settings := rolling.Settings{Accounts: []string{"new", "on-time", "later", "busy", "disabled"}}

	var claimed []string
	for _, account := range r.claimDue(accounts, settings, now) {
		claimed = append(claimed, account.ID)
	}
	if want := []string{"new", "on-time"}; !slices.Equal(claimed, want) {
		t.Fatalf("claimed %v, want %v", claimed, want)
	}
	for _, id := range claimed {
		if !r.states[id].Pinging {
			t.Fatalf("%s should be marked as pinging", id)
		}
	}
	if _, ok := r.states["removed"]; ok {
		t.Fatal("state for a removed account should be dropped")
	}
	if again := r.claimDue(accounts, settings, now); len(again) != 0 {
		t.Fatalf("accounts already pinging were claimed again: %v", again)
	}
}

func TestClaimAllowsOnePingPerAccount(t *testing.T) {
	r := newRoller()
	if !r.claim("a") {
		t.Fatal("first claim should succeed")
	}
	if r.claim("a") {
		t.Fatal("second claim should fail while the first ping runs")
	}
	if !r.claim("b") {
		t.Fatal("another account should not be blocked")
	}
	r.release("a")
	if !r.claim("a") {
		t.Fatal("claim should succeed after release")
	}
}

func TestTruncate(t *testing.T) {
	cases := []struct {
		name  string
		value string
		limit int
		want  string
	}{
		{"short", "  rate limited  ", 20, "rate limited"},
		{"exact", "abcde", 5, "abcde"},
		{"ascii", "abcdef", 5, "abcde..."},
		// "é" is two bytes, so a 5-byte cut lands inside the third one.
		{"multibyte", "ééé", 5, "éé..."},
		{"emoji", "ok 👍👍", 5, "ok ..."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := truncate(tc.value, tc.limit)
			if got != tc.want {
				t.Fatalf("truncate(%q, %d) = %q, want %q", tc.value, tc.limit, got, tc.want)
			}
			if !utf8.ValidString(got) {
				t.Fatalf("truncate(%q, %d) = %q is not valid UTF-8", tc.value, tc.limit, got)
			}
			if len(strings.TrimSuffix(got, "...")) > tc.limit {
				t.Fatalf("truncate(%q, %d) = %q is over the limit", tc.value, tc.limit, got)
			}
		})
	}
}

func TestClaimDueChainedNeedsExplicitOptIn(t *testing.T) {
	now := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	r := newRoller()
	accounts := []pluginapi.HostAuthFileEntry{
		{ID: "local", Provider: "claude"},
		{ID: "phone", Provider: "claude", AccountType: "chained"},
		{ID: "phone-listed", Provider: "claude", AccountType: "chained"},
	}
	settings := rolling.Settings{SelectAll: true, Accounts: []string{"phone-listed"}}
	var claimed []string
	for _, account := range r.claimDue(accounts, settings, now) {
		claimed = append(claimed, account.ID)
	}
	if want := []string{"local", "phone-listed"}; !slices.Equal(claimed, want) {
		t.Fatalf("claimed %v, want %v", claimed, want)
	}
}

func TestAccountKinds(t *testing.T) {
	cases := []struct {
		entry          pluginapi.HostAuthFileEntry
		oauth, chained bool
	}{
		{pluginapi.HostAuthFileEntry{Provider: "claude"}, true, false},
		{pluginapi.HostAuthFileEntry{Provider: "claude", AccountType: "oauth"}, true, false},
		{pluginapi.HostAuthFileEntry{Provider: "claude", AccountType: "api_key"}, false, false},
		{pluginapi.HostAuthFileEntry{Provider: "claude", AccountType: "chained"}, false, true},
		{pluginapi.HostAuthFileEntry{Type: "codex", AccountType: "chained"}, false, true},
	}
	for _, tc := range cases {
		if got := isClaudeOAuth(tc.entry); got != tc.oauth {
			t.Errorf("isClaudeOAuth(%+v) = %v", tc.entry, got)
		}
		if got := isChained(tc.entry); got != tc.chained {
			t.Errorf("isChained(%+v) = %v", tc.entry, got)
		}
	}
	if name := accountName(pluginapi.HostAuthFileEntry{ID: "claude:apikey:x", BaseURL: "http://phone:8317"}); name != "http://phone:8317" {
		t.Errorf("chained account without email should show its proxy, got %q", name)
	}
}

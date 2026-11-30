package announce

import (
	"strings"
	"testing"
	"time"
)

const token = "8f3a5c1d9b7e2f4a6c8d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b"

// The topic must be stable for the same token (or every disconnect would need
// a new QR) and unusable as a hint for anyone who does not have the token.
func TestTopicDerivation(t *testing.T) {
	a := Topic(token)
	if a != Topic(token) {
		t.Fatal("topic must be deterministic")
	}
	if !strings.HasPrefix(a, TopicPrefix) {
		t.Fatalf("topic %q missing prefix", a)
	}
	if strings.Contains(a, token[:8]) {
		t.Fatalf("topic %q leaks the token", a)
	}
	if Topic("other") == a {
		t.Fatal("different tokens must give different topics")
	}
	if Topic("") != "" {
		t.Fatal("empty token must give an empty topic")
	}
	for _, r := range a {
		ok := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-'
		if !ok {
			t.Fatalf("topic %q has a char ntfy may reject: %q", a, r)
		}
	}
}

func TestSignVerify(t *testing.T) {
	now := time.Date(2025, 1, 14, 20, 31, 7, 0, time.UTC)
	p := New(token, "a3f1c9d2", "https://calm-fox.trycloudflare.com", now)
	if !Verify(token, p) {
		t.Fatal("a payload must verify with its own token")
	}
	if p.TS != "2025-01-14T20:31:07Z" {
		t.Fatalf("ts = %q", p.TS)
	}
	if len(p.Sig) != 32 {
		t.Fatalf("sig length = %d, want 32", len(p.Sig))
	}

	// Anything a hijacker could change must break the signature.
	tampered := p
	tampered.URL = "https://evil.example.com"
	if Verify(token, tampered) {
		t.Fatal("a swapped URL must not verify")
	}
	other := p
	other.TS = "2026-01-14T20:31:07Z"
	if Verify(token, other) {
		t.Fatal("a swapped timestamp must not verify")
	}
	if Verify("wrong-token", p) {
		t.Fatal("another token must not verify")
	}
}

func TestPayloadRoundTrip(t *testing.T) {
	p := New(token, "a3f1c9d2", "https://x.trycloudflare.com", time.Now())
	raw, err := p.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, `"v":1`) {
		t.Fatalf("payload missing version: %s", raw)
	}
}

// A pair of phones is out of scope, but two PCs announce on different topics,
// so one PC's tunnel must not be visible to the other's phone.
func TestTopicsAreIndependentPerServer(t *testing.T) {
	if Topic("token-a") == Topic("token-b") {
		t.Fatal("distinct tokens collided")
	}
}

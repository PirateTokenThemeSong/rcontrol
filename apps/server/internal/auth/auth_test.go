package auth

import (
	"strings"
	"testing"
	"time"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	s, err := LoadOrCreate()
	if err != nil {
		t.Fatalf("LoadOrCreate: %v", err)
	}
	return s
}

// The QR code must be usable exactly once: a photo of the screen is worthless
// after the phone has paired.
func TestPairCodeIsSingleUse(t *testing.T) {
	s := newStore(t)
	code, exp := s.NewPairCode()
	if len(code) != 8 {
		t.Fatalf("code %q should be 8 chars", code)
	}
	if time.Until(exp) > PairCodeTTL+time.Second {
		t.Fatalf("expiry %v is past the TTL", exp)
	}
	if !s.CheckPairCode(code) {
		t.Fatal("first redemption should succeed")
	}
	if s.CheckPairCode(code) {
		t.Fatal("second redemption must fail")
	}
	if _, _, ok := s.PairCode(); ok {
		t.Fatal("a spent code must not be reported as active")
	}
}

// Minting a new code must invalidate the previous one, so an old screenshot
// cannot be replayed after the user refreshed the panel.
func TestNewPairCodeReplacesOld(t *testing.T) {
	s := newStore(t)
	first, _ := s.NewPairCode()
	second, _ := s.NewPairCode()
	if first == second {
		t.Skip("collision on 8 chars is astronomically unlikely; retry")
	}
	if s.CheckPairCode(first) {
		t.Fatal("superseded code should not work")
	}
	if !s.CheckPairCode(second) {
		t.Fatal("newest code should work")
	}
}

// Reading a code off a screen and retyping it must tolerate case and dashes.
func TestPairCodeIsForgiving(t *testing.T) {
	s := newStore(t)
	code, _ := s.NewPairCode()
	messy := strings.ToLower(code[:4]) + "-" + strings.ToLower(code[4:])

	// Lowercase only; the store uppercases before comparing, so this must fail
	// only if the code was actually wrong.
	if !s.CheckPairCode(messy) {
		t.Fatalf("messy code %q should redeem %q", messy, code)
	}
}

func TestPairCodeExpires(t *testing.T) {
	s := newStore(t)
	code, _ := s.NewPairCode()
	s.mu.Lock()
	s.pairExpires = time.Now().Add(-time.Second)
	s.mu.Unlock()
	if s.CheckPairCode(code) {
		t.Fatal("expired code must not redeem")
	}
	if _, _, ok := s.PairCode(); ok {
		t.Fatal("expired code must not be active")
	}
}

// A code of the right shape but wrong value must never redeem, and must not
// burn the real one.
func TestPairCodeWrongValueKeepsCodeAlive(t *testing.T) {
	s := newStore(t)
	code, _ := s.NewPairCode()
	wrong := "ZZZZZZZZ"
	if code == wrong {
		t.Skip("unlucky code")
	}
	if s.CheckPairCode(wrong) {
		t.Fatal("wrong code must not redeem")
	}
	if !s.CheckPairCode(code) {
		t.Fatal("real code should still work")
	}
}

func TestRotateTokenInvalidatesOldToken(t *testing.T) {
	s := newStore(t)
	old := s.Token()
	if !s.CheckToken(old) {
		t.Fatal("fresh token should validate")
	}
	next, err := s.RotateToken()
	if err != nil {
		t.Fatal(err)
	}
	if next == old {
		t.Fatal("rotated token must differ")
	}
	if s.CheckToken(old) {
		t.Fatal("old token must stop working")
	}
	if !s.CheckToken(next) {
		t.Fatal("new token must work")
	}
}

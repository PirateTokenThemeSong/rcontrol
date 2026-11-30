package pairlink

import (
	"net/url"
	"strings"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	in := Link{
		LAN:    "http://192.168.1.20:7945",
		Remote: "https://calm-fox-rapid.trycloudflare.com",
		Code:   "ABCD2345",
		Name:   "DESKTOP-RICKY",
		ID:     "a3f1c9d2",
	}
	raw := in.String()
	out, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse(%q): %v", raw, err)
	}
	if out.LAN != in.LAN || out.Remote != in.Remote || out.Code != in.Code {
		t.Fatalf("round trip mismatch: %+v", out)
	}
	if out.Name != in.Name || out.ID != in.ID || out.Version != Version {
		t.Fatalf("round trip mismatch: %+v", out)
	}
}

// The QR content must be byte-stable for identical inputs, otherwise every
// refresh would produce a different-looking code.
func TestStableString(t *testing.T) {
	l := Link{LAN: "http://10.0.0.5:7945", Code: "ZZZZ3333", Name: "pc", ID: "id"}
	if l.String() != l.String() {
		t.Fatal("link string is not deterministic")
	}
	if !strings.HasPrefix(l.String(), "rcontrol://pair?") {
		t.Fatalf("unexpected scheme: %s", l.String())
	}
}

func TestParseAcceptsPlainAddresses(t *testing.T) {
	for _, raw := range []string{"192.168.1.5:7945", "http://192.168.1.5:7945", "https://pc.example.com/"} {
		l, err := Parse(raw)
		if err != nil {
			t.Fatalf("Parse(%q): %v", raw, err)
		}
		if len(l.Endpoints()) != 1 {
			t.Fatalf("Parse(%q) endpoints = %v", raw, l.Endpoints())
		}
	}
}

func TestEndpointsLANFirst(t *testing.T) {
	l := Link{LAN: "http://192.168.1.20:7945", Remote: "https://x.trycloudflare.com"}
	got := l.Endpoints()
	if len(got) != 2 || got[0] != l.LAN || got[1] != l.Remote {
		t.Fatalf("endpoints = %v", got)
	}
}

// A phone that scans a QR from a newer PC build should say so, not misbehave.
func TestParseRejectsFutureVersion(t *testing.T) {
	link := Link{LAN: "http://192.168.1.20:7945", Code: "ABCD2345", Version: 99}
	if _, err := Parse(link.String()); err == nil {
		t.Fatal("expected an error for a future version")
	}
}

func TestParseRejectsJunk(t *testing.T) {
	for _, raw := range []string{"", "rcontrol://pair?v=1", "https://"} {
		if _, err := Parse(raw); err == nil {
			t.Fatalf("Parse(%q) should fail", raw)
		}
	}
}

// Query parameters must survive hosts and codes containing reserved chars.
func TestEscaping(t *testing.T) {
	l := Link{LAN: "http://192.168.1.20:7945", Name: "Riccardo's PC", Code: "AB CD"}
	out, err := Parse(l.String())
	if err != nil {
		t.Fatal(err)
	}
	if out.Name != l.Name || out.Code != l.Code {
		t.Fatalf("escaping broke: %+v", out)
	}
	if _, err := url.Parse(out.LAN); err != nil {
		t.Fatalf("LAN not a URL: %v", err)
	}
}

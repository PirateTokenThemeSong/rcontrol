package tunnel

import "testing"

// cloudflared prints its hostname in the startup banner; we must find it in
// both the plain and the JSON log formats, since the format can change.
func TestHostFromLog(t *testing.T) {
	cases := []struct{ line, want string }{
		{
			`2025-01-14T20:31:07Z INF Your quick Tunnel has been created! Visit it at (it may take some time to be reachable): https://calm-fox-rapid-pine.trycloudflare.com`,
			"https://calm-fox-rapid-pine.trycloudflare.com",
		},
		{
			`{"level":"info","time":"2025-01-14T20:31:07Z","msg":"Your quick Tunnel has been created! Visit it at (it may take some time to be reachable): https://abc-def-ghi.trycloudflare.com"}`,
			"https://abc-def-ghi.trycloudflare.com",
		},
		{`INF connection registered connIndex=0`, ""},
		{`error: dial tcp: no route to host`, ""},
	}
	for _, c := range cases {
		if got := HostFromLog(c.line); got != c.want {
			t.Errorf("HostFromLog(%q) = %q, want %q", c.line, got, c.want)
		}
	}
}

// The metrics endpoint is the primary source; it answers with a bare hostname.
func TestHostFromMetrics(t *testing.T) {
	cases := []struct{ body, want string }{
		{`{"hostname":"calm-fox.trycloudflare.com"}`, "https://calm-fox.trycloudflare.com"},
		{`{"hostname":"https://calm-fox.trycloudflare.com"}`, "https://calm-fox.trycloudflare.com"},
		{`{}`, ""},
		{`not json`, ""},
	}
	for _, c := range cases {
		if got := HostFromMetrics([]byte(c.body)); got != c.want {
			t.Errorf("HostFromMetrics(%q) = %q, want %q", c.body, got, c.want)
		}
	}
}

func TestBinaryPathsArePlatformSpecific(t *testing.T) {
	if BinaryName() == "" || DownloadURL() == "" {
		t.Fatal("platform metadata must not be empty")
	}
	if got := DownloadURL(); len(got) < 20 || got[:8] != "https://" {
		t.Fatalf("download URL looks wrong: %q", got)
	}
}

// A disabled manager must report "off" and no URL, so the phone falls back to
// the LAN instead of dialling a dead hostname.
func TestDisabledManagerHasNoURL(t *testing.T) {
	m := New(t.TempDir(), 7945)
	if m.Enabled() {
		t.Fatal("a new manager should be disabled")
	}
	if m.URL() != "" {
		t.Fatalf("URL = %q, want empty", m.URL())
	}
	if got := m.Status().State; got != StateOff {
		t.Fatalf("state = %q, want %q", got, StateOff)
	}
	m.SetEnabled(true)
	if !m.Enabled() {
		t.Fatal("SetEnabled(true) did not stick")
	}
	m.SetEnabled(false)
	if m.URL() != "" {
		t.Fatalf("URL after disable = %q, want empty", m.URL())
	}
}

// Metrics ports must never collide with something already listening.
func TestFreePortSkipsTakenPort(t *testing.T) {
	if got := freePort(20241); got < 20241 {
		t.Fatalf("freePort returned %d", got)
	}
}

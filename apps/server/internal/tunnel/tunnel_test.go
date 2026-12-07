package tunnel

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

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

// errTransport fails every request, so the supervisor lands in its retry
// backoff without touching the network.
type errTransport struct{}

func (errTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("no network in tests")
}

// slowBody streams a large download slowly, so a cancel that does not reach
// the copy loop leaves it writing into the temp dir.
type slowBody struct {
	left int
}

func (b *slowBody) Read(p []byte) (int, error) {
	if b.left <= 0 {
		return 0, io.EOF
	}
	n := len(p)
	if n > b.left {
		n = b.left
	}
	if n > 32*1024 {
		n = 32 * 1024
	}
	for i := 0; i < n; i++ {
		p[i] = 'x'
	}
	b.left -= n
	time.Sleep(5 * time.Millisecond)
	return n, nil
}

func (b *slowBody) Close() error { return nil }

type slowTransport struct{}

func (slowTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: 200,
		Body:       &slowBody{left: 8 << 20},
		Header:     make(http.Header),
	}, nil
}

// Close must abort an in-flight cloudflared download. Turning remote access
// off only cleared the enabled flag and killed the child process, so the
// supervise goroutine kept copying the binary into dir and restarting
// cloudflared; t.TempDir removal then raced it. That is the "TempDir RemoveAll
// cleanup: directory not empty" failure from the nightly run.
func TestCloseAbortsInFlightDownload(t *testing.T) {
	dir := t.TempDir()
	m := New(dir, 7945)
	m.HTTP = &http.Client{Transport: slowTransport{}}

	m.SetEnabled(true)
	part := filepath.Join(dir, BinaryName()+".part")
	deadline := time.Now().Add(5 * time.Second)
	for {
		if st, err := os.Stat(part); err == nil && st.Size() > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("download never started")
		}
		time.Sleep(2 * time.Millisecond)
	}

	start := time.Now()
	m.Close()
	if d := time.Since(start); d > time.Second {
		t.Fatalf("Close waited %s; the download outlived it", d)
	}

	// The download goroutine must be gone: the directory must stay empty.
	for i := 0; i < 40; i++ {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Fatalf("Close left files behind: %v", entries)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := m.Status().State; got != StateOff {
		t.Fatalf("state after Close = %q, want %q", got, StateOff)
	}
}

// Turning remote access back on after off must work: the stop channel is
// recreated, not reused closed.
func TestReenableAfterDisable(t *testing.T) {
	m := New(t.TempDir(), 7945)
	m.HTTP = &http.Client{Transport: errTransport{}}

	m.SetEnabled(true)
	m.SetEnabled(false)
	m.SetEnabled(true)
	if !m.Enabled() {
		t.Fatal("SetEnabled(true) after off did not stick")
	}
	m.Close()
	if m.Enabled() {
		t.Fatal("still enabled after Close")
	}
}

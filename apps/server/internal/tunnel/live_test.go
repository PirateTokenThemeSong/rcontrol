package tunnel

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"rcontrol-server/internal/announce"
)

// These tests talk to the real internet: they download cloudflared and open a
// quick tunnel, then publish to ntfy.sh. They are opt-in so the normal suite
// stays offline and fast.
//
//	RC_LIVE=1 go test ./internal/tunnel -run Live -v -timeout 5m

func skipUnlessLive(t *testing.T) {
	t.Helper()
	if os.Getenv("RC_LIVE") == "" {
		t.Skip("set RC_LIVE=1 to run live network tests")
	}
}

// The whole remote-access feature rests on one assumption: cloudflared gets a
// public hostname and we can read it. Verify that end to end.
func TestLiveQuickTunnel(t *testing.T) {
	skipUnlessLive(t)

	// A stand-in for the real server.
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			_, _ = io.WriteString(w, `{"ok":true,"version":1,"name":"live-test"}`)
			return
		}
		http.NotFound(w, r)
	}))
	defer origin.Close()

	_, portStr, err := net.SplitHostPort(origin.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	var port int
	_, _ = fmt.Sscanf(portStr, "%d", &port)

	m := New(t.TempDir(), port)
	m.Logf = t.Logf
	m.SetEnabled(true)
	defer m.Close()

	deadline := time.After(3 * time.Minute)
	var publicURL string
	for publicURL == "" {
		select {
		case u := <-m.Updates():
			if u != "" {
				publicURL = u
			}
		case <-deadline:
			t.Fatalf("no tunnel URL; status = %+v", m.Status())
		}
	}
	t.Logf("public URL: %s", publicURL)

	client := &http.Client{Timeout: 20 * time.Second}
	// Cloudflare needs a moment to route the hostname.
	var body []byte
	for attempt := 0; attempt < 20; attempt++ {
		resp, err := client.Get(publicURL + "/health")
		if err == nil {
			body, _ = io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode == 200 {
				break
			}
		}
		time.Sleep(3 * time.Second)
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("tunnel did not reach the origin: %v (%q)", err, string(body))
	}
	if payload["ok"] != true {
		t.Fatalf("unexpected health payload: %v", payload)
	}
	if got := m.URL(); got != publicURL {
		t.Fatalf("URL() = %q, want %q", got, publicURL)
	}
}

// ntfy must accept our message, keep it cached, and give it back in the shape
// the phone parses.
func TestLiveAnnounceRoundTrip(t *testing.T) {
	skipUnlessLive(t)

	token := fmt.Sprintf("live-test-%d", time.Now().UnixNano())
	pub := announce.NewPublisher("")
	p := announce.New(token, "liveid01", "https://live-test.trycloudflare.com", time.Now())
	msg, err := p.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	topic := announce.Topic(token)
	if err := pub.Publish(topic, msg); err != nil {
		t.Fatalf("publish: %v", err)
	}

	// Read back exactly like the phone does. Polling right after publishing can
	// come back empty while ntfy propagates the message, so allow a few tries.
	url := "https://ntfy.sh/" + topic + "/json?poll=1&since=all"
	client := &http.Client{Timeout: 20 * time.Second}
	var raw []byte
	for attempt := 0; attempt < 6 && len(raw) == 0; attempt++ {
		if attempt > 0 {
			time.Sleep(2 * time.Second)
		}
		resp, err := client.Get(url)
		if err != nil {
			continue
		}
		raw, _ = io.ReadAll(resp.Body)
		resp.Body.Close()
	}
	t.Logf("channel: %s", raw)

	found := false
	for _, line := range splitLines(string(raw)) {
		var ev struct {
			Event   string `json:"event"`
			Message string `json:"message"`
			Time    int64  `json:"time"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil || ev.Event != "message" {
			continue
		}
		var got announce.Payload
		if err := json.Unmarshal([]byte(ev.Message), &got); err != nil {
			continue
		}
		if announce.Verify(token, got) && got.ID == "liveid01" {
			found = true
		}
	}
	if !found {
		t.Fatalf("announcement did not come back verifiable; body = %s", raw)
	}
}

func splitLines(s string) []string {
	var out []string
	cur := ""
	for _, r := range s {
		if r == '\n' {
			if cur != "" {
				out = append(out, cur)
			}
			cur = ""
			continue
		}
		cur += string(r)
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

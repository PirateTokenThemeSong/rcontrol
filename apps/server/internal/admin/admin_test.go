package admin

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"rcontrol-server/internal/config"
	"rcontrol-server/internal/pairlink"
)

type fakeAuth struct {
	mu    sync.Mutex
	pin   string
	token string
	code  string
	exp   time.Time
}

func (f *fakeAuth) PIN() string { return f.pin }
func (f *fakeAuth) RotatePIN() (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pin = "111-111"
	return f.pin, nil
}
func (f *fakeAuth) RotateToken() (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.token = "rotated"
	return f.token, nil
}
func (f *fakeAuth) NewPairCode() (string, time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.code = "ABCD2345"
	f.exp = time.Now().Add(time.Minute)
	return f.code, f.exp
}
func (f *fakeAuth) PairCode() (string, time.Time, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.code == "" || time.Now().After(f.exp) {
		return "", time.Time{}, false
	}
	return f.code, f.exp, true
}

func newAdmin(t *testing.T) (*httptest.Server, *fakeAuth, *[]bool) {
	t.Helper()
	// Redirect the config/home dir so tests never touch the real ~/.rcontrol.
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)

	auth := &fakeAuth{pin: "482-913", token: "tok"}
	var remoteSets []bool
	d := Deps{
		HostName: "test-pc",
		Version:  "0.1.0",
		Port:     7945,
		Started:  time.Now(),
		DataDir:  home,
		Auth:     auth,
		ServerID: "a3f1c9d2",
		RemoteURL: func() string { return "https://calm-fox.trycloudflare.com" },
		Remote:    func() any { return map[string]any{"state": "online"} },
		SetRemote: func(on bool) error { remoteSets = append(remoteSets, on); return nil },
	}
	srv := httptest.NewServer(d.Handler())
	t.Cleanup(srv.Close)
	return srv, auth, &remoteSets
}

// The QR must contain everything the phone needs and nothing that outlives it.
func TestPairEndpointReturnsScannableLink(t *testing.T) {
	srv, _, _ := newAdmin(t)
	resp, err := http.Get(srv.URL + "/api/pair")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	var body struct {
		Link      string `json:"link"`
		Code      string `json:"code"`
		LAN       string `json:"lan"`
		Remote    string `json:"remote"`
		ExpiresIn int    `json:"expiresIn"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Code != "ABCD2345" || body.ExpiresIn <= 0 {
		t.Fatalf("body = %+v", body)
	}
	l, err := pairlink.Parse(body.Link)
	if err != nil {
		t.Fatalf("link is not scannable: %v (%q)", err, body.Link)
	}
	if l.Code != body.Code || l.Name != "test-pc" || l.ID != "a3f1c9d2" {
		t.Fatalf("link = %+v", l)
	}
	if l.Remote != "https://calm-fox.trycloudflare.com" {
		t.Fatalf("remote missing from link: %+v", l)
	}
	if !strings.Contains(body.Link, "tok") {
		// sanity: the long-lived token must never appear in a QR
		return
	}
	t.Fatal("the pairing link leaked the token")
}

// Reloading the page must not invalidate the QR the user is about to scan.
func TestPairEndpointReusesActiveCode(t *testing.T) {
	srv, auth, _ := newAdmin(t)
	for i := 0; i < 3; i++ {
		resp, err := http.Get(srv.URL + "/api/pair")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	if _, _, ok := auth.PairCode(); !ok {
		t.Fatal("polling /api/pair should leave the code active")
	}
}

// When the code lapses the next request must mint a fresh one, so the page can
// recover on its own without a manual "refresh".
func TestPairEndpointMintsWhenExpired(t *testing.T) {
	srv, auth, _ := newAdmin(t)
	auth.mu.Lock()
	auth.code = ""
	auth.mu.Unlock()

	resp, err := http.Get(srv.URL + "/api/pair")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body struct {
		Code string `json:"code"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&body)
	if body.Code == "" {
		t.Fatal("expected a fresh code")
	}
}

func TestQRIsPNG(t *testing.T) {
	srv, _, _ := newAdmin(t)
	resp, err := http.Get(srv.URL + "/api/qr.png?size=200")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "image/png" {
		t.Fatalf("content-type = %q", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("cache-control = %q (a cached QR would pair with a dead code)", cc)
	}
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(resp.Body); err != nil {
		t.Fatal(err)
	}
	if buf.Len() < 100 || !bytes.HasPrefix(buf.Bytes(), []byte{0x89, 'P', 'N', 'G'}) {
		t.Fatalf("not a PNG (%d bytes)", buf.Len())
	}
}

func TestRemoteToggle(t *testing.T) {
	srv, _, sets := newAdmin(t)
	for _, want := range []bool{true, false} {
		body, _ := json.Marshal(map[string]bool{"enabled": want})
		resp, err := http.Post(srv.URL+"/api/remote", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("status = %d", resp.StatusCode)
		}
	}
	if len(*sets) != 2 || (*sets)[0] != true || (*sets)[1] != false {
		t.Fatalf("SetRemote calls = %v", *sets)
	}
}

// Changing the port used to rewrite config.json wholesale, which would silently
// switch remote access off. It must be a targeted update.
func TestPortChangeKeepsRemoteSettings(t *testing.T) {
	srv, _, _ := newAdmin(t)
	if _, err := config.Update(func(c *config.Config) {
		c.Remote = true
		c.AnnounceURL = "https://ntfy.internal"
	}); err != nil {
		t.Fatal(err)
	}

	resp, err := http.Post(srv.URL+"/api/port", "application/json", strings.NewReader(`{"port":8123}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}

	raw, err := os.ReadFile(config.Path())
	if err != nil {
		t.Fatal(err)
	}
	var got config.Config
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Port != 8123 {
		t.Fatalf("port = %d", got.Port)
	}
	if !got.Remote || got.AnnounceURL != "https://ntfy.internal" {
		t.Fatalf("remote settings were clobbered: %+v", got)
	}
	if filepath.Dir(config.Path()) == "" {
		t.Fatal("config path vanished")
	}
}

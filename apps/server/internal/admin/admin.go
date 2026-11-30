// Package admin serves the local settings UI (loopback only) that the tray
// icon opens in the browser.
package admin

import (
	"embed"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"
	"rcontrol-server/internal/config"
	"rcontrol-server/internal/pairlink"
)

//go:embed index.html
var assets embed.FS

//go:embed lang/*.json
var langs embed.FS

// Auth is the credential store.
type Auth interface {
	PIN() string
	RotatePIN() (string, error)
	RotateToken() (string, error)
	NewPairCode() (string, time.Time)
	PairCode() (string, time.Time, bool)
}

// Startup controls the login entry.
type Startup interface {
	Enabled() bool
	Set(bool) error
}

// Deps is what the settings UI can read and change.
type Deps struct {
	HostName   string
	Version    string
	Port       int
	Started    time.Time
	DataDir    string
	Auth       Auth
	Helper     func() bool
	Startup    Startup
	Quit       func()
	Restart    func() error
	OpenFolder func()
	// Remote reports tunnel status for the settings page (nil = feature off).
	Remote func() any
	// RemoteURL is the current public URL, or "".
	RemoteURL func() string
	// SetRemote persists and applies the remote-access switch.
	SetRemote func(bool) error
	// ServerID identifies this PC inside the pairing QR.
	ServerID string
}

// Serve starts the settings server on addr (loopback only).
func Serve(addr string, d Deps) (*http.Server, error) {
	srv := &http.Server{Addr: addr, Handler: d.Handler()}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	go func() { _ = srv.Serve(ln) }()
	return srv, nil
}

// Handler builds the settings-page routes. Split from Serve so tests can drive
// it with httptest instead of binding a real port.
func (d Deps) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		b, err := assets.ReadFile("index.html")
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(b)
	})
	mux.HandleFunc("/api/i18n", func(w http.ResponseWriter, r *http.Request) {
		lang := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("lang")))
		if len(lang) != 2 {
			lang = "en"
		}
		for _, c := range lang {
			if c < 'a' || c > 'z' {
				lang = "en"
				break
			}
		}
		b, err := langs.ReadFile("lang/" + lang + ".json")
		if err != nil {
			b, err = langs.ReadFile("lang/en.json")
		}
		if err != nil {
			jsonOut(w, 500, map[string]any{"error": "no language files"})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "max-age=3600")
		_, _ = w.Write(b)
	})

	mux.HandleFunc("/api/state", func(w http.ResponseWriter, r *http.Request) {
		jsonOut(w, 200, d.state())
	})
	mux.HandleFunc("/api/pin", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			jsonOut(w, 405, map[string]any{"error": "POST only"})
			return
		}
		pin, err := d.Auth.RotatePIN()
		if err != nil {
			jsonOut(w, 500, map[string]any{"error": err.Error()})
			return
		}
		jsonOut(w, 200, map[string]any{"pin": pin})
	})
	mux.HandleFunc("/api/paircode", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			jsonOut(w, 405, map[string]any{"error": "POST only"})
			return
		}
		code, exp := d.Auth.NewPairCode()
		jsonOut(w, 200, map[string]any{
			"code":      code,
			"expiresAt": exp.UTC().Format(time.RFC3339),
			"expiresIn": int(time.Until(exp).Seconds()),
		})
	})
	mux.HandleFunc("/api/unpair", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			jsonOut(w, 405, map[string]any{"error": "POST only"})
			return
		}
		if _, err := d.Auth.RotateToken(); err != nil {
			jsonOut(w, 500, map[string]any{"error": err.Error()})
			return
		}
		jsonOut(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/startup", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			jsonOut(w, 405, map[string]any{"error": "POST only"})
			return
		}
		var body struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			jsonOut(w, 400, map[string]any{"error": "bad request"})
			return
		}
		if err := d.Startup.Set(body.Enabled); err != nil {
			jsonOut(w, 500, map[string]any{"error": err.Error()})
			return
		}
		jsonOut(w, 200, map[string]any{"ok": true, "enabled": d.Startup.Enabled()})
	})
	mux.HandleFunc("/api/port", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			jsonOut(w, 405, map[string]any{"error": "POST only"})
			return
		}
		var body struct {
			Port int `json:"port"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Port < 1 || body.Port > 65535 {
			jsonOut(w, 400, map[string]any{"error": "invalid port"})
			return
		}
		// Update, not Save: the remote-access flags must survive a port change.
		if _, err := config.Update(func(c *config.Config) { c.Port = body.Port }); err != nil {
			jsonOut(w, 500, map[string]any{"error": err.Error()})
			return
		}
		jsonOut(w, 200, map[string]any{"ok": true})
	})

	mux.HandleFunc("/api/pair", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			jsonOut(w, 405, map[string]any{"error": "GET only"})
			return
		}
		l, expiresIn := d.pairInfo()
		jsonOut(w, 200, map[string]any{
			"link":      l.String(),
			"code":      l.Code,
			"lan":       l.LAN,
			"remote":    l.Remote,
			"expiresIn": expiresIn,
		})
	})

	// /api/qr.png renders the current pairing link. Fetching it reuses the
	// active code (and mints one when there is none), so the page can simply
	// reload the image when the countdown runs out.
	mux.HandleFunc("/api/qr.png", func(w http.ResponseWriter, r *http.Request) {
		l, _ := d.pairInfo()
		size := 320
		if raw := r.URL.Query().Get("size"); raw != "" {
			if n, err := strconv.Atoi(raw); err == nil && n >= 120 && n <= 1024 {
				size = n
			}
		}
		png, err := qrcode.Encode(l.String(), qrcode.Medium, size)
		if err != nil {
			jsonOut(w, 500, map[string]any{"error": err.Error()})
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(png)
	})

	mux.HandleFunc("/api/remote", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || d.SetRemote == nil {
			jsonOut(w, 405, map[string]any{"error": "not available"})
			return
		}
		var body struct {
			Enabled bool `json:"enabled"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			jsonOut(w, 400, map[string]any{"error": "bad request"})
			return
		}
		if err := d.SetRemote(body.Enabled); err != nil {
			jsonOut(w, 500, map[string]any{"error": err.Error()})
			return
		}
		jsonOut(w, 200, map[string]any{"ok": true, "enabled": body.Enabled})
	})
	mux.HandleFunc("/api/restart", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || d.Restart == nil {
			jsonOut(w, 405, map[string]any{"error": "not available"})
			return
		}
		if err := d.Restart(); err != nil {
			jsonOut(w, 500, map[string]any{"error": err.Error()})
			return
		}
		jsonOut(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/open", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || d.OpenFolder == nil {
			jsonOut(w, 405, map[string]any{"error": "not available"})
			return
		}
		d.OpenFolder()
		jsonOut(w, 200, map[string]any{"ok": true})
	})
	mux.HandleFunc("/api/quit", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || d.Quit == nil {
			jsonOut(w, 405, map[string]any{"error": "not available"})
			return
		}
		jsonOut(w, 200, map[string]any{"ok": true})
		go func() {
			time.Sleep(150 * time.Millisecond)
			d.Quit()
		}()
	})

	return mux
}

func (d Deps) state() map[string]any {
	s := map[string]any{
		"host":    d.HostName,
		"version": d.Version,
		"port":    d.Port,
		"uptimeSeconds": int64(time.Since(d.Started).Seconds()),
		"pin":       d.Auth.PIN(),
		"startup":   d.Startup != nil && d.Startup.Enabled(),
		"dataDir":   d.DataDir,
		"helper":    d.Helper != nil && d.Helper(),
		"addresses": addresses(),
	}
	if code, exp, ok := d.Auth.PairCode(); ok {
		s["pairCode"] = code
		s["pairCodeExpiresIn"] = int(time.Until(exp).Seconds())
	}
	if d.Remote != nil {
		if st := d.Remote(); st != nil {
			s["remote"] = st
		}
	}
	return s
}

// pairInfo builds the QR payload, minting a pairing code when the current one
// is missing or expired. LAN address goes first so the phone prefers the
// direct path.
func (d Deps) pairInfo() (pairlink.Link, int) {
	code, exp, ok := d.Auth.PairCode()
	if !ok {
		code, exp = d.Auth.NewPairCode()
	}
	lan := ""
	for _, a := range addresses() {
		if a.Kind == "lan" {
			lan = "http://" + net.JoinHostPort(a.IP, strconv.Itoa(d.Port))
			break
		}
	}
	remote := ""
	if d.RemoteURL != nil {
		remote = d.RemoteURL()
	}
	l := pairlink.Link{
		Version: pairlink.Version,
		LAN:     lan,
		Remote:  remote,
		Code:    code,
		Name:    d.HostName,
		ID:      d.ServerID,
	}
	return l, int(time.Until(exp).Seconds())
}

// Addr is one IPv4 address the server can be reached on.
type Addr struct {
	Name string `json:"name"`
	IP   string `json:"ip"`
	Kind string `json:"kind"`
}

// addresses lists every non-loopback IPv4 interface, LAN first.
func addresses() []Addr {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var lan, tailscale, other []Addr
	for _, i := range ifaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.To4() == nil {
				continue
			}
			entry := Addr{Name: i.Name, IP: ip.String(), Kind: "other"}
			switch {
			case ip[12] == 100 && ip[13] >= 64 && ip[13] <= 127:
				entry.Kind = "tailscale"
				tailscale = append(tailscale, entry)
			case ip.IsPrivate():
				entry.Kind = "lan"
				lan = append(lan, entry)
			default:
				other = append(other, entry)
			}
		}
	}
	return append(append(lan, tailscale...), other...)
}

func jsonOut(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

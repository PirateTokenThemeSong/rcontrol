// Package tunnel supervises a cloudflared "quick tunnel" so the phone can
// reach this PC from outside the LAN without a domain, an account, or port
// forwarding.
//
// A quick tunnel gets a random https://<words>.trycloudflare.com hostname with
// no Cloudflare account, which is what makes remote access zero-setup. The
// catch is that the hostname changes every time cloudflared starts, which is
// why internal/announce publishes it to a channel the phone can read.
package tunnel

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

// State is the lifecycle position of the tunnel process.
type State string

const (
	StateOff      State = "off"      // user disabled remote access
	StatePreparing State = "preparing" // fetching cloudflared
	StateStarting State = "starting"  // process up, waiting for a hostname
	StateOnline   State = "online"    // public URL known
	StateError    State = "error"     // retrying after a failure
)

// Status is a snapshot for the settings page.
type Status struct {
	State  State  `json:"state"`
	URL    string `json:"url,omitempty"`
	Detail string `json:"detail,omitempty"`
	// Binary is the resolved cloudflared path once it exists.
	Binary string `json:"binary,omitempty"`
}

const (
	// defaultMetrics is the loopback port cloudflared reports itself on.
	defaultMetrics = 20241
	// urlWait is how long cloudflared gets to come up before we retry.
	urlWait = 90 * time.Second
	// firstBackoff/lastBackoff bound the restart delay.
	firstBackoff = 5 * time.Second
	lastBackoff  = 2 * time.Minute
)

// hostPattern catches the hostname in cloudflared's startup banner. Matched
// against raw log lines, so it works with both text and JSON log formats.
var hostPattern = regexp.MustCompile(`https://([a-z0-9-]+\.trycloudflare\.com)`)

// Manager owns at most one cloudflared process and restarts it forever.
type Manager struct {
	dir     string // where the cloudflared binary lives
	port    int    // local HTTP+WS port to expose
	metrics int    // loopback metrics port

	// HTTP fetches the binary; overridable in tests.
	HTTP *http.Client
	// Logf receives human-readable progress notes (may be nil).
	Logf func(format string, args ...any)

	mu      sync.Mutex
	enabled bool
	status  Status
	updates chan string // latest public URL, buffered to 1
	stop    chan struct{}
	cmd     *exec.Cmd
	client  *http.Client
}

// New creates a manager. dir is where cloudflared is cached (usually
// ~/.rcontrol); port is the local server port to publish.
func New(dir string, port int) *Manager {
	return &Manager{
		dir:     dir,
		port:    port,
		metrics: defaultMetrics,
		updates: make(chan string, 1),
		status:  Status{State: StateOff},
		HTTP:    &http.Client{Timeout: 5 * time.Minute},
		client:  &http.Client{Timeout: 5 * time.Second},
	}
}

// Updates delivers each new public URL as it becomes known.
func (m *Manager) Updates() <-chan string { return m.updates }

// Enabled reports whether the tunnel should be running.
func (m *Manager) Enabled() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.enabled
}

// Status returns a copy of the current state.
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status
}

// URL is the current public URL, or "" when offline.
func (m *Manager) URL() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.status.State != StateOnline {
		return ""
	}
	return m.status.URL
}

// SetEnabled turns remote access on or off. Turning it off kills the process
// and forgets the URL, so the phone falls back to LAN discovery.
func (m *Manager) SetEnabled(on bool) {
	m.mu.Lock()
	if m.enabled == on {
		m.mu.Unlock()
		return
	}
	m.enabled = on
	if !on {
		m.status = Status{State: StateOff}
		m.killLocked()
	} else {
		m.status = Status{State: StatePreparing, Detail: "looking for cloudflared"}
	}
	stop := make(chan struct{})
	m.stop = stop
	m.mu.Unlock()

	if on {
		go m.supervise(stop)
	}
	// A new URL is never the old one; wake any waiter.
	m.pushURL("")
}

// Close stops the tunnel and waits for the supervisor to exit.
func (m *Manager) Close() {
	m.SetEnabled(false)
}

// pushURL publishes a URL to Updates without blocking (latest wins).
func (m *Manager) pushURL(u string) {
	select {
	case m.updates <- u:
	default:
		select {
		case <-m.updates:
		default:
		}
		select {
		case m.updates <- u:
		default:
		}
	}
}

func (m *Manager) logf(format string, args ...any) {
	if m.Logf != nil {
		m.Logf(format, args...)
	}
}

func (m *Manager) setStatus(s Status) {
	m.mu.Lock()
	if m.enabled || s.State == StateOff {
		m.status = s
	}
	m.mu.Unlock()
}

// supervise keeps cloudflared alive until disabled.
func (m *Manager) supervise(stop chan struct{}) {
	backoff := firstBackoff
	for {
		select {
		case <-stop:
			return
		default:
		}

		if err := m.ensureBinary(stop); err != nil {
			m.setStatus(Status{State: StateError, Detail: "cloudflared: " + err.Error()})
			if !m.sleep(stop, lastBackoff) {
				return
			}
			continue
		}

		url, err := m.runOnce(stop)
		if err != nil && !m.isStopped(stop) {
			m.setStatus(Status{State: StateError, Detail: err.Error()})
			m.logf("tunnel: %v (retrying in %s)", err, backoff)
			if !m.sleep(stop, backoff) {
				return
			}
			if backoff < lastBackoff {
				backoff *= 2
				if backoff > lastBackoff {
					backoff = lastBackoff
				}
			}
			continue
		}
		if m.isStopped(stop) {
			return
		}
		_ = url
		backoff = firstBackoff
	}
}

func (m *Manager) isStopped(stop chan struct{}) bool {
	select {
	case <-stop:
		return true
	default:
		return false
	}
}

func (m *Manager) sleep(stop chan struct{}, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-stop:
		return false
	case <-t.C:
		return true
	}
}

// runOnce starts cloudflared, waits for its hostname, then blocks until it
// exits. The returned URL is informational.
func (m *Manager) runOnce(stop chan struct{}) (string, error) {
	exe, err := m.binaryPath()
	if err != nil {
		return "", err
	}
	if m.metricsPortTaken() {
		m.mu.Lock()
		m.metrics = freePort(m.metrics + 1)
		m.mu.Unlock()
	}

	m.mu.Lock()
	origin := fmt.Sprintf("http://127.0.0.1:%d", m.port)
	metricsAddr := fmt.Sprintf("127.0.0.1:%d", m.metrics)
	cmd := exec.Command(exe,
		"tunnel",
		"--url", origin,
		"--no-autoupdate",
		"--metrics", metricsAddr,
	)
	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		m.mu.Unlock()
		_ = pw.Close()
		return "", fmt.Errorf("start cloudflared: %w", err)
	}
	m.cmd = cmd
	m.status = Status{State: StateStarting, Detail: "connecting to Cloudflare", Binary: exe}
	m.mu.Unlock()

	defer func() {
		_ = pw.Close()
		_ = pr.Close()
	}()

	urlCh := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for sc.Scan() {
			line := sc.Text()
			if u := HostFromLog(line); u != "" {
				select {
				case urlCh <- u:
				default:
				}
			}
		}
	}()
	go m.pollMetrics(stop, urlCh)

	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()

	timeout := time.NewTimer(urlWait)
	defer timeout.Stop()

	var publicURL string
	select {
	case u := <-urlCh:
		publicURL = u
	case err := <-exited:
		m.clearCmd(cmd)
		if err == nil {
			return "", fmt.Errorf("cloudflared exited")
		}
		return "", fmt.Errorf("cloudflared: %w", tailError(err))
	case <-timeout.C:
		m.clearCmd(cmd)
		_ = cmd.Process.Kill()
		return "", fmt.Errorf("no tunnel URL after %s", urlWait)
	case <-stop:
		m.clearCmd(cmd)
		_ = cmd.Process.Kill()
		return "", nil
	}

	m.setStatus(Status{State: StateOnline, URL: publicURL, Binary: exe})
	m.pushURL(publicURL)
	m.logf("tunnel: online at %s", publicURL)

	select {
	case err := <-exited:
		m.clearCmd(cmd)
		m.pushURL("")
		if m.isStopped(stop) {
			return "", nil
		}
		if err != nil {
			return publicURL, fmt.Errorf("cloudflared stopped: %w", tailError(err))
		}
		return publicURL, fmt.Errorf("cloudflared stopped")
	case <-stop:
		m.clearCmd(cmd)
		m.pushURL("")
		return publicURL, nil
	}
}

func (m *Manager) clearCmd(cmd *exec.Cmd) {
	m.mu.Lock()
	if m.cmd == cmd {
		m.cmd = nil
	}
	m.mu.Unlock()
}

func (m *Manager) killLocked() {
	if m.cmd != nil && m.cmd.Process != nil {
		_ = m.cmd.Process.Kill()
	}
}

// pollMetrics asks cloudflared for its quick-tunnel hostname. This is the
// primary source; log scraping is the fallback for older builds.
func (m *Manager) pollMetrics(stop chan struct{}, out chan<- string) {
	m.mu.Lock()
	addr := fmt.Sprintf("127.0.0.1:%d", m.metrics)
	m.mu.Unlock()
	for {
		select {
		case <-stop:
			return
		case <-time.After(time.Second):
		}
		resp, err := m.client.Get("http://" + addr + "/quicktunnel")
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		if host := HostFromMetrics(body); host != "" {
			select {
			case out <- host:
			default:
			}
		}
	}
}

func (m *Manager) metricsPortTaken() bool {
	m.mu.Lock()
	port := m.metrics
	m.mu.Unlock()
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return true
	}
	_ = l.Close()
	return false
}

func freePort(start int) int {
	for p := start; p < start+40; p++ {
		l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
		if err != nil {
			continue
		}
		_ = l.Close()
		return p
	}
	return start
}

// HostFromLog extracts the public URL from a cloudflared log line.
func HostFromLog(line string) string {
	if mm := hostPattern.FindStringSubmatch(line); len(mm) == 2 {
		return "https://" + mm[1]
	}
	return ""
}

// HostFromMetrics reads the /quicktunnel JSON body.
func HostFromMetrics(body []byte) string {
	var v struct {
		Hostname string `json:"hostname"`
	}
	if err := json.Unmarshal(body, &v); err != nil {
		return ""
	}
	if v.Hostname == "" {
		return ""
	}
	if strings.HasPrefix(v.Hostname, "https://") {
		return v.Hostname
	}
	return "https://" + v.Hostname
}

// binaryPath is where the downloaded cloudflared lives.
func (m *Manager) binaryPath() (string, error) {
	p := filepath.Join(m.dir, BinaryName())
	if st, err := os.Stat(p); err == nil && st.Size() > 1<<20 {
		return p, nil
	}
	return p, fmt.Errorf("not downloaded")
}

// ensureBinary downloads cloudflared on first use so the user never installs
// anything by hand.
func (m *Manager) ensureBinary(stop chan struct{}) error {
	if _, err := m.binaryPath(); err == nil {
		return nil
	}
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return err
	}
	m.setStatus(Status{State: StatePreparing, Detail: "downloading cloudflared (one time)"})
	m.logf("tunnel: downloading cloudflared")
	if m.isStopped(stop) {
		return fmt.Errorf("cancelled")
	}
	if err := m.download(m.dir); err != nil {
		return err
	}
	// The download only counts as complete once the binary is where we expect.
	if _, err := m.binaryPath(); err != nil {
		return fmt.Errorf("download incomplete")
	}
	return nil
}

func (m *Manager) download(dir string) error {
	resp, err := m.HTTP.Get(DownloadURL())
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("download HTTP %d", resp.StatusCode)
	}
	tmp := filepath.Join(dir, BinaryName()+".part")
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	n, copyErr := io.Copy(f, io.LimitReader(resp.Body, 200<<20))
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(tmp)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return closeErr
	}
	if n < 1<<20 {
		_ = os.Remove(tmp)
		return fmt.Errorf("download too small (%d bytes)", n)
	}
	return os.Rename(tmp, filepath.Join(dir, BinaryName()))
}

// BinaryName is the cloudflared executable name for this platform.
func BinaryName() string {
	if runtime.GOOS == "windows" {
		return "cloudflared.exe"
	}
	return "cloudflared"
}

// DownloadURL is the official release asset for this platform.
func DownloadURL() string {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "windows/amd64":
		return "https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-windows-amd64.exe"
	case "windows/386":
		return "https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-windows-386.exe"
	case "linux/amd64":
		return "https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-linux-amd64"
	case "linux/arm64":
		return "https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-linux-arm64"
	case "darwin/arm64":
		return "https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-darwin-arm64.tgz"
	default:
		return "https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-linux-amd64"
	}
}

// tailError trims an ExitError to the useful part.
func tailError(err error) error {
	if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
		return fmt.Errorf("%s", strings.TrimSpace(string(ee.Stderr)))
	}
	return err
}

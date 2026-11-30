// Package remote glues the cloudflared tunnel to the announcement channel:
// whenever the public URL changes it publishes it, and it republishes on a
// heartbeat so the record never ages out of ntfy's cache window.
package remote

import (
	"context"
	"sync"
	"time"

	"rcontrol-server/internal/announce"
	"rcontrol-server/internal/tunnel"
)

// DefaultHeartbeat keeps the announcement alive. ntfy caches messages for
// roughly 12 hours, so six hours leaves a comfortable margin while costing
// almost nothing.
const DefaultHeartbeat = 6 * time.Hour

// Deps are the collaborators the manager needs.
type Deps struct {
	Tunnel    *tunnel.Manager
	Publisher *announce.Publisher
	Token     func() string
	ServerID  func() string
	Heartbeat time.Duration
	Logf      func(format string, args ...any)
}

// Manager publishes the tunnel URL and reports status to the settings page.
type Manager struct {
	d     Deps
	kick  chan struct{}
	close chan struct{}
	once  sync.Once

	mu           sync.Mutex
	url          string
	lastAnnounce time.Time
	lastError    string
	published    int
}

// New builds a manager; call Run to start it.
func New(d Deps) *Manager {
	if d.Heartbeat <= 0 {
		d.Heartbeat = DefaultHeartbeat
	}
	return &Manager{d: d, kick: make(chan struct{}, 1), close: make(chan struct{})}
}

// Run consumes tunnel updates until Close.
func (m *Manager) Run() {
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-m.close
		cancel()
	}()

	heartbeat := time.NewTicker(m.d.Heartbeat)
	defer heartbeat.Stop()

	go m.consumeTunnel(ctx)
	m.publishPending()

	for {
		select {
		case <-ctx.Done():
			return
		case <-heartbeat.C:
			m.publishPending()
		case <-m.kick:
			m.publishPending()
		}
	}
}

// Close stops the manager.
func (m *Manager) Close() {
	m.once.Do(func() { close(m.close) })
}

func (m *Manager) consumeTunnel(ctx context.Context) {
	if m.d.Tunnel == nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case u := <-m.d.Tunnel.Updates():
			m.mu.Lock()
			changed := m.url != u
			m.url = u
			m.mu.Unlock()
			if changed && u != "" {
				select {
				case m.kick <- struct{}{}:
				default:
				}
			}
		}
	}
}

// URL is the last URL handed out by the tunnel.
func (m *Manager) URL() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.url
}

// Status is the JSON view used by the settings API.
func (m *Manager) Status() any {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]any{
		"topic":     announce.Topic(m.d.Token()),
		"published": m.published,
	}
	if m.d.Tunnel != nil {
		st := m.d.Tunnel.Status()
		out["state"] = string(st.State)
		out["enabled"] = m.d.Tunnel.Enabled()
		if st.URL != "" {
			out["url"] = st.URL
		}
		if st.Detail != "" {
			out["detail"] = st.Detail
		}
		if st.Binary != "" {
			out["binary"] = st.Binary
		}
	}
	if m.url != "" {
		out["url"] = m.url
	}
	if !m.lastAnnounce.IsZero() {
		out["lastAnnounce"] = m.lastAnnounce.UTC().Format(time.RFC3339)
		out["lastAnnounceAge"] = int(time.Since(m.lastAnnounce).Seconds())
	}
	if m.lastError != "" {
		out["announceError"] = m.lastError
	}
	return out
}

// publishPending announces the current URL, retrying a couple of times so a
// flaky network or a busy ntfy instance does not lose the update.
func (m *Manager) publishPending() {
	url := m.URL()
	if url == "" {
		return
	}
	token := m.d.Token()
	if token == "" {
		return
	}
	topic := announce.Topic(token)
	if topic == "" {
		return
	}
	var err error
	for _, wait := range []time.Duration{0, 3 * time.Second, 10 * time.Second} {
		if wait > 0 {
			select {
			case <-m.close:
				return
			case <-time.After(wait):
			}
		}
		// Re-read: the URL may have changed while we waited.
		if current := m.URL(); current != url {
			url = current
			if url == "" {
				return
			}
		}
		p := announce.New(token, m.d.ServerID(), url, time.Now())
		msg, mErr := p.Marshal()
		if mErr != nil {
			err = mErr
			break
		}
		if err = m.d.Publisher.Publish(topic, msg); err == nil {
			m.mu.Lock()
			m.lastAnnounce = time.Now()
			m.lastError = ""
			m.published++
			m.mu.Unlock()
			if m.d.Logf != nil {
				m.d.Logf("announce: published %s", url)
			}
			return
		}
	}
	m.mu.Lock()
	m.lastError = err.Error()
	m.mu.Unlock()
	if m.d.Logf != nil {
		m.d.Logf("announce: %v", err)
	}
}

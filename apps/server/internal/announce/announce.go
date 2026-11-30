// Package announce publishes this PC's current tunnel URL so a paired phone
// can find it after the URL changed.
//
// Transport is ntfy.sh: a public pub/sub service that needs no account, no
// domain and no server of our own, which keeps remote access zero-setup.
//
// The topic name is derived from the pairing token, so it acts as a
// capability: only the PC and a phone that already paired can compute it, and
// the token itself is never revealed (the derivation is one-way). Every
// message is additionally HMAC-signed with the same token, so a third party
// who does learn the topic still cannot point the phone at a rogue server.
package announce

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Version is the payload schema version.
const Version = 1

// DefaultBaseURL is the public ntfy instance.
const DefaultBaseURL = "https://ntfy.sh"

// TopicPrefix keeps our topics recognisable in the service.
const TopicPrefix = "rc-"

// Topic returns the ntfy topic for a pairing token.
//
// The prefix constant is part of the wire contract: changing it silently
// strands every paired phone, so it must move together with the app.
func Topic(token string) string {
	token = strings.TrimSpace(token)
	if token == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("rcontrol/announce/v1:" + token))
	return TopicPrefix + hex.EncodeToString(sum[:])[:16]
}

// Payload is one announcement.
type Payload struct {
	V   int    `json:"v"`
	ID  string `json:"id"`
	URL string `json:"url"`
	TS  string `json:"ts"`
	Sig string `json:"sig"`
}

// Sign returns the HMAC over the announcement fields.
func Sign(token, id, url, ts string) string {
	mac := hmac.New(sha256.New, []byte(strings.TrimSpace(token)))
	_, _ = io.WriteString(mac, id+"\n"+url+"\n"+ts)
	return hex.EncodeToString(mac.Sum(nil))[:32]
}

// New builds a signed payload for the given public URL.
func New(token, id, url string, now time.Time) Payload {
	ts := now.UTC().Format(time.RFC3339)
	return Payload{V: Version, ID: id, URL: url, TS: ts, Sig: Sign(token, id, url, ts)}
}

// Marshal renders the payload the way it travels on the wire.
func (p Payload) Marshal() (string, error) {
	b, err := json.Marshal(p)
	return string(b), err
}

// Verify checks a payload's signature. The phone does the same before trusting
// a URL, which is what stops a poisoned topic from stealing the token.
func Verify(token string, p Payload) bool {
	if p.V != Version || p.URL == "" || p.ID == "" || p.TS == "" {
		return false
	}
	want := Sign(token, p.ID, p.URL, p.TS)
	return hmac.Equal([]byte(want), []byte(p.Sig))
}

// Publisher sends announcements to an ntfy server.
type Publisher struct {
	BaseURL string
	HTTP    *http.Client
}

// NewPublisher returns a publisher for base (empty means DefaultBaseURL).
func NewPublisher(base string) *Publisher {
	if strings.TrimSpace(base) == "" {
		base = DefaultBaseURL
	}
	return &Publisher{
		BaseURL: strings.TrimRight(base, "/"),
		HTTP:    &http.Client{Timeout: 15 * time.Second},
	}
}

// Publish posts one message to topic.
//
// "Cache: yes" makes ntfy keep the message for its cache window, so a phone
// that connects hours later still finds the URL instead of nothing.
func (p *Publisher) Publish(topic, msg string) error {
	if topic == "" {
		return fmt.Errorf("empty topic")
	}
	req, err := http.NewRequest(http.MethodPost, p.BaseURL+"/"+topic, strings.NewReader(msg))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")
	req.Header.Set("Cache", "yes")
	req.Header.Set("X-Title", "rcontrol")
	req.Header.Set("X-Priority", "low")
	resp, err := p.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("ntfy HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

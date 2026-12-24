package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

// RemoteConfig lets the plugin leave the waking to a wake-on-demand container: the plugin
// asks it over its API (the same one a second instance uses), so the cooldown, quarantine, UPS
// protection, the history and the cost ledger all stay in one place. The plugin only holds the
// request and watches the port.
type RemoteConfig struct {
	URL      string `json:"url"`      // e.g. http://192.168.7.5:8080 (the API port)
	Token    string `json:"token"`    // API token with the permission "peer"
	Server   string `json:"server"`   // server key in the container's config, e.g. "big"
	Instance string `json:"instance"` // name shown in the container's history (default "zoraxy")
	// Fallback: send the magic packet itself when the container cannot be reached
	// (needs server.mac). Default true when a MAC is configured.
	Fallback *bool `json:"fallback,omitempty"`
}

func (r *RemoteConfig) enabled() bool { return r != nil && r.URL != "" }

func (r *RemoteConfig) normalize() {
	r.URL = strings.TrimRight(strings.TrimSpace(r.URL), "/")
	r.Server = strings.ToLower(strings.TrimSpace(r.Server))
	r.Instance = strings.TrimSpace(r.Instance)
	if r.Instance == "" {
		r.Instance = "zoraxy"
	}
}

func (r *RemoteConfig) validate() error {
	if !strings.HasPrefix(r.URL, "http://") && !strings.HasPrefix(r.URL, "https://") {
		return errors.New("wake_on_demand.url must start with http:// or https://")
	}
	if r.Server == "" {
		return errors.New("wake_on_demand.server is required (the server key in the container's config)")
	}
	if r.Token == "" {
		return errors.New("wake_on_demand.token is required (an API token with the permission peer)")
	}
	return nil
}

// RemoteResult is the container's answer to a wake request.
type RemoteResult struct {
	Status  string  `json:"status"` // up | waking | blocked
	Reason  string  `json:"reason"`
	Typical float64 `json:"typical"`
}

// Remote talks to the container.
type Remote struct {
	cfg    *RemoteConfig
	client *http.Client

	mu           sync.Mutex
	lastActivity time.Time
}

func NewRemote(cfg *RemoteConfig) *Remote {
	return &Remote{cfg: cfg, client: &http.Client{Timeout: 5 * time.Second}}
}

func (r *Remote) post(path string, body any) ([]byte, int, error) {
	data, _ := json.Marshal(body)
	req, err := http.NewRequest(http.MethodPost, r.cfg.URL+path, bytes.NewReader(data))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Wake-Token", r.cfg.Token)
	req.Header.Set("X-Wake-Instance", r.cfg.Instance)
	req.Header.Set("User-Agent", "zoraxy-wake-on-demand/"+Version)
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	return out, resp.StatusCode, nil
}

// Wake asks the container to wake the server for a request.
func (r *Remote) Wake(service, host, path, userAgent, client, source string) (RemoteResult, error) {
	if source == "" {
		source = "request"
	}
	out, code, err := r.post("/peer/wake", map[string]string{
		"server": r.cfg.Server, "service": service, "host": host, "path": path,
		"user_agent": userAgent, "client": client, "source": source,
	})
	if err != nil {
		return RemoteResult{}, fmt.Errorf("wake-on-demand not reachable: %w", err)
	}
	switch code {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return RemoteResult{}, errors.New("wake-on-demand refused the token (needs the permission peer)")
	case http.StatusNotFound:
		return RemoteResult{}, fmt.Errorf("wake-on-demand does not know server %q", r.cfg.Server)
	default:
		return RemoteResult{}, fmt.Errorf("wake-on-demand answered HTTP %d", code)
	}
	var res RemoteResult
	if err := json.Unmarshal(out, &res); err != nil {
		return RemoteResult{}, fmt.Errorf("unexpected answer from wake-on-demand: %w", err)
	}
	return res, nil
}

// Activity tells the container that the server is in use, so its auto-sleep waits.
// At most once a minute, in the background.
func (r *Remote) Activity() {
	r.mu.Lock()
	if time.Since(r.lastActivity) < time.Minute {
		r.mu.Unlock()
		return
	}
	r.lastActivity = time.Now()
	r.mu.Unlock()
	go func() {
		if _, code, err := r.post("/peer/activity", map[string]any{"servers": []string{r.cfg.Server}}); err != nil {
			log.Printf("Reporting activity to wake-on-demand failed: %v", err)
		} else if code != http.StatusOK {
			log.Printf("Reporting activity to wake-on-demand: HTTP %d", code)
		}
	}()
}

// zoraxy-wake-on-demand – Zoraxy plugin that wakes a sleeping server via
// Wake-on-LAN when a request for one of its services arrives.
//
// Copyright (C) 2026 Mike Ehrenberg
// Licensed under the GNU Affero General Public License v3.0 (see LICENSE).
package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	plugin "github.com/mikehr03/zoraxy-wake-on-demand/mod/zoraxy_plugin"
)

const (
	PluginID       = "io.github.mikehr03.wake-on-demand"
	SniffPath      = "/sniff"
	CapturePath    = "/capture"
	UIPath         = "/ui"
	WebRoot        = "/www"
	ConfigFileName = "config.json"
)

// Version is set at build time via -ldflags "-X main.Version=1.2.3".
var Version = "0.0.0"

//go:embed www/*
var content embed.FS

// App holds the reloadable config and waker.
type App struct {
	mu       sync.RWMutex
	cfg      *Config
	waker    *Waker
	cfgErr   string
	cfgPath  string
	freshCfg bool
}

func (a *App) current() (*Config, *Waker) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.cfg, a.waker
}

func (a *App) load() {
	cfg, created, err := LoadOrCreateConfig(a.cfgPath)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.freshCfg = created
	switch {
	case created:
		a.cfg, a.waker, a.cfgErr = nil, nil, "A template config.json was created - edit it in the plugin UI."
	case err != nil:
		a.cfg, a.waker, a.cfgErr = nil, nil, err.Error()
	default:
		a.cfg, a.waker, a.cfgErr = cfg, NewWaker(cfg), ""
	}
	if a.cfgErr != "" {
		log.Printf("Config: %s", a.cfgErr)
	} else {
		log.Printf("Config loaded: %d service(s), %d host(s)", len(cfg.Services), len(cfg.HostServiceMap))
	}
}

func hostOnly(h string) string {
	h = strings.TrimSpace(strings.SplitN(h, ",", 2)[0])
	if strings.HasPrefix(h, "[") {
		if i := strings.Index(h, "]"); i != -1 {
			return strings.ToLower(h[1:i])
		}
	}
	return strings.ToLower(strings.SplitN(h, ":", 2)[0])
}

// requestPath returns path+query, also when the URI is in absolute form.
func requestPath(uri string) string {
	if u, err := url.ParseRequestURI(uri); err == nil {
		return u.RequestURI()
	}
	return uri
}

func ignoreReason(cfg *Config, uri, ua string) string {
	uri, ua = strings.ToLower(uri), strings.ToLower(ua)
	for _, p := range cfg.ForwardAuth.IgnoreWakePaths {
		if strings.HasPrefix(uri, p) {
			return "path " + p
		}
	}
	for _, u := range cfg.ForwardAuth.IgnoreWakeUserAgents {
		if strings.Contains(ua, u) {
			return "user-agent " + u
		}
	}
	return ""
}

// Sniff decides per request. Skip = let Zoraxy proxy normally (service is up
// or not ours). While the server wakes, the sniff call is simply held open.
func (a *App) Sniff(r *plugin.DynamicSniffForwardRequest) plugin.SniffResult {
	cfg, w := a.current()
	if cfg == nil {
		return plugin.SniffResultSkip
	}
	host := hostOnly(r.Hostname)
	if host == "" {
		host = hostOnly(r.Host)
	}
	key, ok := cfg.HostServiceMap[host]
	if !ok {
		return plugin.SniffResultSkip
	}
	svc := cfg.Services[key]

	ua := http.Header(r.Header).Get("User-Agent")
	path := requestPath(r.RequestURI)
	if w.IsReachable(svc.Port, true) {
		if w.remote != nil && ignoreReason(cfg, path, ua) == "" {
			w.remote.Activity() // the container's auto-sleep sees the use
		}
		return plugin.SniffResultSkip
	}

	if reason := ignoreReason(cfg, path, ua); reason != "" {
		log.Printf("Wake suppressed for %s (%s, path=%s)", svc.Name, reason, path)
		return r.Deny(http.StatusServiceUnavailable, "wake-on-demand-asleep")
	}

	client := r.ClientIP
	if client == "" {
		client = hostOnly(r.RemoteAddr)
	}
	ok, _, _, blocked := w.Wake(key, svc, Trigger{Host: host, Path: path, UserAgent: ua, Client: client})
	if ok {
		return plugin.SniffResultSkip
	}
	if blocked != "" {
		return r.Deny(http.StatusServiceUnavailable, "wake-on-demand-blocked")
	}
	return r.Deny(http.StatusServiceUnavailable, "wake-on-demand-timeout")
}

/* ---------- UI API ---------- */

type serviceStatus struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	Port      int    `json:"port"`
	Reachable bool   `json:"reachable"`
}

func (a *App) apiStatus(w http.ResponseWriter, r *http.Request) {
	cfg, wk := a.current()
	a.mu.RLock()
	resp := map[string]any{"version": Version, "configured": cfg != nil, "error": a.cfgErr}
	a.mu.RUnlock()
	if cfg != nil {
		list := []serviceStatus{}
		for k, s := range cfg.Services {
			list = append(list, serviceStatus{k, s.Name, s.Port, wk.dial(s.Port, 500*time.Millisecond)})
		}
		resp["server"] = cfg.Server.Name
		resp["mode"] = "local"
		if cfg.Remote() {
			resp["mode"] = "container"
			resp["container"] = cfg.WakeOnDemand.URL
			resp["fallback"] = cfg.LocalFallback()
		}
		resp["services"] = list
		resp["hosts"] = cfg.HostServiceMap
	}
	writeJSON(w, resp)
}

func (a *App) apiConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		data, err := os.ReadFile(a.cfgPath)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(data)
	case http.MethodPost:
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		raw := r.PostForm.Get("config")
		if _, err := ParseConfig([]byte(raw)); err != nil {
			writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if err := os.WriteFile(a.cfgPath, []byte(raw), 0o600); err != nil {
			writeJSON(w, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		a.load()
		writeJSON(w, map[string]any{"ok": true})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (a *App) apiWake(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	cfg, wk := a.current()
	if cfg == nil {
		writeJSON(w, map[string]any{"ok": false, "error": "not configured"})
		return
	}
	_ = r.ParseForm()
	key := strings.ToLower(r.PostForm.Get("service"))
	svc, ok := cfg.Services[key]
	if !ok {
		writeJSON(w, map[string]any{"ok": false, "error": "unknown service"})
		return
	}
	up, waited, sent, blocked := wk.Wake(key, svc, Trigger{Source: "dashboard"})
	writeJSON(w, map[string]any{"ok": up, "wake_sent": sent, "wait_seconds": waited.Seconds(), "blocked": blocked})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func parseVersion() (int, int, int) {
	p := strings.SplitN(strings.TrimPrefix(Version, "v"), ".", 3)
	n := func(i int) int {
		if i >= len(p) {
			return 0
		}
		v, _ := strconv.Atoi(strings.SplitN(p[i], "-", 2)[0])
		return v
	}
	return n(0), n(1), n(2)
}

func main() {
	major, minor, patch := parseVersion()
	runtimeCfg, err := plugin.ServeAndRecvSpec(&plugin.IntroSpect{
		ID:            PluginID,
		Name:          "wake-on-demand",
		Author:        "Mike Ehrenberg",
		AuthorContact: "https://github.com/mikehr03",
		Description:   "Wakes a sleeping server via Wake-on-LAN when someone opens one of its services, and holds the request until it is up.",
		URL:           "https://github.com/mikehr03/zoraxy-wake-on-demand",
		Type:          plugin.PluginType_Router,
		VersionMajor:  major,
		VersionMinor:  minor,
		VersionPatch:  patch,

		DynamicCaptureSniff:   SniffPath,
		DynamicCaptureIngress: CapturePath,
		UIPath:                UIPath,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "This is a Zoraxy plugin and must be started by Zoraxy:", err)
		os.Exit(1)
	}

	wd, _ := os.Getwd()
	app := &App{cfgPath: filepath.Join(wd, ConfigFileName)}
	app.load()

	router := plugin.NewPathRouter()
	router.RegisterDynamicSniffHandler(SniffPath, http.DefaultServeMux, app.Sniff)
	router.RegisterDynamicCaptureHandle(CapturePath, http.DefaultServeMux, func(w http.ResponseWriter, r *http.Request) {
		// Never accepted by Sniff; answer safely if it ever happens.
		http.Error(w, "Service Unavailable", http.StatusServiceUnavailable)
	})

	ui := plugin.NewPluginEmbedUIRouter(PluginID, &content, WebRoot, UIPath)
	ui.RegisterTerminateHandler(func() { log.Println("wake-on-demand stopped") }, nil)
	ui.HandleFunc("/api/status", app.apiStatus, nil)
	ui.HandleFunc("/api/config", app.apiConfig, nil)
	ui.HandleFunc("/api/wake", app.apiWake, nil)
	ui.AttachHandlerToMux(nil)

	addr := "127.0.0.1:" + strconv.Itoa(runtimeCfg.Port)
	log.Printf("wake-on-demand %s listening on %s", Version, addr)
	log.Fatal(http.ListenAndServe(addr, nil))
}

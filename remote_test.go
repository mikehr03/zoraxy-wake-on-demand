package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeContainer emulates the /peer API of wake-on-demand.
type fakeContainer struct {
	mu       sync.Mutex
	wakes    []map[string]string
	activity int32
	answer   map[string]any
	code     int
}

func (f *fakeContainer) server(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Wake-Token") != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/peer/wake":
			var body map[string]string
			json.NewDecoder(r.Body).Decode(&body)
			body["instance"] = r.Header.Get("X-Wake-Instance")
			f.mu.Lock()
			f.wakes = append(f.wakes, body)
			code, answer := f.code, f.answer
			f.mu.Unlock()
			if code != 0 {
				w.WriteHeader(code)
				return
			}
			json.NewEncoder(w).Encode(answer)
		case "/peer/activity":
			atomic.AddInt32(&f.activity, 1)
			json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func remoteApp(t *testing.T, port int, url, mac string, timeout float64) (*App, *int32) {
	t.Helper()
	cfgJSON := `{
	  "server": {"name":"Test","mac":"` + mac + `","ip":"127.0.0.1","timeout": ` + strconv.FormatFloat(timeout, 'f', -1, 64) + `,
	             "check_interval": 0.05},
	  "forward_auth": {"ignore_wake_paths": ["/users/me"]},
	  "services": {"jf": {"name":"Jellyfin","port": ` + strconv.Itoa(port) + `}},
	  "host_service_map": {"jf.example.com": "jf"},
	  "wake_on_demand": {"url": "` + url + `/", "token": "secret", "server": "Big", "instance": "dmz"}
	}`
	path := filepath.Join(t.TempDir(), ConfigFileName)
	if err := os.WriteFile(path, []byte(cfgJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	app := &App{cfgPath: path}
	app.load()
	if app.cfgErr != "" {
		t.Fatal(app.cfgErr)
	}
	var sent int32
	app.waker.sendPackets = func() error { atomic.AddInt32(&sent, 1); return nil }
	return app, &sent
}

func TestRemoteConfigValidation(t *testing.T) {
	if _, err := ParseConfig([]byte(`{"server":{"ip":"1.2.3.4"},"services":{"a":{"port":80}},
		"wake_on_demand":{"url":"http://x:8080","token":"t","server":"big"}}`)); err != nil {
		t.Fatalf("no MAC needed with a container: %v", err)
	}
	for _, bad := range []string{`{"url":"x:8080","token":"t","server":"big"}`, `{"url":"http://x","token":"t"}`,
		`{"url":"http://x","server":"big"}`} {
		if _, err := ParseConfig([]byte(`{"server":{"ip":"1.2.3.4"},"services":{"a":{"port":80}},"wake_on_demand":` + bad + `}`)); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
}

func TestContainerWakesAndPluginWaits(t *testing.T) {
	fc := &fakeContainer{answer: map[string]any{"status": "waking", "typical": 40}}
	cs := fc.server(t)
	defer cs.Close()
	port := freePort(t)
	app, sent := remoteApp(t, port, cs.URL, "", 3)
	srv := sniffServer(app)
	defer srv.Close()
	time.AfterFunc(300*time.Millisecond, func() { l := listen(t, port); t.Cleanup(func() { l.Close() }) })
	if r, _ := zoraxySniff(t, srv, "jf.example.com", "/web/index.html", "Infuse"); r != "skip" {
		t.Fatalf("got %s", r)
	}
	if *sent != 0 || len(fc.wakes) != 1 {
		t.Fatalf("sent %d, wakes %d", *sent, len(fc.wakes))
	}
	w := fc.wakes[0]
	if w["server"] != "big" || w["service"] != "jf" || w["host"] != "jf.example.com" || w["path"] != "/web/index.html" ||
		w["user_agent"] != "Infuse" || w["client"] != "203.0.113.5" || w["source"] != "request" || w["instance"] != "dmz" {
		t.Fatalf("unexpected wake request %v", w)
	}
	// up now: requests report activity, at most once a minute
	zoraxySniff(t, srv, "jf.example.com", "/web/", "Infuse")
	zoraxySniff(t, srv, "jf.example.com", "/web/", "Infuse")
	time.Sleep(100 * time.Millisecond)
	if n := atomic.LoadInt32(&fc.activity); n != 1 {
		t.Fatalf("activity reported %d times", n)
	}
}

func TestContainerBlocksTheWake(t *testing.T) {
	fc := &fakeContainer{answer: map[string]any{"status": "blocked", "reason": "quarantine (3 false wakes)"}}
	cs := fc.server(t)
	defer cs.Close()
	app, sent := remoteApp(t, freePort(t), cs.URL, "aa:bb:cc:dd:ee:ff", 2)
	srv := sniffServer(app)
	defer srv.Close()
	start := time.Now()
	if r, st := zoraxySniff(t, srv, "jf.example.com", "/", ""); r != "deny" || st != 503 {
		t.Fatalf("got %s %d", r, st)
	}
	if time.Since(start) > time.Second || *sent != 0 {
		t.Fatalf("waited %v, sent %d", time.Since(start), *sent)
	}
	// ignore rules still apply locally, without asking
	zoraxySniff(t, srv, "jf.example.com", "/users/me", "")
	if len(fc.wakes) != 1 {
		t.Fatalf("asked %d times", len(fc.wakes))
	}
}

func TestFallbackWhenContainerIsDown(t *testing.T) {
	fc := &fakeContainer{}
	cs := fc.server(t)
	url := cs.URL
	cs.Close() // nobody listens there now
	app, sent := remoteApp(t, freePort(t), url, "aa:bb:cc:dd:ee:ff", 0.3)
	srv := sniffServer(app)
	defer srv.Close()
	zoraxySniff(t, srv, "jf.example.com", "/", "")
	if atomic.LoadInt32(sent) != 1 {
		t.Fatalf("fallback did not send the packet (%d)", *sent)
	}
	// without a MAC there is no fallback
	app2, sent2 := remoteApp(t, freePort(t), url, "", 0.3)
	srv2 := sniffServer(app2)
	defer srv2.Close()
	if r, _ := zoraxySniff(t, srv2, "jf.example.com", "/", ""); r != "deny" || atomic.LoadInt32(sent2) != 0 {
		t.Fatalf("got %s, sent %d", r, *sent2)
	}
}

func TestContainerRefusesTheToken(t *testing.T) {
	fc := &fakeContainer{code: http.StatusUnauthorized}
	cs := fc.server(t)
	defer cs.Close()
	r := NewRemote(&RemoteConfig{URL: cs.URL, Token: "secret", Server: "big", Instance: "x"})
	if _, err := r.Wake("jf", "", "", "", "", ""); err == nil {
		t.Fatal("expected an error")
	}
}

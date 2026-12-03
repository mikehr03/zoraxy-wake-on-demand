package main

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	plugin "github.com/mikehr03/zoraxy-wake-on-demand/mod/zoraxy_plugin"
)

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func listen(t *testing.T, port int) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	return l
}

func testApp(t *testing.T, port int, timeout float64) (*App, *int32) {
	t.Helper()
	cfgJSON := `{
	  "server": {"name":"Test","mac":"aa:bb:cc:dd:ee:ff","ip":"127.0.0.1","broadcast":"127.255.255.255",
	             "timeout": ` + strconv.FormatFloat(timeout, 'f', -1, 64) + `, "check_interval": 0.05, "wake_cooldown": 60},
	  "forward_auth": {"ignore_wake_paths": ["/Users/Me"], "ignore_wake_user_agents": ["Poller"]},
	  "services": {"Media": {"name":"Media","port": ` + strconv.Itoa(port) + `}},
	  "host_service_map": {"Media.Example.com": "media"}
	}`
	dir := t.TempDir()
	path := filepath.Join(dir, ConfigFileName)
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

// zoraxySniff emulates how Zoraxy calls the sniff endpoint (POST JSON to
// <sniff>/) and maps the reply: 200 = plugin takes it, 286 = deny, else skip.
func zoraxySniff(t *testing.T, srv *httptest.Server, host, uri, ua string) (string, int) {
	t.Helper()
	req := httptest.NewRequest("GET", "http://"+host+uri, nil)
	req.Header.Set("User-Agent", ua)
	payload, _ := json.Marshal(plugin.EncodeForwardRequestPayload(req, "203.0.113.5"))
	resp, err := http.Post(srv.URL+SniffPath+"/", "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return "accept", 0
	case int(plugin.ControlStatusCode_DENY):
		st, _ := strconv.Atoi(resp.Header.Get("X-Zoraxy-Deny-Status"))
		return "deny", st
	default:
		return "skip", 0
	}
}

func sniffServer(app *App) *httptest.Server {
	mux := http.NewServeMux()
	plugin.NewPathRouter().RegisterDynamicSniffHandler(SniffPath, mux, app.Sniff)
	return httptest.NewServer(mux)
}

func TestMagicPacket(t *testing.T) {
	p, err := BuildMagicPacket("AA-BB-CC-DD-EE-FF")
	if err != nil || len(p) != 102 || !bytes.Equal(p[:6], bytes.Repeat([]byte{0xff}, 6)) {
		t.Fatalf("bad packet: %v %d", err, len(p))
	}
	if _, err := BuildMagicPacket("zz:zz"); err == nil {
		t.Fatal("expected error for invalid MAC")
	}
}

func TestConfigValidation(t *testing.T) {
	_, err := ParseConfig([]byte(`{"server":{"mac":"aa:bb:cc:dd:ee:ff","ip":"1.2.3.4"},"services":{"a":{"port":1}},"host_service_map":{"x.y":"b"}}`))
	if err == nil {
		t.Fatal("expected unknown service error")
	}
	cfg, err := ParseConfig([]byte(`{"server":{"mac":"aa:bb:cc:dd:ee:ff","ip":"1.2.3.4"},"services":{"A":{"port":1}},"host_service_map":{"X.Y":"a"}}`))
	if err != nil || cfg.Server.Timeout != 120 || cfg.HostServiceMap["x.y"] != "a" {
		t.Fatalf("defaults/normalize failed: %v %+v", err, cfg)
	}
}

func TestTemplateCreatedOnFirstStart(t *testing.T) {
	path := filepath.Join(t.TempDir(), ConfigFileName)
	_, created, err := LoadOrCreateConfig(path)
	if err != nil || !created {
		t.Fatalf("expected template: %v %v", created, err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestUnknownHostIsSkipped(t *testing.T) {
	app, sent := testApp(t, freePort(t), 1)
	srv := sniffServer(app)
	defer srv.Close()
	if r, _ := zoraxySniff(t, srv, "other.example.com", "/", ""); r != "skip" || *sent != 0 {
		t.Fatalf("got %s, sent %d", r, *sent)
	}
}

func TestReachableIsSkippedWithoutWake(t *testing.T) {
	port := freePort(t)
	l := listen(t, port)
	defer l.Close()
	app, sent := testApp(t, port, 1)
	srv := sniffServer(app)
	defer srv.Close()
	if r, _ := zoraxySniff(t, srv, "media.example.com:443", "/web", ""); r != "skip" || *sent != 0 {
		t.Fatalf("got %s, sent %d", r, *sent)
	}
}

func TestIgnoredRequestsAreDeniedWithoutWake(t *testing.T) {
	app, sent := testApp(t, freePort(t), 1)
	srv := sniffServer(app)
	defer srv.Close()
	if r, st := zoraxySniff(t, srv, "media.example.com", "/users/me?x=1", ""); r != "deny" || st != 503 {
		t.Fatalf("path rule: got %s %d", r, st)
	}
	if r, st := zoraxySniff(t, srv, "media.example.com", "/", "Some-Poller/1.0"); r != "deny" || st != 503 {
		t.Fatalf("ua rule: got %s %d", r, st)
	}
	if *sent != 0 {
		t.Fatalf("wake sent for ignored request")
	}
}

func TestHeldUntilServiceComesUp(t *testing.T) {
	port := freePort(t)
	app, sent := testApp(t, port, 3)
	srv := sniffServer(app)
	defer srv.Close()
	lc := make(chan net.Listener, 1)
	time.AfterFunc(400*time.Millisecond, func() { lc <- listen(t, port) })
	start := time.Now()
	r, _ := zoraxySniff(t, srv, "media.example.com", "/web/index.html", "Mozilla")
	defer (<-lc).Close()
	if r != "skip" || *sent != 1 || time.Since(start) < 300*time.Millisecond {
		t.Fatalf("got %s, sent %d, after %v", r, *sent, time.Since(start))
	}
}

func TestTimeoutDeniesAndCooldownPreventsSpam(t *testing.T) {
	app, sent := testApp(t, freePort(t), 0.3)
	srv := sniffServer(app)
	defer srv.Close()
	r1, st1 := zoraxySniff(t, srv, "media.example.com", "/", "")
	r2, _ := zoraxySniff(t, srv, "media.example.com", "/", "")
	if r1 != "deny" || st1 != 503 || r2 != "deny" || atomic.LoadInt32(sent) != 1 {
		t.Fatalf("got %s/%d %s, sent %d", r1, st1, r2, *sent)
	}
}

func TestConcurrentRequestsShareOneWake(t *testing.T) {
	app, sent := testApp(t, freePort(t), 0.5)
	srv := sniffServer(app)
	defer srv.Close()
	var wg sync.WaitGroup
	start := time.Now()
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); zoraxySniff(t, srv, "media.example.com", "/", "") }()
	}
	wg.Wait()
	if atomic.LoadInt32(sent) != 1 {
		t.Fatalf("expected 1 wake, got %d", *sent)
	}
	if time.Since(start) > 1500*time.Millisecond {
		t.Fatalf("requests were serialized: %v", time.Since(start))
	}
}

func TestHostOnly(t *testing.T) {
	cases := map[string]string{"A.example.com:443": "a.example.com", "[::1]:80": "::1", "x.y, z": "x.y"}
	for in, want := range cases {
		if got := hostOnly(in); got != want {
			t.Fatalf("%q -> %q, want %q", in, got, want)
		}
	}
}

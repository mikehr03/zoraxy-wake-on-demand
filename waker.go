package main

import (
	"bytes"
	"log"
	"net"
	"strconv"
	"sync"
	"time"
)

func secs(f float64) time.Duration { return time.Duration(f * float64(time.Second)) }

// BuildMagicPacket returns the 102-byte Wake-on-LAN payload.
func BuildMagicPacket(mac string) ([]byte, error) {
	hw, err := normalizeMAC(mac)
	if err != nil {
		return nil, err
	}
	pkt := bytes.Repeat([]byte{0xff}, 6)
	for i := 0; i < 16; i++ {
		pkt = append(pkt, hw...)
	}
	return pkt, nil
}

// Waker holds the shared wake state for all request goroutines.
type Waker struct {
	cfg *Config

	mu             sync.Mutex
	lastWake       time.Time
	reachableUntil map[int]time.Time

	remote     *Remote // nil: wake locally
	lastAsk    time.Time
	lastAnswer RemoteResult
	lastErr    error

	// overridable for tests
	sendPackets func() error
	dial        func(port int, timeout time.Duration) bool
}

func NewWaker(cfg *Config) *Waker {
	w := &Waker{cfg: cfg, reachableUntil: map[int]time.Time{}}
	w.sendPackets = w.sendMagicPackets
	w.dial = w.portOpen
	if cfg.Remote() {
		w.remote = NewRemote(cfg.WakeOnDemand)
	}
	return w
}

// Trigger describes the request that wants the server.
type Trigger struct {
	Host, Path, UserAgent, Client string
	Source                        string // request (default) or dashboard
}

// askRemote asks the container, sharing one answer between requests for a few seconds.
func (w *Waker) askRemote(key string, t Trigger) (RemoteResult, error) {
	w.mu.Lock()
	if !w.lastAsk.IsZero() && time.Since(w.lastAsk) < 5*time.Second {
		res, err := w.lastAnswer, w.lastErr
		w.mu.Unlock()
		return res, err
	}
	w.lastAsk = time.Now()
	w.mu.Unlock()
	res, err := w.remote.Wake(key, t.Host, t.Path, t.UserAgent, t.Client, t.Source)
	w.mu.Lock()
	w.lastAnswer, w.lastErr = res, err
	w.mu.Unlock()
	return res, err
}

// Wake wakes the server for a request and waits. With a container it asks the container
// first: blocked is its reason when it refuses (quiet hours, quarantine, UPS …).
func (w *Waker) Wake(key string, svc Service, t Trigger) (ok bool, waited time.Duration, sent bool, blocked string) {
	if w.IsReachable(svc.Port, true) {
		return true, 0, false, ""
	}
	if w.remote == nil {
		ok, waited, sent = w.WakeAndWait(svc)
		return ok, waited, sent, ""
	}
	log.Printf("%s is down - asking wake-on-demand", svc.Name)
	res, err := w.askRemote(key, t)
	switch {
	case err != nil && w.cfg.LocalFallback():
		log.Printf("%v - sending the magic packet myself", err)
		sent = w.maybeWake()
	case err != nil:
		log.Printf("%v", err)
		return false, 0, false, ""
	case res.Status == "blocked":
		log.Printf("wake-on-demand does not wake %s: %s", svc.Name, res.Reason)
		return false, 0, false, res.Reason
	default:
		sent = res.Status == "waking"
	}
	ok, waited = w.waitFor(svc)
	return ok, waited, sent, ""
}

func (w *Waker) portOpen(port int, timeout time.Duration) bool {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(w.cfg.Server.IP, strconv.Itoa(port)), timeout)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// IsReachable checks the port, using a short positive cache.
func (w *Waker) IsReachable(port int, useCache bool) bool {
	now := time.Now()
	if useCache {
		w.mu.Lock()
		until := w.reachableUntil[port]
		w.mu.Unlock()
		if until.After(now) {
			return true
		}
	}
	ok := w.dial(port, time.Second)
	w.mu.Lock()
	if ok {
		w.reachableUntil[port] = now.Add(secs(w.cfg.Server.ReachableCacheSeconds))
	} else {
		delete(w.reachableUntil, port)
	}
	w.mu.Unlock()
	return ok
}

func (w *Waker) sendMagicPackets() error {
	s := w.cfg.Server
	pkt, err := BuildMagicPacket(s.MAC)
	if err != nil {
		return err
	}
	addr, err := net.ResolveUDPAddr("udp4", net.JoinHostPort(s.Broadcast, strconv.Itoa(s.WakePort)))
	if err != nil {
		return err
	}
	conn, err := net.DialUDP("udp4", nil, addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	log.Printf("Sending %d magic packet(s) to %s via %s:%d", s.WakePackets, s.Name, s.Broadcast, s.WakePort)
	for i := 0; i < s.WakePackets; i++ {
		if _, err := conn.Write(pkt); err != nil {
			return err
		}
		if i < s.WakePackets-1 {
			time.Sleep(secs(s.WakePacketInterval))
		}
	}
	return nil
}

// maybeWake sends packets unless a wake happened within the cooldown.
func (w *Waker) maybeWake() bool {
	w.mu.Lock()
	if !w.lastWake.IsZero() && time.Since(w.lastWake) < secs(w.cfg.Server.WakeCooldown) {
		w.mu.Unlock()
		log.Printf("Wake cooldown active - waiting only")
		return false
	}
	w.lastWake = time.Now()
	w.mu.Unlock()
	// Sending happens outside the lock so no other request is blocked.
	if err := w.sendPackets(); err != nil {
		log.Printf("Failed to send magic packet: %v", err)
	}
	return true
}

func (w *Waker) waitFor(svc Service) (bool, time.Duration) {
	start := time.Now()
	deadline := start.Add(secs(w.cfg.Server.Timeout))
	for time.Now().Before(deadline) {
		if w.IsReachable(svc.Port, false) {
			elapsed := time.Since(start)
			log.Printf("%s reachable after %.1fs", svc.Name, elapsed.Seconds())
			return true, elapsed
		}
		time.Sleep(secs(w.cfg.Server.CheckInterval))
	}
	elapsed := time.Since(start)
	log.Printf("%s not reachable within %.0fs", svc.Name, elapsed.Seconds())
	return false, elapsed
}

// WakeAndWait returns (reachable, waited, wakeSent).
func (w *Waker) WakeAndWait(svc Service) (bool, time.Duration, bool) {
	if w.IsReachable(svc.Port, true) {
		return true, 0, false
	}
	log.Printf("%s is down - starting wake", svc.Name)
	sent := w.maybeWake()
	ok, elapsed := w.waitFor(svc)
	return ok, elapsed, sent
}

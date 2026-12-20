package main

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

// Config mirrors the config.yaml of the standalone wake-on-demand service,
// stored as JSON in the plugin folder (config.json).
type Config struct {
	Server         ServerConfig       `json:"server"`
	ForwardAuth    ForwardAuthConfig  `json:"forward_auth"`
	Services       map[string]Service `json:"services"`
	HostServiceMap map[string]string  `json:"host_service_map"`
	// Optional: let a wake-on-demand container decide and wake (see remote.go).
	WakeOnDemand *RemoteConfig `json:"wake_on_demand,omitempty"`
}

type ServerConfig struct {
	Name                  string  `json:"name"`
	MAC                   string  `json:"mac"`
	IP                    string  `json:"ip"`
	Broadcast             string  `json:"broadcast"`
	WakePort              int     `json:"wake_port"`
	WakePackets           int     `json:"wake_packets"`
	WakePacketInterval    float64 `json:"wake_packet_interval"`
	Timeout               float64 `json:"timeout"`
	CheckInterval         float64 `json:"check_interval"`
	WakeCooldown          float64 `json:"wake_cooldown"`
	ReachableCacheSeconds float64 `json:"reachable_cache_seconds"`
}

type ForwardAuthConfig struct {
	IgnoreWakePaths      []string `json:"ignore_wake_paths"`
	IgnoreWakeUserAgents []string `json:"ignore_wake_user_agents"`
}

type Service struct {
	Name string `json:"name"`
	Port int    `json:"port"`
}

// DefaultConfig is written on first start so users have a template to edit.
func DefaultConfig() *Config {
	return &Config{
		Server: ServerConfig{
			Name:      "Media Server",
			MAC:       "AA:BB:CC:DD:EE:FF",
			IP:        "192.168.1.50",
			Broadcast: "255.255.255.255",
		},
		ForwardAuth: ForwardAuthConfig{
			IgnoreWakePaths: []string{
				"/branding/configuration",
				"/users/me",
				"/displaypreferences/livetv",
				"/displaypreferences/usersettings",
			},
			IgnoreWakeUserAgents: []string{},
		},
		Services:       map[string]Service{"jellyfin": {Name: "Jellyfin", Port: 8096}},
		HostServiceMap: map[string]string{"jellyfin.example.com": "jellyfin"},
	}
}

func (c *Config) applyDefaults() {
	s := &c.Server
	if s.Name == "" {
		s.Name = "Server"
	}
	if s.Broadcast == "" {
		s.Broadcast = "255.255.255.255"
	}
	if s.WakePort == 0 {
		s.WakePort = 9
	}
	if s.WakePackets <= 0 {
		s.WakePackets = 3
	}
	if s.WakePacketInterval == 0 {
		s.WakePacketInterval = 0.4
	}
	if s.Timeout == 0 {
		s.Timeout = 120
	}
	if s.CheckInterval == 0 {
		s.CheckInterval = 1
	}
	if s.WakeCooldown == 0 {
		s.WakeCooldown = 300
	}
	if s.ReachableCacheSeconds == 0 {
		s.ReachableCacheSeconds = 5
	}
}

// normalize lower-cases keys and patterns so lookups are case-insensitive.
func (c *Config) normalize() {
	services := map[string]Service{}
	for k, v := range c.Services {
		if v.Name == "" {
			v.Name = k
		}
		services[strings.ToLower(k)] = v
	}
	c.Services = services

	hosts := map[string]string{}
	for h, s := range c.HostServiceMap {
		hosts[strings.ToLower(strings.TrimSpace(h))] = strings.ToLower(s)
	}
	c.HostServiceMap = hosts

	lower := func(in []string) []string {
		out := []string{}
		for _, v := range in {
			if v = strings.ToLower(strings.TrimSpace(v)); v != "" {
				out = append(out, v)
			}
		}
		return out
	}
	c.ForwardAuth.IgnoreWakePaths = lower(c.ForwardAuth.IgnoreWakePaths)
	c.ForwardAuth.IgnoreWakeUserAgents = lower(c.ForwardAuth.IgnoreWakeUserAgents)
	if c.WakeOnDemand != nil {
		c.WakeOnDemand.normalize()
	}
}

// Remote reports whether the container decides about wakes.
func (c *Config) Remote() bool { return c.WakeOnDemand.enabled() }

// LocalFallback reports whether the plugin sends the magic packet itself when the
// container is unreachable (or always, without a container).
func (c *Config) LocalFallback() bool {
	if !c.Remote() {
		return true
	}
	if c.WakeOnDemand.Fallback != nil && !*c.WakeOnDemand.Fallback {
		return false
	}
	_, err := normalizeMAC(c.Server.MAC)
	return err == nil
}

// Validate checks the config and returns a readable error.
func (c *Config) Validate() error {
	if c.Server.IP == "" {
		return errors.New("server.ip is required")
	}
	if c.Remote() {
		if err := c.WakeOnDemand.validate(); err != nil {
			return err
		}
		if c.Server.MAC != "" {
			if _, err := normalizeMAC(c.Server.MAC); err != nil {
				return err
			}
		}
	} else if _, err := normalizeMAC(c.Server.MAC); err != nil {
		return err
	}
	if len(c.Services) == 0 {
		return errors.New("at least one entry under services is required")
	}
	for k, s := range c.Services {
		if s.Port <= 0 || s.Port > 65535 {
			return fmt.Errorf("services.%s.port out of range: %d", k, s.Port)
		}
	}
	for h, s := range c.HostServiceMap {
		if _, ok := c.Services[s]; !ok {
			return fmt.Errorf("host_service_map[%s] points to unknown service %q", h, s)
		}
	}
	return nil
}

// ParseConfig parses, defaults, normalizes and validates JSON config data.
func ParseConfig(data []byte) (*Config, error) {
	cfg := &Config{}
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	cfg.applyDefaults()
	cfg.normalize()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// LoadOrCreateConfig reads path; if it does not exist a template is written.
func LoadOrCreateConfig(path string) (*Config, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		tmpl, _ := json.MarshalIndent(DefaultConfig(), "", "  ")
		if werr := os.WriteFile(path, tmpl, 0o600); werr != nil {
			return nil, false, werr
		}
		return nil, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	cfg, err := ParseConfig(data)
	return cfg, false, err
}

func normalizeMAC(mac string) ([]byte, error) {
	cleaned := strings.NewReplacer(":", "", "-", "", ".", "", " ", "").Replace(mac)
	b, err := hex.DecodeString(cleaned)
	if err != nil || len(b) != 6 {
		return nil, fmt.Errorf("invalid MAC address: %q", mac)
	}
	return b, nil
}

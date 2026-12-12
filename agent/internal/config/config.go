// Package config loads/saves the agent config (~/.config/tally/config.json, 0600)
// and resolves config/state directories with env overrides (see SPEC "Agent CLI").
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// DefaultSyncInterval is used when neither config nor server specify one. Hourly, because
// usage is uploaded as hourly totals and every sync wakes the server's database.
const DefaultSyncInterval = 3600

// ProviderConfig is the per-provider config block.
type ProviderConfig struct {
	Enabled *bool             `json:"enabled,omitempty"`
	APIKey  string            `json:"api_key,omitempty"`
	Options map[string]string `json:"options,omitempty"`
}

// Config is the on-disk config.
type Config struct {
	Server              string                     `json:"server,omitempty"`
	DeviceID            string                     `json:"device_id,omitempty"`
	Token               string                     `json:"token,omitempty"`
	UserEmail           string                     `json:"user_email,omitempty"`
	SyncIntervalSeconds int                        `json:"sync_interval_seconds,omitempty"`
	AutoUpdate          *bool                      `json:"auto_update,omitempty"`  // nil = on
	LivePricing         *bool                      `json:"live_pricing,omitempty"` // nil = on
	Providers           map[string]*ProviderConfig `json:"providers,omitempty"`

	path string
}

// Dir returns the config directory: $TALLY_CONFIG_DIR, else $XDG_CONFIG_HOME/tally,
// else ~/.config/tally (also on macOS, per SPEC).
func Dir() string {
	if d := os.Getenv("TALLY_CONFIG_DIR"); d != "" {
		return d
	}
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" && filepath.IsAbs(x) {
		return filepath.Join(x, "tally")
	}
	return filepath.Join(home(), ".config", "tally")
}

// StateDir returns the state/cache directory: $TALLY_STATE_DIR, else
// $XDG_STATE_HOME/tally, else ~/.local/state/tally.
func StateDir() string {
	if d := os.Getenv("TALLY_STATE_DIR"); d != "" {
		return d
	}
	if x := os.Getenv("XDG_STATE_HOME"); x != "" && filepath.IsAbs(x) {
		return filepath.Join(x, "tally")
	}
	return filepath.Join(home(), ".local", "state", "tally")
}

// Path is the config file path.
func Path() string { return filepath.Join(Dir(), "config.json") }

func home() string {
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		return h
	}
	return "."
}

// Load reads the config file (missing file → empty config).
func Load() (*Config, error) { return LoadFrom(Path()) }

// LoadFrom reads a config from an explicit path.
func LoadFrom(path string) (*Config, error) {
	c := &Config{path: path}
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			c.Providers = map[string]*ProviderConfig{}
			return c, nil
		}
		return c, err
	}
	if len(strings.TrimSpace(string(b))) > 0 {
		if err := json.Unmarshal(b, c); err != nil {
			return c, fmt.Errorf("parse %s: %w", path, err)
		}
	}
	if c.Providers == nil {
		c.Providers = map[string]*ProviderConfig{}
	}
	return c, nil
}

// Save writes the config atomically with mode 0600.
func (c *Config) Save() error {
	if c.path == "" {
		c.path = Path()
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(c.path), ".config-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), c.path); err != nil {
		return err
	}
	return os.Chmod(c.path, 0o600)
}

// FilePath returns where this config is stored.
func (c *Config) FilePath() string {
	if c.path == "" {
		return Path()
	}
	return c.path
}

// ServerURL resolves the server: $TALLY_SERVER, config.server, then def.
func (c *Config) ServerURL(def string) string {
	s := os.Getenv("TALLY_SERVER")
	if s == "" {
		s = c.Server
	}
	if s == "" {
		s = def
	}
	return strings.TrimRight(s, "/")
}

// CheckServerURL rejects a server the agent must not send its device token to or
// take updates from: anything but https, except plain http to a loopback host (a
// local dev server). Userinfo, query strings and fragments are refused too.
func CheckServerURL(s string) error {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || u.Opaque != "" {
		return fmt.Errorf("server %q is not a valid URL (expected https://host)", s)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("server %q must be a plain https://host URL", s)
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if IsLoopbackHost(u.Hostname()) {
			return nil
		}
		return fmt.Errorf("server %q uses plain http; use https (http is only allowed for localhost)", s)
	default:
		return fmt.Errorf("server %q must use https", s)
	}
}

// IsLoopbackHost reports whether host (no port) is localhost or a loopback IP.
func IsLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// AuthToken resolves the device token: $TALLY_TOKEN, then config.token.
func (c *Config) AuthToken() string {
	if t := os.Getenv("TALLY_TOKEN"); t != "" {
		return t
	}
	return c.Token
}

// Interval returns the configured sync interval in seconds (0 = not set).
func (c *Config) Interval() int { return c.SyncIntervalSeconds }

// AutoUpdateEnabled: the daemon updates itself daily unless TALLY_AUTO_UPDATE is
// 0/false/off/no or the config sets "auto_update": false.
func (c *Config) AutoUpdateEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("TALLY_AUTO_UPDATE"))) {
	case "0", "false", "off", "no":
		return false
	}
	return c.AutoUpdate == nil || *c.AutoUpdate
}

// LivePricingEnabled: each sync refreshes model prices from the public price list
// unless TALLY_LIVE_PRICING is 0/false/off/no or the config sets "live_pricing": false.
// Off, the agent keeps the prices it already has.
func (c *Config) LivePricingEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("TALLY_LIVE_PRICING"))) {
	case "0", "false", "off", "no":
		return false
	}
	return c.LivePricing == nil || *c.LivePricing
}

// Provider returns (creating) the config block for a provider.
func (c *Config) Provider(id string) *ProviderConfig {
	if c.Providers == nil {
		c.Providers = map[string]*ProviderConfig{}
	}
	p := c.Providers[id]
	if p == nil {
		p = &ProviderConfig{}
		c.Providers[id] = p
	}
	return p
}

// Enabled resolves whether a provider is enabled: explicit config wins, else def.
func (c *Config) Enabled(id string, def bool) bool {
	if p := c.Providers[id]; p != nil && p.Enabled != nil {
		return *p.Enabled
	}
	return def
}

// ExplicitlyEnabled reports whether the user explicitly enabled the provider.
func (c *Config) ExplicitlyEnabled(id string) bool {
	p := c.Providers[id]
	return p != nil && p.Enabled != nil && *p.Enabled
}

// SetEnabled records an explicit enable/disable.
func (c *Config) SetEnabled(id string, on bool) {
	v := on
	c.Provider(id).Enabled = &v
}

// APIKey resolves a provider key: config first, then the given env vars.
// Returns the key and where it came from ("config", env var name, or "").
func (c *Config) APIKey(id string, envKeys []string) (string, string) {
	if p := c.Providers[id]; p != nil && strings.TrimSpace(p.APIKey) != "" {
		return strings.TrimSpace(p.APIKey), "config"
	}
	for _, k := range envKeys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v, k
		}
	}
	return "", ""
}

// Options returns provider options (never nil).
func (c *Config) Options(id string) map[string]string {
	if p := c.Providers[id]; p != nil && p.Options != nil {
		return p.Options
	}
	return map[string]string{}
}

// Prune removes empty provider blocks.
func (c *Config) Prune() {
	for id, p := range c.Providers {
		if p == nil || (p.Enabled == nil && p.APIKey == "" && len(p.Options) == 0) {
			delete(c.Providers, id)
		}
	}
}

// Mask shortens a secret for display: "sk-or-…a1b2".
func Mask(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= 8 {
		return strings.Repeat("•", len(s))
	}
	n := 4
	if len(s) >= 20 {
		n = 6
	}
	return s[:n] + "…" + s[len(s)-4:]
}

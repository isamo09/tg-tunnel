// Package serverconfig owns the editable command-line server configuration.
package serverconfig

import (
	"encoding/json"
	"fmt"
	"github.com/isamo09/tg-tunnel/internal/general"
	"os"
	"path/filepath"
	"time"
)

type Config struct {
	Mode          string        `json:"mode"`
	Port          int           `json:"port"`
	WebPort       int           `json:"webPort"`
	Secret        string        `json:"secret,omitempty"`
	DCIP          string        `json:"dcIP"`
	TCPFallback   bool          `json:"tcpFallback"`
	NoPanel       bool          `json:"noPanel"`
	AutoUpdate    bool          `json:"autoUpdate"`
	UpdateChannel string        `json:"updateChannel"`
	StatsInterval string        `json:"statsInterval"`
	General       general.Rules `json:"general"`
	TunInterface  string        `json:"tunInterface,omitempty"`
}

func Default(channel string) Config {
	return Config{Mode: "telegram", Port: 1443, DCIP: "2:149.154.167.220,4:149.154.167.220", UpdateChannel: channel, StatsInterval: "1m", General: general.Defaults()}
}
func Path() string {
	d, e := os.UserConfigDir()
	if e != nil {
		return "tg-tunnel-server.json"
	}
	return filepath.Join(d, "tg-tunnel", "server.json")
}
func Load(path string, defaults Config) (Config, error) {
	c := defaults
	b, e := os.ReadFile(path)
	if os.IsNotExist(e) {
		if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			return c, e
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if os.IsExist(err) {
			return Load(path, defaults)
		}
		if err != nil {
			return c, err
		}
		enc := json.NewEncoder(f)
		enc.SetIndent("", "  ")
		e = enc.Encode(c)
		closeErr := f.Close()
		if e == nil {
			e = closeErr
		}
		if e != nil {
			os.Remove(path)
		}
		return c, e
	}
	if e != nil {
		return c, e
	}
	if e = json.Unmarshal(b, &c); e != nil {
		return c, e
	}
	if c.Mode != "telegram" && c.Mode != "general" && c.Mode != "both" && c.Mode != "vpn" {
		return c, fmt.Errorf("mode must be telegram, general, both or vpn")
	}
	if c.Port < 0 || c.Port > 65535 || c.WebPort < 0 || c.WebPort > 65535 {
		return c, fmt.Errorf("invalid port")
	}
	if d, e := time.ParseDuration(c.StatsInterval); e != nil || d < 0 {
		return c, fmt.Errorf("invalid statsInterval")
	}
	if c.General, e = general.Normalize(c.General); e != nil {
		return c, e
	}
	return c, nil
}

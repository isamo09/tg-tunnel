// Package settings persists per-user update preferences and the MTProto secret.
package settings

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
)

type Config struct {
	Channel         string `json:"channel"`
	ChannelExplicit bool   `json:"channelExplicit"`
	Auto            bool   `json:"auto"`
	Debug           bool   `json:"debug"`
	SystemVPN       bool   `json:"systemVPN"`
	Width           int    `json:"width"`
	Height          int    `json:"height"`
	Secret          string `json:"secret"`
}

func path(name string) (string, error) {
	d, e := os.UserConfigDir()
	if e != nil {
		return "", e
	}
	d = filepath.Join(d, "tg-tunnel")
	if e = os.MkdirAll(d, 0700); e != nil {
		return "", e
	}
	return filepath.Join(d, name+".json"), nil
}
func Load(name, channel string) (Config, error) {
	c := Config{Channel: channel, SystemVPN: true}
	p, e := path(name)
	if e != nil {
		return c, e
	}
	b, e := os.ReadFile(p)
	if e == nil {
		if e = json.Unmarshal(b, &c); e != nil {
			return c, e
		}
	} else if !os.IsNotExist(e) {
		return c, e
	}
	if !c.ChannelExplicit || (c.Channel != "stable" && c.Channel != "prerelease") {
		c.Channel = channel
	}
	if c.Secret == "" {
		var secret [16]byte
		if _, e = rand.Read(secret[:]); e != nil {
			return c, e
		}
		c.Secret = hex.EncodeToString(secret[:])
		e = Save(name, c)
	}
	return c, e
}
func Save(name string, c Config) error {
	p, e := path(name)
	if e != nil {
		return e
	}
	b, e := json.MarshalIndent(c, "", "  ")
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(p), ".settings-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(b); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(f.Name(), p)
}

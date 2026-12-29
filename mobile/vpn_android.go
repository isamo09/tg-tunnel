package mobile

import (
	"fmt"
	"sync"
	"time"

	"github.com/isamo09/tg-tunnel/internal/tunnel"
)

// AppMatcher is implemented by Android's active VPN service.
type AppMatcher interface {
	MatchApp(source string, sourcePort int, destination string, destinationPort int) bool
}

var vpnMu sync.Mutex
var vpnSession *tunnel.Session

func StartVPN(fd int, matcher AppMatcher) error {
	vpnMu.Lock()
	defer vpnMu.Unlock()
	if vpnSession != nil {
		select {
		case <-vpnSession.Done():
			vpnSession = nil
		default:
			return nil
		}
	}
	mu.Lock()
	m := proxy
	mu.Unlock()
	if m == nil || !m.Status().General.Running {
		return fmt.Errorf("general proxy not running")
	}
	dev, e := tunnel.NewFD(fd)
	if e != nil {
		return fmt.Errorf("duplicate TUN: %w", e)
	}
	var match tunnel.Match
	if matcher != nil {
		match = matcher.MatchApp
	}
	s, e := tunnel.New(dev, m.General, 1500, match)
	if e != nil {
		return e
	}
	vpnSession = s
	return nil
}

func StopVPN() {
	vpnMu.Lock()
	s := vpnSession
	vpnSession = nil
	vpnMu.Unlock()
	if s != nil {
		s.CloseWithin(2 * time.Second)
	}
}

// VPNHealth is a non-blocking status snapshot; only the worker calls it.
func VPNHealth() string {
	vpnMu.Lock()
	s := vpnSession
	vpnMu.Unlock()
	if s == nil {
		return ""
	}
	return s.Error()
}

// VPNPackets reports IP packet counters for local diagnostics.
func VPNPackets() string {
	vpnMu.Lock()
	s := vpnSession
	vpnMu.Unlock()
	if s == nil {
		return "0 / 0"
	}
	rx, tx := s.Packets()
	return fmt.Sprintf("%d / %d", rx, tx)
}

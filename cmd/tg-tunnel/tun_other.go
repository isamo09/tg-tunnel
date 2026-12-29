//go:build windows || (darwin && !ios)

package main

import (
	"fmt"
	"github.com/isamo09/tg-tunnel/internal/general"
	"github.com/isamo09/tg-tunnel/internal/systemvpn"
)

func startServerTUN(name string, p *general.Proxy) (func(), error) {
	if name != "" && name != "auto" {
		return nil, fmt.Errorf("VPN on this platform requires automatic TUN creation; use -tun-interface auto")
	}
	s, e := systemvpn.Start(p)
	if e != nil {
		return nil, e
	}
	return s.Close, nil
}

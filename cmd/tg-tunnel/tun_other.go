//go:build !linux || android

package main

import (
	"fmt"
	"github.com/isamo09/tg-tunnel/internal/general"
)

func startServerTUN(name string, p *general.Proxy) (func(), error) {
	return nil, fmt.Errorf("server TUN is currently Linux-only; use mode general for explicit HTTP/HTTPS proxy on this platform")
}

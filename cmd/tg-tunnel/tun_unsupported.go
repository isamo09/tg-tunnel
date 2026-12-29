//go:build (!linux && !windows && !darwin) || android || ios

package main

import (
	"fmt"
	"github.com/isamo09/tg-tunnel/internal/general"
)

func startServerTUN(name string, p *general.Proxy) (func(), error) {
	return nil, fmt.Errorf("system TUN unavailable on this platform")
}

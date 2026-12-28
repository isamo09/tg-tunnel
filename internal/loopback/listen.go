// Package loopback binds only to localhost. A requested port is a preference,
// not a requirement: Windows can reserve an otherwise unused port.
package loopback

import (
	"fmt"
	"net"
	"strconv"
)

// Listen tries the requested port atomically, then lets the OS allocate a free
// ephemeral port on any bind failure. No port scanning or process killing.
func Listen(preferred int) (net.Listener, error) {
	if preferred < 0 || preferred > 65535 {
		return nil, fmt.Errorf("invalid port: %d", preferred)
	}
	bind := func(port int) (net.Listener, error) {
		return net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	}
	ln, err := bind(preferred)
	if err == nil || preferred == 0 {
		return ln, err
	}
	ln, fallbackErr := bind(0)
	if fallbackErr != nil {
		return nil, fmt.Errorf("preferred port %d: %v; automatic port: %w", preferred, err, fallbackErr)
	}
	return ln, nil
}

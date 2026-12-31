package main

import (
	"errors"
	"net"
	"time"
)

// listenAlone opens a TCP port only when nobody answers there: macOS lets one program have the port on all addresses
// and another one on 127.0.0.1, and one of them never hears anything.
func listenAlone(addr string) (net.Listener, error) {
	if _, port, err := net.SplitHostPort(addr); err == nil {
		if c, err := net.DialTimeout("tcp4", "127.0.0.1:"+port, 300*time.Millisecond); err == nil {
			c.Close()
			return nil, errors.New("another program answers on this port")
		}
	}
	return net.Listen("tcp", addr)
}

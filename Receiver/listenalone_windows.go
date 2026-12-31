package main

import (
	"context"
	"net"
	"syscall"
)

// listenAlone opens a TCP port exclusively: otherwise Windows lets two programs open the same port, and one of them
// never hears anything.
func listenAlone(addr string) (net.Listener, error) {
	const soExclusiveAddrUse = ^4
	lc := net.ListenConfig{Control: func(_, _ string, c syscall.RawConn) error {
		var err error
		if e := c.Control(func(fd uintptr) {
			err = syscall.SetsockoptInt(syscall.Handle(fd), syscall.SOL_SOCKET, soExclusiveAddrUse, 1)
		}); e != nil {
			return e
		}
		return err
	}}
	return lc.Listen(context.Background(), "tcp", addr)
}

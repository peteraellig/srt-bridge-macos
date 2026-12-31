package camnet

import "net"

func listenTCP(at string) (net.Listener, error) { return net.Listen("tcp4", at) }

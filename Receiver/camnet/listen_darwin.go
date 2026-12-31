package camnet

// macOS lets an ordinary program open a port below 1024 (web page of a camera: 80 and 443) only on all addresses at
// once, not on a single one. So all cameras share one listener per port; a connection goes to the camera whose address
// was called, and one to any other address of this Mac is closed at once.

import (
	"net"
	"net/netip"
	"sync"
)

func listenTCP(at string) (net.Listener, error) {
	ap, err := netip.ParseAddrPort(at)
	if err != nil {
		return nil, err
	}
	if ap.Port() >= 1024 {
		return net.Listen("tcp4", at)
	}
	return listenShared(ap)
}

type sharedPort struct {
	ln    net.Listener
	parts map[netip.Addr]*partListener
}

var shared = struct {
	sync.Mutex
	ports map[uint16]*sharedPort
}{ports: map[uint16]*sharedPort{}}

type partListener struct {
	at    netip.AddrPort
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func listenShared(at netip.AddrPort) (net.Listener, error) {
	if !OnThisPC(at.Addr().String()) {
		return nil, &net.OpError{Op: "listen", Net: "tcp4", Addr: net.TCPAddrFromAddrPort(at), Err: errNotHere}
	}
	shared.Lock()
	defer shared.Unlock()
	s := shared.ports[at.Port()]
	if s == nil {
		ln, err := net.Listen("tcp4", netip.AddrPortFrom(netip.IPv4Unspecified(), at.Port()).String())
		if err != nil {
			return nil, err
		}
		s = &sharedPort{ln: ln, parts: map[netip.Addr]*partListener{}}
		shared.ports[at.Port()] = s
		go s.accept()
	}
	if s.parts[at.Addr()] != nil {
		return nil, &net.OpError{Op: "listen", Net: "tcp4", Addr: net.TCPAddrFromAddrPort(at), Err: errInUse}
	}
	p := &partListener{at: at, conns: make(chan net.Conn, 16), done: make(chan struct{})}
	s.parts[at.Addr()] = p
	return p, nil
}

type listenError string

func (e listenError) Error() string { return string(e) }

const (
	errNotHere = listenError("this Mac does not have the address")
	errInUse   = listenError("address already in use")
)

func (s *sharedPort) accept() {
	for {
		c, err := s.ln.Accept()
		if err != nil {
			return // closed with the last camera
		}
		var p *partListener
		if a, ok := c.LocalAddr().(*net.TCPAddr); ok {
			shared.Lock()
			p = s.parts[a.AddrPort().Addr().Unmap()]
			shared.Unlock()
		}
		if p == nil {
			c.Close()
			continue
		}
		select {
		case p.conns <- c:
		default:
			c.Close()
		}
	}
}

func (p *partListener) Accept() (net.Conn, error) {
	select {
	case <-p.done:
		return nil, net.ErrClosed
	case c := <-p.conns:
		return c, nil
	}
}

func (p *partListener) Addr() net.Addr { return net.TCPAddrFromAddrPort(p.at) }

func (p *partListener) Close() error {
	p.once.Do(func() {
		shared.Lock()
		defer shared.Unlock()
		close(p.done)
		s := shared.ports[p.at.Port()]
		delete(s.parts, p.at.Addr())
		if len(s.parts) == 0 {
			s.ln.Close()
			delete(shared.ports, p.at.Port())
		}
		for {
			select {
			case c := <-p.conns:
				c.Close()
			default:
				return
			}
		}
	})
	return nil
}

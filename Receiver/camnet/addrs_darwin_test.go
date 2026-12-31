package camnet

// macOS only has 127.0.0.1 for itself; the second address is that of a network adapter. The tests of receiver and
// sender cannot run at the same time.
func testAddrs() (cam, room string) {
	for _, a := range Adapters() {
		if len(a.Addrs) > 0 {
			return "127.0.0.1", a.Addrs[0]
		}
	}
	return "127.0.0.1", "127.0.0.2" // no network: the tests fail
}

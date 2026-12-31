package main

// IPv6: every device has its own public address, so there is nothing to detect from outside and nothing to
// forward. The interface shows this PC's global IPv6 addresses; a caller with IPv6 calls one of them directly
// (the router's firewall must let the UDP port in). Windows keeps a stable address and temporary ones that
// change daily; only the stable one is fit to give to callers.

type IPv6Addr struct {
	IP        string `json:"ip"`
	Adapter   string `json:"adapter"`
	Temporary bool   `json:"temporary"` // random suffix that Windows replaces regularly (privacy address)
}

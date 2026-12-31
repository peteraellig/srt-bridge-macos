package main

import "testing"

func TestParseIfconfigIPv6(t *testing.T) {
	out := []byte(`lo0: flags=8049<UP,LOOPBACK,RUNNING,MULTICAST> mtu 16384
	inet6 ::1 prefixlen 128
en0: flags=8863<UP,BROADCAST,SMART,RUNNING,SIMPLEX,MULTICAST> mtu 1500
	inet6 fe80::1c2b:3d4e:5f60:7182%en0 prefixlen 64 secured scopeid 0xe
	inet6 2001:db8:1:2:aaaa:bbbb:cccc:dddd prefixlen 64 autoconf temporary
	inet6 2001:db8:1:2::10 prefixlen 64 autoconf secured
	inet6 2001:db8:1:2::99 prefixlen 64 deprecated autoconf temporary
	inet6 fd00::5 prefixlen 64 autoconf secured
	inet 192.168.1.20 netmask 0xffffff00 broadcast 192.168.1.255
en5: flags=8822<BROADCAST,SMART,SIMPLEX,MULTICAST> mtu 1500
	inet6 2001:db8:9::1 prefixlen 64 autoconf secured
`)
	got := parseIfconfigIPv6(out)
	want := []IPv6Addr{
		{IP: "2001:db8:1:2::10", Adapter: "en0"},
		{IP: "2001:db8:1:2:aaaa:bbbb:cccc:dddd", Adapter: "en0", Temporary: true},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

package main

// Network settings: the state of the macOS firewall and the public address by STUN.

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"time"
)

// FirewallState says whether devices in the network can reach the SRT port
// and, with remote access on, the HTTPS port, and with WHIP on, the WHIP port.
type FirewallState struct {
	Ports     string `json:"ports"`     // "21101" or "21101-21108"
	Rule      bool   `json:"rule"`      // a rule with our name exists
	Match     bool   `json:"match"`     // the rules open everything that is needed (UDP, and TCP if remote access is on)
	UDPMatch  bool   `json:"udpMatch"`  // the SRT rule opens all of these ports for UDP (it may open more)
	WebPort   int    `json:"webPort"`   // TCP port of remote access; 0 = remote access is off
	WebMatch  bool   `json:"webMatch"`  // the rule for remote access opens it
	WhipPort  int    `json:"whipPort"`  // TCP and UDP port of the WHIP input; 0 = WHIP is off
	WhipMatch bool   `json:"whipMatch"` // the WHIP rule opens it for TCP and UDP
	Detail    string `json:"detail"`    // why the state could not be read
	// MacFw, on macOS only: the Application Firewall allows programs, not ports. "off" = it is off,
	// "allowed" / "blocked" = this program is in its list, "ask" = on, this program not in the list yet,
	// "blockall" = it blocks every incoming connection.
	MacFw string `json:"macFw,omitempty"`
}


// detectPublicIPv4 asks a STUN server which address this site has on the
// internet (one binding request, RFC 5389), as FastVideo and FastIntercom do.
func detectPublicIPv4() (string, error) {
	conn, err := net.Dial("udp4", "stun.cloudflare.com:3478")
	if err != nil {
		return "", err
	}
	defer conn.Close()
	req := make([]byte, 20)
	binary.BigEndian.PutUint16(req[0:], 0x0001)
	binary.BigEndian.PutUint32(req[4:], 0x2112A442)
	rand.Read(req[8:])
	buf := make([]byte, 2048)
	for try := 0; try < 2; try++ {
		conn.SetDeadline(time.Now().Add(3 * time.Second))
		if _, err := conn.Write(req); err != nil {
			return "", err
		}
		n, err := conn.Read(buf)
		if err != nil || n < 20 || string(buf[8:20]) != string(req[8:20]) {
			continue
		}
		end := 20 + int(binary.BigEndian.Uint16(buf[2:]))
		if end > n {
			end = n
		}
		for pos := 20; pos+4 <= end; {
			kind, length := binary.BigEndian.Uint16(buf[pos:]), int(binary.BigEndian.Uint16(buf[pos+2:]))
			if pos+4+length > end {
				break
			}
			v := buf[pos+4 : pos+4+length]
			if (kind == 0x0020 || kind == 0x0001) && len(v) >= 8 && v[1] == 1 {
				raw := binary.BigEndian.Uint32(v[4:])
				if kind == 0x0020 {
					raw ^= 0x2112A442
				}
				ip := make(net.IP, 4)
				binary.BigEndian.PutUint32(ip, raw)
				return ip.String(), nil
			}
			pos += 4 + length + (4-length%4)%4
		}
	}
	return "", errors.New("no answer from the STUN server (outgoing UDP blocked?)")
}

package camnet

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Reads, and writes nothing to the system: the real adding needs administrator rights.
func TestAdaptersAndScript(t *testing.T) {
	list, dir := Adapters(), t.TempDir()
	const exe = "/Applications/it's x.app/Contents/MacOS/p"
	for _, a := range list {
		t.Logf("%d %q %q %v nets=%v", a.Index, a.Name, a.What, a.Addrs, a.nets)
	}
	for _, s := range []string{"", "8.8.8.8", "127.0.0.5", "abc", "192.168.1.5; rm x"} {
		if _, err := (Change{Adapter: 1, Add: []string{s}}).script(exe, dir); err == nil {
			t.Errorf("%q accepted", s)
		}
	}
	for _, s := range []string{"", "127.0.0.1", "192.168.1.5", "abc"} {
		if _, err := (Change{Add: []string{s}}).script(exe, dir); err == nil {
			t.Errorf("%q accepted for this Mac only", s)
		}
	}
	file := filepath.Join(dir, daemonLabel+"p.plist")
	// The script itself, with harmless stand-ins for the commands that need the administrator.
	run := func(text string) {
		t.Helper()
		if out, err := exec.Command("/bin/sh", "-n", "-c", text).CombinedOutput(); err != nil {
			t.Fatalf("%v %s\n%s", err, out, text)
		}
		for _, tool := range []string{"/sbin/ifconfig", "/bin/launchctl", "/usr/sbin/chown", "/usr/libexec/ApplicationFirewall/socketfilterfw"} {
			lines := strings.Split(text, "\n")
			for i, l := range lines {
				if strings.HasPrefix(l, tool+" ") {
					lines[i] = ": " + strings.TrimPrefix(l, tool)
				}
				if strings.HasPrefix(l, "for i in") {
					lines[i] = ":"
				}
			}
			text = strings.Join(lines, "\n")
		}
		if out, err := exec.Command("/bin/sh", "-c", text).CombinedOutput(); err != nil {
			t.Fatalf("%v %s\n%s", err, out, text)
		}
	}
	text, err := Change{Add: []string{"127.77.1.41", "127.77.1.42"}}.script(exe, dir)
	if err != nil || !strings.Contains(text, "ifconfig lo0 alias 127.77.1.41 255.255.255.255 ||") {
		t.Fatal(err, text)
	}
	run(text)
	if out, err := exec.Command("/usr/bin/plutil", "-lint", file).CombinedOutput(); err != nil {
		t.Fatalf("%s", out)
	}
	if k := kept(file); !slices.Equal(k, []string{"lo0/127.77.1.41/255.255.255.255", "lo0/127.77.1.42/255.255.255.255"}) {
		t.Fatal(k)
	}
	if out, err := exec.Command("/bin/sh", "-n", "-c", keeper).CombinedOutput(); err != nil {
		t.Fatalf("%s", out)
	}
	for _, a := range list {
		if len(a.nets) == 0 {
			continue
		}
		text, err := Change{Adapter: a.Index, Add: []string{"10.213.77.9"}, Remove: []string{"127.77.1.41"}, Rule: "x"}.script(exe, dir)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(text, "ifconfig "+a.What+" alias 10.213.77.9 255.255.255.0 ") || !strings.Contains(text, `--add '/Applications/it'\''s x.app`) {
			t.Fatal(text)
		}
		run(text)
		if k := kept(file); !slices.Equal(k, []string{"lo0/127.77.1.42/255.255.255.255", a.What + "/10.213.77.9/255.255.255.0"}) {
			t.Fatal(k)
		}
		if _, err := (Change{Adapter: a.Index, Add: []string{"10.213.77.255"}}).script(exe, dir); err == nil {
			t.Error("broadcast address accepted")
		}
		for _, n := range a.nets {
			if n.Addr().IsPrivate() && n.Bits() < 31 {
				if !OnThisPC(n.Addr().String()) {
					t.Error("own address not found")
				}
				if _, err := (Change{Adapter: a.Index, Add: []string{n.Masked().Addr().String()}}).script(exe, dir); err == nil {
					t.Error("network address accepted")
				}
			}
		}
		break
	}
	// Something this program did not add is never deleted without being named.
	if text, _ := (Change{Remove: []string{"10.213.77.8"}}).script(exe, dir); text != "" {
		t.Fatal(text)
	}
	text, _ = Change{Remove: []string{"127.77.1.41", "127.77.1.42", "10.213.77.9"}}.script(exe, dir)
	run(text)
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Error("the file stays without addresses")
	}
}

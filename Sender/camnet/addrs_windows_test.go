package camnet

import (
	"fmt"
	"os"
)

// The tests of receiver and sender may run at the same time.
func testAddrs() (cam, room string) {
	own := fmt.Sprintf("127.%d.%d.", 1+os.Getpid()>>2%250, 1+os.Getpid()>>10%250)
	return own + "41", own + "42"
}

package main

// The macOS windows «Open» and «Save as» for productions (filedialog_darwin.m), in front of the window of the program.

/*
#cgo LDFLAGS: -framework UniformTypeIdentifiers
#include <stdlib.h>
int fvAskPath(int save, const char *title, const char *start, char *out, int size);
int fvAskReplace(const char *title, const char *text);
*/
import "C"

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"unsafe"
)

var dialogOpen sync.Mutex

// askPath opens the window and returns the chosen path, "" when it was cancelled. start is offered at first.
func askPath(save bool, title, start string) (string, error) {
	if !dialogOpen.TryLock() {
		return "", errors.New("a file window is open already")
	}
	defer dialogOpen.Unlock()
	ctitle, cstart := C.CString(title), C.CString(start)
	defer C.free(unsafe.Pointer(ctitle))
	defer C.free(unsafe.Pointer(cstart))
	flag := C.int(0)
	if save {
		flag = 1
	}
	out := make([]byte, 4096)
	switch C.fvAskPath(flag, ctitle, cstart, (*C.char)(unsafe.Pointer(&out[0])), C.int(len(out))) {
	case 0:
		return "", nil
	case 1:
		path, _, _ := strings.Cut(string(out), "\x00")
		return path, nil
	}
	return "", errors.New("the file window needs the program's own window: start it as an app")
}

func askReplace(name string) bool {
	title := C.CString(fmt.Sprintf("There is a production %q in the list already.", name))
	text := C.CString("Replace it?")
	defer C.free(unsafe.Pointer(title))
	defer C.free(unsafe.Pointer(text))
	return C.fvAskReplace(title, text) == 1
}

// sameFolder: macOS normally does not tell capital letters apart.
func sameFolder(a, b string) bool { return strings.EqualFold(filepath.Clean(a), filepath.Clean(b)) }

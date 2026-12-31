package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

// The preview rate for the media processes: a 4-byte file in the temporary folder that this program and every media
// process map into memory (mmap), the counterpart of the named file mapping on Windows. --preview-map passes its path;
// media/platform.h maps it read-only. Same approach as FastVideo Receiver.
func initPreviewControl() {
	path := filepath.Join(os.TempDir(), fmt.Sprintf("FastVideoSender-preview-%d", os.Getpid()))
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		log.Printf("preview control: %v", err)
		return
	}
	defer f.Close()
	if err := f.Truncate(4); err != nil {
		log.Printf("preview control: %v", err)
		return
	}
	b, err := syscall.Mmap(int(f.Fd()), 0, 4, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		log.Printf("preview control: %v", err)
		return
	}
	previewMap = path
	previewShared = (*int32)(unsafe.Pointer(&b[0]))
}

// closePreviewControl removes the file (the media processes have ended by then).
func closePreviewControl() {
	if previewMap != "" {
		os.Remove(previewMap)
	}
}

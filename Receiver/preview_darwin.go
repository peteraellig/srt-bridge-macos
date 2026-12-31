package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

// The shared block is a small file in the temporary folder that this program and the media processes map into
// memory (mmap); --preview-map passes its path. It is removed when the receiver ends (removePreviewControl).
func initPreviewControl() {
	path := filepath.Join(os.TempDir(), fmt.Sprintf("FastVideoReceiver-preview-%d", os.Getpid()))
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

func removePreviewControl() {
	if previewMap != "" {
		os.Remove(previewMap)
	}
}

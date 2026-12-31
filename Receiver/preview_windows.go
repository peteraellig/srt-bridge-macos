package main

import (
	"fmt"
	"log"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

func initPreviewControl() {
	previewMap = fmt.Sprintf("Local\\FastVideoReceiver-preview-%d", os.Getpid())
	name, _ := windows.UTF16PtrFromString(previewMap)
	h, err := windows.CreateFileMapping(windows.InvalidHandle, nil, windows.PAGE_READWRITE, 0, 4, name)
	if err != nil {
		log.Printf("preview control: %v", err)
		previewMap = ""
		return
	}
	address, err := windows.MapViewOfFile(h, windows.FILE_MAP_WRITE, 0, 0, 4)
	if err != nil {
		log.Printf("preview control: %v", err)
		previewMap = ""
		return
	}
	previewShared = *(**int32)(unsafe.Pointer(&address))
}

func removePreviewControl() {}

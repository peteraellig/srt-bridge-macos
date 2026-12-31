package main

import (
	"io/fs"
	"net/http"
)

func webFileServer(static fs.FS) http.Handler { return http.FileServerFS(static) }

package main

// Only so that this tree still compiles for Windows: the real file belongs to the Windows sources.

import "net/http"

type windowReopen struct{}

var reopen windowReopen

func (windowReopen) start(string)                                                             {}
func (windowReopen) handlers(*http.ServeMux, func(http.ResponseWriter, *http.Request, error)) {}

package main

import "net/http"

// productionDialogs: name "" in the answer = cancelled. In the tests other functions take the place of the windows.
func productionDialogs(mux *http.ServeMux, e *Engine, ask func(save bool, title, start string) (string, error), replace func(name string) bool) {
	type result struct {
		Name   string `json:"name"`
		Path   string `json:"path"`
		Listed bool   `json:"listed"` // it is in the list of this program
	}
	mux.HandleFunc("POST /api/import-production", sameOrigin(func(w http.ResponseWriter, r *http.Request) {
		path, err := ask(false, "Import a production", "")
		var name string
		if err == nil && path != "" {
			name, err = e.importProduction(path, replace)
		}
		if err != nil {
			answer(w, err)
			return
		}
		writeJSON(w, result{name, path, name != ""})
	}))
	mux.HandleFunc("POST /api/save-production-as", sameOrigin(func(w http.ResponseWriter, r *http.Request) {
		var name string
		var listed bool
		path, err := ask(true, "Save the production as", e.saveAsStart())
		if err == nil && path != "" {
			name, listed, err = e.saveProductionAs(path)
		}
		if err != nil {
			answer(w, err)
			return
		}
		writeJSON(w, result{name, path, listed})
	}))
}

package main

import "net/http"

// productionDialogs: name "" in the answer = cancelled. In the tests other functions take the place of the windows.
func productionDialogs(mux *http.ServeMux, h *Hub, o *Output, ask func(save bool, title, start string) (string, error), replace func(name string) bool) {
	type result struct {
		Name   string `json:"name"`
		Path   string `json:"path"`
		Listed bool   `json:"listed"` // it is in the list of this program
	}
	mux.HandleFunc("POST /api/import-production", sameOrigin(func(w http.ResponseWriter, r *http.Request) {
		path, err := ask(false, "Import a production", "")
		var name string
		if err == nil && path != "" {
			name, err = h.importProduction(path, replace)
		}
		if err != nil {
			jsonError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, result{name, path, name != ""})
	}))
	mux.HandleFunc("POST /api/save-production-as", sameOrigin(func(w http.ResponseWriter, r *http.Request) {
		var name string
		var listed bool
		path, err := ask(true, "Save the production as", h.saveAsStart())
		if err == nil && path != "" {
			name, listed, err = h.saveProductionAs(o, path)
		}
		if err != nil {
			jsonError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, result{name, path, listed})
	}))
}

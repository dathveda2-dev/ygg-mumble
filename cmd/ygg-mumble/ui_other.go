//go:build !windows

package main

import (
	"context"
	"encoding/json"
	"io/fs"
	"log"
	"net/http"
	"os"

	"ygg-mumble-win/internal/app"
	"ygg-mumble-win/internal/web"
)

var previewServer *http.Server

func platformHooks() app.PlatformHooks {
	return app.PlatformHooks{
		IsAdmin: func() bool { return os.Geteuid() == 0 },
		Quit: func() {
			if previewServer != nil {
				_ = previewServer.Shutdown(context.Background())
			}
		},
	}
}

func runUI(ctrl *app.Controller) {
	sub, err := fs.Sub(web.StaticFS, "static")
	if err != nil {
		log.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.FS(sub)))
	mux.HandleFunc("/api/invoke", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			Method  string          `json:"method"`
			Payload json.RawMessage `json:"payload"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		res, err := ctrl.Dispatch(req.Method, req.Payload)
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(res)
	})

	addr := "127.0.0.1:8765"
	previewServer = &http.Server{Addr: addr, Handler: mux}
	log.Printf("YggMumble Linux preview UI running at http://%s/", addr)
	if err := previewServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

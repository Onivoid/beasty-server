// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"beasty/server/internal/auth"
	"beasty/server/internal/relay"
)

func main() {
	addr := os.Getenv("BEASTY_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	mux := http.NewServeMux()
	mux.Handle("/", relay.New(log).Handler())
	mux.Handle("/auth/", auth.New(auth.FromEnv(), log).Handler())
	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Info("event", "event", "listen")
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Info("event", "event", "listen_failed")
		os.Exit(1)
	}
}

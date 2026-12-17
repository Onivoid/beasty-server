// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"beasty/server/internal/auth"
	"beasty/server/internal/relay"
	"beasty/server/internal/stats/sqlite"
)

func main() {
	addr := os.Getenv("BEASTY_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	hub := relay.New(log)
	if pepper := os.Getenv("BEASTY_STATS_PEPPER"); pepper != "" {
		db, err := sqlite.Open(statsPath())
		if err != nil {
			log.Info("event", "event", "stats_closed")
		} else {
			hub.UseStats(pepper, db)
		}
	}
	mux := http.NewServeMux()
	mux.Handle("/", hub.Handler())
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

func statsPath() string {
	if path := os.Getenv("BEASTY_STATS_PATH"); path != "" {
		return path
	}
	exe, err := os.Executable()
	if err != nil {
		return "beasty-stats.sqlite"
	}
	return filepath.Join(filepath.Dir(exe), "beasty-stats.sqlite")
}

// SPDX-License-Identifier: AGPL-3.0-or-later

// Package sqlite stores counters in a file beside the process.
// The pepper never enters this file. Neither does a name or an image.
package sqlite

import (
	"database/sql"
	"encoding/hex"
	"errors"
	"regexp"

	"beasty/server/internal/stats"

	_ "modernc.org/sqlite"
)

var counterName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

type DB struct {
	db *sql.DB
}

func Open(path string) (*DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS stats (
		stat_key TEXT NOT NULL,
		counter TEXT NOT NULL,
		value INTEGER NOT NULL,
		PRIMARY KEY (stat_key, counter)
	)`); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &DB{db: db}, nil
}

func (d *DB) Close() error {
	return d.db.Close()
}

func (d *DB) Add(key []byte, counter string, delta int64) error {
	hexKey, err := check(key, counter)
	if err != nil || delta == 0 {
		if err != nil {
			return err
		}
		return errors.New("stats")
	}
	_, err = d.db.Exec(`
		INSERT INTO stats (stat_key, counter, value) VALUES (?, ?, ?)
		ON CONFLICT (stat_key, counter) DO UPDATE SET value = value + excluded.value
	`, hexKey, counter, delta)
	if err != nil {
		return stats.ErrClosed
	}
	return nil
}

func (d *DB) Get(key []byte) (map[string]int64, error) {
	if len(key) != 32 {
		return nil, errors.New("stats")
	}
	rows, err := d.db.Query(`SELECT counter, value FROM stats WHERE stat_key = ?`, hex.EncodeToString(key))
	if err != nil {
		return nil, stats.ErrClosed
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var name string
		var value int64
		if err := rows.Scan(&name, &value); err != nil {
			return nil, stats.ErrClosed
		}
		out[name] = value
	}
	if err := rows.Err(); err != nil {
		return nil, stats.ErrClosed
	}
	return out, nil
}

func check(key []byte, counter string) (string, error) {
	if len(key) != 32 || !counterName.MatchString(counter) {
		return "", errors.New("stats")
	}
	return hex.EncodeToString(key), nil
}

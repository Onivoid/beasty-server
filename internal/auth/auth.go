// SPDX-License-Identifier: AGPL-3.0-or-later

// Package auth reads a public profile from Twitch or Discord.
// The access token lives in the exchange call, then it is dropped.
// Nothing here is written to disk, and the log never sees the name,
// the image, the provider id, or the token.
package auth

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"sync"
	"time"
)

const ticketTTL = 2 * time.Minute

type Profile struct {
	Provider    string
	ProviderID  string
	DisplayName string
	AvatarURL   string
}

type Config struct {
	PublicOrigin  string
	TwitchID      string
	TwitchSecret  string
	DiscordID     string
	DiscordSecret string
	endpoints     endpoints
}

func FromEnv() Config {
	origin := strings.TrimRight(os.Getenv("BEASTY_PUBLIC_ORIGIN"), "/")
	if origin == "" {
		origin = "http://localhost:5173"
	}
	return Config{
		PublicOrigin:  origin,
		TwitchID:      os.Getenv("TWITCH_CLIENT_ID"),
		TwitchSecret:  os.Getenv("TWITCH_CLIENT_SECRET"),
		DiscordID:     os.Getenv("DISCORD_CLIENT_ID"),
		DiscordSecret: os.Getenv("DISCORD_CLIENT_SECRET"),
	}
}

type memory struct {
	mu    sync.Mutex
	items map[string]item
}

type item struct {
	profile   Profile
	roomToken string
	hasRoom   bool
	deadline  time.Time
}

func (m *memory) put(profile Profile, roomToken string, hasRoom bool) (string, error) {
	id, err := randomID()
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.items == nil {
		m.items = map[string]item{}
	}
	m.sweep(time.Now())
	m.items[id] = item{profile: profile, roomToken: roomToken, hasRoom: hasRoom, deadline: time.Now().Add(ticketTTL)}
	return id, nil
}

// take returns the value once. A second call is a miss.
func (m *memory) take(id string) (item, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sweep(time.Now())
	it, ok := m.items[id]
	if !ok {
		return item{}, false
	}
	delete(m.items, id)
	return it, true
}

func (m *memory) sweep(now time.Time) {
	for id, it := range m.items {
		if now.After(it.deadline) {
			delete(m.items, id)
		}
	}
}

func randomID() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}

func validToken(token string) bool {
	if len(token) != 32 {
		return false
	}
	for _, r := range token {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f':
		default:
			return false
		}
	}
	return true
}

var errProvider = errors.New("auth_failed")

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func ready(id, secret string) bool {
	return id != "" && secret != ""
}

// SPDX-License-Identifier: AGPL-3.0-or-later

// Package room keeps one match in memory. It relays nothing by itself
// and it does not simulate. Profile fields stay here until detach, then
// they are cleared. Nothing in this package writes them anywhere.
package room

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"
)

const (
	MaxPlayers      = 12
	InputsPerSecond = 40
)

var (
	ErrRoomFull     = errors.New("room_full")
	ErrLocked       = errors.New("room_locked")
	ErrNotOwner     = errors.New("not_owner")
	ErrOwnerPresent = errors.New("owner_present")
	ErrPaused       = errors.New("room_paused")
	ErrRateLimited  = errors.New("rate_limited")
	ErrUnknown      = errors.New("bad_message")
)

type Profile struct {
	Provider    string
	ProviderID  string
	DisplayName string
	AvatarURL   string
}

type Player struct {
	ID    string
	Owner bool

	online  bool
	profile Profile
}

type Room struct {
	mu       sync.Mutex
	id       string
	token    string
	ownerKey string
	locked   bool
	paused   bool
	ownerID  string
	players  map[string]*Player
	inputs   map[string]*inputWindow
}

type inputWindow struct {
	start time.Time
	n     int
}

func New() (*Room, error) {
	id, err := randomHex(16)
	if err != nil {
		return nil, err
	}
	token, err := randomHex(16)
	if err != nil {
		return nil, err
	}
	ownerKey, err := randomHex(16)
	if err != nil {
		return nil, err
	}
	return &Room{
		id:       id,
		token:    token,
		ownerKey: ownerKey,
		paused:   true,
		players:  map[string]*Player{},
		inputs:   map[string]*inputWindow{},
	}, nil
}

func (r *Room) ID() string       { return r.id }
func (r *Room) Token() string    { return r.token }
func (r *Room) OwnerKey() string { return r.ownerKey }

func (r *Room) Paused() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.paused
}

func (r *Room) OwnerID() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ownerID
}

func (r *Room) Len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.players)
}

// Join adds a player. claim is true only after the owner key matched.
// A returning owner keeps the same id and the room leaves pause.
func (r *Room) Join(claim bool, profile Profile) (*Player, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if claim {
		if r.ownerID != "" {
			p := r.players[r.ownerID]
			if p.online {
				return nil, false, ErrOwnerPresent
			}
			p.online = true
			p.profile = profile
			r.paused = false
			return p, true, nil
		}
		if len(r.players) >= MaxPlayers {
			return nil, false, ErrRoomFull
		}
		p := newPlayer(true, profile)
		r.ownerID = p.ID
		r.players[p.ID] = p
		r.paused = false
		return p, false, nil
	}
	if r.locked {
		return nil, false, ErrLocked
	}
	limit := MaxPlayers
	if r.ownerID == "" {
		limit = MaxPlayers - 1
	}
	if len(r.players) >= limit {
		return nil, false, ErrRoomFull
	}
	p := newPlayer(false, profile)
	r.players[p.ID] = p
	return p, false, nil
}

// SessionKey is HMAC-SHA256(pepper, provider and stable id). Without a stable
// id it is the HMAC of the normalized name. The name itself is not returned.
// An empty pepper yields no key, and the caller keeps playing.
func (r *Room) SessionKey(id, pepper string) []byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	if pepper == "" {
		return nil
	}
	p := r.players[id]
	if p == nil {
		return nil
	}
	mac := hmac.New(sha256.New, []byte(pepper))
	if p.profile.ProviderID != "" {
		_, _ = mac.Write([]byte(p.profile.Provider))
		_, _ = mac.Write([]byte{0})
		_, _ = mac.Write([]byte(p.profile.ProviderID))
	} else {
		name := strings.ToLower(strings.TrimSpace(p.profile.DisplayName))
		if name == "" {
			return nil
		}
		_, _ = mac.Write([]byte(name))
	}
	return mac.Sum(nil)
}

// Name is the display name kept in memory for this player. Callers may put it
// on a presence frame. They do not log it.
func (r *Room) Name(id string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.players[id]
	if p == nil {
		return ""
	}
	return p.profile.DisplayName
}

// Detach drops a viewer. An owner stays reserved, profile cleared, room paused.
func (r *Room) Detach(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.players[id]
	if p == nil {
		return
	}
	if p.Owner {
		p.online = false
		p.profile = Profile{}
		r.paused = true
		return
	}
	delete(r.players, id)
	delete(r.inputs, id)
}

func (r *Room) AdmitSnapshot(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.players[id]
	if p == nil || !p.Owner || !p.online {
		return ErrNotOwner
	}
	return nil
}

func (r *Room) AdmitInput(id string, now time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.paused || r.ownerID == "" {
		return ErrPaused
	}
	p := r.players[id]
	if p == nil || p.Owner || !p.online {
		return ErrNotOwner
	}
	w := r.inputs[id]
	if w == nil || now.Sub(w.start) >= time.Second {
		r.inputs[id] = &inputWindow{start: now, n: 1}
		return nil
	}
	if w.n >= InputsPerSecond {
		return ErrRateLimited
	}
	w.n++
	return nil
}

func (r *Room) AdmitObject(id string) error {
	return r.AdmitSnapshot(id)
}

func (r *Room) Kick(by, target string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.players[by]
	if p == nil || !p.Owner || !p.online {
		return ErrNotOwner
	}
	t := r.players[target]
	if t == nil || t.Owner {
		return ErrUnknown
	}
	delete(r.players, target)
	delete(r.inputs, target)
	return nil
}

func (r *Room) SetLocked(by string, locked bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.players[by]
	if p == nil || !p.Owner || !p.online {
		return ErrNotOwner
	}
	r.locked = locked
	return nil
}

func (r *Room) Locked() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.locked
}

func newPlayer(owner bool, profile Profile) *Player {
	return &Player{
		ID:      mustHex(8),
		Owner:   owner,
		online:  true,
		profile: profile,
	}
}

func mustHex(n int) string {
	s, err := randomHex(n)
	if err != nil {
		panic(err)
	}
	return s
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// KeyMatches reports whether given is the owner key. A wrong length is not a match.
func KeyMatches(stored, given string) bool {
	a, errA := hex.DecodeString(stored)
	b, errB := hex.DecodeString(given)
	if errA != nil || errB != nil || len(a) == 0 || len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare(a, b) == 1
}

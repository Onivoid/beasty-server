// SPDX-License-Identifier: AGPL-3.0-or-later

// Package protocol is the versioned relay contract.
// A snapshot is copied through as the owner sent it. The server does not
// read positions. A player object may carry weight, the mass in kilograms.
package protocol

import (
	"encoding/json"
	"errors"
)

const Version = 1

const (
	TypeJoin      = "join"
	TypeInput     = "input"
	TypeSnapshot  = "snapshot"
	TypeObjectCmd = "object_cmd"
	TypeKick      = "kick"
	TypeLock      = "lock"
	TypeError     = "error"
	TypeWelcome   = "welcome"
	TypePresence  = "presence"
)

const (
	PresenceJoin   = "join"
	PresenceLeave  = "leave"
	PresencePause  = "pause"
	PresenceResume = "resume"
)

const (
	CodeBadMessage   = "bad_message"
	CodeRoomNotFound = "room_not_found"
	CodeRoomFull     = "room_full"
	CodeRoomLocked   = "room_locked"
	CodeNotOwner     = "not_owner"
	CodeOwnerPresent = "owner_present"
	CodeKicked       = "kicked"
)

var ErrBadMessage = errors.New(CodeBadMessage)

type Header struct {
	V    int    `json:"v"`
	Type string `json:"type"`
}

type Join struct {
	V           int    `json:"v"`
	Type        string `json:"type"`
	Token       string `json:"token"`
	OwnerKey    string `json:"ownerKey,omitempty"`
	Provider    string `json:"provider,omitempty"`
	ProviderID  string `json:"providerId,omitempty"`
	DisplayName string `json:"displayName,omitempty"`
	AvatarURL   string `json:"avatarUrl,omitempty"`
}

type Kick struct {
	V        int    `json:"v"`
	Type     string `json:"type"`
	PlayerID string `json:"playerId"`
}

type Lock struct {
	V      int    `json:"v"`
	Type   string `json:"type"`
	Locked bool   `json:"locked"`
}

func Decode(raw []byte) (Header, error) {
	var h Header
	if err := json.Unmarshal(raw, &h); err != nil || h.V != Version || h.Type == "" {
		return Header{}, ErrBadMessage
	}
	return h, nil
}

func DecodeJoin(raw []byte) (Join, error) {
	h, err := Decode(raw)
	if err != nil {
		return Join{}, err
	}
	if h.Type != TypeJoin {
		return Join{}, ErrBadMessage
	}
	var j Join
	if err := json.Unmarshal(raw, &j); err != nil {
		return Join{}, ErrBadMessage
	}
	j.Provider = clip(j.Provider, 16)
	j.ProviderID = clip(j.ProviderID, 64)
	j.DisplayName = clip(j.DisplayName, 40)
	j.AvatarURL = clip(j.AvatarURL, 200)
	return j, nil
}

func Error(code string) []byte {
	return must(struct {
		V    int    `json:"v"`
		Type string `json:"type"`
		Code string `json:"code"`
	}{Version, TypeError, code})
}

func Welcome(playerID, roomID string, owner, paused bool) []byte {
	return must(struct {
		V        int    `json:"v"`
		Type     string `json:"type"`
		PlayerID string `json:"playerId"`
		RoomID   string `json:"roomId"`
		Owner    bool   `json:"owner"`
		Paused   bool   `json:"paused"`
	}{Version, TypeWelcome, playerID, roomID, owner, paused})
}

func Presence(playerID, kind, name string) []byte {
	return must(struct {
		V           int    `json:"v"`
		Type        string `json:"type"`
		PlayerID    string `json:"playerId"`
		Kind        string `json:"kind"`
		DisplayName string `json:"displayName,omitempty"`
	}{Version, TypePresence, playerID, kind, name})
}

// StampPlayer sets the sender on a relayed input. The client cannot choose this id.
func StampPlayer(raw []byte, playerID string) ([]byte, error) {
	var msg map[string]json.RawMessage
	if err := json.Unmarshal(raw, &msg); err != nil {
		return nil, err
	}
	id, err := json.Marshal(playerID)
	if err != nil {
		return nil, err
	}
	msg["playerId"] = id
	return json.Marshal(msg)
}

func must(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

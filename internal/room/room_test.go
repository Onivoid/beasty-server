// SPDX-License-Identifier: AGPL-3.0-or-later

package room

import (
	"bytes"
	"testing"
	"time"
)

func TestKeyMatches(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if !KeyMatches(r.OwnerKey(), r.OwnerKey()) {
		t.Fatal("same key")
	}
	if KeyMatches(r.OwnerKey(), r.Token()) || KeyMatches(r.OwnerKey(), "") || KeyMatches(r.OwnerKey(), "zz") {
		t.Fatal("wrong key matched")
	}
	if len(r.Token()) != 32 || len(r.OwnerKey()) != 32 || r.Token() == r.OwnerKey() {
		t.Fatalf("token %d key %d", len(r.Token()), len(r.OwnerKey()))
	}
}

func TestJoinPauseKickAndLock(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if !r.Paused() {
		t.Fatal("a room without an owner is paused")
	}
	owner, rejoined, err := r.Join(true, Profile{DisplayName: "Ada", Provider: "twitch", ProviderID: "9"})
	if err != nil || rejoined || !owner.Owner || r.Paused() {
		t.Fatal(err, rejoined, owner)
	}
	if owner.profile.DisplayName != "Ada" {
		t.Fatal("name kept for the connection")
	}
	viewer, _, err := r.Join(false, Profile{DisplayName: "Bea"})
	if err != nil || viewer.Owner {
		t.Fatal(err)
	}

	if err := r.AdmitSnapshot(viewer.ID); err != ErrNotOwner {
		t.Fatalf("viewer snapshot: %v", err)
	}
	if err := r.AdmitSnapshot(owner.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.AdmitObject(viewer.ID); err != ErrNotOwner {
		t.Fatal(err)
	}

	now := time.Unix(100, 0)
	for i := 0; i < InputsPerSecond; i++ {
		if err := r.AdmitInput(viewer.ID, now); err != nil {
			t.Fatalf("input %d: %v", i, err)
		}
	}
	if err := r.AdmitInput(viewer.ID, now); err != ErrRateLimited {
		t.Fatalf("limit: %v", err)
	}
	if err := r.AdmitInput(viewer.ID, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	r.Detach(owner.ID)
	if !r.Paused() || r.OwnerID() != owner.ID {
		t.Fatal("owner slot lost")
	}
	if r.players[owner.ID].profile.DisplayName != "" {
		t.Fatal("name kept after detach")
	}
	if err := r.AdmitInput(viewer.ID, now); err != ErrPaused {
		t.Fatalf("paused: %v", err)
	}
	if err := r.AdmitSnapshot(owner.ID); err != ErrNotOwner {
		t.Fatal(err)
	}

	again, rejoined, err := r.Join(true, Profile{DisplayName: "Ada"})
	if err != nil || !rejoined || again.ID != owner.ID || r.Paused() {
		t.Fatal(err, rejoined, again)
	}

	if err := r.SetLocked(viewer.ID, true); err != ErrNotOwner {
		t.Fatal(err)
	}
	if err := r.SetLocked(owner.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.Join(false, Profile{}); err != ErrLocked {
		t.Fatalf("locked: %v", err)
	}
	if err := r.Kick(viewer.ID, owner.ID); err != ErrNotOwner {
		t.Fatal(err)
	}
	if err := r.Kick(owner.ID, viewer.ID); err != nil {
		t.Fatal(err)
	}
	if r.Len() != 1 {
		t.Fatalf("len %d", r.Len())
	}
	if err := r.Kick(owner.ID, viewer.ID); err != ErrUnknown {
		t.Fatal(err)
	}
}

func TestTwelfthViewerIsRefusedUntilTheOwnerExists(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < MaxPlayers-1; i++ {
		if _, _, err := r.Join(false, Profile{}); err != nil {
			t.Fatalf("viewer %d: %v", i, err)
		}
	}
	if _, _, err := r.Join(false, Profile{}); err != ErrRoomFull {
		t.Fatalf("12th viewer: %v", err)
	}
	if _, _, err := r.Join(true, Profile{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.Join(false, Profile{}); err != ErrRoomFull {
		t.Fatal(err)
	}
}

func TestSecondOwnerIsRefused(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.Join(true, Profile{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.Join(true, Profile{}); err != ErrOwnerPresent {
		t.Fatal(err)
	}
}

func TestSessionKeyIgnoresTheLabelWhenTheIDIsStable(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	player, _, err := r.Join(true, Profile{Provider: "twitch", ProviderID: "9", DisplayName: "Ada"})
	if err != nil {
		t.Fatal(err)
	}
	if r.SessionKey(player.ID, "") != nil {
		t.Fatal("no pepper, no key")
	}
	first := r.SessionKey(player.ID, "pepper")
	r.Detach(player.ID)
	again, _, err := r.Join(true, Profile{Provider: "twitch", ProviderID: "9", DisplayName: "Bea"})
	if err != nil {
		t.Fatal(err)
	}
	second := r.SessionKey(again.ID, "pepper")
	if !bytes.Equal(first, second) || bytes.Contains(first, []byte("Ada")) {
		t.Fatal("key changed with the label, or kept the name")
	}
	named, _, err := r.Join(false, Profile{DisplayName: "  Ada  "})
	if err != nil {
		t.Fatal(err)
	}
	onlyName := r.SessionKey(named.ID, "pepper")
	if bytes.Equal(onlyName, first) || onlyName == nil {
		t.Fatal("a name without an id must not share the provider key")
	}
}

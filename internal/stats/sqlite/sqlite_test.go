// SPDX-License-Identifier: AGPL-3.0-or-later

package sqlite_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"beasty/server/internal/room"
	"beasty/server/internal/stats/sqlite"
)

func TestTheSamePlayerFindsTheCounter(t *testing.T) {
	const (
		pepper = "pepper-stays-out-of-the-file"
		name   = "AdaShouldNotBeStored"
		avatar = "https://cdn.example/ada-face.png"
		id     = "twitch-id-should-not-be-stored"
	)
	dir := t.TempDir()
	path := filepath.Join(dir, "beasty-stats.sqlite")
	db, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	rm, err := room.New()
	if err != nil {
		t.Fatal(err)
	}
	player, _, err := rm.Join(true, room.Profile{
		Provider:    "twitch",
		ProviderID:  id,
		DisplayName: name,
		AvatarURL:   avatar,
	})
	if err != nil {
		t.Fatal(err)
	}
	key := rm.SessionKey(player.ID, pepper)
	if err := db.Add(key, "visits", 1); err != nil {
		t.Fatal(err)
	}
	rm.Detach(player.ID)
	again, rejoined, err := rm.Join(true, room.Profile{
		Provider:    "twitch",
		ProviderID:  id,
		DisplayName: "A different label",
		AvatarURL:   avatar,
	})
	if err != nil || !rejoined {
		t.Fatal(err, rejoined)
	}
	if err := db.Add(rm.SessionKey(again.ID, pepper), "visits", 1); err != nil {
		t.Fatal(err)
	}
	got, err := db.Get(key)
	if err != nil {
		t.Fatal(err)
	}
	if got["visits"] != 2 {
		t.Fatalf("visits %d", got["visits"])
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{name, avatar, id, pepper, "A different label"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatalf("the file contains %q", secret)
		}
	}
}

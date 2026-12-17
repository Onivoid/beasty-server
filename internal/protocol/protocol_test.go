// SPDX-License-Identifier: AGPL-3.0-or-later

package protocol

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDecodeRejectsABadVersion(t *testing.T) {
	if _, err := Decode([]byte(`{"v":2,"type":"join"}`)); err != ErrBadMessage {
		t.Fatalf("version: %v", err)
	}
	if _, err := Decode([]byte(`not json`)); err != ErrBadMessage {
		t.Fatalf("json: %v", err)
	}
}

func TestDecodeJoinKeepsTheContractFields(t *testing.T) {
	raw := []byte(`{"v":1,"type":"join","token":"abc","ownerKey":"def","provider":"twitch","providerId":"9","displayName":"Ada","avatarUrl":"https://cdn/a"}`)
	j, err := DecodeJoin(raw)
	if err != nil {
		t.Fatal(err)
	}
	if j.Token != "abc" || j.OwnerKey != "def" || j.Provider != "twitch" || j.ProviderID != "9" {
		t.Fatalf("%+v", j)
	}
	if j.DisplayName != "Ada" || j.AvatarURL != "https://cdn/a" {
		t.Fatalf("profile: %+v", j)
	}
}

func TestDecodeJoinClipsALongName(t *testing.T) {
	name := strings.Repeat("é", 50)
	raw := []byte(`{"v":1,"type":"join","token":"t","displayName":"` + name + `"}`)
	j, err := DecodeJoin(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len([]rune(j.DisplayName)) != 40 {
		t.Fatalf("len %d", len([]rune(j.DisplayName)))
	}
}

func TestDecodeJoinRejectsAnotherType(t *testing.T) {
	if _, err := DecodeJoin([]byte(`{"v":1,"type":"snapshot"}`)); err != ErrBadMessage {
		t.Fatal(err)
	}
}

func TestWelcomeAndErrorRoundTrip(t *testing.T) {
	h, err := Decode(Welcome("p", "r", true, false))
	if err != nil || h.Type != TypeWelcome {
		t.Fatal(err, h)
	}
	h, err = Decode(Error(CodeNotOwner))
	if err != nil || h.Type != TypeError {
		t.Fatal(err, h)
	}
	h, err = Decode(Presence("p", PresencePause, ""))
	if err != nil || h.Type != TypePresence {
		t.Fatal(err, h)
	}
	var named map[string]any
	if err := json.Unmarshal(Presence("p", PresenceJoin, "Bleu"), &named); err != nil {
		t.Fatal(err)
	}
	if named["displayName"] != "Bleu" || named["kind"] != PresenceJoin {
		t.Fatalf("%v", named)
	}
}

func TestStampPlayerOverwritesTheSender(t *testing.T) {
	out, err := StampPlayer([]byte(`{"v":1,"type":"input","seq":4,"moveX":1,"playerId":"spoof"}`), "abc")
	if err != nil {
		t.Fatal(err)
	}
	var msg map[string]any
	if err := json.Unmarshal(out, &msg); err != nil {
		t.Fatal(err)
	}
	if msg["playerId"] != "abc" || msg["seq"].(float64) != 4 || msg["moveX"].(float64) != 1 {
		t.Fatalf("%s", out)
	}
}

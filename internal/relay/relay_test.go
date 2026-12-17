// SPDX-License-Identifier: AGPL-3.0-or-later

package relay_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"beasty/server/internal/protocol"
	"beasty/server/internal/relay"
	"beasty/server/internal/room"
)

type created struct {
	ID       string `json:"id"`
	Token    string `json:"token"`
	OwnerKey string `json:"ownerKey"`
}

func start(t *testing.T) (*httptest.Server, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	srv := httptest.NewServer(relay.New(log).Handler())
	t.Cleanup(srv.Close)
	return srv, &buf
}

func createRoom(t *testing.T, srv *httptest.Server) created {
	t.Helper()
	res, err := http.Post(srv.URL+"/rooms", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("status %d", res.StatusCode)
	}
	var out created
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if len(out.Token) != 32 || len(out.OwnerKey) != 32 || out.Token == out.OwnerKey || out.ID == "" {
		t.Fatalf("%+v", out)
	}
	return out
}

func wsURL(srv *httptest.Server) string {
	return "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
}

func dial(t *testing.T, srv *httptest.Server) *websocket.Conn {
	t.Helper()
	conn, _, err := websocket.Dial(t.Context(), wsURL(srv), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(websocket.StatusNormalClosure, "") })
	return conn
}

func send(t *testing.T, conn *websocket.Conn, payload string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := conn.Write(ctx, websocket.MessageText, []byte(payload)); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, conn *websocket.Conn) map[string]any {
	t.Helper()
	return decode(t, readRaw(t, conn))
}

func readRaw(t *testing.T, conn *websocket.Conn) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	_, raw, err := conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func decode(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var msg map[string]any
	if err := json.Unmarshal(raw, &msg); err != nil {
		t.Fatal(err)
	}
	return msg
}

func join(t *testing.T, conn *websocket.Conn, meta created, owner bool, name string) map[string]any {
	t.Helper()
	msg := map[string]any{
		"v":           1,
		"type":        protocol.TypeJoin,
		"token":       meta.Token,
		"displayName": name,
		"providerId":  "provider-" + name,
	}
	if owner {
		msg["ownerKey"] = meta.OwnerKey
	}
	raw, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := conn.Write(ctx, websocket.MessageText, raw); err != nil {
		t.Fatal(err)
	}
	return read(t, conn)
}

func playerID(t *testing.T, msg map[string]any) string {
	t.Helper()
	id, _ := msg["playerId"].(string)
	if id == "" {
		t.Fatalf("no player id %+v", msg)
	}
	return id
}

type downStore struct{}

func (downStore) Add([]byte, string, int64) error { return errors.New("down") }
func (downStore) Get([]byte) (map[string]int64, error) {
	return nil, errors.New("down")
}

func TestJoinContinuesWhenStatsAreDown(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, nil))
	hub := relay.New(log)
	hub.UseStats("pepper", downStore{})
	srv := httptest.NewServer(hub.Handler())
	t.Cleanup(srv.Close)
	meta := createRoom(t, srv)
	conn := dial(t, srv)
	hello := join(t, conn, meta, true, "AdaShouldNotBeLogged")
	if hello["type"] != protocol.TypeWelcome {
		t.Fatalf("welcome %+v", hello)
	}
	if !strings.Contains(buf.String(), "stats_failed") || strings.Contains(buf.String(), "AdaShouldNotBeLogged") {
		t.Fatalf("log %s", buf.String())
	}
}

func TestTwoClientsAndARejectedSnapshot(t *testing.T) {
	srv, log := start(t)
	meta := createRoom(t, srv)
	owner := dial(t, srv)
	viewer := dial(t, srv)
	hello := join(t, owner, meta, true, "NameShouldNotBeLoggedZZ")
	if hello["type"] != protocol.TypeWelcome || hello["owner"] != true || hello["roomId"] != meta.ID {
		t.Fatalf("owner welcome %+v", hello)
	}
	other := join(t, viewer, meta, false, "OtherNameShouldNotBeLogged")
	if other["owner"] != false {
		t.Fatalf("viewer welcome %+v", other)
	}
	presence := read(t, owner)
	if presence["type"] != protocol.TypePresence || presence["kind"] != protocol.PresenceJoin || presence["displayName"] != "OtherNameShouldNotBeLogged" {
		t.Fatalf("presence %+v", presence)
	}

	snapshot := `{"v":1,"type":"snapshot","tick":1,"players":[{"id":"p","weight":18,"position":{"x":1,"y":2,"z":3}}]}`
	send(t, viewer, snapshot)
	rejected := read(t, viewer)
	if rejected["type"] != protocol.TypeError || rejected["code"] != protocol.CodeNotOwner {
		t.Fatalf("reject %+v", rejected)
	}
	send(t, viewer, `{"v":1,"type":"input","seq":4}`)
	forwardedInput := read(t, owner)
	if forwardedInput["type"] != protocol.TypeInput || forwardedInput["playerId"] != playerID(t, other) {
		t.Fatalf("intruder snapshot reached the owner: %+v", forwardedInput)
	}

	send(t, owner, snapshot)
	got := readRaw(t, viewer)
	if string(got) != snapshot {
		t.Fatalf("forwarded %s", got)
	}

	text := log.String()
	for _, secret := range []string{
		"NameShouldNotBeLoggedZZ",
		"OtherNameShouldNotBeLogged",
		meta.Token,
		meta.OwnerKey,
		"provider-NameShouldNotBeLoggedZZ",
	} {
		if strings.Contains(text, secret) {
			t.Fatalf("log contains %q\n%s", secret, text)
		}
	}
	if !strings.Contains(text, meta.ID) {
		t.Fatal("room id missing from the log")
	}
}

func TestInputLimitLockKickAndPause(t *testing.T) {
	srv, _ := start(t)
	meta := createRoom(t, srv)
	owner := dial(t, srv)
	viewer := dial(t, srv)
	ownerHello := join(t, owner, meta, true, "owner")
	viewerHello := join(t, viewer, meta, false, "viewer")
	read(t, owner)

	for i := 0; i < 40; i++ {
		send(t, viewer, `{"v":1,"type":"input","seq":1}`)
	}
	send(t, viewer, `{"v":1,"type":"input","seq":41}`)
	for i := 0; i < 40; i++ {
		msg := read(t, owner)
		if msg["seq"] != float64(1) {
			t.Fatalf("input %d %+v", i, msg)
		}
	}
	time.Sleep(time.Second + 50*time.Millisecond)
	send(t, viewer, `{"v":1,"type":"input","seq":99}`)
	next := read(t, owner)
	if next["seq"] != float64(99) {
		t.Fatalf("rate limit let seq 41 through: %+v", next)
	}

	send(t, viewer, `{"v":1,"type":"object_cmd","id":"box"}`)
	denied := read(t, viewer)
	if denied["code"] != protocol.CodeNotOwner {
		t.Fatalf("object %+v", denied)
	}
	cmd := `{"v":1,"type":"object_cmd","id":"box"}`
	send(t, owner, cmd)
	if string(readRaw(t, viewer)) != cmd {
		t.Fatal("object not forwarded")
	}

	_ = owner.Close(websocket.StatusNormalClosure, "")
	paused := read(t, viewer)
	if paused["kind"] != protocol.PresencePause {
		t.Fatalf("pause %+v", paused)
	}
	send(t, viewer, `{"v":1,"type":"input","seq":7}`)
	back := dial(t, srv)
	again := join(t, back, meta, true, "owner")
	if again["playerId"] != playerID(t, ownerHello) || again["paused"] != false {
		t.Fatalf("resume %+v", again)
	}
	resumed := read(t, viewer)
	if resumed["kind"] != protocol.PresenceResume {
		t.Fatalf("resume notice %+v", resumed)
	}
	send(t, viewer, `{"v":1,"type":"input","seq":8}`)
	resumedInput := read(t, back)
	if resumedInput["seq"] != float64(8) {
		t.Fatalf("input during pause was kept: %+v", resumedInput)
	}

	send(t, back, `{"v":1,"type":"lock","locked":true}`)
	blocked := dial(t, srv)
	refused := join(t, blocked, meta, false, "late")
	if refused["code"] != protocol.CodeRoomLocked {
		t.Fatalf("lock %+v", refused)
	}

	send(t, back, `{"v":1,"type":"kick","playerId":"`+playerID(t, viewerHello)+`"}`)
	kicked := read(t, viewer)
	if kicked["code"] != protocol.CodeKicked {
		t.Fatalf("kick %+v", kicked)
	}
	left := read(t, back)
	if left["kind"] != protocol.PresenceLeave {
		t.Fatalf("leave %+v", left)
	}
}

func TestRoomCapsAtTwelve(t *testing.T) {
	srv, _ := start(t)
	meta := createRoom(t, srv)
	owner := dial(t, srv)
	join(t, owner, meta, true, "owner")
	for i := 0; i < room.MaxPlayers-1; i++ {
		conn := dial(t, srv)
		hello := join(t, conn, meta, false, "v")
		if hello["type"] != protocol.TypeWelcome {
			t.Fatalf("viewer %d %+v", i, hello)
		}
		read(t, owner)
	}
	extra := dial(t, srv)
	refused := join(t, extra, meta, false, "full")
	if refused["code"] != protocol.CodeRoomFull {
		t.Fatalf("cap %+v", refused)
	}
}

func TestLocalBrowserOrigin(t *testing.T) {
	srv, _ := start(t)
	conn, _, err := websocket.Dial(t.Context(), wsURL(srv), &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": {"http://localhost:5173"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(websocket.StatusNormalClosure, "") })
}

func TestForeignOriginRejected(t *testing.T) {
	srv, _ := start(t)
	_, _, err := websocket.Dial(t.Context(), wsURL(srv), &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": {"https://evil.example"}},
	})
	if err == nil {
		t.Fatal("foreign origin joined")
	}
}

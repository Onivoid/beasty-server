// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestTwitchNamesATicketOnceAndDropsTheToken(t *testing.T) {
	const access = "super-secret-token"
	const refresh = "refresh-secret"
	const name = "Ada"
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			if err := r.ParseForm(); err != nil || r.Form.Get("code") != "good-code" {
				http.Error(w, "no", http.StatusBadRequest)
				return
			}
			_, _ = io.WriteString(w, `{"access_token":"`+access+`","refresh_token":"`+refresh+`"}`)
		case "/user":
			if r.Header.Get("Authorization") != "Bearer "+access || r.Header.Get("Client-Id") != "cid" {
				http.Error(w, "no", http.StatusUnauthorized)
				return
			}
			_, _ = io.WriteString(w, `{"data":[{"id":"9","display_name":"`+name+`","profile_image_url":"https://cdn/a"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer fake.Close()

	var logs bytes.Buffer
	app := New(Config{
		TwitchID:     "cid",
		TwitchSecret: "sec",
		endpoints: endpoints{
			twitchAuth:  fake.URL + "/authorize",
			twitchToken: fake.URL + "/token",
			twitchUser:  fake.URL + "/user",
		},
	}, slog.New(slog.NewTextHandler(&logs, nil)))
	srv := httptest.NewServer(app.Handler())
	defer srv.Close()
	app.cfg.PublicOrigin = srv.URL

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	room := "0123456789abcdef0123456789abcdef"
	start, err := client.Get(srv.URL + "/auth/twitch?room=" + room)
	if err != nil {
		t.Fatal(err)
	}
	start.Body.Close()
	authURL, err := url.Parse(start.Header.Get("Location"))
	if err != nil || authURL.Query().Get("state") == "" {
		t.Fatalf("start redirect: %s", start.Header.Get("Location"))
	}
	state := authURL.Query().Get("state")
	back, err := client.Get(srv.URL + "/auth/twitch/callback?code=good-code&state=" + state)
	if err != nil {
		t.Fatal(err)
	}
	back.Body.Close()
	done, err := url.Parse(back.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	ticket := done.Query().Get("ticket")
	res, err := client.Get(srv.URL + "/auth/ticket?id=" + ticket)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("ticket status %d", res.StatusCode)
	}
	var got struct {
		Provider    string `json:"provider"`
		DisplayName string `json:"displayName"`
		RoomToken   string `json:"roomToken"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if got.Provider != "twitch" || got.DisplayName != name || got.RoomToken != room {
		t.Fatalf("ticket %#v", got)
	}
	if strings.Contains(string(body), access) || strings.Contains(string(body), refresh) {
		t.Fatal("token leaked into the ticket")
	}
	again, err := client.Get(srv.URL + "/auth/ticket?id=" + ticket)
	if err != nil {
		t.Fatal(err)
	}
	again.Body.Close()
	if again.StatusCode != http.StatusNotFound {
		t.Fatalf("second read %d", again.StatusCode)
	}
	replay, err := client.Get(srv.URL + "/auth/twitch/callback?code=good-code&state=" + state)
	if err != nil {
		t.Fatal(err)
	}
	replay.Body.Close()
	failed, err := url.Parse(replay.Header.Get("Location"))
	if err != nil || failed.Query().Get("auth") != "failed" {
		t.Fatalf("replay redirect %s", replay.Header.Get("Location"))
	}
	written := logs.String()
	if strings.Contains(written, access) || strings.Contains(written, refresh) || strings.Contains(written, name) {
		t.Fatal("log kept a profile or a token")
	}
}

func TestDiscordUsesTheGlobalName(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_, _ = io.WriteString(w, `{"access_token":"discord-secret","refresh_token":"discord-refresh"}`)
		case "/user":
			_, _ = io.WriteString(w, `{"id":"42","username":"ada","global_name":"Blue","avatar":"hash"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer fake.Close()

	var logs bytes.Buffer
	app := New(Config{
		DiscordID:     "did",
		DiscordSecret: "dsec",
		endpoints: endpoints{
			discordAuth:  fake.URL + "/authorize",
			discordToken: fake.URL + "/token",
			discordUser:  fake.URL + "/user",
		},
	}, slog.New(slog.NewTextHandler(&logs, nil)))
	srv := httptest.NewServer(app.Handler())
	defer srv.Close()
	app.cfg.PublicOrigin = srv.URL
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	start, err := client.Get(srv.URL + "/auth/discord")
	if err != nil {
		t.Fatal(err)
	}
	start.Body.Close()
	authURL, _ := url.Parse(start.Header.Get("Location"))
	if authURL.Query().Get("scope") != "identify" {
		t.Fatalf("scope %s", authURL.Query().Get("scope"))
	}
	back, err := client.Get(srv.URL + "/auth/discord/callback?code=ok&state=" + authURL.Query().Get("state"))
	if err != nil {
		t.Fatal(err)
	}
	back.Body.Close()
	done, _ := url.Parse(back.Header.Get("Location"))
	res, err := client.Get(srv.URL + "/auth/ticket?id=" + done.Query().Get("ticket"))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	var got struct {
		Provider    string `json:"provider"`
		DisplayName string `json:"displayName"`
		AvatarURL   string `json:"avatarUrl"`
		RoomToken   string `json:"roomToken"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if got.Provider != "discord" || got.DisplayName != "Blue" || got.RoomToken != "" {
		t.Fatalf("ticket %#v", got)
	}
	if !strings.Contains(got.AvatarURL, "/42/hash.png") {
		t.Fatalf("avatar %s", got.AvatarURL)
	}
	if strings.Contains(string(body), "discord-secret") || strings.Contains(logs.String(), "Blue") {
		t.Fatal("kept a secret or a name")
	}
}

func TestMissingProviderSendsThePlayerBack(t *testing.T) {
	app := New(Config{PublicOrigin: "http://localhost:5173"}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv := httptest.NewServer(app.Handler())
	defer srv.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	res, err := client.Get(srv.URL + "/auth/twitch")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusFound || !strings.Contains(res.Header.Get("Location"), "auth=failed") {
		t.Fatalf("status %d loc %s", res.StatusCode, res.Header.Get("Location"))
	}
}

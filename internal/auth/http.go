// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
)

type App struct {
	cfg    Config
	log    *slog.Logger
	states memory
	passes memory
}

func New(cfg Config, log *slog.Logger) *App {
	if log == nil {
		log = slog.Default()
	}
	return &App{cfg: cfg, log: log}
}

func (a *App) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /auth/twitch", a.begin("twitch"))
	mux.HandleFunc("GET /auth/discord", a.begin("discord"))
	mux.HandleFunc("GET /auth/twitch/callback", a.callback("twitch"))
	mux.HandleFunc("GET /auth/discord/callback", a.callback("discord"))
	mux.HandleFunc("GET /auth/ticket", a.ticket)
	return mux
}

func (a *App) begin(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		provider, ok := a.provider(name)
		room := r.URL.Query().Get("room")
		if room != "" && !validToken(room) {
			room = ""
		}
		if !ok {
			a.fail(w, r, room)
			return
		}
		state, err := a.states.put(Profile{}, room, room != "")
		if err != nil {
			a.fail(w, r, room)
			return
		}
		http.Redirect(w, r, provider.authorize(state), http.StatusFound)
	}
}

type exchanger interface {
	authorize(state string) string
	exchange(r *http.Request, code string) (Profile, error)
}

func (a *App) provider(name string) (exchanger, bool) {
	ends := a.cfg.ends()
	switch name {
	case "twitch":
		if !ready(a.cfg.TwitchID, a.cfg.TwitchSecret) {
			return nil, false
		}
		return twitch{
			id:       a.cfg.TwitchID,
			secret:   a.cfg.TwitchSecret,
			redirect: a.cfg.PublicOrigin + "/auth/twitch/callback",
			authURL:  ends.twitchAuth,
			tokenURL: ends.twitchToken,
			userURL:  ends.twitchUser,
		}, true
	case "discord":
		if !ready(a.cfg.DiscordID, a.cfg.DiscordSecret) {
			return nil, false
		}
		return discord{
			id:       a.cfg.DiscordID,
			secret:   a.cfg.DiscordSecret,
			redirect: a.cfg.PublicOrigin + "/auth/discord/callback",
			authURL:  ends.discordAuth,
			tokenURL: ends.discordToken,
			userURL:  ends.discordUser,
		}, true
	default:
		return nil, false
	}
}

func (a *App) callback(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		provider, ok := a.provider(name)
		state := r.URL.Query().Get("state")
		kept, known := a.states.take(state)
		room := ""
		if known && kept.hasRoom {
			room = kept.roomToken
		}
		if !ok || !known || r.URL.Query().Get("code") == "" || r.URL.Query().Get("error") != "" {
			a.event("auth_failed")
			a.fail(w, r, room)
			return
		}
		profile, err := provider.exchange(r, r.URL.Query().Get("code"))
		if err != nil {
			a.event("auth_failed")
			a.fail(w, r, room)
			return
		}
		id, err := a.passes.put(profile, room, room != "")
		if err != nil {
			a.event("auth_failed")
			a.fail(w, r, room)
			return
		}
		a.event("auth_ok")
		http.Redirect(w, r, a.cfg.PublicOrigin+"/?ticket="+url.QueryEscape(id), http.StatusFound)
	}
}

func (a *App) ticket(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	it, ok := a.passes.take(r.URL.Query().Get("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(struct {
		Provider    string `json:"provider"`
		ProviderID  string `json:"providerId"`
		DisplayName string `json:"displayName"`
		AvatarURL   string `json:"avatarUrl"`
		RoomToken   string `json:"roomToken"`
	}{
		Provider:    it.profile.Provider,
		ProviderID:  it.profile.ProviderID,
		DisplayName: it.profile.DisplayName,
		AvatarURL:   it.profile.AvatarURL,
		RoomToken:   it.roomToken,
	})
}

func (a *App) fail(w http.ResponseWriter, r *http.Request, room string) {
	target := a.cfg.PublicOrigin + "/?auth=failed"
	if validToken(room) {
		target = a.cfg.PublicOrigin + "/?token=" + room + "&auth=failed"
	}
	http.Redirect(w, r, target, http.StatusFound)
}

func (a *App) event(name string) {
	a.log.Info("event", "event", name)
}

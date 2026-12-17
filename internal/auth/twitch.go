// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"encoding/json"
	"net/http"
	"net/url"
)

type twitch struct {
	id       string
	secret   string
	redirect string
	authURL  string
	tokenURL string
	userURL  string
}

func (t twitch) authorize(state string) string {
	return authorizeURL(t.authURL, t.id, t.redirect, state, "")
}

func (t twitch) exchange(r *http.Request, code string) (Profile, error) {
	ctx := r.Context()
	form := url.Values{}
	form.Set("client_id", t.id)
	form.Set("client_secret", t.secret)
	form.Set("code", code)
	form.Set("grant_type", "authorization_code")
	form.Set("redirect_uri", t.redirect)
	raw, err := postForm(ctx, t.tokenURL, form)
	if err != nil {
		return Profile{}, err
	}
	access, err := readToken(raw)
	if err != nil {
		return Profile{}, err
	}
	userRaw, err := getJSON(ctx, t.userURL, access, func(req *http.Request) {
		req.Header.Set("Client-Id", t.id)
	})
	access = ""
	if err != nil {
		return Profile{}, err
	}
	var payload struct {
		Data []struct {
			ID          string `json:"id"`
			DisplayName string `json:"display_name"`
			Image       string `json:"profile_image_url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(userRaw, &payload); err != nil || len(payload.Data) == 0 {
		return Profile{}, errProvider
	}
	user := payload.Data[0]
	name := clip(user.DisplayName, 40)
	if user.ID == "" || name == "" {
		return Profile{}, errProvider
	}
	return Profile{
		Provider:    "twitch",
		ProviderID:  clip(user.ID, 64),
		DisplayName: name,
		AvatarURL:   clip(user.Image, 200),
	}, nil
}

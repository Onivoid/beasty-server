// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"encoding/json"
	"net/http"
	"net/url"
)

type discord struct {
	id       string
	secret   string
	redirect string
	authURL  string
	tokenURL string
	userURL  string
}

func (d discord) authorize(state string) string {
	return authorizeURL(d.authURL, d.id, d.redirect, state, "identify")
}

func (d discord) exchange(r *http.Request, code string) (Profile, error) {
	ctx := r.Context()
	form := url.Values{}
	form.Set("client_id", d.id)
	form.Set("client_secret", d.secret)
	form.Set("code", code)
	form.Set("grant_type", "authorization_code")
	form.Set("redirect_uri", d.redirect)
	raw, err := postForm(ctx, d.tokenURL, form)
	if err != nil {
		return Profile{}, err
	}
	access, err := readToken(raw)
	if err != nil {
		return Profile{}, err
	}
	userRaw, err := getJSON(ctx, d.userURL, access, func(*http.Request) {})
	access = ""
	if err != nil {
		return Profile{}, err
	}
	var user struct {
		ID       string `json:"id"`
		Username string `json:"username"`
		Global   string `json:"global_name"`
		Avatar   string `json:"avatar"`
	}
	if err := json.Unmarshal(userRaw, &user); err != nil || user.ID == "" {
		return Profile{}, errProvider
	}
	name := user.Global
	if name == "" {
		name = user.Username
	}
	name = clip(name, 40)
	if name == "" {
		return Profile{}, errProvider
	}
	image := ""
	if user.Avatar != "" {
		image = "https://cdn.discordapp.com/avatars/" + user.ID + "/" + user.Avatar + ".png"
	}
	return Profile{
		Provider:    "discord",
		ProviderID:  clip(user.ID, 64),
		DisplayName: name,
		AvatarURL:   clip(image, 200),
	}, nil
}

// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type endpoints struct {
	twitchAuth   string
	twitchToken  string
	twitchUser   string
	discordAuth  string
	discordToken string
	discordUser  string
}

func liveEndpoints() endpoints {
	return endpoints{
		twitchAuth:   "https://id.twitch.tv/oauth2/authorize",
		twitchToken:  "https://id.twitch.tv/oauth2/token",
		twitchUser:   "https://api.twitch.tv/helix/users",
		discordAuth:  "https://discord.com/oauth2/authorize",
		discordToken: "https://discord.com/api/oauth2/token",
		discordUser:  "https://discord.com/api/users/@me",
	}
}

func (c Config) ends() endpoints {
	live := liveEndpoints()
	got := c.endpoints
	if got.twitchAuth == "" {
		got.twitchAuth = live.twitchAuth
	}
	if got.twitchToken == "" {
		got.twitchToken = live.twitchToken
	}
	if got.twitchUser == "" {
		got.twitchUser = live.twitchUser
	}
	if got.discordAuth == "" {
		got.discordAuth = live.discordAuth
	}
	if got.discordToken == "" {
		got.discordToken = live.discordToken
	}
	if got.discordUser == "" {
		got.discordUser = live.discordUser
	}
	return got
}

var client = &http.Client{Timeout: 8 * time.Second}

func postForm(ctx context.Context, endpoint string, form url.Values) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, errProvider
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return nil, errProvider
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil || res.StatusCode != http.StatusOK {
		return nil, errProvider
	}
	return body, nil
}

func getJSON(ctx context.Context, endpoint, token string, header func(*http.Request)) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errProvider
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	header(req)
	res, err := client.Do(req)
	if err != nil {
		return nil, errProvider
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil || res.StatusCode != http.StatusOK {
		return nil, errProvider
	}
	return body, nil
}

type tokenBody struct {
	AccessToken string `json:"access_token"`
}

func readToken(raw []byte) (string, error) {
	var body tokenBody
	if err := json.Unmarshal(raw, &body); err != nil || body.AccessToken == "" {
		return "", errProvider
	}
	return body.AccessToken, nil
}

func authorizeURL(base, id, redirect, state, scope string) string {
	q := url.Values{}
	q.Set("client_id", id)
	q.Set("redirect_uri", redirect)
	q.Set("response_type", "code")
	q.Set("state", state)
	if scope != "" {
		q.Set("scope", scope)
	}
	return base + "?" + q.Encode()
}

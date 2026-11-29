package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"sync"
	"time"
)

const (
	twitchCacheKey = "twitch"
	tokenCacheKey  = "twitch_token"
	twitchTTL      = 300 * time.Second
	httpTimeout    = 10 * time.Second
)

type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

type TwitchContext struct {
	Cache      *Cache
	Config     AppConfig
	HTTPClient HTTPDoer
}

var defaultTwitchHTTPClient = &http.Client{Timeout: httpTimeout}

func (tc TwitchContext) client() HTTPDoer {
	if tc.HTTPClient != nil {
		return tc.HTTPClient
	}
	return defaultTwitchHTTPClient
}

func getTwitch(ctx context.Context, tc TwitchContext) (map[string]any, error) {
	if cached, ok := tc.Cache.Get(twitchCacheKey); ok {
		if data, ok := cached.(map[string]any); ok {
			return data, nil
		}
	}

	data, err := fetchTwitch(ctx, tc)
	if err != nil {
		return nil, err
	}

	tc.Cache.Set(twitchCacheKey, data, twitchTTL)
	return data, nil
}

func fetchTwitch(ctx context.Context, tc TwitchContext) (map[string]any, error) {
	clientID := tc.Config.TwitchClientID
	clientSecret := tc.Config.TwitchClientSecret
	login := tc.Config.TwitchLogin

	if clientID == "" || clientSecret == "" {
		return map[string]any{
			"configured": false,
			"login":      login,
			"message":    "Twitch credentials are not configured",
		}, nil
	}

	token, err := getTwitchToken(ctx, tc)
	if err != nil {
		return nil, err
	}

	users, err := helixGet(ctx, tc, token, "https://api.twitch.tv/helix/users", map[string]string{
		"login": login,
	})
	if err != nil {
		return nil, err
	}

	user := firstDataItem(users)
	if user == nil {
		return map[string]any{
			"configured": true,
			"found":      false,
			"login":      login,
			"message":    "Twitch channel not found",
		}, nil
	}

	userID, ok := user["id"].(string)
	if !ok || userID == "" {
		return nil, errors.New("Twitch user id missing from response")
	}

	var (
		followers  int64
		streams    map[string]any
		lastStream map[string]any
		wg         sync.WaitGroup
	)

	wg.Add(3)
	go func() {
		defer wg.Done()
		followers = getFollowerCount(ctx, tc, token, userID)
	}()
	go func() {
		defer wg.Done()
		res, err := helixGet(ctx, tc, token, "https://api.twitch.tv/helix/streams", map[string]string{
			"user_id": userID,
		})
		if err == nil {
			streams = res
		}
	}()
	go func() {
		defer wg.Done()
		lastStream = getLastStream(ctx, tc, token, userID)
	}()
	wg.Wait()

	stream := firstDataItem(streams)
	live := stream != nil

	userLogin := any(login)
	if v, exists := user["login"]; exists && v != nil {
		userLogin = v
	}

	return map[string]any{
		"configured":        true,
		"found":             true,
		"login":             userLogin,
		"display_name":      mapValueOrNil(user, "display_name"),
		"profile_image_url": mapValueOrNil(user, "profile_image_url"),
		"followers":         followers,
		"live":              live,
		"title":             mapValueOrNil(stream, "title"),
		"game_name":         mapValueOrNil(stream, "game_name"),
		"viewer_count":      mapValueOrNil(stream, "viewer_count"),
		"started_at":        mapValueOrNil(stream, "started_at"),
		"last_stream":       lastStream,
		"updated_at":        nowSecs(),
	}, nil
}

func getLastStream(ctx context.Context, tc TwitchContext, token, userID string) map[string]any {
	var (
		videos   map[string]any
		channels map[string]any
		wg       sync.WaitGroup
	)

	wg.Add(2)
	go func() {
		defer wg.Done()
		res, err := helixGet(ctx, tc, token, "https://api.twitch.tv/helix/videos", map[string]string{
			"user_id": userID,
			"type":    "archive",
			"first":   "1",
		})
		if err == nil {
			videos = res
		}
	}()
	go func() {
		defer wg.Done()
		res, err := helixGet(ctx, tc, token, "https://api.twitch.tv/helix/channels", map[string]string{
			"broadcaster_id": userID,
		})
		if err == nil {
			channels = res
		}
	}()
	wg.Wait()

	video := firstDataItem(videos)
	channel := firstDataItem(channels)

	if video == nil && channel == nil {
		return nil
	}

	// VODs carry no category, so the channel's current category stands in for it.
	title := mapValueOrNil(video, "title")
	if title == nil {
		title = mapValueOrNil(channel, "title")
	}

	return map[string]any{
		"title":      title,
		"game_name":  mapValueOrNil(channel, "game_name"),
		"started_at": mapValueOrNil(video, "created_at"),
		"duration":   mapValueOrNil(video, "duration"),
		"view_count": mapValueOrNil(video, "view_count"),
		"url":        mapValueOrNil(video, "url"),
	}
}

func getFollowerCount(ctx context.Context, tc TwitchContext, token, userID string) int64 {
	// Get Users Follows was removed (410 Gone). Channel Followers returns `total`
	// for app access tokens; the follower list itself requires a user token.
	body, err := helixGet(ctx, tc, token, "https://api.twitch.tv/helix/channels/followers", map[string]string{
		"broadcaster_id": userID,
		"first":          "1",
	})
	if err != nil {
		return 0
	}
	if total, ok := body["total"].(float64); ok && !math.IsNaN(total) && !math.IsInf(total, 0) {
		return int64(total)
	}
	return 0
}

func helixGet(
	ctx context.Context,
	tc TwitchContext,
	token string,
	baseURL string,
	query map[string]string,
) (map[string]any, error) {
	parsedURL, err := url.Parse(baseURL)
	if err != nil {
		return nil, err
	}
	q := parsedURL.Query()
	for k, v := range query {
		q.Set(k, v)
	}
	parsedURL.RawQuery = q.Encode()

	reqCtx, cancel := context.WithTimeout(ctx, httpTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, parsedURL.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Client-Id", tc.Config.TwitchClientID)
	req.Header.Set("Authorization", "Bearer "+token)

	res, err := tc.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("Twitch API error (%s)", res.Status)
	}

	var body map[string]any
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return nil, err
	}
	return body, nil
}

func getTwitchToken(ctx context.Context, tc TwitchContext) (string, error) {
	if cached, ok := tc.Cache.Get(tokenCacheKey); ok {
		if token, ok := cached.(string); ok && token != "" {
			return token, nil
		}
	}

	parsedURL, err := url.Parse("https://id.twitch.tv/oauth2/token")
	if err != nil {
		return "", err
	}
	q := parsedURL.Query()
	q.Set("client_id", tc.Config.TwitchClientID)
	q.Set("client_secret", tc.Config.TwitchClientSecret)
	q.Set("grant_type", "client_credentials")
	parsedURL.RawQuery = q.Encode()

	reqCtx, cancel := context.WithTimeout(ctx, httpTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, parsedURL.String(), nil)
	if err != nil {
		return "", err
	}

	res, err := tc.client().Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()

	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", fmt.Errorf("Twitch token request failed (%s)", res.Status)
	}

	var body map[string]any
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return "", err
	}

	token, ok := body["access_token"].(string)
	if !ok || token == "" {
		return "", errors.New("Twitch token missing access_token")
	}

	expiresIn := 3600.0
	if v, ok := body["expires_in"].(float64); ok && !math.IsNaN(v) && !math.IsInf(v, 0) {
		expiresIn = v
	}
	ttlSecs := max(60, int(math.Floor(expiresIn))-60)
	tc.Cache.Set(tokenCacheKey, token, time.Duration(ttlSecs)*time.Second)

	return token, nil
}

func firstDataItem(body map[string]any) map[string]any {
	if body == nil {
		return nil
	}
	data, ok := body["data"].([]any)
	if !ok || len(data) == 0 {
		return nil
	}
	first, ok := data[0].(map[string]any)
	if !ok {
		return nil
	}
	return first
}

func mapValueOrNil(m map[string]any, key string) any {
	if m == nil {
		return nil
	}
	return m[key]
}

package twitch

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

	"media-kit/backend/internal/cache"
	"media-kit/backend/internal/config"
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

type Client struct {
	cache      *cache.Cache
	config     config.Config
	httpClient HTTPDoer
}

var defaultHTTPClient = &http.Client{Timeout: httpTimeout}

func NewClient(cfg config.Config, c *cache.Cache, httpClient HTTPDoer) *Client {
	return &Client{
		cache:      c,
		config:     cfg,
		httpClient: httpClient,
	}
}

func (c *Client) doer() HTTPDoer {
	if c.httpClient != nil {
		return c.httpClient
	}
	return defaultHTTPClient
}

func (c *Client) Get(ctx context.Context) (map[string]any, error) {
	if cached, ok := c.cache.Get(twitchCacheKey); ok {
		if data, ok := cached.(map[string]any); ok {
			return data, nil
		}
	}

	data, err := c.fetch(ctx)
	if err != nil {
		return nil, err
	}

	c.cache.Set(twitchCacheKey, data, twitchTTL)
	return data, nil
}

func (c *Client) fetch(ctx context.Context) (map[string]any, error) {
	clientID := c.config.TwitchClientID
	clientSecret := c.config.TwitchClientSecret
	login := c.config.TwitchLogin

	if clientID == "" || clientSecret == "" {
		return map[string]any{
			"configured": false,
			"login":      login,
			"message":    "Twitch credentials are not configured",
		}, nil
	}

	token, err := c.getToken(ctx)
	if err != nil {
		return nil, err
	}

	users, err := c.helixGet(ctx, token, "https://api.twitch.tv/helix/users", map[string]string{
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
		followers = c.getFollowerCount(ctx, token, userID)
	}()
	go func() {
		defer wg.Done()
		res, err := c.helixGet(ctx, token, "https://api.twitch.tv/helix/streams", map[string]string{
			"user_id": userID,
		})
		if err == nil {
			streams = res
		}
	}()
	go func() {
		defer wg.Done()
		lastStream = c.getLastStream(ctx, token, userID)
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
		"updated_at":        time.Now().Unix(),
	}, nil
}

func (c *Client) getLastStream(ctx context.Context, token, userID string) map[string]any {
	var (
		videos   map[string]any
		channels map[string]any
		wg       sync.WaitGroup
	)

	wg.Add(2)
	go func() {
		defer wg.Done()
		res, err := c.helixGet(ctx, token, "https://api.twitch.tv/helix/videos", map[string]string{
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
		res, err := c.helixGet(ctx, token, "https://api.twitch.tv/helix/channels", map[string]string{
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

func (c *Client) getFollowerCount(ctx context.Context, token, userID string) int64 {
	// Get Users Follows was removed (410 Gone). Channel Followers returns `total`
	// for app access tokens; the follower list itself requires a user token.
	body, err := c.helixGet(ctx, token, "https://api.twitch.tv/helix/channels/followers", map[string]string{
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

func (c *Client) helixGet(
	ctx context.Context,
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
	req.Header.Set("Client-Id", c.config.TwitchClientID)
	req.Header.Set("Authorization", "Bearer "+token)

	res, err := c.doer().Do(req)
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

func (c *Client) getToken(ctx context.Context) (string, error) {
	if cached, ok := c.cache.Get(tokenCacheKey); ok {
		if token, ok := cached.(string); ok && token != "" {
			return token, nil
		}
	}

	parsedURL, err := url.Parse("https://id.twitch.tv/oauth2/token")
	if err != nil {
		return "", err
	}
	q := parsedURL.Query()
	q.Set("client_id", c.config.TwitchClientID)
	q.Set("client_secret", c.config.TwitchClientSecret)
	q.Set("grant_type", "client_credentials")
	parsedURL.RawQuery = q.Encode()

	reqCtx, cancel := context.WithTimeout(ctx, httpTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, parsedURL.String(), nil)
	if err != nil {
		return "", err
	}

	res, err := c.doer().Do(req)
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
	c.cache.Set(tokenCacheKey, token, time.Duration(ttlSecs)*time.Second)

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

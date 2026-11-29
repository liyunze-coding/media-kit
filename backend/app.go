package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	mediaKitCacheKey = "media_kit"
	mediaKitTTL      = 300 * time.Second
	MaxUploadBytes   = 5 * 1024 * 1024
)

var imageExtensions = map[string]string{
	"image/png":  "png",
	"image/jpeg": "jpg",
	"image/webp": "webp",
	"image/gif":  "gif",
	"image/avif": "avif",
}

type AppDependencies struct {
	DB         *sql.DB
	Config     AppConfig
	Cache      *Cache
	HTTPClient HTTPDoer
}

type appHandler struct {
	db         *sql.DB
	config     AppConfig
	cache      *Cache
	httpClient HTTPDoer
	lastStamp  atomic.Int64
}

func createApp(deps AppDependencies) http.Handler {
	cache := deps.Cache
	if cache == nil {
		cache = NewCache()
	}

	return &appHandler{
		db:         deps.DB,
		config:     deps.Config,
		cache:      cache,
		httpClient: deps.HTTPClient,
	}
}

func (a *appHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rawPath := r.URL.EscapedPath()
	cleanPath := r.URL.Path

	if strings.HasPrefix(cleanPath, "/api/admin/") && cleanPath != "/api/admin/verify" {
		if !isAuthorized(a.config, r.Header) {
			writeJSONError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
	}

	if cleanPath == "/api" || strings.HasPrefix(cleanPath, "/api/") {
		a.handleAPI(w, r, cleanPath)
		return
	}

	if strings.HasPrefix(rawPath, "/uploads/") {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeNotFound(w)
			return
		}
		wildcard := strings.TrimPrefix(rawPath, "/uploads/")
		if !serveFileFromDir(w, r, a.config.UploadsDir, wildcard, false) {
			writeNotFound(w)
		}
		return
	}

	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeNotFound(w)
		return
	}
	if !serveFileFromDir(w, r, a.config.StaticDir, rawPath, true) {
		writeNotFound(w)
	}
}

func (a *appHandler) handleAPI(w http.ResponseWriter, r *http.Request, path string) {
	switch {
	case r.Method == http.MethodGet && path == "/api/media-kit":
		a.handleGetMediaKit(w, r)
	case r.Method == http.MethodGet && path == "/api/admin/verify":
		a.handleAdminVerify(w, r)
	case r.Method == http.MethodGet && path == "/api/admin/state":
		a.handleAdminState(w, r)
	case r.Method == http.MethodPut && path == "/api/admin/content":
		a.handlePutContent(w, r)
	case r.Method == http.MethodPut && path == "/api/admin/platforms":
		a.handlePutPlatforms(w, r)
	case r.Method == http.MethodPut && path == "/api/admin/monthly-views":
		a.handlePutMonthlyViews(w, r)
	case r.Method == http.MethodPut && path == "/api/admin/collabs":
		a.handlePutCollabs(w, r)
	case r.Method == http.MethodPut && path == "/api/admin/twitch-locations":
		a.handlePutTwitchLocations(w, r)
	case r.Method == http.MethodPut && path == "/api/admin/audience/genders":
		a.handlePutAudienceGenders(w, r)
	case r.Method == http.MethodPut && path == "/api/admin/audience/age-genders":
		a.handlePutAudienceAgeGenders(w, r)
	case r.Method == http.MethodPost && path == "/api/admin/upload":
		a.handleUpload(w, r)
	default:
		writeNotFound(w)
	}
}

func (a *appHandler) handleGetMediaKit(w http.ResponseWriter, r *http.Request) {
	if cached, ok := a.cache.Get(mediaKitCacheKey); ok {
		writeJSON(w, http.StatusOK, cached)
		return
	}

	content, err := getContent(a.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	platforms, err := getPlatforms(a.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	collabs, err := getCollabs(a.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	twitchLocations, err := getTwitchLocations(a.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	audienceGenders, err := getAudienceGenders(a.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	audienceAgeGenders, err := getAudienceAgeGenders(a.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	monthlyViews, err := getMonthlyViews(a.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	twitch, err := getTwitch(r.Context(), TwitchContext{
		Cache:      a.cache,
		Config:     a.config,
		HTTPClient: a.httpClient,
	})
	if err != nil {
		twitch = map[string]any{
			"configured": true,
			"found":      false,
			"login":      a.config.TwitchLogin,
			"message":    err.Error(),
		}
	}

	payload := map[string]any{
		"content":              content,
		"platforms":            platforms,
		"monthly_views":        monthlyViews,
		"collabs":              collabs,
		"twitch":               twitch,
		"twitch_locations":     twitchLocations,
		"audience_genders":     audienceGenders,
		"audience_age_genders": audienceAgeGenders,
	}

	a.cache.Set(mediaKitCacheKey, payload, mediaKitTTL)
	writeJSON(w, http.StatusOK, payload)
}

func (a *appHandler) handleAdminVerify(w http.ResponseWriter, r *http.Request) {
	if isAuthorized(a.config, r.Header) {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusUnauthorized)
}

func (a *appHandler) handleAdminState(w http.ResponseWriter, _ *http.Request) {
	content, err := getContent(a.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	platforms, err := getPlatforms(a.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	monthlyViews, err := getMonthlyViews(a.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	collabs, err := getCollabs(a.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	twitchLocations, err := getTwitchLocations(a.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	audienceGenders, err := getAudienceGenders(a.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	audienceAgeGenders, err := getAudienceAgeGenders(a.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"content":              content,
		"platforms":            platforms,
		"monthly_views":        monthlyViews,
		"collabs":              collabs,
		"twitch_locations":     twitchLocations,
		"audience_genders":     audienceGenders,
		"audience_age_genders": audienceAgeGenders,
	})
}

func (a *appHandler) handlePutContent(w http.ResponseWriter, r *http.Request) {
	var body map[string]string
	if err := decodeStrictJSON(r.Body, &body); err != nil || body == nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid request payload")
		return
	}

	if err := upsertContent(a.db, body); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.cache.Invalidate(mediaKitCacheKey)

	content, err := getContent(a.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"content": content})
}

func (a *appHandler) handlePutPlatforms(w http.ResponseWriter, r *http.Request) {
	type platformPayload struct {
		Name      *string  `json:"name"`
		Handle    *string  `json:"handle"`
		URL       *string  `json:"url"`
		Followers *float64 `json:"followers"`
	}

	var raw []platformPayload
	if err := decodeStrictJSON(r.Body, &raw); err != nil || raw == nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid request payload")
		return
	}

	cleaned := make([]Platform, 0, len(raw))
	for _, item := range raw {
		if item.Name == nil || item.Handle == nil || item.URL == nil || item.Followers == nil ||
			math.IsNaN(*item.Followers) || math.IsInf(*item.Followers, 0) {
			writeJSONError(w, http.StatusBadRequest, "Invalid request payload")
			return
		}
		cleaned = append(cleaned, Platform{
			Name:      *item.Name,
			Handle:    *item.Handle,
			URL:       *item.URL,
			Followers: int64(math.Trunc(*item.Followers)),
		})
	}

	if err := upsertPlatforms(a.db, cleaned); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.cache.Invalidate(mediaKitCacheKey)

	platforms, err := getPlatforms(a.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"platforms": platforms})
}

func (a *appHandler) handlePutMonthlyViews(w http.ResponseWriter, r *http.Request) {
	type monthlyViewsPayload struct {
		Platform *string  `json:"platform"`
		Views    *float64 `json:"views"`
	}

	var raw []monthlyViewsPayload
	if err := decodeStrictJSON(r.Body, &raw); err != nil || raw == nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid request payload")
		return
	}

	cleaned := make([]MonthlyViews, 0, len(raw))
	for _, entry := range raw {
		if entry.Platform == nil || entry.Views == nil {
			writeJSONError(w, http.StatusBadRequest, "Invalid request payload")
			return
		}
		platform := strings.ToLower(strings.TrimSpace(*entry.Platform))
		if platform == "" {
			writeJSONError(w, http.StatusBadRequest, "Each view entry needs a platform")
			return
		}
		views := *entry.Views
		if math.IsNaN(views) || math.IsInf(views, 0) || math.Trunc(views) != views || views < 0 {
			writeJSONError(w, http.StatusBadRequest, "View counts must be 0 or greater")
			return
		}
		cleaned = append(cleaned, MonthlyViews{
			Platform: platform,
			Views:    int64(views),
		})
	}

	if err := upsertMonthlyViews(a.db, cleaned); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.cache.Invalidate(mediaKitCacheKey)

	monthlyViews, err := getMonthlyViews(a.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"monthly_views": monthlyViews})
}

func (a *appHandler) handlePutCollabs(w http.ResponseWriter, r *http.Request) {
	type collabPayload struct {
		Name  *string `json:"name"`
		Image *string `json:"image"`
		URL   *string `json:"url"`
	}

	var raw []collabPayload
	if err := decodeStrictJSON(r.Body, &raw); err != nil || raw == nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid request payload")
		return
	}

	cleaned := make([]CollabInput, 0, len(raw))
	for _, collab := range raw {
		if collab.Name == nil || collab.Image == nil || collab.URL == nil {
			writeJSONError(w, http.StatusBadRequest, "Invalid request payload")
			return
		}
		name := strings.TrimSpace(*collab.Name)
		image := strings.TrimSpace(*collab.Image)
		rawURL := strings.TrimSpace(*collab.URL)

		if name == "" && image == "" && rawURL == "" {
			continue
		}
		if name == "" {
			writeJSONError(w, http.StatusBadRequest, "Each collaboration needs a name")
			return
		}
		cleaned = append(cleaned, CollabInput{
			Name:  name,
			Image: image,
			URL:   rawURL,
		})
	}

	if err := replaceCollabs(a.db, cleaned); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.cache.Invalidate(mediaKitCacheKey)

	collabs, err := getCollabs(a.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"collabs": collabs})
}

func (a *appHandler) handlePutTwitchLocations(w http.ResponseWriter, r *http.Request) {
	type locationPayload struct {
		Country *string  `json:"country"`
		Percent *float64 `json:"percent"`
	}

	var raw []locationPayload
	if err := decodeStrictJSON(r.Body, &raw); err != nil || raw == nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid request payload")
		return
	}

	cleaned := make([]TwitchLocationInput, 0, len(raw))
	var total float64

	for _, loc := range raw {
		if loc.Country == nil || loc.Percent == nil {
			writeJSONError(w, http.StatusBadRequest, "Invalid request payload")
			return
		}
		country := strings.TrimSpace(*loc.Country)
		percent := *loc.Percent

		if country == "" && percent == 0 {
			continue
		}
		if country == "" {
			writeJSONError(w, http.StatusBadRequest, "Each location needs a country")
			return
		}
		if msg := validatePercent(percent); msg != "" {
			writeJSONError(w, http.StatusBadRequest, msg)
			return
		}

		total += percent
		cleaned = append(cleaned, TwitchLocationInput{
			Country: country,
			Percent: percent,
		})
	}

	if msg := validateTotal(total); msg != "" {
		writeJSONError(w, http.StatusBadRequest, msg)
		return
	}

	if err := replaceTwitchLocations(a.db, cleaned); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.cache.Invalidate(mediaKitCacheKey)

	locations, err := getTwitchLocations(a.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"twitch_locations": locations})
}

func (a *appHandler) handlePutAudienceGenders(w http.ResponseWriter, r *http.Request) {
	type genderPayload struct {
		Gender  *string  `json:"gender"`
		Percent *float64 `json:"percent"`
		Color   *string  `json:"color"`
	}

	var raw []genderPayload
	if err := decodeStrictJSON(r.Body, &raw); err != nil || raw == nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid request payload")
		return
	}

	cleaned := make([]AudienceGenderInput, 0, len(raw))
	var total float64

	for _, entry := range raw {
		if entry.Gender == nil || entry.Percent == nil {
			writeJSONError(w, http.StatusBadRequest, "Invalid request payload")
			return
		}
		gender := strings.TrimSpace(*entry.Gender)
		percent := *entry.Percent

		var color *string
		if entry.Color != nil {
			trimmed := strings.TrimSpace(*entry.Color)
			if trimmed != "" {
				color = &trimmed
			}
		}

		if gender == "" && percent == 0 {
			continue
		}
		if gender == "" {
			writeJSONError(w, http.StatusBadRequest, "Each gender row needs a name")
			return
		}
		if msg := validatePercent(percent); msg != "" {
			writeJSONError(w, http.StatusBadRequest, msg)
			return
		}

		total += percent
		cleaned = append(cleaned, AudienceGenderInput{
			Gender:  gender,
			Percent: percent,
			Color:   color,
		})
	}

	if msg := validateTotal(total); msg != "" {
		writeJSONError(w, http.StatusBadRequest, msg)
		return
	}

	if err := replaceAudienceGenders(a.db, cleaned); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.cache.Invalidate(mediaKitCacheKey)

	genders, err := getAudienceGenders(a.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"audience_genders": genders})
}

func (a *appHandler) handlePutAudienceAgeGenders(w http.ResponseWriter, r *http.Request) {
	type ageGenderPayload struct {
		AgeRange *string  `json:"age_range"`
		Gender   *string  `json:"gender"`
		Percent  *float64 `json:"percent"`
	}

	var raw []ageGenderPayload
	if err := decodeStrictJSON(r.Body, &raw); err != nil || raw == nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid request payload")
		return
	}

	cleaned := make([]AudienceAgeGenderInput, 0, len(raw))
	var total float64

	for _, row := range raw {
		if row.AgeRange == nil || row.Gender == nil || row.Percent == nil {
			writeJSONError(w, http.StatusBadRequest, "Invalid request payload")
			return
		}
		ageRange := strings.TrimSpace(*row.AgeRange)
		gender := strings.TrimSpace(*row.Gender)
		percent := *row.Percent

		if ageRange == "" && gender == "" && percent == 0 {
			continue
		}
		if ageRange == "" || gender == "" {
			writeJSONError(w, http.StatusBadRequest, "Each age row needs an age range and gender")
			return
		}
		if msg := validatePercent(percent); msg != "" {
			writeJSONError(w, http.StatusBadRequest, msg)
			return
		}

		total += percent
		cleaned = append(cleaned, AudienceAgeGenderInput{
			AgeRange: ageRange,
			Gender:   gender,
			Percent:  percent,
		})
	}

	if msg := validateTotal(total); msg != "" {
		writeJSONError(w, http.StatusBadRequest, msg)
		return
	}

	if err := replaceAudienceAgeGenders(a.db, cleaned); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	a.cache.Invalidate(mediaKitCacheKey)

	ageGenders, err := getAudienceAgeGenders(a.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"audience_age_genders": ageGenders})
}

func (a *appHandler) handleUpload(w http.ResponseWriter, r *http.Request) {
	contentType := r.Header.Get("Content-Type")
	if semi := strings.IndexByte(contentType, ';'); semi != -1 {
		contentType = contentType[:semi]
	}
	contentType = strings.ToLower(strings.TrimSpace(contentType))

	if cl := r.Header.Get("Content-Length"); cl != "" {
		if declared, err := strconv.ParseInt(strings.TrimSpace(cl), 10, 64); err == nil && declared > MaxUploadBytes {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "Image must be 5 MB or smaller")
			return
		}
	}

	data, err := io.ReadAll(io.LimitReader(r.Body, MaxUploadBytes+1))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, "Failed to read upload body")
		return
	}
	if len(data) > MaxUploadBytes {
		writeJSONError(w, http.StatusRequestEntityTooLarge, "Image must be 5 MB or smaller")
		return
	}

	ext, ok := imageExtensions[contentType]
	if !ok {
		writeJSONError(w, http.StatusBadRequest, "Image must be PNG, JPEG, WebP, GIF, or AVIF")
		return
	}

	if len(data) == 0 {
		writeJSONError(w, http.StatusBadRequest, "Image is empty")
		return
	}

	stamp := a.nextTimestampNano()
	filename := fmt.Sprintf("%d.%s", stamp, ext)
	if err := os.WriteFile(filepath.Join(a.config.UploadsDir, filename), data, 0o644); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"url": "/uploads/" + filename,
	})
}

func (a *appHandler) nextTimestampNano() int64 {
	for {
		now := time.Now().UnixNano()
		prev := a.lastStamp.Load()
		next := now
		if next <= prev {
			next = prev + 1
		}
		if a.lastStamp.CompareAndSwap(prev, next) {
			return next
		}
	}
}

func validatePercent(percent float64) string {
	if math.IsNaN(percent) || math.IsInf(percent, 0) || percent < 0 || percent > 100 {
		return "Percentages must be between 0 and 100"
	}
	return ""
}

func validateTotal(total float64) string {
	if total > 100+1e-6 {
		return "Percentages add up to more than 100"
	}
	return ""
}

func decodeStrictJSON(body io.Reader, dst any) error {
	dec := json.NewDecoder(body)
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("unexpected trailing data")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeJSONError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeNotFound(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write([]byte("Not Found"))
}

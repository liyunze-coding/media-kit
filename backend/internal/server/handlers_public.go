package server

import (
	"net/http"

	"media-kit/backend/internal/db"
)

func (h *handler) handleGetMediaKit(w http.ResponseWriter, r *http.Request) {
	if cached, ok := h.cache.Get(mediaKitCacheKey); ok {
		writeJSON(w, http.StatusOK, cached)
		return
	}

	content, err := db.GetContent(h.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	platforms, err := db.GetPlatforms(h.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	collabs, err := db.GetCollabs(h.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	twitchLocations, err := db.GetTwitchLocations(h.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	audienceGenders, err := db.GetAudienceGenders(h.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	audienceAgeGenders, err := db.GetAudienceAgeGenders(h.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	monthlyViews, err := db.GetMonthlyViews(h.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	twitchData, err := h.twitch.Get(r.Context())
	if err != nil {
		twitchData = map[string]any{
			"configured": true,
			"found":      false,
			"login":      h.config.TwitchLogin,
			"message":    err.Error(),
		}
	}

	payload := map[string]any{
		"content":              content,
		"platforms":            platforms,
		"monthly_views":        monthlyViews,
		"collabs":              collabs,
		"twitch":               twitchData,
		"twitch_locations":     twitchLocations,
		"audience_genders":     audienceGenders,
		"audience_age_genders": audienceAgeGenders,
	}

	h.cache.Set(mediaKitCacheKey, payload, mediaKitTTL)
	writeJSON(w, http.StatusOK, payload)
}

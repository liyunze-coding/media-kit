package server

import (
	"math"
	"net/http"
	"strings"

	"media-kit/backend/internal/auth"
	"media-kit/backend/internal/db"
)

func (h *handler) handleAdminVerify(w http.ResponseWriter, r *http.Request) {
	if auth.IsAuthorized(h.config.AdminUser, h.config.AdminPassword, r.Header) {
		w.WriteHeader(http.StatusOK)
		return
	}
	w.WriteHeader(http.StatusUnauthorized)
}

func (h *handler) handleAdminState(w http.ResponseWriter, _ *http.Request) {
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
	monthlyViews, err := db.GetMonthlyViews(h.db)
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

func (h *handler) handlePutContent(w http.ResponseWriter, r *http.Request) {
	var body map[string]string
	if err := decodeStrictJSON(r.Body, &body); err != nil || body == nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid request payload")
		return
	}

	if err := db.UpsertContent(h.db, body); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.cache.Invalidate(mediaKitCacheKey)

	content, err := db.GetContent(h.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"content": content})
}

func (h *handler) handlePutPlatforms(w http.ResponseWriter, r *http.Request) {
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

	cleaned := make([]db.Platform, 0, len(raw))
	for _, item := range raw {
		if item.Name == nil || item.Handle == nil || item.URL == nil || item.Followers == nil ||
			math.IsNaN(*item.Followers) || math.IsInf(*item.Followers, 0) {
			writeJSONError(w, http.StatusBadRequest, "Invalid request payload")
			return
		}
		cleaned = append(cleaned, db.Platform{
			Name:      *item.Name,
			Handle:    *item.Handle,
			URL:       *item.URL,
			Followers: int64(math.Trunc(*item.Followers)),
		})
	}

	if err := db.UpsertPlatforms(h.db, cleaned); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.cache.Invalidate(mediaKitCacheKey)

	platforms, err := db.GetPlatforms(h.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"platforms": platforms})
}

func (h *handler) handlePutMonthlyViews(w http.ResponseWriter, r *http.Request) {
	type monthlyViewsPayload struct {
		Platform *string  `json:"platform"`
		Views    *float64 `json:"views"`
	}

	var raw []monthlyViewsPayload
	if err := decodeStrictJSON(r.Body, &raw); err != nil || raw == nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid request payload")
		return
	}

	cleaned := make([]db.MonthlyViews, 0, len(raw))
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
		cleaned = append(cleaned, db.MonthlyViews{
			Platform: platform,
			Views:    int64(views),
		})
	}

	if err := db.UpsertMonthlyViews(h.db, cleaned); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.cache.Invalidate(mediaKitCacheKey)

	monthlyViews, err := db.GetMonthlyViews(h.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"monthly_views": monthlyViews})
}

func (h *handler) handlePutCollabs(w http.ResponseWriter, r *http.Request) {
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

	cleaned := make([]db.CollabInput, 0, len(raw))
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
		cleaned = append(cleaned, db.CollabInput{
			Name:  name,
			Image: image,
			URL:   rawURL,
		})
	}

	if err := db.ReplaceCollabs(h.db, cleaned); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.cache.Invalidate(mediaKitCacheKey)

	collabs, err := db.GetCollabs(h.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"collabs": collabs})
}

func (h *handler) handlePutTwitchLocations(w http.ResponseWriter, r *http.Request) {
	type locationPayload struct {
		Country *string  `json:"country"`
		Percent *float64 `json:"percent"`
	}

	var raw []locationPayload
	if err := decodeStrictJSON(r.Body, &raw); err != nil || raw == nil {
		writeJSONError(w, http.StatusBadRequest, "Invalid request payload")
		return
	}

	cleaned := make([]db.TwitchLocationInput, 0, len(raw))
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
		cleaned = append(cleaned, db.TwitchLocationInput{
			Country: country,
			Percent: percent,
		})
	}

	if msg := validateTotal(total); msg != "" {
		writeJSONError(w, http.StatusBadRequest, msg)
		return
	}

	if err := db.ReplaceTwitchLocations(h.db, cleaned); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.cache.Invalidate(mediaKitCacheKey)

	locations, err := db.GetTwitchLocations(h.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"twitch_locations": locations})
}

func (h *handler) handlePutAudienceGenders(w http.ResponseWriter, r *http.Request) {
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

	cleaned := make([]db.AudienceGenderInput, 0, len(raw))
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
		cleaned = append(cleaned, db.AudienceGenderInput{
			Gender:  gender,
			Percent: percent,
			Color:   color,
		})
	}

	if msg := validateTotal(total); msg != "" {
		writeJSONError(w, http.StatusBadRequest, msg)
		return
	}

	if err := db.ReplaceAudienceGenders(h.db, cleaned); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.cache.Invalidate(mediaKitCacheKey)

	genders, err := db.GetAudienceGenders(h.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"audience_genders": genders})
}

func (h *handler) handlePutAudienceAgeGenders(w http.ResponseWriter, r *http.Request) {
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

	cleaned := make([]db.AudienceAgeGenderInput, 0, len(raw))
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
		cleaned = append(cleaned, db.AudienceAgeGenderInput{
			AgeRange: ageRange,
			Gender:   gender,
			Percent:  percent,
		})
	}

	if msg := validateTotal(total); msg != "" {
		writeJSONError(w, http.StatusBadRequest, msg)
		return
	}

	if err := db.ReplaceAudienceAgeGenders(h.db, cleaned); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.cache.Invalidate(mediaKitCacheKey)

	ageGenders, err := db.GetAudienceAgeGenders(h.db)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"audience_age_genders": ageGenders})
}

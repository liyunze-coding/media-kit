package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"media-kit/backend/internal/auth"
	"media-kit/backend/internal/cache"
	"media-kit/backend/internal/config"
	"media-kit/backend/internal/twitch"
)

const (
	mediaKitCacheKey = "media_kit"
	mediaKitTTL      = 300 * time.Second
)

type Dependencies struct {
	DB         *sql.DB
	Config     config.Config
	Cache      *cache.Cache
	HTTPClient twitch.HTTPDoer
}

type handler struct {
	db        *sql.DB
	config    config.Config
	cache     *cache.Cache
	twitch    *twitch.Client
	lastStamp atomic.Int64
}

func New(deps Dependencies) http.Handler {
	c := deps.Cache
	if c == nil {
		c = cache.New()
	}

	return &handler{
		db:     deps.DB,
		config: deps.Config,
		cache:  c,
		twitch: twitch.NewClient(deps.Config, c, deps.HTTPClient),
	}
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rawPath := r.URL.EscapedPath()
	cleanPath := r.URL.Path

	if strings.HasPrefix(cleanPath, "/api/admin/") && cleanPath != "/api/admin/verify" {
		if !auth.IsAuthorized(h.config.AdminUser, h.config.AdminPassword, r.Header) {
			writeJSONError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
	}

	if cleanPath == "/api" || strings.HasPrefix(cleanPath, "/api/") {
		h.handleAPI(w, r, cleanPath)
		return
	}

	if strings.HasPrefix(rawPath, "/uploads/") {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeNotFound(w)
			return
		}
		wildcard := strings.TrimPrefix(rawPath, "/uploads/")
		if !serveFileFromDir(w, r, h.config.UploadsDir, wildcard, false) {
			writeNotFound(w)
		}
		return
	}

	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeNotFound(w)
		return
	}
	if !serveFileFromDir(w, r, h.config.StaticDir, rawPath, true) {
		writeNotFound(w)
	}
}

func (h *handler) handleAPI(w http.ResponseWriter, r *http.Request, path string) {
	switch {
	case r.Method == http.MethodGet && path == "/api/media-kit":
		h.handleGetMediaKit(w, r)
	case r.Method == http.MethodGet && path == "/api/admin/verify":
		h.handleAdminVerify(w, r)
	case r.Method == http.MethodGet && path == "/api/admin/state":
		h.handleAdminState(w, r)
	case r.Method == http.MethodPut && path == "/api/admin/content":
		h.handlePutContent(w, r)
	case r.Method == http.MethodPut && path == "/api/admin/platforms":
		h.handlePutPlatforms(w, r)
	case r.Method == http.MethodPut && path == "/api/admin/monthly-views":
		h.handlePutMonthlyViews(w, r)
	case r.Method == http.MethodPut && path == "/api/admin/collabs":
		h.handlePutCollabs(w, r)
	case r.Method == http.MethodPut && path == "/api/admin/twitch-locations":
		h.handlePutTwitchLocations(w, r)
	case r.Method == http.MethodPut && path == "/api/admin/audience/genders":
		h.handlePutAudienceGenders(w, r)
	case r.Method == http.MethodPut && path == "/api/admin/audience/age-genders":
		h.handlePutAudienceAgeGenders(w, r)
	case r.Method == http.MethodPost && path == "/api/admin/upload":
		h.handleUpload(w, r)
	default:
		writeNotFound(w)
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

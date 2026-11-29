package main

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func basicAuth(user, pass string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
}

type testEnv struct {
	tempDir    string
	db         *sql.DB
	config     AppConfig
	authHeader string
}

func setupTestEnv(t *testing.T) *testEnv {
	t.Helper()

	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "media_kit.db")
	uploadsDir := filepath.Join(tempDir, "uploads")
	staticDir := filepath.Join(tempDir, "static")

	if err := os.MkdirAll(uploadsDir, 0o755); err != nil {
		t.Fatalf("mkdir uploads: %v", err)
	}
	if err := os.MkdirAll(staticDir, 0o755); err != nil {
		t.Fatalf("mkdir static: %v", err)
	}
	if err := os.WriteFile(filepath.Join(staticDir, "index.html"), []byte("<!doctype html><html><body>ok</body></html>"), 0o644); err != nil {
		t.Fatalf("write index.html: %v", err)
	}
	if err := os.WriteFile(filepath.Join(staticDir, "hello.txt"), []byte("hello world"), 0o644); err != nil {
		t.Fatalf("write hello.txt: %v", err)
	}

	cfg := AppConfig{
		DatabasePath:       dbPath,
		UploadsDir:         uploadsDir,
		StaticDir:          staticDir,
		TwitchClientID:     "",
		TwitchClientSecret: "",
		TwitchLogin:        "rythondev",
		AdminUser:          "admin",
		AdminPassword:      "p@$$w0rd:with:colons!",
		Port:               3000,
	}

	db, err := openDatabase(dbPath)
	if err != nil {
		t.Fatalf("openDatabase: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Close()
	})

	return &testEnv{
		tempDir:    tempDir,
		db:         db,
		config:     cfg,
		authHeader: basicAuth(cfg.AdminUser, cfg.AdminPassword),
	}
}

func doReq(t *testing.T, h http.Handler, method, target string, body io.Reader, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, body)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeBody(t *testing.T, rec *httptest.ResponseRecorder, dst any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), dst); err != nil {
		t.Fatalf("decode JSON body %q: %v", rec.Body.String(), err)
	}
}

func TestSeedDefaultDataAndMediaKit(t *testing.T) {
	env := setupTestEnv(t)
	app := createApp(AppDependencies{DB: env.db, Config: env.config})

	rec := doReq(t, app, http.MethodGet, "http://localhost/api/media-kit", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var body struct {
		Content            map[string]string   `json:"content"`
		Platforms          []Platform          `json:"platforms"`
		MonthlyViews       []MonthlyViews      `json:"monthly_views"`
		Collabs            []Collab            `json:"collabs"`
		Twitch             map[string]any      `json:"twitch"`
		TwitchLocations    []TwitchLocation    `json:"twitch_locations"`
		AudienceGenders    []AudienceGender    `json:"audience_genders"`
		AudienceAgeGenders []AudienceAgeGender `json:"audience_age_genders"`
	}
	decodeBody(t, rec, &body)

	if body.Content["brand_name"] != "RythonDev" {
		t.Fatalf("unexpected brand_name: %q", body.Content["brand_name"])
	}
	if body.Content["email"] != "hello@rython.dev" {
		t.Fatalf("unexpected email: %q", body.Content["email"])
	}

	wantPlatforms := []string{"youtube", "tiktok", "instagram"}
	if len(body.Platforms) != len(wantPlatforms) {
		t.Fatalf("expected %d platforms, got %d", len(wantPlatforms), len(body.Platforms))
	}
	for i, name := range wantPlatforms {
		if body.Platforms[i].Name != name {
			t.Fatalf("platform[%d] = %q, want %q", i, body.Platforms[i].Name, name)
		}
	}

	wantViews := []string{"twitch", "instagram", "tiktok", "youtube"}
	if len(body.MonthlyViews) != len(wantViews) {
		t.Fatalf("expected %d monthly_views, got %d", len(wantViews), len(body.MonthlyViews))
	}
	for i, p := range wantViews {
		if body.MonthlyViews[i].Platform != p {
			t.Fatalf("monthly_views[%d] = %q, want %q", i, body.MonthlyViews[i].Platform, p)
		}
	}

	wantCollabs := []string{"ProtonPass", "ProtonVPN", "Brick", "Focumon"}
	if len(body.Collabs) != len(wantCollabs) {
		t.Fatalf("expected %d collabs, got %d", len(wantCollabs), len(body.Collabs))
	}
	for i, name := range wantCollabs {
		if body.Collabs[i].Name != name {
			t.Fatalf("collabs[%d] = %q, want %q", i, body.Collabs[i].Name, name)
		}
	}

	if body.Twitch["configured"] != false || body.Twitch["login"] != "rythondev" ||
		body.Twitch["message"] != "Twitch credentials are not configured" {
		t.Fatalf("unexpected twitch payload: %#v", body.Twitch)
	}

	// Ensure empty arrays serialize as [] and not null
	var raw map[string]json.RawMessage
	decodeBody(t, rec, &raw)
	for _, key := range []string{"twitch_locations", "audience_genders", "audience_age_genders"} {
		if strings.TrimSpace(string(raw[key])) != "[]" {
			t.Fatalf("expected %s to be [], got %s", key, string(raw[key]))
		}
	}
}

func TestAuthVerifyAndAdminRejection(t *testing.T) {
	env := setupTestEnv(t)
	app := createApp(AppDependencies{DB: env.db, Config: env.config})

	if rec := doReq(t, app, http.MethodGet, "http://localhost/api/admin/verify", nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	if rec := doReq(t, app, http.MethodGet, "http://localhost/api/admin/verify", nil, map[string]string{
		"Authorization": basicAuth("admin", "wrong"),
	}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}

	if rec := doReq(t, app, http.MethodGet, "http://localhost/api/admin/verify", nil, map[string]string{
		"Authorization": env.authHeader,
	}); rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	stateNoAuth := doReq(t, app, http.MethodGet, "http://localhost/api/admin/state", nil, nil)
	if stateNoAuth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", stateNoAuth.Code)
	}
	var errBody map[string]string
	decodeBody(t, stateNoAuth, &errBody)
	if errBody["error"] != "unauthorized" {
		t.Fatalf("expected unauthorized error, got %#v", errBody)
	}

	// Must return 401 even when body is invalid JSON
	putNoAuth := doReq(t, app, http.MethodPut, "http://localhost/api/admin/content", strings.NewReader("not-valid-json"), map[string]string{
		"Content-Type": "application/json",
	})
	if putNoAuth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", putNoAuth.Code)
	}
}

func TestAdminCRUDAndCacheInvalidation(t *testing.T) {
	env := setupTestEnv(t)
	app := createApp(AppDependencies{DB: env.db, Config: env.config})
	authJSON := map[string]string{
		"Content-Type":  "application/json",
		"Authorization": env.authHeader,
	}

	// Prime cache
	initial := doReq(t, app, http.MethodGet, "http://localhost/api/media-kit", nil, nil)
	var mk struct {
		Content map[string]string `json:"content"`
	}
	decodeBody(t, initial, &mk)
	if mk.Content["tagline"] != "Game developer & live streamer" {
		t.Fatalf("unexpected initial tagline: %q", mk.Content["tagline"])
	}

	// Update content
	contentRec := doReq(t, app, http.MethodPut, "http://localhost/api/admin/content",
		strings.NewReader(`{"tagline":"Updated tagline","custom_note":"Hello"}`), authJSON)
	if contentRec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", contentRec.Code, contentRec.Body.String())
	}
	var contentResp struct {
		Content map[string]string `json:"content"`
	}
	decodeBody(t, contentRec, &contentResp)
	if contentResp.Content["tagline"] != "Updated tagline" || contentResp.Content["custom_note"] != "Hello" {
		t.Fatalf("unexpected content response: %#v", contentResp.Content)
	}

	// Verify cache invalidated
	refreshed := doReq(t, app, http.MethodGet, "http://localhost/api/media-kit", nil, nil)
	decodeBody(t, refreshed, &mk)
	if mk.Content["tagline"] != "Updated tagline" {
		t.Fatalf("expected refreshed tagline, got %q", mk.Content["tagline"])
	}

	// Update platforms (reordered)
	platformsRec := doReq(t, app, http.MethodPut, "http://localhost/api/admin/platforms",
		strings.NewReader(`[
			{"name":"instagram","handle":"@rython","url":"https://ig.test","followers":1234},
			{"name":"youtube","handle":"@rython","url":"https://yt.test","followers":5678},
			{"name":"tiktok","handle":"@rython","url":"https://tt.test","followers":91011}
		]`), authJSON)
	if platformsRec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", platformsRec.Code, platformsRec.Body.String())
	}
	var platformsResp struct {
		Platforms []Platform `json:"platforms"`
	}
	decodeBody(t, platformsRec, &platformsResp)
	if len(platformsResp.Platforms) != 3 ||
		platformsResp.Platforms[0].Name != "instagram" ||
		platformsResp.Platforms[0].Followers != 1234 ||
		platformsResp.Platforms[1].Name != "youtube" ||
		platformsResp.Platforms[2].Name != "tiktok" {
		t.Fatalf("unexpected platforms: %#v", platformsResp.Platforms)
	}

	// Monthly views validation + update
	badViews := doReq(t, app, http.MethodPut, "http://localhost/api/admin/monthly-views",
		strings.NewReader(`[{"platform":"twitch","views":-5}]`), authJSON)
	if badViews.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", badViews.Code)
	}
	var errResp map[string]string
	decodeBody(t, badViews, &errResp)
	if errResp["error"] != "View counts must be 0 or greater" {
		t.Fatalf("unexpected error: %#v", errResp)
	}

	goodViews := doReq(t, app, http.MethodPut, "http://localhost/api/admin/monthly-views",
		strings.NewReader(`[{"platform":" YouTube ","views":42000},{"platform":"twitch","views":10000}]`), authJSON)
	if goodViews.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", goodViews.Code, goodViews.Body.String())
	}
	var viewsResp struct {
		MonthlyViews []MonthlyViews `json:"monthly_views"`
	}
	decodeBody(t, goodViews, &viewsResp)
	foundYT := false
	for _, mv := range viewsResp.MonthlyViews {
		if mv.Platform == "youtube" && mv.Views == 42000 {
			foundYT = true
		}
	}
	if !foundYT {
		t.Fatalf("expected youtube views 42000, got %#v", viewsResp.MonthlyViews)
	}

	// Collabs validation + update (blank row skipped)
	badCollab := doReq(t, app, http.MethodPut, "http://localhost/api/admin/collabs",
		strings.NewReader(`[{"name":"  ","image":"/img.png","url":""}]`), authJSON)
	if badCollab.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", badCollab.Code)
	}
	decodeBody(t, badCollab, &errResp)
	if errResp["error"] != "Each collaboration needs a name" {
		t.Fatalf("unexpected error: %#v", errResp)
	}

	goodCollab := doReq(t, app, http.MethodPut, "http://localhost/api/admin/collabs",
		strings.NewReader(`[{"name":"  ","image":"","url":""},{"name":" Acme ","image":" /acme.png ","url":" https://acme.test "}]`), authJSON)
	if goodCollab.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", goodCollab.Code, goodCollab.Body.String())
	}
	var collabResp struct {
		Collabs []Collab `json:"collabs"`
	}
	decodeBody(t, goodCollab, &collabResp)
	if len(collabResp.Collabs) != 1 || collabResp.Collabs[0].Name != "Acme" {
		t.Fatalf("unexpected collabs: %#v", collabResp.Collabs)
	}

	// Twitch locations validation + update
	overLoc := doReq(t, app, http.MethodPut, "http://localhost/api/admin/twitch-locations",
		strings.NewReader(`[{"country":"US","percent":60},{"country":"CA","percent":50}]`), authJSON)
	if overLoc.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", overLoc.Code)
	}
	decodeBody(t, overLoc, &errResp)
	if errResp["error"] != "Percentages add up to more than 100" {
		t.Fatalf("unexpected error: %#v", errResp)
	}

	goodLoc := doReq(t, app, http.MethodPut, "http://localhost/api/admin/twitch-locations",
		strings.NewReader(`[{"country":"United States","percent":55.5},{"country":"Canada","percent":14.5}]`), authJSON)
	if goodLoc.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", goodLoc.Code, goodLoc.Body.String())
	}

	// Audience genders
	gendersRec := doReq(t, app, http.MethodPut, "http://localhost/api/admin/audience/genders",
		strings.NewReader(`[{"gender":"Male","percent":70,"color":" #06b6d4 "},{"gender":"Female","percent":30,"color":"   "}]`), authJSON)
	if gendersRec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", gendersRec.Code, gendersRec.Body.String())
	}
	var gendersResp struct {
		AudienceGenders []AudienceGender `json:"audience_genders"`
	}
	decodeBody(t, gendersRec, &gendersResp)
	if len(gendersResp.AudienceGenders) != 2 ||
		gendersResp.AudienceGenders[0].Color == nil || *gendersResp.AudienceGenders[0].Color != "#06b6d4" ||
		gendersResp.AudienceGenders[1].Color != nil {
		t.Fatalf("unexpected audience_genders: %#v", gendersResp.AudienceGenders)
	}

	// Audience age-genders
	ageRec := doReq(t, app, http.MethodPut, "http://localhost/api/admin/audience/age-genders",
		strings.NewReader(`[{"age_range":"18-24","gender":"Male","percent":45},{"age_range":"25-34","gender":"Female","percent":25}]`), authJSON)
	if ageRec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", ageRec.Code, ageRec.Body.String())
	}

	// Admin state returns everything
	stateRec := doReq(t, app, http.MethodGet, "http://localhost/api/admin/state", nil, map[string]string{
		"Authorization": env.authHeader,
	})
	if stateRec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", stateRec.Code)
	}
	var state struct {
		TwitchLocations    []TwitchLocation    `json:"twitch_locations"`
		AudienceGenders    []AudienceGender    `json:"audience_genders"`
		AudienceAgeGenders []AudienceAgeGender `json:"audience_age_genders"`
	}
	decodeBody(t, stateRec, &state)
	if len(state.TwitchLocations) != 2 || len(state.AudienceGenders) != 2 || len(state.AudienceAgeGenders) != 2 {
		t.Fatalf("unexpected state counts: %#v", state)
	}
}

func TestImageUploadValidationServingAndTraversal(t *testing.T) {
	env := setupTestEnv(t)
	app := createApp(AppDependencies{DB: env.db, Config: env.config})

	// Invalid content type
	badType := doReq(t, app, http.MethodPost, "http://localhost/api/admin/upload",
		strings.NewReader("<svg></svg>"), map[string]string{
			"Content-Type":  "image/svg+xml",
			"Authorization": env.authHeader,
		})
	if badType.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", badType.Code)
	}
	var errResp map[string]string
	decodeBody(t, badType, &errResp)
	if errResp["error"] != "Image must be PNG, JPEG, WebP, GIF, or AVIF" {
		t.Fatalf("unexpected error: %#v", errResp)
	}

	// Empty body
	emptyRes := doReq(t, app, http.MethodPost, "http://localhost/api/admin/upload",
		bytes.NewReader(nil), map[string]string{
			"Content-Type":  "image/png",
			"Authorization": env.authHeader,
		})
	if emptyRes.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", emptyRes.Code)
	}
	decodeBody(t, emptyRes, &errResp)
	if errResp["error"] != "Image is empty" {
		t.Fatalf("unexpected error: %#v", errResp)
	}

	// Oversized body (> 5MB)
	oversized := make([]byte, MaxUploadBytes+1)
	tooBig := doReq(t, app, http.MethodPost, "http://localhost/api/admin/upload",
		bytes.NewReader(oversized), map[string]string{
			"Content-Type":  "image/png",
			"Authorization": env.authHeader,
		})
	if tooBig.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d", tooBig.Code)
	}

	// Valid upload
	sampleBytes := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}
	uploadRes := doReq(t, app, http.MethodPost, "http://localhost/api/admin/upload",
		bytes.NewReader(sampleBytes), map[string]string{
			"Content-Type":  "image/png",
			"Authorization": env.authHeader,
		})
	if uploadRes.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", uploadRes.Code, uploadRes.Body.String())
	}
	var uploadBody struct {
		URL string `json:"url"`
	}
	decodeBody(t, uploadRes, &uploadBody)
	if !regexp.MustCompile(`^/uploads/\d+\.png$`).MatchString(uploadBody.URL) {
		t.Fatalf("unexpected upload url: %q", uploadBody.URL)
	}

	// Served back from /uploads/*
	getUpload := doReq(t, app, http.MethodGet, "http://localhost"+uploadBody.URL, nil, nil)
	if getUpload.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", getUpload.Code)
	}
	if !bytes.Equal(getUpload.Body.Bytes(), sampleBytes) {
		t.Fatalf("uploaded bytes mismatch")
	}

	// HEAD request for upload
	headUpload := doReq(t, app, http.MethodHead, "http://localhost"+uploadBody.URL, nil, nil)
	if headUpload.Code != http.StatusOK || headUpload.Body.Len() != 0 {
		t.Fatalf("unexpected HEAD upload response: code=%d bodyLen=%d", headUpload.Code, headUpload.Body.Len())
	}

	// Path traversal blocked
	traversal := doReq(t, app, http.MethodGet, "http://localhost/uploads/%2e%2e/media_kit.db", nil, nil)
	if traversal.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for traversal, got %d", traversal.Code)
	}
}

func TestStaticServingAndTraversal(t *testing.T) {
	env := setupTestEnv(t)
	app := createApp(AppDependencies{DB: env.db, Config: env.config})

	root := doReq(t, app, http.MethodGet, "http://localhost/", nil, nil)
	if root.Code != http.StatusOK || !strings.Contains(root.Body.String(), "<body>ok</body>") {
		t.Fatalf("unexpected root response: code=%d body=%q", root.Code, root.Body.String())
	}

	txt := doReq(t, app, http.MethodGet, "http://localhost/hello.txt", nil, nil)
	if txt.Code != http.StatusOK || txt.Body.String() != "hello world" {
		t.Fatalf("unexpected hello.txt response: code=%d body=%q", txt.Code, txt.Body.String())
	}

	api404 := doReq(t, app, http.MethodGet, "http://localhost/api/does-not-exist", nil, nil)
	if api404.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", api404.Code)
	}

	staticTraversal := doReq(t, app, http.MethodGet, "http://localhost/%2e%2e/media_kit.db", nil, nil)
	if staticTraversal.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for static traversal, got %d", staticTraversal.Code)
	}
}

type mockHTTPDoer func(req *http.Request) (*http.Response, error)

func (f mockHTTPDoer) Do(req *http.Request) (*http.Response, error) {
	return f(req)
}

func jsonHTTPResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestTwitchHelixIntegration(t *testing.T) {
	env := setupTestEnv(t)
	cfg := env.config
	cfg.TwitchClientID = "test-client"
	cfg.TwitchClientSecret = "test-secret"

	mockClient := mockHTTPDoer(func(req *http.Request) (*http.Response, error) {
		u := req.URL.String()
		switch {
		case strings.HasPrefix(u, "https://id.twitch.tv/oauth2/token"):
			return jsonHTTPResponse(200, `{"access_token":"tok_123","expires_in":3600}`), nil
		case strings.HasPrefix(u, "https://api.twitch.tv/helix/users"):
			return jsonHTTPResponse(200, `{"data":[{"id":"42","login":"rythondev","display_name":"RythonDev","profile_image_url":"https://cdn.twitch.test/pfp.png"}]}`), nil
		case strings.HasPrefix(u, "https://api.twitch.tv/helix/channels/followers"):
			return jsonHTTPResponse(200, `{"total":1500}`), nil
		case strings.HasPrefix(u, "https://api.twitch.tv/helix/streams"):
			return jsonHTTPResponse(200, `{"data":[{"title":"Building Go backend","game_name":"Software and Game Development","viewer_count":99,"started_at":"2026-11-25T10:00:00Z"}]}`), nil
		case strings.HasPrefix(u, "https://api.twitch.tv/helix/videos"):
			return jsonHTTPResponse(200, `{"data":[{"title":"Last VOD","created_at":"2026-11-24T10:00:00Z","duration":"2h30m","view_count":320,"url":"https://twitch.tv/videos/1"}]}`), nil
		case strings.HasPrefix(u, "https://api.twitch.tv/helix/channels"):
			return jsonHTTPResponse(200, `{"data":[{"title":"Channel Title","game_name":"Software and Game Development"}]}`), nil
		default:
			return jsonHTTPResponse(404, `{"error":"not found"}`), nil
		}
	})

	app := createApp(AppDependencies{DB: env.db, Config: cfg, HTTPClient: mockClient})
	rec := doReq(t, app, http.MethodGet, "http://localhost/api/media-kit", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var body struct {
		Twitch map[string]any `json:"twitch"`
	}
	decodeBody(t, rec, &body)

	if body.Twitch["configured"] != true || body.Twitch["found"] != true ||
		body.Twitch["followers"] != float64(1500) || body.Twitch["live"] != true ||
		body.Twitch["viewer_count"] != float64(99) {
		t.Fatalf("unexpected twitch response: %#v", body.Twitch)
	}

	lastStream, ok := body.Twitch["last_stream"].(map[string]any)
	if !ok {
		t.Fatalf("expected last_stream object, got %#v", body.Twitch["last_stream"])
	}
	if lastStream["title"] != "Last VOD" ||
		lastStream["game_name"] != "Software and Game Development" ||
		lastStream["started_at"] != "2026-11-24T10:00:00Z" ||
		lastStream["duration"] != "2h30m" ||
		lastStream["view_count"] != float64(320) ||
		lastStream["url"] != "https://twitch.tv/videos/1" {
		t.Fatalf("unexpected last_stream: %#v", lastStream)
	}
}

func TestLegacyMigrationAndExistingSQLiteDataPreservation(t *testing.T) {
	tempDir := t.TempDir()

	// 1. Legacy schema with avg_reach and without sort_order + retired content
	legacyPath := filepath.Join(tempDir, "legacy.db")
	rawDB, err := sql.Open("sqlite", legacyPath)
	if err != nil {
		t.Fatalf("open legacy db: %v", err)
	}
	_, err = rawDB.Exec(`
		CREATE TABLE content (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at INTEGER NOT NULL);
		INSERT INTO content VALUES ('twitch_avg_reach', '100', 1);
		INSERT INTO content VALUES ('brand_name', 'CustomBrand', 1);
		CREATE TABLE platforms (
			name TEXT PRIMARY KEY,
			handle TEXT NOT NULL DEFAULT '',
			url TEXT NOT NULL DEFAULT '',
			followers INTEGER NOT NULL DEFAULT 0,
			avg_reach INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL
		);
		INSERT INTO platforms VALUES ('youtube', '@yt', 'https://yt', 10, 5, 1);
	`)
	if err != nil {
		t.Fatalf("seed legacy db: %v", err)
	}
	_ = rawDB.Close()

	migrated, err := openDatabase(legacyPath)
	if err != nil {
		t.Fatalf("openDatabase on legacy db: %v", err)
	}
	defer migrated.Close()

	hasAvgReach, err := columnExists(migrated, "platforms", "avg_reach")
	if err != nil || hasAvgReach {
		t.Fatalf("expected avg_reach column dropped, hasAvgReach=%v err=%v", hasAvgReach, err)
	}
	hasSortOrder, err := columnExists(migrated, "platforms", "sort_order")
	if err != nil || !hasSortOrder {
		t.Fatalf("expected sort_order column added, hasSortOrder=%v err=%v", hasSortOrder, err)
	}

	content, err := getContent(migrated)
	if err != nil {
		t.Fatalf("getContent: %v", err)
	}
	if _, exists := content["twitch_avg_reach"]; exists {
		t.Fatalf("expected retired content key twitch_avg_reach removed")
	}
	if content["brand_name"] != "CustomBrand" {
		t.Fatalf("expected existing content preserved, got %q", content["brand_name"])
	}

	platforms, err := getPlatforms(migrated)
	if err != nil {
		t.Fatalf("getPlatforms: %v", err)
	}
	foundCustomYT := false
	for _, p := range platforms {
		if p.Name == "youtube" && p.Handle == "@yt" && p.Followers == 10 {
			foundCustomYT = true
		}
	}
	if !foundCustomYT {
		t.Fatalf("expected existing youtube platform preserved, got %#v", platforms)
	}

	// 2. Existing SQLite databases on disk (copied to temp so we never mutate local data)
	for _, candidate := range []string{
		filepath.Join("data", "media_kit.db"),
		filepath.Join("..", "data", "media_kit.db"),
	} {
		data, err := os.ReadFile(candidate)
		if err != nil {
			continue
		}
		copyPath := filepath.Join(tempDir, strings.ReplaceAll(candidate, string(filepath.Separator), "_"))
		if err := os.WriteFile(copyPath, data, 0o644); err != nil {
			t.Fatalf("copy db %s: %v", candidate, err)
		}

		// Snapshot row counts before opening with Go backend
		beforeDB, err := sql.Open("sqlite", copyPath)
		if err != nil {
			t.Fatalf("open before db: %v", err)
		}
		beforeContent, err := getContent(beforeDB)
		if err != nil {
			t.Fatalf("read before content: %v", err)
		}
		beforePlatforms, err := getPlatforms(beforeDB)
		if err != nil {
			t.Fatalf("read before platforms: %v", err)
		}
		beforeCollabs, err := getCollabs(beforeDB)
		if err != nil {
			t.Fatalf("read before collabs: %v", err)
		}
		beforeLocations, _ := getTwitchLocations(beforeDB)
		beforeGenders, _ := getAudienceGenders(beforeDB)
		beforeAgeGenders, _ := getAudienceAgeGenders(beforeDB)
		beforeMonthlyViews, _ := getMonthlyViews(beforeDB)
		_ = beforeDB.Close()

		existing, err := openDatabase(copyPath)
		if err != nil {
			t.Fatalf("openDatabase on %s: %v", candidate, err)
		}
		afterContent, err := getContent(existing)
		if err != nil {
			t.Fatalf("getContent on %s: %v", candidate, err)
		}
		afterPlatforms, err := getPlatforms(existing)
		if err != nil {
			t.Fatalf("getPlatforms on %s: %v", candidate, err)
		}
		afterCollabs, err := getCollabs(existing)
		if err != nil {
			t.Fatalf("getCollabs on %s: %v", candidate, err)
		}
		afterLocations, err := getTwitchLocations(existing)
		if err != nil {
			t.Fatalf("getTwitchLocations on %s: %v", candidate, err)
		}
		afterGenders, err := getAudienceGenders(existing)
		if err != nil {
			t.Fatalf("getAudienceGenders on %s: %v", candidate, err)
		}
		afterAgeGenders, err := getAudienceAgeGenders(existing)
		if err != nil {
			t.Fatalf("getAudienceAgeGenders on %s: %v", candidate, err)
		}
		afterMonthlyViews, err := getMonthlyViews(existing)
		if err != nil {
			t.Fatalf("getMonthlyViews on %s: %v", candidate, err)
		}
		_ = existing.Close()

		for k, v := range beforeContent {
			if k == "demographics_age" || k == "demographics_gender" || k == "demographics_location" || k == "twitch_avg_reach" {
				continue
			}
			if afterContent[k] != v {
				t.Fatalf("%s: content[%q] changed from %q to %q", candidate, k, v, afterContent[k])
			}
		}
		if len(afterPlatforms) < len(beforePlatforms) {
			t.Fatalf("%s: platforms lost: before=%d after=%d", candidate, len(beforePlatforms), len(afterPlatforms))
		}
		if len(afterCollabs) != len(beforeCollabs) {
			t.Fatalf("%s: collabs count changed: before=%d after=%d", candidate, len(beforeCollabs), len(afterCollabs))
		}
		if len(afterLocations) != len(beforeLocations) {
			t.Fatalf("%s: twitch_locations count changed: before=%d after=%d", candidate, len(beforeLocations), len(afterLocations))
		}
		if len(afterGenders) != len(beforeGenders) {
			t.Fatalf("%s: audience_genders count changed: before=%d after=%d", candidate, len(beforeGenders), len(afterGenders))
		}
		if len(afterAgeGenders) != len(beforeAgeGenders) {
			t.Fatalf("%s: audience_age_genders count changed: before=%d after=%d", candidate, len(beforeAgeGenders), len(afterAgeGenders))
		}
		if len(beforeMonthlyViews) > 0 && len(afterMonthlyViews) < len(beforeMonthlyViews) {
			t.Fatalf("%s: monthly_views lost: before=%d after=%d", candidate, len(beforeMonthlyViews), len(afterMonthlyViews))
		}
	}
}

func TestParseEnvLine(t *testing.T) {
	tests := []struct {
		line    string
		wantKey string
		wantVal string
		wantOK  bool
	}{
		{"# comment", "", "", false},
		{"   ", "", "", false},
		{"ADMIN_PASSWORD='p@$$w0rd!'", "ADMIN_PASSWORD", "p@$$w0rd!", true},
		{`export FOO="hello\nworld"`, "FOO", "hello\nworld", true},
		{"BAR=baz # inline comment", "BAR", "baz", true},
		{"BAZ=foo#notcomment", "BAZ", "foo#notcomment", true},
	}

	for _, tc := range tests {
		k, v, ok := parseEnvLine(tc.line)
		if ok != tc.wantOK || k != tc.wantKey || v != tc.wantVal {
			t.Fatalf("parseEnvLine(%q) = (%q, %q, %v), want (%q, %q, %v)",
				tc.line, k, v, ok, tc.wantKey, tc.wantVal, tc.wantOK)
		}
	}
}

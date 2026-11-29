package main

import (
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

type Platform struct {
	Name      string `json:"name"`
	Handle    string `json:"handle"`
	URL       string `json:"url"`
	Followers int64  `json:"followers"`
}

type MonthlyViews struct {
	Platform string `json:"platform"`
	Views    int64  `json:"views"`
}

type CollabInput struct {
	Name  string `json:"name"`
	Image string `json:"image"`
	URL   string `json:"url"`
}

type Collab struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Image string `json:"image"`
	URL   string `json:"url"`
}

type TwitchLocationInput struct {
	Country string  `json:"country"`
	Percent float64 `json:"percent"`
}

type TwitchLocation struct {
	ID      int64   `json:"id"`
	Country string  `json:"country"`
	Percent float64 `json:"percent"`
}

type AudienceGenderInput struct {
	Gender  string  `json:"gender"`
	Percent float64 `json:"percent"`
	Color   *string `json:"color"`
}

type AudienceGender struct {
	ID      int64   `json:"id"`
	Gender  string  `json:"gender"`
	Percent float64 `json:"percent"`
	Color   *string `json:"color"`
}

type AudienceAgeGenderInput struct {
	AgeRange string  `json:"age_range"`
	Gender   string  `json:"gender"`
	Percent  float64 `json:"percent"`
}

type AudienceAgeGender struct {
	ID       int64   `json:"id"`
	AgeRange string  `json:"age_range"`
	Gender   string  `json:"gender"`
	Percent  float64 `json:"percent"`
}

func nowSecs() int64 {
	return time.Now().Unix()
}

func openDatabase(dbPath string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite database: %w", err)
	}

	// Keep a single persistent SQLite connection so PRAGMA busy_timeout stays active
	// and concurrent Go handlers serialize writes cleanly without SQLITE_BUSY.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)
	db.SetConnMaxIdleTime(0)

	if _, err := db.Exec("PRAGMA busy_timeout = 5000;"); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("set busy_timeout pragma: %w", err)
	}

	if err := initDB(db); err != nil {
		_ = db.Close()
		return nil, err
	}

	return db, nil
}

func initDB(db *sql.DB) error {
	const schema = `
		CREATE TABLE IF NOT EXISTS content (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL,
			updated_at INTEGER NOT NULL
		);

		CREATE TABLE IF NOT EXISTS platforms (
			name TEXT PRIMARY KEY,
			handle TEXT NOT NULL DEFAULT '',
			url TEXT NOT NULL DEFAULT '',
			followers INTEGER NOT NULL DEFAULT 0,
			sort_order INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL
		);

		CREATE TABLE IF NOT EXISTS collabs (
			id INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			image TEXT NOT NULL DEFAULT '',
			url TEXT NOT NULL DEFAULT '',
			sort_order INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL
		);

		CREATE TABLE IF NOT EXISTS twitch_locations (
			id INTEGER PRIMARY KEY,
			country TEXT NOT NULL,
			percent REAL NOT NULL DEFAULT 0,
			sort_order INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL
		);

		CREATE TABLE IF NOT EXISTS audience_genders (
			id INTEGER PRIMARY KEY,
			gender TEXT NOT NULL,
			percent REAL NOT NULL DEFAULT 0,
			color TEXT,
			sort_order INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL
		);

		CREATE TABLE IF NOT EXISTS audience_age_genders (
			id INTEGER PRIMARY KEY,
			age_range TEXT NOT NULL,
			gender TEXT NOT NULL,
			percent REAL NOT NULL DEFAULT 0,
			sort_order INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL
		);

		CREATE TABLE IF NOT EXISTS monthly_views (
			platform TEXT PRIMARY KEY,
			views INTEGER NOT NULL DEFAULT 0,
			sort_order INTEGER NOT NULL DEFAULT 0,
			updated_at INTEGER NOT NULL
		);
	`
	if _, err := db.Exec(schema); err != nil {
		return fmt.Errorf("init schema: %w", err)
	}

	if err := migrateDB(db); err != nil {
		return fmt.Errorf("migrate db: %w", err)
	}

	if err := removeRetiredContent(db); err != nil {
		return fmt.Errorf("remove retired content: %w", err)
	}

	if err := seedDB(db); err != nil {
		return fmt.Errorf("seed db: %w", err)
	}

	return nil
}

func columnExists(db *sql.DB, table, column string) (bool, error) {
	rows, err := db.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return false, err
	}
	defer rows.Close()

	for rows.Next() {
		var (
			cid       int
			name      string
			colType   string
			notNull   int
			dfltValue sql.NullString
			pk        int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dfltValue, &pk); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

func migrateDB(db *sql.DB) error {
	hasAvgReach, err := columnExists(db, "platforms", "avg_reach")
	if err != nil {
		return err
	}
	if hasAvgReach {
		if _, err := db.Exec("ALTER TABLE platforms DROP COLUMN avg_reach"); err != nil {
			return err
		}
	}

	hasSortOrder, err := columnExists(db, "platforms", "sort_order")
	if err != nil {
		return err
	}
	if !hasSortOrder {
		if _, err := db.Exec("ALTER TABLE platforms ADD COLUMN sort_order INTEGER NOT NULL DEFAULT 0"); err != nil {
			return err
		}
		if _, err := db.Exec("UPDATE platforms SET sort_order = (SELECT COUNT(*) FROM platforms p WHERE p.name < platforms.name)"); err != nil {
			return err
		}
	}

	return nil
}

func removeRetiredContent(db *sql.DB) error {
	_, err := db.Exec(
		"DELETE FROM content WHERE key IN ('demographics_age', 'demographics_gender', 'demographics_location', 'twitch_avg_reach')",
	)
	return err
}

func seedDB(db *sql.DB) error {
	now := nowSecs()

	contentDefaults := [][2]string{
		{"brand_name", "RythonDev"},
		{"tagline", "Game developer & live streamer"},
		{"about", "I build games and stream the process on Twitch."},
		{"email", "hello@rython.dev"},
		{"profile_image_url", "/images/pfp_new_medium.webp"},
		{"profile_image_light_url", ""},
		{
			"services",
			"Sponsored content\nProduct reviews\nLivestream integrations\nSocial media campaigns\nBrand partnerships\nEvent appearances",
		},
		{"stream_schedule", ""},
	}

	insertContent, err := db.Prepare(
		"INSERT OR IGNORE INTO content (key, value, updated_at) VALUES (?1, ?2, ?3)",
	)
	if err != nil {
		return err
	}
	defer insertContent.Close()
	for _, entry := range contentDefaults {
		if _, err := insertContent.Exec(entry[0], entry[1], now); err != nil {
			return err
		}
	}

	platformDefaults := []struct {
		name      string
		handle    string
		url       string
		followers int64
	}{
		{"youtube", "@rythondev", "https://youtube.com/@rythondev", 0},
		{"tiktok", "@rythondev", "https://tiktok.com/@rythondev", 0},
		{"instagram", "@rythondev", "https://instagram.com/rythondev", 0},
	}

	insertPlatform, err := db.Prepare(
		"INSERT OR IGNORE INTO platforms (name, handle, url, followers, sort_order, updated_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6)",
	)
	if err != nil {
		return err
	}
	defer insertPlatform.Close()
	for idx, p := range platformDefaults {
		if _, err := insertPlatform.Exec(p.name, p.handle, p.url, p.followers, idx, now); err != nil {
			return err
		}
	}

	monthlyViewsDefaults := []string{"twitch", "instagram", "tiktok", "youtube"}
	insertMonthlyViews, err := db.Prepare(
		"INSERT OR IGNORE INTO monthly_views (platform, views, sort_order, updated_at) VALUES (?1, 0, ?2, ?3)",
	)
	if err != nil {
		return err
	}
	defer insertMonthlyViews.Close()
	for idx, platform := range monthlyViewsDefaults {
		if _, err := insertMonthlyViews.Exec(platform, idx, now); err != nil {
			return err
		}
	}

	var collabCount int
	if err := db.QueryRow("SELECT COUNT(*) FROM collabs").Scan(&collabCount); err != nil {
		return err
	}
	if collabCount == 0 {
		collabDefaults := [][3]string{
			{"ProtonPass", "/images/collaborations/proton-pass.webp", "https://proton.me/pass"},
			{"ProtonVPN", "/images/collaborations/proton-vpn.webp", "https://protonvpn.com/"},
			{"Brick", "/images/collaborations/brick.webp", "https://getbrick.com/"},
			{"Focumon", "/images/collaborations/focumon.webp", "https://www.focumon.com/landing"},
		}
		insertCollab, err := db.Prepare(
			"INSERT INTO collabs (name, image, url, sort_order, updated_at) VALUES (?1, ?2, ?3, ?4, ?5)",
		)
		if err != nil {
			return err
		}
		defer insertCollab.Close()
		for idx, c := range collabDefaults {
			if _, err := insertCollab.Exec(c[0], c[1], c[2], idx, now); err != nil {
				return err
			}
		}
	}

	return nil
}

func getContent(db *sql.DB) (map[string]string, error) {
	rows, err := db.Query("SELECT key, value FROM content ORDER BY key")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make(map[string]string)
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		result[key] = value
	}
	return result, rows.Err()
}

func upsertContent(db *sql.DB, entries map[string]string) error {
	now := nowSecs()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`
		INSERT INTO content (key, value, updated_at) VALUES (?1, ?2, ?3)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for key, value := range entries {
		if _, err := stmt.Exec(key, value, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func getPlatforms(db *sql.DB) ([]Platform, error) {
	rows, err := db.Query("SELECT name, handle, url, followers FROM platforms ORDER BY sort_order, name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]Platform, 0)
	for rows.Next() {
		var p Platform
		if err := rows.Scan(&p.Name, &p.Handle, &p.URL, &p.Followers); err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, rows.Err()
}

func upsertPlatforms(db *sql.DB, platforms []Platform) error {
	now := nowSecs()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`
		INSERT INTO platforms (name, handle, url, followers, sort_order, updated_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6)
		ON CONFLICT(name) DO UPDATE SET
			handle = excluded.handle,
			url = excluded.url,
			followers = excluded.followers,
			sort_order = excluded.sort_order,
			updated_at = excluded.updated_at
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for idx, p := range platforms {
		if _, err := stmt.Exec(p.Name, p.Handle, p.URL, p.Followers, idx, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func getMonthlyViews(db *sql.DB) ([]MonthlyViews, error) {
	rows, err := db.Query("SELECT platform, views FROM monthly_views ORDER BY sort_order, platform")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]MonthlyViews, 0)
	for rows.Next() {
		var mv MonthlyViews
		if err := rows.Scan(&mv.Platform, &mv.Views); err != nil {
			return nil, err
		}
		result = append(result, mv)
	}
	return result, rows.Err()
}

func upsertMonthlyViews(db *sql.DB, entries []MonthlyViews) error {
	now := nowSecs()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`
		INSERT INTO monthly_views (platform, views, sort_order, updated_at) VALUES (?1, ?2, ?3, ?4)
		ON CONFLICT(platform) DO UPDATE SET
			views = excluded.views,
			sort_order = excluded.sort_order,
			updated_at = excluded.updated_at
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for idx, entry := range entries {
		if _, err := stmt.Exec(entry.Platform, entry.Views, idx, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func getCollabs(db *sql.DB) ([]Collab, error) {
	rows, err := db.Query("SELECT id, name, image, url FROM collabs ORDER BY sort_order, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]Collab, 0)
	for rows.Next() {
		var c Collab
		if err := rows.Scan(&c.ID, &c.Name, &c.Image, &c.URL); err != nil {
			return nil, err
		}
		result = append(result, c)
	}
	return result, rows.Err()
}

func replaceCollabs(db *sql.DB, collabs []CollabInput) error {
	now := nowSecs()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec("DELETE FROM collabs"); err != nil {
		return err
	}

	stmt, err := tx.Prepare(
		"INSERT INTO collabs (name, image, url, sort_order, updated_at) VALUES (?1, ?2, ?3, ?4, ?5)",
	)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for idx, c := range collabs {
		if _, err := stmt.Exec(c.Name, c.Image, c.URL, idx, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func getTwitchLocations(db *sql.DB) ([]TwitchLocation, error) {
	rows, err := db.Query("SELECT id, country, percent FROM twitch_locations ORDER BY sort_order, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]TwitchLocation, 0)
	for rows.Next() {
		var loc TwitchLocation
		if err := rows.Scan(&loc.ID, &loc.Country, &loc.Percent); err != nil {
			return nil, err
		}
		result = append(result, loc)
	}
	return result, rows.Err()
}

func replaceTwitchLocations(db *sql.DB, locations []TwitchLocationInput) error {
	now := nowSecs()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec("DELETE FROM twitch_locations"); err != nil {
		return err
	}

	stmt, err := tx.Prepare(
		"INSERT INTO twitch_locations (country, percent, sort_order, updated_at) VALUES (?1, ?2, ?3, ?4)",
	)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for idx, loc := range locations {
		if _, err := stmt.Exec(loc.Country, loc.Percent, idx, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func getAudienceGenders(db *sql.DB) ([]AudienceGender, error) {
	rows, err := db.Query("SELECT id, gender, percent, color FROM audience_genders ORDER BY sort_order, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]AudienceGender, 0)
	for rows.Next() {
		var (
			entry AudienceGender
			color sql.NullString
		)
		if err := rows.Scan(&entry.ID, &entry.Gender, &entry.Percent, &color); err != nil {
			return nil, err
		}
		if color.Valid {
			c := color.String
			entry.Color = &c
		}
		result = append(result, entry)
	}
	return result, rows.Err()
}

func replaceAudienceGenders(db *sql.DB, genders []AudienceGenderInput) error {
	now := nowSecs()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec("DELETE FROM audience_genders"); err != nil {
		return err
	}

	stmt, err := tx.Prepare(
		"INSERT INTO audience_genders (gender, percent, color, sort_order, updated_at) VALUES (?1, ?2, ?3, ?4, ?5)",
	)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for idx, entry := range genders {
		var colorArg any
		if entry.Color != nil {
			colorArg = *entry.Color
		}
		if _, err := stmt.Exec(entry.Gender, entry.Percent, colorArg, idx, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func getAudienceAgeGenders(db *sql.DB) ([]AudienceAgeGender, error) {
	rows, err := db.Query(
		"SELECT id, age_range, gender, percent FROM audience_age_genders ORDER BY sort_order, id",
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make([]AudienceAgeGender, 0)
	for rows.Next() {
		var row AudienceAgeGender
		if err := rows.Scan(&row.ID, &row.AgeRange, &row.Gender, &row.Percent); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func replaceAudienceAgeGenders(db *sql.DB, rows []AudienceAgeGenderInput) error {
	now := nowSecs()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec("DELETE FROM audience_age_genders"); err != nil {
		return err
	}

	stmt, err := tx.Prepare(
		"INSERT INTO audience_age_genders (age_range, gender, percent, sort_order, updated_at) VALUES (?1, ?2, ?3, ?4, ?5)",
	)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for idx, row := range rows {
		if _, err := stmt.Exec(row.AgeRange, row.Gender, row.Percent, idx, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

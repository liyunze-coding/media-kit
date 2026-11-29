package db

import (
	"database/sql"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

func nowSecs() int64 {
	return time.Now().Unix()
}

func Open(dbPath string) (*sql.DB, error) {
	database, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite database: %w", err)
	}

	// Keep a single persistent SQLite connection so PRAGMA busy_timeout stays active
	// and concurrent Go handlers serialize writes cleanly without SQLITE_BUSY.
	database.SetMaxOpenConns(1)
	database.SetMaxIdleConns(1)
	database.SetConnMaxLifetime(0)
	database.SetConnMaxIdleTime(0)

	if _, err := database.Exec("PRAGMA busy_timeout = 5000;"); err != nil {
		_ = database.Close()
		return nil, fmt.Errorf("set busy_timeout pragma: %w", err)
	}

	if err := initDB(database); err != nil {
		_ = database.Close()
		return nil, err
	}

	return database, nil
}

func initDB(database *sql.DB) error {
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
	if _, err := database.Exec(schema); err != nil {
		return fmt.Errorf("init schema: %w", err)
	}

	if err := migrateDB(database); err != nil {
		return fmt.Errorf("migrate db: %w", err)
	}

	if err := removeRetiredContent(database); err != nil {
		return fmt.Errorf("remove retired content: %w", err)
	}

	if err := seedDB(database); err != nil {
		return fmt.Errorf("seed db: %w", err)
	}

	return nil
}

func columnExists(database *sql.DB, table, column string) (bool, error) {
	rows, err := database.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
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

func migrateDB(database *sql.DB) error {
	hasAvgReach, err := columnExists(database, "platforms", "avg_reach")
	if err != nil {
		return err
	}
	if hasAvgReach {
		if _, err := database.Exec("ALTER TABLE platforms DROP COLUMN avg_reach"); err != nil {
			return err
		}
	}

	hasSortOrder, err := columnExists(database, "platforms", "sort_order")
	if err != nil {
		return err
	}
	if !hasSortOrder {
		if _, err := database.Exec("ALTER TABLE platforms ADD COLUMN sort_order INTEGER NOT NULL DEFAULT 0"); err != nil {
			return err
		}
		if _, err := database.Exec("UPDATE platforms SET sort_order = (SELECT COUNT(*) FROM platforms p WHERE p.name < platforms.name)"); err != nil {
			return err
		}
	}

	return nil
}

func removeRetiredContent(database *sql.DB) error {
	_, err := database.Exec(
		"DELETE FROM content WHERE key IN ('demographics_age', 'demographics_gender', 'demographics_location', 'twitch_avg_reach')",
	)
	return err
}

func seedDB(database *sql.DB) error {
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

	insertContent, err := database.Prepare(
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

	insertPlatform, err := database.Prepare(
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
	insertMonthlyViews, err := database.Prepare(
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
	if err := database.QueryRow("SELECT COUNT(*) FROM collabs").Scan(&collabCount); err != nil {
		return err
	}
	if collabCount == 0 {
		collabDefaults := [][3]string{
			{"ProtonPass", "/images/collaborations/proton-pass.webp", "https://proton.me/pass"},
			{"ProtonVPN", "/images/collaborations/proton-vpn.webp", "https://protonvpn.com/"},
			{"Brick", "/images/collaborations/brick.webp", "https://getbrick.com/"},
			{"Focumon", "/images/collaborations/focumon.webp", "https://www.focumon.com/landing"},
		}
		insertCollab, err := database.Prepare(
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

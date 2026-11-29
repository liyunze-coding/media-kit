package db

import "database/sql"

func GetContent(database *sql.DB) (map[string]string, error) {
	rows, err := database.Query("SELECT key, value FROM content ORDER BY key")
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

func UpsertContent(database *sql.DB, entries map[string]string) error {
	now := nowSecs()
	tx, err := database.Begin()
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

func GetPlatforms(database *sql.DB) ([]Platform, error) {
	rows, err := database.Query("SELECT name, handle, url, followers FROM platforms ORDER BY sort_order, name")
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

func UpsertPlatforms(database *sql.DB, platforms []Platform) error {
	now := nowSecs()
	tx, err := database.Begin()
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

func GetMonthlyViews(database *sql.DB) ([]MonthlyViews, error) {
	rows, err := database.Query("SELECT platform, views FROM monthly_views ORDER BY sort_order, platform")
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

func UpsertMonthlyViews(database *sql.DB, entries []MonthlyViews) error {
	now := nowSecs()
	tx, err := database.Begin()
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

func GetCollabs(database *sql.DB) ([]Collab, error) {
	rows, err := database.Query("SELECT id, name, image, url FROM collabs ORDER BY sort_order, id")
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

func ReplaceCollabs(database *sql.DB, collabs []CollabInput) error {
	now := nowSecs()
	tx, err := database.Begin()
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

func GetTwitchLocations(database *sql.DB) ([]TwitchLocation, error) {
	rows, err := database.Query("SELECT id, country, percent FROM twitch_locations ORDER BY sort_order, id")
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

func ReplaceTwitchLocations(database *sql.DB, locations []TwitchLocationInput) error {
	now := nowSecs()
	tx, err := database.Begin()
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

func GetAudienceGenders(database *sql.DB) ([]AudienceGender, error) {
	rows, err := database.Query("SELECT id, gender, percent, color FROM audience_genders ORDER BY sort_order, id")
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

func ReplaceAudienceGenders(database *sql.DB, genders []AudienceGenderInput) error {
	now := nowSecs()
	tx, err := database.Begin()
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

func GetAudienceAgeGenders(database *sql.DB) ([]AudienceAgeGender, error) {
	rows, err := database.Query(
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

func ReplaceAudienceAgeGenders(database *sql.DB, rows []AudienceAgeGenderInput) error {
	now := nowSecs()
	tx, err := database.Begin()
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

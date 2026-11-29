package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type AppConfig struct {
	DatabasePath       string
	UploadsDir         string
	StaticDir          string
	TwitchClientID     string
	TwitchClientSecret string
	TwitchLogin        string
	AdminUser          string
	AdminPassword      string
	Port               int
}

func parseEnvLine(rawLine string) (string, string, bool) {
	line := strings.TrimSpace(rawLine)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", false
	}
	if strings.HasPrefix(line, "export ") {
		line = strings.TrimSpace(line[len("export "):])
	}

	eqIdx := strings.IndexByte(line, '=')
	if eqIdx <= 0 {
		return "", "", false
	}

	key := strings.TrimSpace(line[:eqIdx])
	if key == "" {
		return "", "", false
	}

	value := strings.TrimSpace(line[eqIdx+1:])

	if len(value) >= 2 && strings.HasPrefix(value, "'") && strings.HasSuffix(value, "'") {
		// Single-quoted values are taken literally without variable expansion
		return key, value[1 : len(value)-1], true
	}

	if len(value) >= 2 && strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`) {
		inner := value[1 : len(value)-1]
		return key, unescapeDoubleQuoted(inner), true
	}

	// Strip inline comments on unquoted values (preceded by whitespace)
	for i := 1; i < len(value); i++ {
		if value[i] == '#' && isASCIIWhitespace(value[i-1]) {
			value = strings.TrimSpace(value[:i])
			break
		}
	}

	return key, value, true
}

func unescapeDoubleQuoted(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			switch s[i+1] {
			case 'n':
				b.WriteByte('\n')
				i++
				continue
			case 'r':
				b.WriteByte('\r')
				i++
				continue
			case 't':
				b.WriteByte('\t')
				i++
				continue
			case '"':
				b.WriteByte('"')
				i++
				continue
			case '\\':
				b.WriteByte('\\')
				i++
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}

// loadEnvFile loads `.env` from startDir (or the current working directory if empty),
// walking up parent directories until one is found. Existing environment variables
// are never overwritten.
func loadEnvFile(startDir string) {
	if startDir == "" {
		var err error
		startDir, err = os.Getwd()
		if err != nil {
			return
		}
	}

	dir, err := filepath.Abs(startDir)
	if err != nil {
		return
	}

	for {
		candidate := filepath.Join(dir, ".env")
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			f, err := os.Open(candidate)
			if err != nil {
				return
			}
			scanner := bufio.NewScanner(f)
			for scanner.Scan() {
				key, value, ok := parseEnvLine(scanner.Text())
				if !ok {
					continue
				}
				if _, exists := os.LookupEnv(key); !exists {
					_ = os.Setenv(key, value)
				}
			}
			_ = f.Close()
			return
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return
		}
		dir = parent
	}
}

func envOr(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return fallback
}

func loadConfig() AppConfig {
	databasePath := envOr("DATABASE_PATH", "data/media_kit.db")

	uploadsDir, hasUploadsDir := os.LookupEnv("UPLOADS_DIR")
	if !hasUploadsDir {
		uploadsDir = filepath.Join(filepath.Dir(databasePath), "uploads")
	}

	port := 3000
	if parsed, err := strconv.Atoi(envOr("PORT", "3000")); err == nil && parsed > 0 {
		port = parsed
	}

	return AppConfig{
		DatabasePath:       databasePath,
		UploadsDir:         uploadsDir,
		StaticDir:          envOr("STATIC_DIR", "frontend/dist"),
		TwitchClientID:     envOr("TWITCH_CLIENT_ID", ""),
		TwitchClientSecret: envOr("TWITCH_CLIENT_SECRET", ""),
		TwitchLogin:        envOr("TWITCH_LOGIN", "rythondev"),
		AdminUser:          envOr("ADMIN_USER", "admin"),
		AdminPassword:      envOr("ADMIN_PASSWORD", "change-me"),
		Port:               port,
	}
}

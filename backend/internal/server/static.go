package server

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

func resolveSafePath(baseDir, rawRequestPath string) (string, bool) {
	decoded, err := url.PathUnescape(rawRequestPath)
	if err != nil {
		return "", false
	}

	if strings.ContainsRune(decoded, 0) || strings.ContainsRune(decoded, '\\') {
		return "", false
	}

	rawSegments := strings.Split(decoded, "/")
	segments := make([]string, 0, len(rawSegments))
	for _, seg := range rawSegments {
		if seg == "" {
			continue
		}
		if seg == "." || seg == ".." {
			return "", false
		}
		segments = append(segments, seg)
	}

	resolvedBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", false
	}

	parts := make([]string, 0, len(segments)+1)
	parts = append(parts, resolvedBase)
	parts = append(parts, segments...)
	resolvedTarget, err := filepath.Abs(filepath.Join(parts...))
	if err != nil {
		return "", false
	}

	if resolvedTarget != resolvedBase &&
		!strings.HasPrefix(resolvedTarget, resolvedBase+string(filepath.Separator)) {
		return "", false
	}

	return resolvedTarget, true
}

func serveFileFromDir(
	w http.ResponseWriter,
	r *http.Request,
	baseDir string,
	rawRequestPath string,
	appendIndexHTML bool,
) bool {
	target, ok := resolveSafePath(baseDir, rawRequestPath)
	if !ok {
		return false
	}

	info, err := os.Stat(target)
	if err != nil {
		return false
	}

	if info.IsDir() {
		if !appendIndexHTML {
			return false
		}
		target = filepath.Join(target, "index.html")
		info, err = os.Stat(target)
		if err != nil || !info.Mode().IsRegular() {
			return false
		}
	} else if !info.Mode().IsRegular() {
		return false
	}

	f, err := os.Open(target)
	if err != nil {
		return false
	}
	defer f.Close()

	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
	return true
}

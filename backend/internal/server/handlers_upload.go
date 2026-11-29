package server

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const MaxUploadBytes = 5 * 1024 * 1024

var imageExtensions = map[string]string{
	"image/png":  "png",
	"image/jpeg": "jpg",
	"image/webp": "webp",
	"image/gif":  "gif",
	"image/avif": "avif",
}

func (h *handler) handleUpload(w http.ResponseWriter, r *http.Request) {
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

	stamp := h.nextTimestampNano()
	filename := fmt.Sprintf("%d.%s", stamp, ext)
	if err := os.WriteFile(filepath.Join(h.config.UploadsDir, filename), data, 0o644); err != nil {
		writeJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"url": "/uploads/" + filename,
	})
}

func (h *handler) nextTimestampNano() int64 {
	for {
		now := time.Now().UnixNano()
		prev := h.lastStamp.Load()
		next := now
		if next <= prev {
			next = prev + 1
		}
		if h.lastStamp.CompareAndSwap(prev, next) {
			return next
		}
	}
}

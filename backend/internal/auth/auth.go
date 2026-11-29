package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"regexp"
	"strings"
)

var base64Re = regexp.MustCompile(`^[A-Za-z0-9+/]*={0,2}$`)

func constantTimeEquals(a, b string) bool {
	hashA := sha256.Sum256([]byte(a))
	hashB := sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(hashA[:], hashB[:]) == 1
}

func IsAuthorized(expectedUser, expectedPassword string, headers http.Header) bool {
	value := headers.Get("Authorization")
	if !strings.HasPrefix(value, "Basic ") {
		return false
	}

	encoded := value[len("Basic "):]
	if len(encoded)%4 != 0 || !base64Re.MatchString(encoded) {
		return false
	}

	decodedBytes, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return false
	}

	decoded := string(decodedBytes)
	user, pass, _ := strings.Cut(decoded, ":")

	userOk := constantTimeEquals(user, expectedUser)
	passOk := constantTimeEquals(pass, expectedPassword)
	return userOk && passOk
}

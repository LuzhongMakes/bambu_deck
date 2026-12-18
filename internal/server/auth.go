package server

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"hash"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	authIssuer     = "bambu-deck"
	authAudience   = "bambu-deck-ui"
	authSecretFile = "auth_jwt_secret.key"
)

type authClaims struct {
	Username string
	IssuedAt int64
	Expires  int64
}

func (s *Server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.cfg.AuthEnabled {
			next(w, r)
			return
		}
		if _, ok := s.authenticateRequest(r); ok {
			next(w, r)
			return
		}
		loginURL := s.loginURL(r)
		if strings.HasPrefix(r.URL.Path, "/api/") {
			s.writeJSON(w, http.StatusUnauthorized, map[string]any{
				"ok":        false,
				"error":     "系统登录已过期，请重新登录",
				"login_url": loginURL,
			})
			return
		}
		http.Redirect(w, r, loginURL, http.StatusSeeOther)
	}
}

func (s *Server) authenticateRequest(r *http.Request) (authClaims, bool) {
	cookie, err := r.Cookie(s.cfg.AuthCookieName)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		return authClaims{}, false
	}
	claims, err := s.verifyAuthToken(cookie.Value, time.Now())
	return claims, err == nil
}

func (s *Server) verifySystemCredentials(username string, password string) bool {
	if strings.TrimSpace(username) != strings.TrimSpace(s.cfg.AuthUsername) {
		return false
	}
	return verifyPassword(password, s.cfg.AuthPasswordHash)
}

func verifyPassword(password string, encodedHash string) bool {
	parts := strings.Split(encodedHash, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2_sha256" {
		return false
	}
	iterations, err := strconv.Atoi(parts[1])
	if err != nil || iterations <= 0 {
		return false
	}
	salt, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	expected, err := base64.RawURLEncoding.DecodeString(parts[3])
	if err != nil {
		return false
	}
	actual := pbkdf2Key([]byte(password), salt, iterations, len(expected), sha256.New)
	return hmac.Equal(actual, expected)
}

func (s *Server) createAuthToken(username string, now time.Time) (string, int64, error) {
	ttl := s.cfg.AuthTokenTTLSeconds
	if ttl < 60 {
		ttl = 60
	}
	issuedAt := now.Unix()
	expires := issuedAt + ttl
	header := map[string]any{"alg": "HS256", "typ": "JWT"}
	payload := map[string]any{
		"sub": username,
		"iat": issuedAt,
		"exp": expires,
		"iss": authIssuer,
		"aud": authAudience,
	}
	headerJSON, err := json.Marshal(header)
	if err != nil {
		return "", 0, err
	}
	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		return "", 0, err
	}
	headerPart := base64.RawURLEncoding.EncodeToString(headerJSON)
	payloadPart := base64.RawURLEncoding.EncodeToString(payloadJSON)
	signed := headerPart + "." + payloadPart
	secret, err := s.authSecret()
	if err != nil {
		return "", 0, err
	}
	signature := hmacSHA256([]byte(signed), secret)
	return signed + "." + base64.RawURLEncoding.EncodeToString(signature), expires, nil
}

func (s *Server) verifyAuthToken(token string, now time.Time) (authClaims, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return authClaims{}, errors.New("invalid token")
	}
	signed := parts[0] + "." + parts[1]
	actual, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return authClaims{}, err
	}
	secret, err := s.authSecret()
	if err != nil {
		return authClaims{}, err
	}
	expected := hmacSHA256([]byte(signed), secret)
	if !hmac.Equal(expected, actual) {
		return authClaims{}, errors.New("invalid signature")
	}
	var header map[string]any
	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return authClaims{}, err
	}
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return authClaims{}, err
	}
	if header["alg"] != "HS256" {
		return authClaims{}, errors.New("invalid alg")
	}
	var payload map[string]any
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return authClaims{}, err
	}
	if err := json.Unmarshal(payloadBytes, &payload); err != nil {
		return authClaims{}, err
	}
	username := strings.TrimSpace(stringValue(payload["sub"]))
	expires := int64Value(payload["exp"])
	issuedAt := int64Value(payload["iat"])
	if username == "" || expires < now.Unix() {
		return authClaims{}, errors.New("expired or empty subject")
	}
	if payload["iss"] != authIssuer || payload["aud"] != authAudience {
		return authClaims{}, errors.New("invalid issuer or audience")
	}
	return authClaims{Username: username, IssuedAt: issuedAt, Expires: expires}, nil
}

func (s *Server) authSecret() ([]byte, error) {
	if strings.TrimSpace(s.cfg.AuthJWTSecret) != "" {
		sum := sha256.Sum256([]byte(s.cfg.AuthJWTSecret))
		return sum[:], nil
	}
	secretPath := filepath.Join(s.cfg.AppRoot, "data", authSecretFile)
	if value, err := os.ReadFile(secretPath); err == nil {
		secret, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(string(value)))
		if err == nil && len(secret) >= 32 {
			return secret, nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(secretPath), 0o700); err != nil {
		return nil, err
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	if err := os.WriteFile(secretPath, []byte(base64.RawURLEncoding.EncodeToString(secret)), 0o600); err != nil {
		return nil, err
	}
	return secret, nil
}

func hmacSHA256(value []byte, secret []byte) []byte {
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write(value)
	return mac.Sum(nil)
}

func pbkdf2Key(password []byte, salt []byte, iterations int, keyLen int, h func() hash.Hash) []byte {
	prf := hmac.New(h, password)
	hashLen := prf.Size()
	numBlocks := (keyLen + hashLen - 1) / hashLen
	var derived []byte
	var blockIndex [4]byte
	for block := 1; block <= numBlocks; block++ {
		binary.BigEndian.PutUint32(blockIndex[:], uint32(block))
		prf.Reset()
		_, _ = prf.Write(salt)
		_, _ = prf.Write(blockIndex[:])
		u := prf.Sum(nil)
		t := append([]byte(nil), u...)
		for i := 1; i < iterations; i++ {
			prf.Reset()
			_, _ = prf.Write(u)
			u = prf.Sum(nil)
			for j := range t {
				t[j] ^= u[j]
			}
		}
		derived = append(derived, t...)
	}
	return derived[:keyLen]
}

func int64Value(value any) int64 {
	switch item := value.(type) {
	case float64:
		return int64(item)
	case int64:
		return item
	case int:
		return int64(item)
	case json.Number:
		result, _ := item.Int64()
		return result
	default:
		return 0
	}
}

func stringValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

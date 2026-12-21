package auth

import (
	"crypto/rand"
	"errors"
	"math/big"
	"strconv"
	"sync"
	"time"

	"github.com/bluelightgit/octopus/internal/conf"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/golang-jwt/jwt/v5"
)

const maxSession = 24 * time.Hour

// Octopus is a single process. Only active session IDs are held in memory.
// A restart or an upgrade invalidates all previously issued bearer tokens.
var sessions = struct {
	sync.Mutex
	key    []byte
	active map[string]time.Time
}{key: []byte(rand.Text() + rand.Text()), active: make(map[string]time.Time)}

func GenerateJWTToken(seconds int) (string, string, error) {
	return issue(seconds, op.UserVersion())
}

func Login(username, password string, seconds int) (string, string, error) {
	version, err := op.UserVerify(username, password)
	if err != nil {
		return "", "", err
	}
	return issue(seconds, version)
}

func issue(seconds int, version uint64) (string, string, error) {
	if seconds == 0 {
		seconds = 900
	}
	if seconds == -1 || seconds > int(maxSession/time.Second) {
		seconds = int(maxSession / time.Second)
	}
	if seconds < 1 {
		return "", "", errors.New("invalid session lifetime")
	}
	now := time.Now()
	claims := jwt.RegisteredClaims{
		ID: rand.Text(), Subject: strconv.FormatUint(version, 10),
		IssuedAt: jwt.NewNumericDate(now), NotBefore: jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(time.Duration(seconds) * time.Second)), Issuer: conf.APP_NAME,
	}
	sessions.Lock()
	defer sessions.Unlock()
	for id, expiry := range sessions.active {
		if !expiry.After(now) {
			delete(sessions.active, id)
		}
	}
	if len(sessions.active) >= 256 {
		return "", "", errors.New("too many active sessions")
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(sessions.key)
	if err != nil {
		return "", "", err
	}
	sessions.active[claims.ID] = claims.ExpiresAt.Time
	return token, claims.ExpiresAt.Format(time.RFC3339), nil
}

func sessionID(raw string) string {
	var claims jwt.RegisteredClaims
	token, err := jwt.ParseWithClaims(raw, &claims, func(*jwt.Token) (any, error) {
		return sessions.key, nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired(), jwt.WithIssuer(conf.APP_NAME), jwt.WithSubject(strconv.FormatUint(op.UserVersion(), 10)))
	if err != nil || !token.Valid {
		return ""
	}
	return claims.ID
}

func VerifyJWTToken(raw string) bool {
	id := sessionID(raw)
	sessions.Lock()
	defer sessions.Unlock()
	return id != "" && sessions.active[id].After(time.Now())
}

func Revoke(raw string) {
	id := sessionID(raw)
	sessions.Lock()
	delete(sessions.active, id)
	sessions.Unlock()
}

func RevokeAll() {
	sessions.Lock()
	clear(sessions.active)
	sessions.Unlock()
}

func GenerateAPIKey() string {
	const keyChars = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	b := make([]byte, 48)
	maxI := big.NewInt(int64(len(keyChars)))
	for i := range b {
		n, err := rand.Int(rand.Reader, maxI)
		if err != nil {
			return ""
		}
		b[i] = keyChars[n.Int64()]
	}
	return "sk-" + conf.APP_NAME + "-" + string(b)
}

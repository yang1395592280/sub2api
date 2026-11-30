package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/url"
	"strconv"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const desktopAuthCodeLifetime = 90 * time.Second

var (
	ErrDesktopAuthInvalidRequest = infraerrors.BadRequest("DESKTOP_AUTH_INVALID_REQUEST", "Invalid desktop authorization request")
	ErrDesktopAuthInvalidGrant   = infraerrors.BadRequest("DESKTOP_AUTH_INVALID_GRANT", "The desktop authorization is invalid or expired")
	ErrDesktopAuthUnavailable    = infraerrors.ServiceUnavailable("DESKTOP_AUTH_UNAVAILABLE", "Desktop authorization is temporarily unavailable")
)

type DesktopAuthCode struct {
	UserID       int64
	TokenVersion int64
}

type DesktopAuthCodeStore interface {
	Store(context.Context, string, DesktopAuthCode, time.Duration) error
	// Consume atomically removes a code. A nil record means it expired or was already used.
	Consume(context.Context, string) (*DesktopAuthCode, error)
}

func validDesktopRedirectURI(raw string) bool {
	if len(raw) > 64 {
		return false
	}
	redirect, err := url.Parse(raw)
	if err != nil || redirect.Scheme != "http" || redirect.Hostname() != "127.0.0.1" {
		return false
	}
	port, err := strconv.Atoi(redirect.Port())
	return err == nil && port >= 1024 && port <= 65535 &&
		raw == "http://127.0.0.1:"+strconv.Itoa(port)+"/loomex-agent-callback"
}

func validDesktopAuthorizationSecret(value string) bool {
	if len(value) != base64.RawURLEncoding.EncodedLen(sha256.Size) {
		return false
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(value)
	return err == nil && len(decoded) == sha256.Size
}

func desktopAuthCodeKey(code, redirectURI, challenge string) string {
	// Bind all three values before the atomic read-and-delete so an incorrect
	// verifier or redirect cannot burn the legitimate client's grant.
	digest := sha256.Sum256([]byte(code + "\n" + redirectURI + "\n" + challenge))
	return hex.EncodeToString(digest[:])
}

func (s *AuthService) IssueDesktopAuthCode(ctx context.Context, userID int64, redirectURI, challenge, method string) (string, error) {
	if !validDesktopRedirectURI(redirectURI) || method != "S256" || !validDesktopAuthorizationSecret(challenge) {
		return "", ErrDesktopAuthInvalidRequest
	}
	if s.desktopAuthCodes == nil {
		return "", ErrDesktopAuthUnavailable
	}
	user, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return "", err
	}
	if !user.IsActive() {
		return "", ErrUserNotActive
	}
	if s.settingService != nil && s.settingService.IsBackendModeEnabled(ctx) && !user.IsAdmin() {
		return "", ErrDesktopAuthInvalidGrant
	}

	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return "", err
	}
	code := base64.RawURLEncoding.EncodeToString(secret[:])
	key := desktopAuthCodeKey(code, redirectURI, challenge)
	grant := DesktopAuthCode{UserID: user.ID, TokenVersion: resolvedTokenVersion(user)}
	if err := s.desktopAuthCodes.Store(ctx, key, grant, desktopAuthCodeLifetime); err != nil {
		return "", err
	}
	return code, nil
}

func (s *AuthService) ExchangeDesktopAuthCode(ctx context.Context, code, redirectURI, verifier string) (*TokenPair, error) {
	if !validDesktopAuthorizationSecret(code) || !validDesktopRedirectURI(redirectURI) || !validPKCECodeVerifier(verifier) {
		return nil, ErrDesktopAuthInvalidGrant
	}
	if s.desktopAuthCodes == nil {
		return nil, ErrDesktopAuthUnavailable
	}
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	grant, err := s.desktopAuthCodes.Consume(ctx, desktopAuthCodeKey(code, redirectURI, challenge))
	if err != nil {
		return nil, err
	}
	if grant == nil {
		return nil, ErrDesktopAuthInvalidGrant
	}
	user, err := s.userRepo.GetByID(ctx, grant.UserID)
	if errors.Is(err, ErrUserNotFound) {
		return nil, ErrDesktopAuthInvalidGrant
	}
	if err != nil {
		return nil, err
	}
	if !user.IsActive() || resolvedTokenVersion(user) != grant.TokenVersion ||
		(s.settingService != nil && s.settingService.IsBackendModeEnabled(ctx) && !user.IsAdmin()) {
		return nil, ErrDesktopAuthInvalidGrant
	}
	// Generate a new session with the desktop request's binding and token family.
	return s.GenerateTokenPair(ctx, user, "")
}

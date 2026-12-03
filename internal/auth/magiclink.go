package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"strings"
	"time"
)

const (
	MagicLinkLifetime = 15 * time.Minute
	SessionLifetime   = 8 * time.Hour
	MagicLinkCooldown = time.Minute
	SessionCookieName = "ekdbot_session"
)

var (
	ErrInvalidMagicLink  = errors.New("magic link is invalid or expired")
	ErrEmailAuthDisabled = errors.New("email sign-in is not configured")
)

type TokenHash [sha256.Size]byte

type LoginStore interface {
	CreateMagicLink(context.Context, string, TokenHash, time.Time, time.Time, time.Time) (bool, error)
	DeleteMagicLink(context.Context, string, TokenHash) error
	ConsumeMagicLink(context.Context, string, TokenHash, TokenHash, time.Time, time.Time) (bool, error)
	GetSession(context.Context, TokenHash, time.Time) (string, bool, error)
	RevokeSession(context.Context, TokenHash) error
}

type MagicLinkMailer interface {
	SendMagicLink(context.Context, string, string) error
}

type LoginSession struct {
	Token     string
	Email     string
	ExpiresAt time.Time
}

type MagicLinkService struct {
	store     LoginStore
	mailer    MagicLinkMailer
	owner     string
	publicURL string
	now       func() time.Time
}

func NewMagicLinkService(store LoginStore, mailer MagicLinkMailer, ownerEmail, publicURL string) (*MagicLinkService, error) {
	if store == nil {
		return nil, errors.New("login store is required")
	}
	owner, err := normalizeEmail(ownerEmail)
	if err != nil {
		return nil, fmt.Errorf("invalid owner email: %w", err)
	}
	parsed, err := url.Parse(strings.TrimRight(strings.TrimSpace(publicURL), "/"))
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" ||
		parsed.Fragment != "" || (parsed.Path != "" && parsed.Path != "/") {
		return nil, errors.New("public URL must be an origin")
	}
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && isLoopbackHost(parsed.Hostname())) {
		return nil, errors.New("public URL must use HTTPS except for loopback development")
	}
	return &MagicLinkService{
		store:     store,
		mailer:    mailer,
		owner:     owner,
		publicURL: strings.TrimRight(parsed.String(), "/"),
		now:       time.Now,
	}, nil
}

func (s *MagicLinkService) Ready() bool {
	return s != nil && s.mailer != nil
}

func (s *MagicLinkService) Request(ctx context.Context, address string) error {
	if !s.Ready() {
		return ErrEmailAuthDisabled
	}
	recipient, err := normalizeEmail(address)
	if err != nil || recipient != s.owner {
		return nil
	}

	token, tokenHash, err := newToken()
	if err != nil {
		return fmt.Errorf("generate sign-in token: %w", err)
	}
	now := s.now().UTC()
	expiresAt := now.Add(MagicLinkLifetime)
	created, err := s.store.CreateMagicLink(ctx, s.owner, tokenHash, expiresAt, now, now.Add(-MagicLinkCooldown))
	if err != nil {
		return fmt.Errorf("store sign-in token: %w", err)
	}
	if !created {
		return nil
	}

	link := s.publicURL + "/v1/auth/verify?token=" + url.QueryEscape(token)
	if err := s.mailer.SendMagicLink(ctx, s.owner, link); err != nil {
		deleteErr := s.store.DeleteMagicLink(ctx, s.owner, tokenHash)
		if deleteErr != nil {
			return errors.Join(fmt.Errorf("send sign-in email: %w", err), fmt.Errorf("remove unsent sign-in token: %w", deleteErr))
		}
		return fmt.Errorf("send sign-in email: %w", err)
	}
	return nil
}

func (s *MagicLinkService) Verify(ctx context.Context, token string) (LoginSession, error) {
	tokenHash, err := hashToken(token)
	if err != nil {
		return LoginSession{}, ErrInvalidMagicLink
	}
	sessionToken, sessionHash, err := newToken()
	if err != nil {
		return LoginSession{}, fmt.Errorf("generate session token: %w", err)
	}
	now := s.now().UTC()
	expiresAt := now.Add(SessionLifetime)
	consumed, err := s.store.ConsumeMagicLink(ctx, s.owner, tokenHash, sessionHash, now, expiresAt)
	if err != nil {
		return LoginSession{}, fmt.Errorf("verify sign-in token: %w", err)
	}
	if !consumed {
		return LoginSession{}, ErrInvalidMagicLink
	}
	return LoginSession{Token: sessionToken, Email: s.owner, ExpiresAt: expiresAt}, nil
}

func (s *MagicLinkService) LookupSession(ctx context.Context, token string) (string, bool, error) {
	tokenHash, err := hashToken(token)
	if err != nil {
		return "", false, nil
	}
	return s.store.GetSession(ctx, tokenHash, s.now().UTC())
}

func (s *MagicLinkService) RevokeSession(ctx context.Context, token string) error {
	tokenHash, err := hashToken(token)
	if err != nil {
		return nil
	}
	return s.store.RevokeSession(ctx, tokenHash)
}

func normalizeEmail(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || strings.ContainsAny(value, "\r\n") {
		return "", errors.New("email is required")
	}
	parsed, err := mail.ParseAddress(value)
	if err != nil || parsed.Address == "" {
		return "", errors.New("email is invalid")
	}
	return strings.ToLower(parsed.Address), nil
}

func newToken() (string, TokenHash, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", TokenHash{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw[:])
	return token, sha256.Sum256([]byte(token)), nil
}

func hashToken(token string) (TokenHash, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(decoded) != 32 {
		return TokenHash{}, ErrInvalidMagicLink
	}
	return sha256.Sum256([]byte(token)), nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

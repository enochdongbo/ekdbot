package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"ekdbot/control-plane/internal/auth"
)

func (s *Postgres) CreateMagicLink(
	ctx context.Context,
	email string,
	tokenHash auth.TokenHash,
	expiresAt, requestedAt, cooldownBefore time.Time,
) (bool, error) {
	result, err := s.pool.Exec(ctx, `
		INSERT INTO magic_link_tokens (email, token_hash, expires_at, requested_at)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (email) DO UPDATE
		SET token_hash = EXCLUDED.token_hash,
		    expires_at = EXCLUDED.expires_at,
		    requested_at = EXCLUDED.requested_at
		WHERE magic_link_tokens.requested_at <= $5
	`, email, tokenHash[:], expiresAt, requestedAt, cooldownBefore)
	if err != nil {
		return false, fmt.Errorf("write magic link token: %w", err)
	}
	return result.RowsAffected() == 1, nil
}

func (s *Postgres) DeleteMagicLink(ctx context.Context, email string, tokenHash auth.TokenHash) error {
	if _, err := s.pool.Exec(ctx, `
		DELETE FROM magic_link_tokens WHERE email = $1 AND token_hash = $2
	`, email, tokenHash[:]); err != nil {
		return fmt.Errorf("delete unsent magic link: %w", err)
	}
	return nil
}

func (s *Postgres) ConsumeMagicLink(
	ctx context.Context,
	email string,
	linkHash, sessionHash auth.TokenHash,
	now, sessionExpiresAt time.Time,
) (bool, error) {
	transaction, err := s.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin magic link verification: %w", err)
	}
	defer func() {
		_ = transaction.Rollback(ctx)
	}()

	var consumedEmail string
	err = transaction.QueryRow(ctx, `
		DELETE FROM magic_link_tokens
		WHERE email = $1 AND token_hash = $2 AND expires_at > $3
		RETURNING email
	`, email, linkHash[:], now).Scan(&consumedEmail)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("consume magic link token: %w", err)
	}
	if _, err := transaction.Exec(ctx, `
		INSERT INTO auth_sessions (token_hash, email, expires_at)
		VALUES ($1, $2, $3)
	`, sessionHash[:], consumedEmail, sessionExpiresAt); err != nil {
		return false, fmt.Errorf("create authenticated session: %w", err)
	}
	if err := transaction.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit magic link verification: %w", err)
	}
	return true, nil
}

func (s *Postgres) GetSession(ctx context.Context, tokenHash auth.TokenHash, now time.Time) (string, bool, error) {
	var email string
	err := s.pool.QueryRow(ctx, `
		SELECT email
		FROM auth_sessions
		WHERE token_hash = $1 AND expires_at > $2
	`, tokenHash[:], now).Scan(&email)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("read authenticated session: %w", err)
	}
	return email, true, nil
}

func (s *Postgres) RevokeSession(ctx context.Context, tokenHash auth.TokenHash) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM auth_sessions WHERE token_hash = $1`, tokenHash[:]); err != nil {
		return fmt.Errorf("revoke authenticated session: %w", err)
	}
	return nil
}

var _ auth.LoginStore = (*Postgres)(nil)

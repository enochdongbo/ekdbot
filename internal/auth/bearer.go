package auth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"strings"
)

type Principal struct {
	TenantID string
	ActorID  string
}

type principalKey struct{}

func ValidateBearer(header, expectedToken string) bool {
	scheme, token, found := strings.Cut(header, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") || token == "" ||
		strings.ContainsAny(token, " \t\r\n") {
		return false
	}

	expectedHash := sha256.Sum256([]byte(expectedToken))
	providedHash := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(expectedHash[:], providedHash[:]) == 1
}

func WithPrincipal(ctx context.Context, principal Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, principal)
}

func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	principal, ok := ctx.Value(principalKey{}).(Principal)
	return principal, ok
}

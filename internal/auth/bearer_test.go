package auth

import (
	"context"
	"strings"
	"testing"
)

func TestValidateBearer(t *testing.T) {
	token := strings.Repeat("x", 32)
	if !ValidateBearer("Bearer "+token, token) {
		t.Fatal("valid bearer token was rejected")
	}
	for _, header := range []string{"", token, "Basic " + token, "Bearer ", "Bearer " + token + " other"} {
		if ValidateBearer(header, token) {
			t.Errorf("invalid authorization header %q was accepted", header)
		}
	}
	if ValidateBearer("Bearer "+strings.Repeat("y", 32), token) {
		t.Fatal("different bearer token was accepted")
	}
}

func TestPrincipalContext(t *testing.T) {
	want := Principal{TenantID: "tenant-a", ActorID: "owner"}
	got, ok := PrincipalFromContext(WithPrincipal(context.Background(), want))
	if !ok || got != want {
		t.Fatalf("PrincipalFromContext() = (%+v, %v), want (%+v, true)", got, ok, want)
	}
}

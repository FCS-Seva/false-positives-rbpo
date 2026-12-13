package api

import (
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func testSigningKey(t *testing.T) []byte {
	t.Helper()
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	return key
}

func TestAccessTokenClaims(t *testing.T) {
	s := server{signingKey: testSigningKey(t)}
	token, expires, err := s.issueToken(42, "requester")
	if err != nil {
		t.Fatal(err)
	}
	user, ok := s.tokenIdentity(token)
	if !ok || user.ID != 42 || user.Role != "requester" {
		t.Fatal("issued token did not verify as the expected user")
	}
	var claims accessClaims
	parsed, err := jwt.ParseWithClaims(token, &claims, func(*jwt.Token) (any, error) { return s.signingKey, nil })
	if err != nil || parsed.Method.Alg() != "HS256" || claims.Issuer != accessTokenIssuer || len(claims.Audience) != 1 || claims.Audience[0] != accessTokenAudience {
		t.Fatal("JWT issuer, audience or algorithm did not match")
	}
	if claims.ExpiresAt == nil || claims.IssuedAt == nil || !claims.ExpiresAt.Time.Equal(expires) || expires.Sub(claims.IssuedAt.Time) != accessTokenLifetime {
		t.Fatal("JWT expiry did not match the issued session")
	}
	id, err := base64.RawURLEncoding.DecodeString(claims.ID)
	if err != nil || len(id) != 32 {
		t.Fatal("JWT did not contain the expected random session identifier")
	}
	other := server{signingKey: testSigningKey(t)}
	if _, ok := other.tokenIdentity(token); ok {
		t.Fatal("token was accepted with a different signing key")
	}
	if _, ok := s.tokenIdentity(strings.Repeat("A", 43)); ok {
		t.Fatal("legacy opaque token was accepted")
	}
}

func TestAccessTokenRejectsExpiredClaims(t *testing.T) {
	s := server{signingKey: testSigningKey(t)}
	claims := accessClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    accessTokenIssuer,
			Audience:  jwt.ClaimStrings{accessTokenAudience},
			Subject:   "42",
			ID:        base64.RawURLEncoding.EncodeToString(testSigningKey(t)),
			IssuedAt:  jwt.NewNumericDate(time.Now().Add(-9 * time.Hour)),
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(-time.Hour)),
		},
		Role: "requester",
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.signingKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.tokenIdentity(token); ok {
		t.Fatal("expired token was accepted")
	}
}

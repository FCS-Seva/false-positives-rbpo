package api

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	accessTokenIssuer   = "helpdesk"
	accessTokenAudience = "helpdesk-api"
	accessTokenLifetime = 8 * time.Hour
	maxAccessTokenBytes = 2048
)

type accessClaims struct {
	jwt.RegisteredClaims
	Role string `json:"role"`
}

var accessTokenParser = jwt.NewParser(
	jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
	jwt.WithIssuer(accessTokenIssuer),
	jwt.WithAudience(accessTokenAudience),
	jwt.WithExpirationRequired(),
	jwt.WithIssuedAt(),
	jwt.WithStrictDecoding(),
)

func validRole(role string) bool {
	return role == "requester" || role == "specialist"
}

func (s *server) issueToken(id int64, role string) (string, time.Time, error) {
	if !validRole(role) {
		return "", time.Time{}, errors.New("invalid account role")
	}
	var randomID [32]byte
	if _, err := rand.Read(randomID[:]); err != nil {
		return "", time.Time{}, err
	}
	issued := time.Now().UTC().Truncate(time.Second)
	expires := issued.Add(accessTokenLifetime)
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, accessClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    accessTokenIssuer,
			Audience:  jwt.ClaimStrings{accessTokenAudience},
			Subject:   strconv.FormatInt(id, 10),
			ID:        base64.RawURLEncoding.EncodeToString(randomID[:]),
			IssuedAt:  jwt.NewNumericDate(issued),
			ExpiresAt: jwt.NewNumericDate(expires),
		},
		Role: role,
	})
	signed, err := token.SignedString(s.signingKey)
	return signed, expires, err
}

func (s *server) tokenIdentity(encoded string) (identity, bool) {
	var claims accessClaims
	token, err := accessTokenParser.ParseWithClaims(encoded, &claims, func(*jwt.Token) (any, error) {
		return s.signingKey, nil
	})
	if err != nil || !token.Valid || claims.IssuedAt == nil || claims.ID == "" || !validRole(claims.Role) {
		return identity{}, false
	}
	id, ok := positiveID(claims.Subject)
	if !ok {
		return identity{}, false
	}
	return identity{ID: id, Role: claims.Role}, true
}

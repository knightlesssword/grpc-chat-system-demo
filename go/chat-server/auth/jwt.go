// auth/jwt.go — JWT token creation, validation, and PerRPCCredentials.
//
// ── JWT overview ──────────────────────────────────────────────────────────────
//
// A JWT (JSON Web Token) has three base64url-encoded parts: header.payload.sig
//
//   Header:  {"alg":"HS256","typ":"JWT"}
//   Payload: {"sub":"user-1","roles":["member"],"exp":1234567890}
//   Sig:     HMAC-SHA256(header + "." + payload, secret)
//
// The server validates the signature with the same secret. No database lookup
// needed — the token is self-contained. Expiry is checked from the "exp" claim.
//
// In production: use RS256 (asymmetric) so the secret never leaves the auth
// server. Here we use HS256 with a shared secret for simplicity.
//
// ── PerRPCCredentials ─────────────────────────────────────────────────────────
//
// grpc.PerRPCCredentials is an interface that attaches per-call credentials.
// It is called once per RPC (not once per connection) so it can inject a
// freshly-refreshed token on every call — important for short-lived JWTs.
//
//   GetRequestMetadata(ctx, uri) (map[string]string, error)
//     Return the metadata to attach. Usually {"authorization": "Bearer <token>"}.
//   RequireTransportSecurity() bool
//     Return true to require TLS. We set it to false here so demos run
//     without certs too — in production always return true.
package auth

import (
	"context"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// JWTSecret is the HMAC signing key. In production load from env/vault.
// Never hardcode secrets in real services.
const JWTSecret = "learngrpc-demo-secret-do-not-use-in-prod"

// Claims is our custom JWT payload.
type Claims struct {
	UserID string   `json:"sub"`
	Roles  []string `json:"roles"`
	jwt.RegisteredClaims
}

// IssueToken creates a signed JWT for the given user.
func IssueToken(userID string, roles []string, ttl time.Duration) (string, error) {
	claims := Claims{
		UserID: userID,
		Roles:  roles,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(ttl)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Issuer:    "learngrpc-chat",
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(JWTSecret))
}

// ValidateToken parses and validates a JWT string.
// Returns the claims if the token is valid, or an error if it is not.
func ValidateToken(tokenStr string) (*Claims, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (any, error) {
		// Verify the signing algorithm matches what we expect.
		// This prevents "alg:none" attacks where a malicious token claims
		// no signature is needed.
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return []byte(JWTSecret), nil
	})
	if err != nil {
		return nil, err
	}
	if !token.Valid {
		return nil, fmt.Errorf("token is not valid")
	}
	return claims, nil
}

// ── PerRPCCredentials ─────────────────────────────────────────────────────────

// BearerCredentials implements grpc.PerRPCCredentials.
// It attaches a JWT as "Authorization: Bearer <token>" on every RPC call.
type BearerCredentials struct {
	Token string
}

func (c BearerCredentials) GetRequestMetadata(_ context.Context, _ ...string) (map[string]string, error) {
	return map[string]string{
		"authorization": "Bearer " + c.Token,
	}, nil
}

func (c BearerCredentials) RequireTransportSecurity() bool {
	// Set to true in production so the token is never sent over a plain connection.
	// False here so the demo works with both TLS and insecure modes.
	return false
}

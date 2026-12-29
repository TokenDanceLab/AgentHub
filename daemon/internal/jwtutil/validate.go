package jwtutil

import (
	"errors"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	sharedjwt "github.com/TokenDanceLab/AgentHub/pkg/jwtutil"
)

// HubClaims carries the user identity extracted from a Hub-issued HS256 JWT.
// Alias of the shared pkg/jwtutil.HubSessionClaims single source (#1675) —
// hub signs the same struct via its own alias, so the wire contract cannot
// drift between signer and verifier.
type HubClaims = sharedjwt.HubSessionClaims

const (
	// minSecretLen is the minimum length for an HMAC-SHA256 secret.
	// Keys shorter than 32 bytes are vulnerable to brute-force attacks.
	minSecretLen = 32

	expectedIssuer     = "agenthub-hub"
	expectedAudience   = "agenthub-edge"
	expectedPurpose    = "edge-api"
	expectedDeviceType = "edge"
)

var (
	ErrTokenExpired   = errors.New("hub token has expired")
	ErrTokenInvalid   = errors.New("hub token is invalid")
	ErrSecretEmpty    = errors.New("hub jwt secret is empty")
	ErrSecretTooShort = errors.New("hub jwt secret is too short")
	ErrTokenEmpty     = errors.New("hub token is empty")
	errAlgMismatch    = errors.New("hub token is invalid")
)

// ValidateHubToken validates a Hub-issued HS256 JWT against the shared secret.
// This allows Edge to trust requests that were authenticated via TokenDance ID -> Hub.
//
// It returns the parsed claims on success, or a sentinel error on failure.
// Callers can use errors.Is to distinguish expired vs. other invalid tokens.
func ValidateHubToken(tokenStr string, secret []byte, expectedDeviceID string) (*HubClaims, error) {
	if len(secret) == 0 {
		return nil, ErrSecretEmpty
	}
	if len(secret) < minSecretLen {
		return nil, ErrSecretTooShort
	}
	if tokenStr == "" {
		return nil, ErrTokenEmpty
	}
	if strings.TrimSpace(expectedDeviceID) == "" {
		return nil, ErrTokenInvalid
	}

	token, err := jwt.ParseWithClaims(tokenStr, &HubClaims{}, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errAlgMismatch
		}
		return secret, nil
	},
		jwt.WithLeeway(30*time.Second),
		jwt.WithValidMethods([]string{"HS256"}),
		jwt.WithIssuer(expectedIssuer),
		jwt.WithAudience(expectedAudience),
	)
	if err != nil {
		if errors.Is(err, jwt.ErrTokenExpired) {
			return nil, ErrTokenExpired
		}
		return nil, ErrTokenInvalid
	}

	claims, ok := token.Claims.(*HubClaims)
	if !ok || !token.Valid {
		return nil, ErrTokenInvalid
	}
	if claims.UserID == "" || claims.DeviceID == "" {
		return nil, ErrTokenInvalid
	}
	if claims.DeviceID != expectedDeviceID {
		return nil, ErrTokenInvalid
	}
	if claims.DeviceType != expectedDeviceType {
		return nil, ErrTokenInvalid
	}
	if claims.Purpose != expectedPurpose {
		return nil, ErrTokenInvalid
	}

	return claims, nil
}

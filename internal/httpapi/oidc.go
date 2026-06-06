package httpapi

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/openedt/openedt/internal/config"
)

const oidcFallbackEmailDomain = "oidc.openedt.local"

type oidcVerifier struct {
	issuer       string
	audience     string
	jwksURL      string
	discoveryURL string
	cacheTTL     time.Duration
	clockSkew    time.Duration
	client       *http.Client

	mu       sync.Mutex
	keys     map[string]*rsa.PublicKey
	cachedAt time.Time
}

type oidcClaims struct {
	Issuer            string      `json:"iss"`
	Subject           string      `json:"sub"`
	Audience          jwtAudience `json:"aud"`
	ExpiresAt         int64       `json:"exp"`
	NotBefore         int64       `json:"nbf,omitempty"`
	IssuedAt          int64       `json:"iat,omitempty"`
	Email             string      `json:"email,omitempty"`
	Name              string      `json:"name,omitempty"`
	PreferredUsername string      `json:"preferred_username,omitempty"`
}

type jwtAudience []string

type jwtHeader struct {
	Algorithm string `json:"alg"`
	KeyID     string `json:"kid"`
	Type      string `json:"typ"`
}

type oidcDiscoveryDocument struct {
	JWKSURI string `json:"jwks_uri"`
}

type jwksDocument struct {
	Keys []jwkKey `json:"keys"`
}

type jwkKey struct {
	KeyType   string `json:"kty"`
	KeyID     string `json:"kid"`
	Use       string `json:"use,omitempty"`
	Algorithm string `json:"alg,omitempty"`
	Modulus   string `json:"n"`
	Exponent  string `json:"e"`
}

func newOIDCVerifier(cfg config.API) *oidcVerifier {
	return &oidcVerifier{
		issuer:       strings.TrimSpace(cfg.OIDCIssuer),
		audience:     strings.TrimSpace(cfg.OIDCAudience),
		jwksURL:      strings.TrimSpace(cfg.OIDCJWKSURL),
		discoveryURL: strings.TrimSpace(cfg.OIDCDiscoveryURL),
		cacheTTL:     cfg.OIDCJWKSCacheTTL,
		clockSkew:    cfg.OIDCClockSkew,
		client:       &http.Client{Timeout: 10 * time.Second},
	}
}

func (v *oidcVerifier) verify(ctx context.Context, token string, now time.Time) (*oidcClaims, error) {
	if strings.TrimSpace(v.issuer) == "" {
		return nil, errors.New("OPENEDT_OIDC_ISSUER is required")
	}
	if strings.TrimSpace(v.audience) == "" {
		return nil, errors.New("OPENEDT_OIDC_AUDIENCE is required")
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errors.New("OIDC bearer token must be a JWT")
	}

	var header jwtHeader
	if err := decodeJWTJSON(parts[0], &header); err != nil {
		return nil, fmt.Errorf("decode JWT header: %w", err)
	}
	if header.Algorithm != "RS256" {
		return nil, fmt.Errorf("unsupported JWT alg %q", header.Algorithm)
	}

	var claims oidcClaims
	if err := decodeJWTJSON(parts[1], &claims); err != nil {
		return nil, fmt.Errorf("decode JWT claims: %w", err)
	}
	if err := v.validateClaims(claims, now); err != nil {
		return nil, err
	}

	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, errors.New("JWT signature is not base64url")
	}
	key, err := v.key(ctx, header.KeyID)
	if err != nil {
		return nil, err
	}
	signed := []byte(parts[0] + "." + parts[1])
	digest := sha256.Sum256(signed)
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature); err != nil {
		return nil, errors.New("JWT signature verification failed")
	}
	return &claims, nil
}

func (v *oidcVerifier) validateClaims(claims oidcClaims, now time.Time) error {
	skew := v.clockSkew
	if skew <= 0 {
		skew = 2 * time.Minute
	}
	if claims.Issuer != v.issuer {
		return errors.New("JWT issuer does not match OPENEDT_OIDC_ISSUER")
	}
	if strings.TrimSpace(claims.Subject) == "" {
		return errors.New("JWT subject is required")
	}
	if !claims.Audience.Contains(v.audience) {
		return errors.New("JWT audience does not include OPENEDT_OIDC_AUDIENCE")
	}
	if claims.ExpiresAt <= 0 {
		return errors.New("JWT exp claim is required")
	}
	if now.After(time.Unix(claims.ExpiresAt, 0).Add(skew)) {
		return errors.New("JWT is expired")
	}
	if claims.NotBefore > 0 && now.Add(skew).Before(time.Unix(claims.NotBefore, 0)) {
		return errors.New("JWT is not yet valid")
	}
	if claims.IssuedAt > 0 && now.Add(skew).Before(time.Unix(claims.IssuedAt, 0)) {
		return errors.New("JWT was issued in the future")
	}
	return nil
}

func (v *oidcVerifier) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	now := time.Now()
	if v.keys == nil || now.Sub(v.cachedAt) >= v.effectiveCacheTTL() {
		if err := v.refreshKeysLocked(ctx); err != nil {
			return nil, err
		}
	}
	key, ok := v.selectKeyLocked(kid)
	if ok {
		return key, nil
	}
	if err := v.refreshKeysLocked(ctx); err != nil {
		return nil, err
	}
	if key, ok := v.selectKeyLocked(kid); ok {
		return key, nil
	}
	if strings.TrimSpace(kid) == "" {
		return nil, errors.New("JWT kid is required when JWKS has more than one signing key")
	}
	return nil, fmt.Errorf("JWKS signing key not found for kid %q", kid)
}

func (v *oidcVerifier) selectKeyLocked(kid string) (*rsa.PublicKey, bool) {
	if len(v.keys) == 0 {
		return nil, false
	}
	kid = strings.TrimSpace(kid)
	if kid != "" {
		key, ok := v.keys[kid]
		return key, ok
	}
	if len(v.keys) == 1 {
		for _, key := range v.keys {
			return key, true
		}
	}
	return nil, false
}

func (v *oidcVerifier) refreshKeysLocked(ctx context.Context) error {
	jwksURL, err := v.effectiveJWKSURL(ctx)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, jwksURL, nil)
	if err != nil {
		return err
	}
	resp, err := v.client.Do(req)
	if err != nil {
		return fmt.Errorf("fetch JWKS: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("fetch JWKS returned HTTP %d", resp.StatusCode)
	}
	var doc jwksDocument
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc); err != nil {
		return fmt.Errorf("decode JWKS: %w", err)
	}
	keys := map[string]*rsa.PublicKey{}
	for _, jwk := range doc.Keys {
		key, err := rsaPublicKeyFromJWK(jwk)
		if err != nil {
			continue
		}
		keys[jwk.KeyID] = key
	}
	if len(keys) == 0 {
		return errors.New("JWKS contains no usable RSA signing keys")
	}
	v.keys = keys
	v.cachedAt = time.Now()
	return nil
}

func (v *oidcVerifier) effectiveJWKSURL(ctx context.Context) (string, error) {
	if strings.TrimSpace(v.jwksURL) != "" {
		return v.jwksURL, nil
	}
	discoveryURL := strings.TrimSpace(v.discoveryURL)
	if discoveryURL == "" {
		discoveryURL = strings.TrimRight(v.issuer, "/") + "/.well-known/openid-configuration"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, discoveryURL, nil)
	if err != nil {
		return "", err
	}
	resp, err := v.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch OIDC discovery document: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("fetch OIDC discovery document returned HTTP %d", resp.StatusCode)
	}
	var doc oidcDiscoveryDocument
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc); err != nil {
		return "", fmt.Errorf("decode OIDC discovery document: %w", err)
	}
	if strings.TrimSpace(doc.JWKSURI) == "" {
		return "", errors.New("OIDC discovery document missing jwks_uri")
	}
	v.jwksURL = strings.TrimSpace(doc.JWKSURI)
	return v.jwksURL, nil
}

func (v *oidcVerifier) effectiveCacheTTL() time.Duration {
	if v.cacheTTL <= 0 {
		return 5 * time.Minute
	}
	return v.cacheTTL
}

func rsaPublicKeyFromJWK(jwk jwkKey) (*rsa.PublicKey, error) {
	if jwk.KeyType != "RSA" {
		return nil, errors.New("JWK kty is not RSA")
	}
	if strings.TrimSpace(jwk.KeyID) == "" {
		return nil, errors.New("JWK kid is required")
	}
	if jwk.Use != "" && jwk.Use != "sig" {
		return nil, errors.New("JWK use is not sig")
	}
	if jwk.Algorithm != "" && jwk.Algorithm != "RS256" {
		return nil, errors.New("JWK alg is not RS256")
	}
	modulus, err := base64.RawURLEncoding.DecodeString(jwk.Modulus)
	if err != nil {
		return nil, errors.New("JWK modulus is not base64url")
	}
	exponentBytes, err := base64.RawURLEncoding.DecodeString(jwk.Exponent)
	if err != nil {
		return nil, errors.New("JWK exponent is not base64url")
	}
	exponent := new(big.Int).SetBytes(exponentBytes)
	if !exponent.IsInt64() || exponent.Sign() <= 0 {
		return nil, errors.New("JWK exponent is invalid")
	}
	key := &rsa.PublicKey{
		N: new(big.Int).SetBytes(modulus),
		E: int(exponent.Int64()),
	}
	if key.N.BitLen() < 2048 {
		return nil, errors.New("JWK RSA modulus is too small")
	}
	return key, nil
}

func decodeJWTJSON(part string, dst any) error {
	raw, err := base64.RawURLEncoding.DecodeString(part)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dst)
}

func (a *jwtAudience) UnmarshalJSON(raw []byte) error {
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		*a = jwtAudience{single}
		return nil
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err != nil {
		return err
	}
	*a = jwtAudience(many)
	return nil
}

func (a jwtAudience) Contains(value string) bool {
	for _, item := range a {
		if item == value {
			return true
		}
	}
	return false
}

func oidcUserID(issuer string, subject string) string {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte("openedt:oidc:"+issuer+"\x00"+subject)).String()
}

func oidcAuthSubject(issuer string, subject string) string {
	return issuer + "|" + subject
}

func oidcEmail(claims *oidcClaims, userID string) string {
	email := strings.TrimSpace(claims.Email)
	emailParts := strings.Split(email, "@")
	if len(emailParts) == 2 && !strings.ContainsAny(email, " \t\r\n") && emailParts[0] != "" && strings.Contains(emailParts[1], ".") {
		return email
	}
	return userID + "@" + oidcFallbackEmailDomain
}

func oidcDisplayName(claims *oidcClaims, email string) string {
	for _, value := range []string{claims.Name, claims.PreferredUsername, email} {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return email
}

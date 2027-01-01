package auth

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type jwksVerifier struct {
	client  *http.Client
	jwksURL string
	issuers []string
	now     func() time.Time

	mu        sync.Mutex
	refreshMu sync.Mutex
	refresh   *jwksRefresh
	keys      map[string]*rsa.PublicKey
	fetched   time.Time
}

type jwksRefresh struct {
	done chan struct{}
	err  error
}

type jwksDocument struct {
	Keys []jwkKey `json:"keys"`
}

type jwkKey struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	N   string `json:"n"`
	E   string `json:"e"`
	Alg string `json:"alg"`
	Use string `json:"use"`
}

func newJWKSVerifier(client *http.Client, jwksURL string, issuers ...string) *jwksVerifier {
	client = httpClientOrDefault(client)
	return &jwksVerifier{
		client:  client,
		jwksURL: jwksURL,
		issuers: issuers,
		now:     time.Now,
		keys:    map[string]*rsa.PublicKey{},
	}
}

func (v *jwksVerifier) verify(ctx context.Context, rawToken, audience, nonce string) (jwt.MapClaims, error) {
	parser := jwt.NewParser(jwt.WithValidMethods([]string{jwt.SigningMethodRS256.Alg()}))
	token, err := parser.Parse(rawToken, func(token *jwt.Token) (any, error) {
		kid, _ := token.Header["kid"].(string)
		if kid == "" {
			return nil, fmt.Errorf("missing token kid")
		}
		return v.key(ctx, kid)
	})
	if err != nil {
		return nil, fmt.Errorf("verify id token: %w", err)
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok || !token.Valid {
		return nil, fmt.Errorf("invalid id token")
	}
	if iss, _ := claims["iss"].(string); !issuerAllowed(v.issuers, iss) {
		return nil, fmt.Errorf("invalid token issuer")
	}
	if !audienceMatches(claims["aud"], audience) {
		return nil, fmt.Errorf("invalid token audience")
	}
	if nonce != "" {
		got, _ := claims["nonce"].(string)
		if got != nonce {
			return nil, fmt.Errorf("invalid token nonce")
		}
	}
	return claims, nil
}

func (v *jwksVerifier) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	if key, ok := v.cachedKey(kid); ok {
		return key, nil
	}

	refresh, leader := v.joinRefresh()
	if !leader {
		select {
		case <-refresh.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return v.keyAfterRefresh(kid, refresh.err)
	}

	keys, err := v.fetch(context.WithoutCancel(ctx))
	if err == nil {
		v.mu.Lock()
		v.keys = keys
		v.fetched = v.now()
		v.mu.Unlock()
	}
	v.finishRefresh(refresh, err)
	return v.keyAfterRefresh(kid, err)
}

func (v *jwksVerifier) joinRefresh() (*jwksRefresh, bool) {
	v.refreshMu.Lock()
	defer v.refreshMu.Unlock()
	if v.refresh != nil {
		return v.refresh, false
	}
	refresh := &jwksRefresh{done: make(chan struct{})}
	v.refresh = refresh
	return refresh, true
}

func (v *jwksVerifier) finishRefresh(refresh *jwksRefresh, err error) {
	refresh.err = err
	v.refreshMu.Lock()
	if v.refresh == refresh {
		v.refresh = nil
	}
	v.refreshMu.Unlock()
	close(refresh.done)
}

func (v *jwksVerifier) keyAfterRefresh(kid string, refreshErr error) (*rsa.PublicKey, error) {
	if key, ok := v.cachedKey(kid); ok {
		return key, nil
	}
	if refreshErr != nil {
		if key, ok := v.anyCachedKey(kid); ok {
			return key, nil
		}
		return nil, refreshErr
	}
	return nil, fmt.Errorf("unknown signing key")
}

func (v *jwksVerifier) cachedKey(kid string) (*rsa.PublicKey, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	key, ok := v.keys[kid]
	if !ok || v.now().Sub(v.fetched) >= time.Hour {
		return nil, false
	}
	return key, true
}

func (v *jwksVerifier) anyCachedKey(kid string) (*rsa.PublicKey, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	key, ok := v.keys[kid]
	return key, ok
}

func (v *jwksVerifier) fetch(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.jwksURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := v.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch jwks: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch jwks: status %d", resp.StatusCode)
	}

	var doc jwksDocument
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return nil, fmt.Errorf("decode jwks: %w", err)
	}

	keys := make(map[string]*rsa.PublicKey, len(doc.Keys))
	for _, item := range doc.Keys {
		if item.Kty != "RSA" || item.Kid == "" {
			continue
		}
		key, err := rsaPublicKey(item.N, item.E)
		if err != nil {
			return nil, err
		}
		keys[item.Kid] = key
	}
	return keys, nil
}

func rsaPublicKey(nB64, eB64 string) (*rsa.PublicKey, error) {
	nBytes, err := base64.RawURLEncoding.DecodeString(nB64)
	if err != nil {
		return nil, fmt.Errorf("decode jwk n: %w", err)
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(eB64)
	if err != nil {
		return nil, fmt.Errorf("decode jwk e: %w", err)
	}
	e := 0
	for _, b := range eBytes {
		e = e<<8 + int(b)
	}
	if e == 0 {
		return nil, fmt.Errorf("invalid jwk exponent")
	}
	return &rsa.PublicKey{N: new(big.Int).SetBytes(nBytes), E: e}, nil
}

func issuerAllowed(issuers []string, got string) bool {
	for _, issuer := range issuers {
		if issuer == got {
			return true
		}
	}
	return false
}

func audienceMatches(raw any, want string) bool {
	switch aud := raw.(type) {
	case string:
		return aud == want
	case []any:
		for _, item := range aud {
			if s, ok := item.(string); ok && s == want {
				return true
			}
		}
	}
	return false
}

func claimString(claims jwt.MapClaims, key string) string {
	value, _ := claims[key].(string)
	return value
}

func claimBool(claims jwt.MapClaims, key string) bool {
	switch value := claims[key].(type) {
	case bool:
		return value
	case string:
		return value == "true"
	default:
		return false
	}
}

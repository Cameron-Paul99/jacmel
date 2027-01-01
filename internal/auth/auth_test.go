package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/Cameron-Paul99/jacmel/internal/config"
)

func TestStateRoundTrip(t *testing.T) {
	secret := []byte("test-secret")
	raw, err := signState(secret, oauthState{
		Provider: "google",
		Nonce:    "nonce-1",
		Expiry:   time.Now().Add(time.Minute).Unix(),
	})
	if err != nil {
		t.Fatalf("signState: %v", err)
	}

	got, err := verifyState(secret, raw, "google", time.Now())
	if err != nil {
		t.Fatalf("verifyState: %v", err)
	}
	if got.Nonce != "nonce-1" {
		t.Fatalf("nonce = %q, want nonce-1", got.Nonce)
	}
}

func TestStateRejectsTampering(t *testing.T) {
	secret := []byte("test-secret")
	raw, err := signState(secret, oauthState{
		Provider: "google",
		Nonce:    "nonce-1",
		Expiry:   time.Now().Add(time.Minute).Unix(),
	})
	if err != nil {
		t.Fatalf("signState: %v", err)
	}
	if _, err := verifyState(secret, raw+"x", "google", time.Now()); err == nil {
		t.Fatal("expected tampered state to fail")
	}
}

func TestGoogleLoginExchange(t *testing.T) {
	key := mustRSAKey(t)
	idToken := mustIDToken(t, key, "google-kid", jwt.MapClaims{
		"iss":            "https://accounts.google.com",
		"aud":            "google-client",
		"sub":            "google-user",
		"email":          "person@example.com",
		"email_verified": true,
		"name":           "Person",
		"nonce":          "nonce-google",
		"exp":            time.Now().Add(time.Hour).Unix(),
	})

	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		if r.Form.Get("code") != "google-code" {
			t.Errorf("code = %q", r.Form.Get("code"))
		}
		_ = json.NewEncoder(w).Encode(map[string]string{
			"access_token": "google-access",
			"id_token":     idToken,
		})
	})
	mux.HandleFunc("/certs", jwksHandler(t, key, "google-kid"))
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer google-access" {
			t.Errorf("authorization = %q", got)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"sub":            "google-user",
			"email":          "person@example.com",
			"email_verified": true,
			"name":           "Person Example",
			"given_name":     "Person",
			"family_name":    "Example",
			"picture":        "https://example.com/person.png",
			"locale":         "en",
		})
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	svc := testService(t, config.Config{
		AuthStateSecret: "test-secret",
		Google: config.GoogleAuth{
			ClientID:     "google-client",
			ClientSecret: "google-secret",
			RedirectURL:  "https://app.example/auth/google/callback",
		},
	})
	svc.google.tokenURL = server.URL + "/token"
	svc.google.userInfoURL = server.URL + "/userinfo"
	svc.google.verifier.jwksURL = server.URL + "/certs"
	svc.google.verifier.client = server.Client()
	svc.google.httpClient = server.Client()

	state, err := signState(svc.secret, oauthState{
		Provider: "google",
		Nonce:    "nonce-google",
		Expiry:   time.Now().Add(time.Minute).Unix(),
	})
	if err != nil {
		t.Fatalf("signState: %v", err)
	}

	identity, err := svc.Complete(context.Background(), "google", "google-code", state, "")
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if identity.Subject != "google-user" || identity.Email != "person@example.com" || identity.Name != "Person Example" {
		t.Fatalf("identity = %+v", identity)
	}
	if identity.GivenName != "Person" || identity.FamilyName != "Example" || identity.Picture != "https://example.com/person.png" || identity.Locale != "en" {
		t.Fatalf("google profile = %+v", identity)
	}
}

func TestAppleLoginExchange(t *testing.T) {
	appleKey := mustECKeyPEM(t)
	key := mustRSAKey(t)
	idToken := mustIDToken(t, key, "apple-kid", jwt.MapClaims{
		"iss":              "https://appleid.apple.com",
		"aud":              "apple-client",
		"sub":              "apple-user",
		"email":            "apple@example.com",
		"email_verified":   "true",
		"is_private_email": "true",
		"nonce":            "nonce-apple",
		"exp":              time.Now().Add(time.Hour).Unix(),
	})

	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		if r.Form.Get("client_secret") == "" {
			t.Error("missing apple client secret")
		}
		_ = json.NewEncoder(w).Encode(map[string]string{
			"id_token": idToken,
		})
	})
	mux.HandleFunc("/certs", jwksHandler(t, key, "apple-kid"))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	svc, err := NewService(config.Config{
		AuthStateSecret: "test-secret",
		Apple: config.AppleAuth{
			ClientID:    "apple-client",
			TeamID:      "TEAMID",
			KeyID:       "KEYID",
			PrivateKey:  appleKey,
			RedirectURL: "https://app.example/auth/apple/callback",
		},
	}, server.Client())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	svc.apple.tokenURL = server.URL + "/token"
	svc.apple.verifier.jwksURL = server.URL + "/certs"

	state, err := signState(svc.secret, oauthState{
		Provider: "apple",
		Nonce:    "nonce-apple",
		Expiry:   time.Now().Add(time.Minute).Unix(),
	})
	if err != nil {
		t.Fatalf("signState: %v", err)
	}

	identity, err := svc.Complete(context.Background(), "apple", "apple-code", state, `{"name":{"firstName":"Ada","lastName":"Lovelace"},"email":"apple@example.com"}`)
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if identity.Subject != "apple-user" || identity.Name != "Ada Lovelace" || !identity.EmailVerified {
		t.Fatalf("identity = %+v", identity)
	}
	if identity.GivenName != "Ada" || identity.FamilyName != "Lovelace" || !identity.PrivateEmail {
		t.Fatalf("apple profile = %+v", identity)
	}
}

func TestNewServiceUsesHTTPTimeout(t *testing.T) {
	svc := testService(t, config.Config{AuthStateSecret: "test-secret"})
	if svc.google.httpClient.Timeout != providerHTTPTimeout {
		t.Fatalf("google timeout = %s, want %s", svc.google.httpClient.Timeout, providerHTTPTimeout)
	}
	if svc.apple.httpClient.Timeout != providerHTTPTimeout {
		t.Fatalf("apple timeout = %s, want %s", svc.apple.httpClient.Timeout, providerHTTPTimeout)
	}
}

func TestStartURLRequiresConfig(t *testing.T) {
	svc := testService(t, config.Config{AuthStateSecret: "test-secret"})
	if _, err := svc.StartURL("google"); !IsNotConfigured(err) {
		t.Fatalf("err = %v, want not configured", err)
	}
}

func TestStartURLIncludesState(t *testing.T) {
	svc := testService(t, config.Config{
		AuthStateSecret: "test-secret",
		Google: config.GoogleAuth{
			ClientID:     "google-client",
			ClientSecret: "google-secret",
			RedirectURL:  "https://app.example/auth/google/callback",
		},
	})
	raw, err := svc.StartURL("google")
	if err != nil {
		t.Fatalf("StartURL: %v", err)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	if parsed.Query().Get("client_id") != "google-client" {
		t.Fatalf("client_id = %q", parsed.Query().Get("client_id"))
	}
	if parsed.Query().Get("state") == "" || parsed.Query().Get("nonce") == "" {
		t.Fatal("expected state and nonce")
	}
	if !strings.HasPrefix(raw, googleAuthURL) {
		t.Fatalf("url = %q", raw)
	}
}

func testService(t *testing.T, cfg config.Config) *Service {
	t.Helper()
	svc, err := NewService(cfg, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return svc
}

func mustRSAKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	return key
}

func mustIDToken(t *testing.T, key *rsa.PrivateKey, kid string, claims jwt.MapClaims) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = kid
	signed, err := token.SignedString(key)
	if err != nil {
		t.Fatalf("sign id token: %v", err)
	}
	return signed
}

func jwksHandler(t *testing.T, key *rsa.PrivateKey, kid string) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]string{{
				"kty": "RSA",
				"kid": kid,
				"alg": "RS256",
				"use": "sig",
				"n":   base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
				"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
			}},
		})
	}
}

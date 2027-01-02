package httpserver

import (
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

	"github.com/Cameron-Paul99/jacmel/internal/auth"
	"github.com/Cameron-Paul99/jacmel/internal/config"
	"github.com/Cameron-Paul99/jacmel/internal/user"
)

func TestGoogleCallbackStoresProfile(t *testing.T) {
	key := mustRSAKey(t)
	store := &user.MemoryStore{}

	mux := http.NewServeMux()
	var nonce string
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{
			"access_token": "google-access",
			"id_token": mustIDToken(t, key, "google-kid", jwt.MapClaims{
				"iss":            "https://accounts.google.com",
				"aud":            "google-client",
				"sub":            "google-user",
				"email":          "person@example.com",
				"email_verified": true,
				"name":           "Person",
				"nonce":          nonce,
				"exp":            time.Now().Add(time.Hour).Unix(),
			}),
		})
	})
	mux.HandleFunc("/certs", jwksHandler(t, key, "google-kid"))
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, r *http.Request) {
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
	provider := httptest.NewServer(mux)
	t.Cleanup(provider.Close)

	login, err := auth.NewService(config.Config{
		AuthStateSecret: "test-secret",
		Google: config.GoogleAuth{
			ClientID:     "google-client",
			ClientSecret: "google-secret",
			RedirectURL:  "https://app.example/auth/google/callback",
		},
	}, provider.Client())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	login.SetGoogleEndpoints(provider.URL+"/token", provider.URL+"/userinfo", provider.URL+"/certs")

	authURL, err := login.StartURL("google")
	if err != nil {
		t.Fatalf("StartURL: %v", err)
	}
	parsed, err := url.Parse(authURL)
	if err != nil {
		t.Fatalf("parse auth url: %v", err)
	}
	state := parsed.Query().Get("state")
	nonce = stateNonce(t, state)

	req := httptest.NewRequest(http.MethodGet, "/auth/google/callback?code=google-code&state="+url.QueryEscape(state), nil)
	rec := httptest.NewRecorder()
	New(nil, login, nil, nil, store, nil, nil).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	var account user.User
	if err := json.Unmarshal(rec.Body.Bytes(), &account); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if account.Provider != "google" || account.Subject != "google-user" {
		t.Fatalf("callback identity = %+v", account)
	}
	if account.Email != "person@example.com" || account.Name != "Person Example" || account.GivenName != "Person" || account.FamilyName != "Example" {
		t.Fatalf("callback profile = %+v", account)
	}
	if account.Picture != "https://example.com/person.png" || account.Locale != "en" || !account.EmailVerified {
		t.Fatalf("callback google details = %+v", account)
	}

	stored := store.Stored()
	if len(stored) != 1 || stored[0].GoogleSubject != "google-user" || stored[0].Picture != account.Picture {
		t.Fatalf("stored users = %+v", stored)
	}
}

func stateNonce(t *testing.T, state string) string {
	t.Helper()
	encoded, _, ok := strings.Cut(state, ".")
	if !ok {
		t.Fatalf("state = %q", state)
	}
	payload, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("decode state: %v", err)
	}
	var parsed struct {
		Nonce string `json:"nonce"`
	}
	if err := json.Unmarshal(payload, &parsed); err != nil {
		t.Fatalf("state payload: %v", err)
	}
	if parsed.Nonce == "" {
		t.Fatal("state missing nonce")
	}
	return parsed.Nonce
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

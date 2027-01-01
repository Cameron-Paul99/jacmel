package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const stateTTL = 10 * time.Minute

type oauthState struct {
	Provider string `json:"provider"`
	Nonce    string `json:"nonce"`
	Expiry   int64  `json:"exp"`
}

func newNonce() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func signState(secret []byte, state oauthState) (string, error) {
	payload, err := json.Marshal(state)
	if err != nil {
		return "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(payload)
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(encoded))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return encoded + "." + sig, nil
}

func verifyState(secret []byte, raw, provider string, now time.Time) (oauthState, error) {
	encoded, sig, ok := strings.Cut(raw, ".")
	if !ok || encoded == "" || sig == "" {
		return oauthState{}, fmt.Errorf("invalid state")
	}

	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(encoded))
	expected := mac.Sum(nil)
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || !hmac.Equal(expected, got) {
		return oauthState{}, fmt.Errorf("invalid state")
	}

	payload, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return oauthState{}, fmt.Errorf("invalid state")
	}

	var state oauthState
	if err := json.Unmarshal(payload, &state); err != nil {
		return oauthState{}, fmt.Errorf("invalid state")
	}
	if state.Provider != provider || state.Nonce == "" {
		return oauthState{}, fmt.Errorf("invalid state")
	}
	if now.Unix() > state.Expiry {
		return oauthState{}, fmt.Errorf("expired state")
	}
	return state, nil
}

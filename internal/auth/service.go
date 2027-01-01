package auth

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"time"

	"github.com/Cameron-Paul99/jacmel/internal/config"
)

// Service starts Google and Apple login and verifies provider callbacks.
type Service struct {
	secret []byte
	google *googleClient
	apple  *appleClient
	now    func() time.Time
}

const providerHTTPTimeout = 10 * time.Second

func defaultHTTPClient() *http.Client {
	return &http.Client{Timeout: providerHTTPTimeout}
}

func httpClientOrDefault(client *http.Client) *http.Client {
	if client == nil {
		return defaultHTTPClient()
	}
	return client
}

// NewService builds the login service from config.
func NewService(cfg config.Config, httpClient *http.Client) (*Service, error) {
	httpClient = httpClientOrDefault(httpClient)

	secret := []byte(cfg.AuthStateSecret)
	if len(secret) == 0 {
		secret = make([]byte, 32)
		if _, err := rand.Read(secret); err != nil {
			return nil, fmt.Errorf("generate auth state secret: %w", err)
		}
	}

	apple, err := newAppleClient(cfg.Apple, httpClient)
	if err != nil {
		return nil, err
	}

	return &Service{
		secret: secret,
		google: newGoogleClient(cfg.Google, httpClient),
		apple:  apple,
		now:    time.Now,
	}, nil
}

// SetGoogleEndpoints points Google login at test servers.
func (s *Service) SetGoogleEndpoints(tokenURL, userInfoURL, jwksURL string) {
	s.google.tokenURL = tokenURL
	s.google.userInfoURL = userInfoURL
	s.google.verifier.jwksURL = jwksURL
}

// Providers reports which login providers are configured.
func (s *Service) Providers() map[string]bool {
	return map[string]bool{
		"google": s.google.cfg.Configured(),
		"apple":  s.apple.cfg.Configured(),
	}
}

// StartURL returns the provider authorization URL and signed state.
func (s *Service) StartURL(provider string) (string, error) {
	nonce, err := newNonce()
	if err != nil {
		return "", err
	}
	state, err := signState(s.secret, oauthState{
		Provider: provider,
		Nonce:    nonce,
		Expiry:   s.now().Add(stateTTL).Unix(),
	})
	if err != nil {
		return "", err
	}

	switch provider {
	case "google":
		if !s.google.cfg.Configured() {
			return "", errNotConfigured("google")
		}
		return s.google.authorizationURL(state, nonce), nil
	case "apple":
		if !s.apple.cfg.Configured() {
			return "", errNotConfigured("apple")
		}
		return s.apple.authorizationURL(state, nonce), nil
	default:
		return "", fmt.Errorf("unknown provider")
	}
}

// Complete verifies the callback state and exchanges the authorization code.
func (s *Service) Complete(ctx context.Context, provider, code, state, appleUser string) (Identity, error) {
	if code == "" {
		return Identity{}, fmt.Errorf("missing authorization code")
	}
	parsed, err := verifyState(s.secret, state, provider, s.now())
	if err != nil {
		return Identity{}, err
	}

	switch provider {
	case "google":
		if !s.google.cfg.Configured() {
			return Identity{}, errNotConfigured("google")
		}
		return s.google.exchange(ctx, code, parsed.Nonce)
	case "apple":
		if !s.apple.cfg.Configured() {
			return Identity{}, errNotConfigured("apple")
		}
		return s.apple.exchange(ctx, code, parsed.Nonce, appleUser)
	default:
		return Identity{}, fmt.Errorf("unknown provider")
	}
}

type notConfiguredError struct {
	provider string
}

func (e notConfiguredError) Error() string {
	return e.provider + " login is not configured"
}

func errNotConfigured(provider string) error {
	return notConfiguredError{provider: provider}
}

// IsNotConfigured reports whether login failed because credentials are missing.
func IsNotConfigured(err error) bool {
	_, ok := err.(notConfiguredError)
	return ok
}

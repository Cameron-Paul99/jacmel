package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/Cameron-Paul99/jacmel/internal/config"
)

const (
	appleAuthURL  = "https://appleid.apple.com/auth/authorize"
	appleTokenURL = "https://appleid.apple.com/auth/token"
	appleJWKSURL  = "https://appleid.apple.com/auth/keys"
	appleIssuer   = "https://appleid.apple.com"
)

type appleClient struct {
	cfg        config.AppleAuth
	httpClient *http.Client
	authURL    string
	tokenURL   string
	verifier   *jwksVerifier
	now        func() time.Time
	signKey    *ecdsa.PrivateKey
}

type appleUserForm struct {
	Name struct {
		FirstName string `json:"firstName"`
		LastName  string `json:"lastName"`
	} `json:"name"`
	Email string `json:"email"`
}

func newAppleClient(cfg config.AppleAuth, httpClient *http.Client) (*appleClient, error) {
	httpClient = httpClientOrDefault(httpClient)
	client := &appleClient{
		cfg:        cfg,
		httpClient: httpClient,
		authURL:    appleAuthURL,
		tokenURL:   appleTokenURL,
		verifier:   newJWKSVerifier(httpClient, appleJWKSURL, appleIssuer),
		now:        time.Now,
	}
	if cfg.Configured() {
		key, err := parseApplePrivateKey(cfg.PrivateKey)
		if err != nil {
			return nil, err
		}
		client.signKey = key
	}
	return client, nil
}

func (c *appleClient) authorizationURL(state, nonce string) string {
	query := url.Values{}
	query.Set("client_id", c.cfg.ClientID)
	query.Set("redirect_uri", c.cfg.RedirectURL)
	query.Set("response_type", "code")
	query.Set("response_mode", "form_post")
	query.Set("scope", "name email")
	query.Set("state", state)
	query.Set("nonce", nonce)
	return c.authURL + "?" + query.Encode()
}

func (c *appleClient) exchange(ctx context.Context, code, nonce, userJSON string) (Identity, error) {
	secret, err := c.clientSecret()
	if err != nil {
		return Identity{}, err
	}

	form := url.Values{}
	form.Set("code", code)
	form.Set("client_id", c.cfg.ClientID)
	form.Set("client_secret", secret)
	form.Set("redirect_uri", c.cfg.RedirectURL)
	form.Set("grant_type", "authorization_code")

	tokens, err := postForm(ctx, c.httpClient, c.tokenURL, form)
	if err != nil {
		return Identity{}, err
	}
	if tokens.IDToken == "" {
		return Identity{}, fmt.Errorf("apple token response missing id_token")
	}

	claims, err := c.verifier.verify(ctx, tokens.IDToken, c.cfg.ClientID, nonce)
	if err != nil {
		return Identity{}, err
	}

	identity := Identity{
		Provider:      "apple",
		Subject:       claimString(claims, "sub"),
		Email:         claimString(claims, "email"),
		EmailVerified: claimBool(claims, "email_verified"),
		PrivateEmail:  claimBool(claims, "is_private_email"),
	}
	if identity.Subject == "" {
		return Identity{}, fmt.Errorf("apple id token missing subject")
	}

	if userJSON != "" {
		var user appleUserForm
		if err := json.Unmarshal([]byte(userJSON), &user); err != nil {
			return Identity{}, fmt.Errorf("decode apple user: %w", err)
		}
		if user.Email != "" && identity.Email == "" {
			identity.Email = user.Email
		}
		identity.GivenName = strings.TrimSpace(user.Name.FirstName)
		identity.FamilyName = strings.TrimSpace(user.Name.LastName)
		name := strings.TrimSpace(identity.GivenName + " " + identity.FamilyName)
		if name != "" {
			identity.Name = name
		}
	}

	return identity, nil
}

func (c *appleClient) clientSecret() (string, error) {
	if c.signKey == nil {
		return "", fmt.Errorf("apple private key is not configured")
	}
	now := c.now()
	token := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{
		"iss": c.cfg.TeamID,
		"iat": now.Unix(),
		"exp": now.Add(5 * time.Minute).Unix(),
		"aud": appleIssuer,
		"sub": c.cfg.ClientID,
	})
	token.Header["kid"] = c.cfg.KeyID
	signed, err := token.SignedString(c.signKey)
	if err != nil {
		return "", fmt.Errorf("sign apple client secret: %w", err)
	}
	return signed, nil
}

func parseApplePrivateKey(raw string) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(raw))
	if block == nil {
		return nil, fmt.Errorf("apple private key is not PEM")
	}
	if key, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		ecdsaKey, ok := key.(*ecdsa.PrivateKey)
		if !ok {
			return nil, fmt.Errorf("apple private key is not ECDSA")
		}
		return ecdsaKey, nil
	}
	key, err := x509.ParseECPrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse apple private key: %w", err)
	}
	return key, nil
}

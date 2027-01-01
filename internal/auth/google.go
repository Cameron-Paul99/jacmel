package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/Cameron-Paul99/jacmel/internal/config"
)

const (
	googleAuthURL     = "https://accounts.google.com/o/oauth2/v2/auth"
	googleTokenURL    = "https://oauth2.googleapis.com/token"
	googleUserInfoURL = "https://openidconnect.googleapis.com/v1/userinfo"
	googleJWKSURL     = "https://www.googleapis.com/oauth2/v3/certs"
	googleIssuer      = "https://accounts.google.com"
)

type googleClient struct {
	cfg         config.GoogleAuth
	httpClient  *http.Client
	authURL     string
	tokenURL    string
	userInfoURL string
	verifier    *jwksVerifier
}

type tokenResponse struct {
	AccessToken string `json:"access_token"`
	IDToken     string `json:"id_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
	Error       string `json:"error"`
	ErrorDesc   string `json:"error_description"`
}

type googleUserInfo struct {
	Sub           string `json:"sub"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Name          string `json:"name"`
	GivenName     string `json:"given_name"`
	FamilyName    string `json:"family_name"`
	Picture       string `json:"picture"`
	Locale        string `json:"locale"`
}

func newGoogleClient(cfg config.GoogleAuth, httpClient *http.Client) *googleClient {
	httpClient = httpClientOrDefault(httpClient)
	return &googleClient{
		cfg:         cfg,
		httpClient:  httpClient,
		authURL:     googleAuthURL,
		tokenURL:    googleTokenURL,
		userInfoURL: googleUserInfoURL,
		verifier:    newJWKSVerifier(httpClient, googleJWKSURL, googleIssuer, "accounts.google.com"),
	}
}

func (c *googleClient) authorizationURL(state, nonce string) string {
	query := url.Values{}
	query.Set("client_id", c.cfg.ClientID)
	query.Set("redirect_uri", c.cfg.RedirectURL)
	query.Set("response_type", "code")
	query.Set("scope", "openid email profile")
	query.Set("state", state)
	query.Set("nonce", nonce)
	return c.authURL + "?" + query.Encode()
}

func (c *googleClient) exchange(ctx context.Context, code, nonce string) (Identity, error) {
	form := url.Values{}
	form.Set("code", code)
	form.Set("client_id", c.cfg.ClientID)
	form.Set("client_secret", c.cfg.ClientSecret)
	form.Set("redirect_uri", c.cfg.RedirectURL)
	form.Set("grant_type", "authorization_code")

	tokens, err := postForm(ctx, c.httpClient, c.tokenURL, form)
	if err != nil {
		return Identity{}, err
	}
	if tokens.IDToken == "" {
		return Identity{}, fmt.Errorf("google token response missing id_token")
	}

	claims, err := c.verifier.verify(ctx, tokens.IDToken, c.cfg.ClientID, nonce)
	if err != nil {
		return Identity{}, err
	}

	identity := Identity{
		Provider:      "google",
		Subject:       claimString(claims, "sub"),
		Email:         claimString(claims, "email"),
		EmailVerified: claimBool(claims, "email_verified"),
		Name:          claimString(claims, "name"),
		GivenName:     claimString(claims, "given_name"),
		FamilyName:    claimString(claims, "family_name"),
		Picture:       claimString(claims, "picture"),
		Locale:        claimString(claims, "locale"),
	}
	if identity.Subject == "" {
		return Identity{}, fmt.Errorf("google id token missing subject")
	}

	if tokens.AccessToken != "" {
		info, err := c.userInfo(ctx, tokens.AccessToken)
		if err != nil {
			return Identity{}, err
		}
		if info.Sub != "" && info.Sub != identity.Subject {
			return Identity{}, fmt.Errorf("google userinfo subject mismatch")
		}
		if info.Email != "" {
			identity.Email = info.Email
		}
		if info.Name != "" {
			identity.Name = info.Name
		}
		if info.GivenName != "" {
			identity.GivenName = info.GivenName
		}
		if info.FamilyName != "" {
			identity.FamilyName = info.FamilyName
		}
		if info.Picture != "" {
			identity.Picture = info.Picture
		}
		if info.Locale != "" {
			identity.Locale = info.Locale
		}
		identity.EmailVerified = identity.EmailVerified || info.EmailVerified
	}

	return identity, nil
}

func (c *googleClient) userInfo(ctx context.Context, accessToken string) (googleUserInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.userInfoURL, nil)
	if err != nil {
		return googleUserInfo{}, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return googleUserInfo{}, fmt.Errorf("google userinfo: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return googleUserInfo{}, fmt.Errorf("google userinfo: status %d", resp.StatusCode)
	}

	var info googleUserInfo
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return googleUserInfo{}, fmt.Errorf("decode google userinfo: %w", err)
	}
	return info, nil
}

func postForm(ctx context.Context, client *http.Client, endpoint string, form url.Values) (tokenResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return tokenResponse{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := client.Do(req)
	if err != nil {
		return tokenResponse{}, fmt.Errorf("token exchange: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return tokenResponse{}, fmt.Errorf("read token response: %w", err)
	}

	var tokens tokenResponse
	if err := json.Unmarshal(body, &tokens); err != nil {
		return tokenResponse{}, fmt.Errorf("decode token response: %w", err)
	}
	if resp.StatusCode != http.StatusOK || tokens.Error != "" {
		if tokens.Error != "" {
			return tokenResponse{}, fmt.Errorf("token exchange: %s", tokens.Error)
		}
		return tokenResponse{}, fmt.Errorf("token exchange: status %d", resp.StatusCode)
	}
	return tokens, nil
}

package integrations

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

const (
	googleDriveID    = "google-drive"
	googleDriveType  = "drive"
	userInfoEndpoint = "https://www.googleapis.com/oauth2/v2/userinfo?fields=id,email,name,picture"
)

var gdriveScopes = []string{
	"https://www.googleapis.com/auth/drive",
	"https://www.googleapis.com/auth/userinfo.email",
	"https://www.googleapis.com/auth/userinfo.profile",
	"openid",
}

func init() {
	registerProvider(&providerDefinition{
		descriptor: ProviderDescriptor{
			ID:          googleDriveID,
			Name:        "Google Drive",
			Description: "Google Drive e Google Workspace (Unidades compartilhadas), sync via rclone.",
			Available:   true,
			OAuth:       true,
			Scopes:      gdriveScopes,
		},
		rcloneType: googleDriveType,
		authURL: func(creds OAuthCreds, redirectURI, state string) string {
			cfg := oauth2.Config{
				ClientID:     creds.ClientID,
				ClientSecret: creds.ClientSecret,
				RedirectURL:  redirectURI,
				Scopes:       gdriveScopes,
				Endpoint:     google.Endpoint,
			}
			return cfg.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.ApprovalForce)
		},
		exchange: func(ctx context.Context, creds OAuthCreds, redirectURI, code string) (*OAuthExchange, error) {
			cfg := oauth2.Config{
				ClientID:     creds.ClientID,
				ClientSecret: creds.ClientSecret,
				RedirectURL:  redirectURI,
				Scopes:       gdriveScopes,
				Endpoint:     google.Endpoint,
			}
			tok, err := cfg.Exchange(ctx, code)
			if err != nil {
				return nil, fmt.Errorf("google token exchange: %w", err)
			}
			exchange := &OAuthExchange{
				Tokens: OAuthTokens{
					AccessToken:  tok.AccessToken,
					RefreshToken: tok.RefreshToken,
					Expiry:       tok.Expiry,
					Scopes:       tok.TokenType,
				},
			}
			profile, err := googleUserInfo(ctx, cfg.Client(ctx, tok))
			if err != nil {
				return nil, fmt.Errorf("google user profile: %w", err)
			}
			exchange.Email = profile.Email
			exchange.DisplayName = profile.Name
			exchange.AvatarURL = profile.Picture
			return exchange, nil
		},
		revoke: func(ctx context.Context, token string) error {
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://oauth2.googleapis.com/revoke", strings.NewReader("token="+token))
			if err != nil {
				return err
			}
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return err
			}
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode != http.StatusOK {
				return fmt.Errorf("google revoke returned %d", resp.StatusCode)
			}
			return nil
		},
	})
}

type googleProfile struct {
	Email   string `json:"email"`
	Name    string `json:"name"`
	Picture string `json:"picture"`
}

func googleUserInfo(ctx context.Context, client *http.Client) (*googleProfile, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, userInfoEndpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("userinfo returned %d", resp.StatusCode)
	}
	var profile googleProfile
	if err := json.NewDecoder(resp.Body).Decode(&profile); err != nil {
		return nil, err
	}
	if profile.Email == "" {
		return nil, fmt.Errorf("userinfo did not return an email")
	}
	return &profile, nil
}

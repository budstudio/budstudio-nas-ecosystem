package integrations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var errProviderNotConfigured = errors.New("provider OAuth client is not configured")

// providerCreds resolves OAuth client credentials: SQLite settings first, then
// config file / environment defaults.
func (m *Module) providerCreds(providerID string) (OAuthCreds, error) {
	clientID, secretEnc, err := m.store.GetSetting(providerID)
	if err != nil {
		return OAuthCreds{}, err
	}
	if clientID != "" && secretEnc != "" {
		secret, err := m.box.Decrypt(secretEnc)
		if err != nil {
			return OAuthCreds{}, fmt.Errorf("decrypting client secret: %w", err)
		}
		return OAuthCreds{ClientID: clientID, ClientSecret: secret}, nil
	}
	if providerID == googleDriveID {
		id := firstNonEmpty(m.gdriveClientIDEnv, m.cfg.GDriveClientID)
		secret := firstNonEmpty(m.gdriveClientSecretEnv, m.cfg.GDriveClientSecret)
		if id != "" && secret != "" {
			return OAuthCreds{ClientID: id, ClientSecret: secret}, nil
		}
	}
	return OAuthCreds{}, errProviderNotConfigured
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// setProviderCreds stores OAuth client credentials (secret encrypted at rest).
// An empty secret keeps the previously stored secret.
func (m *Module) setProviderCreds(providerID, clientID, secret string) error {
	if _, err := providerByID(providerID); err != nil && providerID != "onedrive" {
		return err
	}
	clientID = strings.TrimSpace(clientID)
	if clientID == "" {
		return errors.New("client_id is required")
	}
	secret = strings.TrimSpace(secret)
	var secretEnc string
	if secret == "" {
		_, oldEnc, err := m.store.GetSetting(providerID)
		if err != nil {
			return err
		}
		secretEnc = oldEnc
	} else {
		enc, err := m.box.Encrypt(secret)
		if err != nil {
			return err
		}
		secretEnc = enc
	}
	if secretEnc == "" {
		return errors.New("client_secret is required")
	}
	return m.store.SetSetting(providerID, clientID, secretEnc)
}

func (m *Module) startOAuth(providerID, redirectURI, user string) (string, string, error) {
	def, err := providerByID(providerID)
	if err != nil {
		return "", "", err
	}
	redirectURI = strings.TrimSpace(redirectURI)
	if redirectURI == "" {
		return "", "", errors.New("redirect_uri is required")
	}
	parsed, err := url.Parse(redirectURI)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", "", errors.New("redirect_uri must be an absolute http(s) URL")
	}
	creds, err := m.providerCreds(providerID)
	if err != nil {
		return "", "", err
	}
	state, err := randomToken(32)
	if err != nil {
		return "", "", err
	}
	m.store.purgeExpiredStates()
	row := &oauthStateRow{
		State:       state,
		Provider:    providerID,
		User:        user,
		RedirectURI: redirectURI,
		ExpiresAt:   time.Now().Add(10 * time.Minute),
	}
	if err := m.store.CreateOAuthState(row); err != nil {
		return "", "", err
	}
	return def.authURL(creds, redirectURI, state), state, nil
}

// completeOAuth consumes the state, exchanges the code, fetches the account
// profile and persists the encrypted account (rclone token included).
func (m *Module) completeOAuth(ctx context.Context, providerID, code, state string) (*Account, error) {
	if code == "" || state == "" {
		return nil, ErrInvalidOAuthState
	}
	row, err := m.store.ConsumeOAuthState(state)
	if err != nil {
		return nil, err
	}
	if row.Provider != providerID {
		return nil, ErrInvalidOAuthState
	}
	def, err := providerByID(providerID)
	if err != nil {
		return nil, err
	}
	creds, err := m.providerCreds(providerID)
	if err != nil {
		return nil, err
	}
	exchange, err := def.exchange(ctx, creds, row.RedirectURI, code)
	if err != nil {
		return nil, err
	}
	if exchange.Email == "" {
		return nil, errors.New("provider did not return an account email")
	}

	existing, err := m.store.GetAccountByEmail(providerID, exchange.Email)
	if err != nil {
		return nil, err
	}
	refreshPlain := exchange.Tokens.RefreshToken
	if refreshPlain == "" {
		if existing == nil {
			return nil, errors.New("provider did not return a refresh token; revoke access in the provider and try again")
		}
		oldTokenJSON, decErr := m.box.Decrypt(existing.TokenEnc)
		if decErr != nil {
			return nil, decErr
		}
		refreshPlain = refreshTokenFromJSON(oldTokenJSON)
	}
	exchange.Tokens.RefreshToken = refreshPlain
	tokenJSON, err := rcloneTokenJSON(exchange.Tokens)
	if err != nil {
		return nil, err
	}
	tokenEnc, err := m.box.Encrypt(tokenJSON)
	if err != nil {
		return nil, err
	}
	secretEnc, err := m.box.Encrypt(creds.ClientSecret)
	if err != nil {
		return nil, err
	}

	account := &Account{
		Provider:        providerID,
		Email:           exchange.Email,
		DisplayName:     exchange.DisplayName,
		AvatarURL:       exchange.AvatarURL,
		ClientID:        creds.ClientID,
		ClientSecretEnc: secretEnc,
		TokenEnc:        tokenEnc,
		ConnectedAt:     nowRFC3339(),
		LastSyncedAt:    nowRFC3339(),
	}
	if existing != nil {
		account.ID = existing.ID
		account.ConnectedAt = existing.ConnectedAt
	} else {
		id, err := randomID()
		if err != nil {
			return nil, err
		}
		account.ID = id
	}
	if err := m.store.UpsertAccount(account); err != nil {
		return nil, err
	}

	m.publish(EventAccountConnected, map[string]any{
		"account_id": account.ID, "provider": account.Provider, "email": account.Email,
	})

	// Quota is best-effort here: the account is already connected.
	if about, err := m.accountAbout(ctx, account); err == nil {
		account.StorageLimit = about.StorageLimit
		account.StorageUsage = about.StorageUsage
		account.StorageInTrash = about.StorageInTrash
	} else {
		m.log.Warn("integrations: initial quota lookup failed", "account", account.ID, "err", err)
	}
	return account, nil
}

func refreshTokenFromJSON(tokenJSON string) string {
	var tok struct {
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal([]byte(tokenJSON), &tok); err != nil {
		return ""
	}
	return tok.RefreshToken
}

// deleteAccount revokes the token at the provider and removes local state.
func (m *Module) deleteAccount(ctx context.Context, id string) error {
	account, err := m.store.GetAccount(id)
	if err != nil {
		return err
	}
	if def, err := providerByID(account.Provider); err == nil {
		if tokenJSON, decErr := m.box.Decrypt(account.TokenEnc); decErr == nil {
			if refresh := refreshTokenFromJSON(tokenJSON); refresh != "" {
				if revErr := def.revoke(ctx, refresh); revErr != nil {
					m.log.Warn("integrations: token revocation failed", "account", id, "err", revErr)
				}
			}
		}
	}
	if tasks, taskErr := m.store.ListTasksByAccount(id); taskErr == nil {
		for _, t := range tasks {
			m.sync.stopTask(t.ID)
		}
	}
	if err := m.store.DeleteAccount(id); err != nil {
		return err
	}
	m.publish(EventAccountRemoved, map[string]any{"account_id": id})
	return nil
}

var oauthResultTemplate = template.Must(template.New("result").Parse(`<!DOCTYPE html>
<html lang="pt-BR">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{if .OK}}Conta conectada{{else}}Falha ao conectar{{end}}</title>
<style>
  body { font-family: system-ui, sans-serif; display: grid; place-items: center; min-height: 100vh; margin: 0; background: Canvas; color: CanvasText; }
  .box { max-width: 420px; padding: 32px; text-align: center; border: 1px solid color-mix(in oklch, CanvasText 15%, transparent); border-radius: 16px; }
  h1 { font-size: 20px; margin: 0 0 8px; }
  p { font-size: 14px; color: color-mix(in oklch, CanvasText 65%, transparent); margin: 0; }
</style>
</head>
<body>
<div class="box">
  {{if .OK}}<h1>Conta conectada</h1><p>Você pode fechar esta janela.</p>{{else}}<h1>Não foi possível conectar</h1><p>{{.Message}}</p>{{end}}
</div>
<script>
  var payload = {{.Payload}};
  try {
    if (window.opener) { window.opener.postMessage(payload, window.location.origin); }
  } catch (e) {}
  {{if .OK}}setTimeout(function () { window.close(); }, 1200);{{end}}
</script>
</body>
</html>`))

type oauthPageData struct {
	OK      bool
	Message string
	Payload template.JS
}

func renderOAuthPage(w http.ResponseWriter, ok bool, payload string, message string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_ = oauthResultTemplate.Execute(w, oauthPageData{
		OK:      ok,
		Message: message,
		Payload: template.JS(payload),
	})
}

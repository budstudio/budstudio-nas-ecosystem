package integrations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/rclone/rclone/backend/local"
	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config/configmap"
	"golang.org/x/oauth2"
)

// rcloneToken mirrors the JSON rclone stores under the "token" config key.
func rcloneTokenJSON(tokens OAuthTokens) (string, error) {
	tok := oauth2.Token{
		AccessToken:  tokens.AccessToken,
		TokenType:    "Bearer",
		RefreshToken: tokens.RefreshToken,
		Expiry:       tokens.Expiry,
	}
	raw, err := json.Marshal(tok)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// accountMapper exposes an account's decrypted rclone configuration to the
// backend and persists refreshed OAuth tokens back to SQLite.
type accountMapper struct {
	m          configmap.Simple
	persist    func(tokenJSON string) error
	persistErr error
}

func (a *accountMapper) Get(key string) (string, bool) {
	return a.m.Get(key)
}

func (a *accountMapper) Set(key, value string) {
	a.m.Set(key, value)
	if key == "token" && a.persist != nil {
		if err := a.persist(value); err != nil && a.persistErr == nil {
			a.persistErr = err
		}
	}
}

// rcloneContext applies sane, quiet rclone defaults for library use.
func rcloneContext(ctx context.Context) context.Context {
	ctx, ci := fs.AddConfig(ctx)
	ci.LogLevel = fs.LogLevelError
	ci.StatsLogLevel = fs.LogLevelError
	ci.Retries = 3
	ci.LowLevelRetries = 3
	return ctx
}

// openRemote builds an rclone filesystem for a stored account rooted at root
// (a path inside the provider, "" for its root).
func (m *Module) openRemote(ctx context.Context, account *Account, root string, extra map[string]string) (fs.Fs, error) {
	def, err := providerByID(account.Provider)
	if err != nil {
		return nil, err
	}
	secret, err := m.box.Decrypt(account.ClientSecretEnc)
	if err != nil {
		return nil, fmt.Errorf("decrypting client secret: %w", err)
	}
	tokenJSON, err := m.box.Decrypt(account.TokenEnc)
	if err != nil {
		return nil, fmt.Errorf("decrypting account token: %w", err)
	}
	if tokenJSON == "" {
		return nil, errors.New("account has no stored token; reconnect the account")
	}
	base := configmap.Simple{
		"client_id":     account.ClientID,
		"client_secret": secret,
		"token":         tokenJSON,
		"scope":         "drive",
	}
	for k, v := range extra {
		base.Set(k, v)
	}
	mapper := &accountMapper{
		m: base,
		persist: func(updated string) error {
			enc, encErr := m.box.Encrypt(updated)
			if encErr != nil {
				return encErr
			}
			return m.store.UpdateAccountToken(account.ID, enc)
		},
	}
	ctx = rcloneContext(ctx)
	f, err := newRcloneFs(ctx, def.rcloneType, "nas-"+account.ID, cleanRemoteRoot(root), mapper)
	if err != nil {
		return nil, fmt.Errorf("rclone: opening %s remote: %w", account.Provider, err)
	}
	if mapper.persistErr != nil {
		m.log.Warn("integrations: persisting refreshed token failed", "account", account.ID, "err", mapper.persistErr)
	}
	return f, nil
}

// openLocalFs builds an rclone local filesystem rooted at a validated directory.
func openLocalFs(ctx context.Context, root string) (fs.Fs, error) {
	return local.NewFs(rcloneContext(ctx), "local", root, configmap.Simple{})
}

// cleanRemoteRoot normalises a remote root path. Empty, "/" and legacy "root"
// all mean the provider root.
func cleanRemoteRoot(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" || p == "/" || strings.EqualFold(p, "root") {
		return ""
	}
	return cleanRemoteSubpath(p)
}

// cleanRemoteSubpath returns a clean, slash-free relative path with no traversal.
func cleanRemoteSubpath(raw string) string {
	p := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	p = path.Clean("/" + p)
	p = strings.TrimPrefix(p, "/")
	if p == "." {
		return ""
	}
	return p
}

// joinRemote joins a remote root and a relative path.
func joinRemote(root, rel string) string {
	parts := []string{}
	if cleaned := cleanRemoteRoot(root); cleaned != "" {
		parts = append(parts, cleaned)
	}
	if cleaned := cleanRemoteSubpath(rel); cleaned != "" {
		parts = append(parts, cleaned)
	}
	return strings.Join(parts, "/")
}

// usageToAbout converts an rclone usage snapshot into the HTTP structure.
func usageToAbout(account *Account, usage *fs.Usage) *AboutInfo {
	info := &AboutInfo{
		Email:       account.Email,
		DisplayName: account.DisplayName,
		AvatarURL:   account.AvatarURL,
	}
	if usage != nil {
		if usage.Total != nil {
			info.StorageLimit = *usage.Total
		}
		if usage.Used != nil {
			info.StorageUsage = *usage.Used
		}
		if usage.Trashed != nil {
			info.StorageInTrash = *usage.Trashed
		}
	}
	return info
}

// accountAbout queries quota through rclone (fs.Abouter) and persists it.
func (m *Module) accountAbout(ctx context.Context, account *Account) (*AboutInfo, error) {
	f, err := m.openRemote(ctx, account, "", nil)
	if err != nil {
		return nil, err
	}
	abouter, ok := f.(fs.Abouter)
	if !ok {
		return usageToAbout(account, nil), nil
	}
	usage, err := abouter.About(rcloneContext(ctx))
	if err != nil {
		return nil, fmt.Errorf("rclone about: %w", err)
	}
	info := usageToAbout(account, usage)
	if err := m.store.UpdateAccountQuota(account.ID, info); err != nil {
		m.log.Warn("integrations: saving account quota failed", "account", account.ID, "err", err)
	}
	return info, nil
}

// listFolders lists subdirectories of path through rclone for the folder picker.
func (m *Module) listFolders(ctx context.Context, account *Account, rawPath string) ([]FolderInfo, error) {
	f, err := m.openRemote(ctx, account, "", nil)
	if err != nil {
		return nil, err
	}
	dir := cleanRemoteSubpath(rawPath)
	entries, err := f.List(rcloneContext(ctx), dir)
	if err != nil {
		if errors.Is(err, fs.ErrorDirNotFound) {
			return []FolderInfo{}, nil
		}
		return nil, fmt.Errorf("rclone list folders: %w", err)
	}
	out := make([]FolderInfo, 0, len(entries))
	for _, entry := range entries {
		if _, ok := entry.(fs.Directory); !ok {
			continue
		}
		remote := cleanRemoteSubpath(entry.Remote())
		out = append(out, FolderInfo{Name: path.Base(remote), Path: remote})
	}
	sortFolders(out)
	return out, nil
}

func sortFolders(folders []FolderInfo) {
	for i := 1; i < len(folders); i++ {
		for j := i; j > 0 && strings.ToLower(folders[j].Name) < strings.ToLower(folders[j-1].Name); j-- {
			folders[j], folders[j-1] = folders[j-1], folders[j]
		}
	}
}

var _ = time.Now

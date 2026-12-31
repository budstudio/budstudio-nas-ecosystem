package integrations

import (
	"errors"
	"time"
)

// ---------- Errors ----------

var (
	ErrAccountNotFound   = errors.New("account not found")
	ErrInvalidOAuthState = errors.New("invalid or expired oauth state")
	ErrPathOutsideRoot   = errors.New("path outside allowed roots")
	ErrProviderNotFound  = errors.New("provider not found or not available")
	ErrTaskNotFound      = errors.New("sync task not found")
)

// ---------- Provider catalog ----------

// ProviderDescriptor describes a cloud provider offered by the module.
type ProviderDescriptor struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Available   bool     `json:"available"`
	OAuth       bool     `json:"oauth"`
	Scopes      []string `json:"scopes,omitempty"`
	Note        string   `json:"note,omitempty"`
}

// ---------- OAuth / credentials ----------

type OAuthCreds struct {
	ClientID     string
	ClientSecret string
}

type OAuthTokens struct {
	AccessToken  string
	RefreshToken string
	Expiry       time.Time
	Scopes       string
}

// OAuthExchange is returned by a provider after trading the authorization code.
type OAuthExchange struct {
	Tokens      OAuthTokens
	Email       string
	DisplayName string
	AvatarURL   string
}

// ---------- Accounts ----------

type Account struct {
	ID             string `json:"id"`
	Provider       string `json:"provider"`
	Email          string `json:"email"`
	DisplayName    string `json:"display_name"`
	AvatarURL      string `json:"avatar_url,omitempty"`
	StorageLimit   int64  `json:"storage_limit"`
	StorageUsage   int64  `json:"storage_usage"`
	StorageInTrash int64  `json:"storage_in_trash"`
	ConnectedAt    string `json:"connected_at"`
	LastSyncedAt   string `json:"last_synced_at,omitempty"`
	LastError      string `json:"last_error,omitempty"`

	// Secrets and client credentials are never serialised to HTTP.
	ClientID        string `json:"-"`
	ClientSecretEnc string `json:"-"`
	TokenEnc        string `json:"-"`
}

// AboutInfo is the quota/profile snapshot returned by the about endpoint.
type AboutInfo struct {
	Email          string `json:"email"`
	DisplayName    string `json:"display_name"`
	AvatarURL      string `json:"avatar_url,omitempty"`
	StorageLimit   int64  `json:"storage_limit"`
	StorageUsage   int64  `json:"storage_usage"`
	StorageInTrash int64  `json:"storage_in_trash"`
}

// FolderInfo is one directory entry returned by the remote folder browser.
type FolderInfo struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// ---------- Sync tasks ----------

type SyncTask struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Provider      string   `json:"provider"`
	AccountID     string   `json:"account_id"`
	LocalRoot     string   `json:"local_root"`
	RemoteRoot    string   `json:"remote_root"`
	Direction     string   `json:"direction"`
	Resolution    string   `json:"resolution"`
	DocHandling   string   `json:"doc_handling"`
	FilterPolicy  string   `json:"filter"`
	MaxFileSize   int64    `json:"max_file_size"`
	AllowPatterns []string `json:"allow_patterns"`
	DenyPatterns  []string `json:"deny_patterns"`
	Concurrency   int      `json:"concurrency"`
	Debounce      int      `json:"debounce"`
	Status        string   `json:"status"`
	LastError     string   `json:"last_error,omitempty"`
	CreatedAt     string   `json:"created_at"`
	UpdatedAt     string   `json:"updated_at"`
	LastSyncAt    string   `json:"last_sync_at,omitempty"`
}

type SyncItem struct {
	ID           string `json:"id"`
	TaskID       string `json:"task_id"`
	LocalRelPath string `json:"local_rel_path"`
	RemoteID     string `json:"remote_id,omitempty"`
	MD5          string `json:"md5_checksum,omitempty"`
	LocalMTime   int64  `json:"local_mtime"`
	RemoteMTime  int64  `json:"remote_mtime,omitempty"`
	Size         int64  `json:"size,omitempty"`
	Status       string `json:"status"`
	UpdatedAt    string `json:"updated_at"`
}

type SyncLog struct {
	ID        int64  `json:"id"`
	TaskID    string `json:"task_id,omitempty"`
	Level     string `json:"level"`
	Message   string `json:"message"`
	CreatedAt string `json:"created_at"`
}

// Event types published on the nas-core bus.
const (
	EventAccountConnected = "integrations.account.connected"
	EventAccountRemoved   = "integrations.account.removed"
	EventTaskStarted      = "integrations.sync_task.started"
	EventTaskFinished     = "integrations.sync_task.finished"
	EventTaskError        = "integrations.sync_task.error"
)

// Supported sync directions, conflict resolutions and Google Doc handling.
var (
	validDirections   = map[string]bool{"bidirectional": true, "upload_only": true, "download_only": true}
	validResolutions  = map[string]bool{"keep_both": true, "remote_wins": true, "local_wins": true}
	validDocHandling  = map[string]bool{"ignore": true, "export_office_pdf": true}
	validFilterPolicy = map[string]bool{"allow": true, "deny": true}
)

var (
	validTaskStatus = map[string]bool{"pending": true, "running": true, "paused": true, "error": true}
)

func nowRFC3339() string {
	return time.Now().UTC().Format(time.RFC3339)
}

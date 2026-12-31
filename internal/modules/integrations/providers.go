package integrations

import (
	"context"
	"sort"
	"sync"

	"github.com/rclone/rclone/backend/drive"
	"github.com/rclone/rclone/fs"
	"github.com/rclone/rclone/fs/config/configmap"
)

// providerDefinition couples a descriptor with its OAuth adapter and the
// rclone backend type used for every cloud operation.
type providerDefinition struct {
	descriptor ProviderDescriptor
	rcloneType string
	authURL    func(creds OAuthCreds, redirectURI, state string) string
	exchange   func(ctx context.Context, creds OAuthCreds, redirectURI, code string) (*OAuthExchange, error)
	revoke     func(ctx context.Context, token string) error
}

var (
	registryMu sync.RWMutex
	registry   = map[string]*providerDefinition{}
)

func registerProvider(def *providerDefinition) {
	registryMu.Lock()
	registry[def.descriptor.ID] = def
	registryMu.Unlock()
}

// Providers returns the available adapters plus planned ones for the UI.
func Providers() []ProviderDescriptor {
	registryMu.RLock()
	out := make([]ProviderDescriptor, 0, len(registry)+1)
	for _, def := range registry {
		out = append(out, def.descriptor)
	}
	registryMu.RUnlock()
	if _, ok := registry["onedrive"]; !ok {
		out = append(out, ProviderDescriptor{
			ID:          "onedrive",
			Name:        "Microsoft OneDrive",
			Description: "Sincronização com o OneDrive via rclone.",
			Available:   false,
			OAuth:       true,
			Note:        "Backend rclone planejado para uma próxima versão.",
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Available != out[j].Available {
			return out[i].Available
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func providerByID(id string) (*providerDefinition, error) {
	registryMu.RLock()
	def, ok := registry[id]
	registryMu.RUnlock()
	if !ok || !def.descriptor.Available {
		return nil, ErrProviderNotFound
	}
	return def, nil
}

// newRcloneFs builds an rclone fs.Fs for the provider's backend type.
// Every cloud operation in the module goes through this filesystem.
func newRcloneFs(ctx context.Context, rcloneType, name, root string, m configmap.Mapper) (fs.Fs, error) {
	switch rcloneType {
	case googleDriveType:
		return drive.NewFs(ctx, name, root, m)
	default:
		return nil, ErrProviderNotFound
	}
}

package nasmods

import (
	"context"
	"log/slog"
	"net/http"
	"path/filepath"

	"github.com/budstudio/nas-ecosystem/internal/events"
)

// Options are the shared module dependencies.
type Options struct {
	ID       string
	EtcDir   string
	StateDir string
	RunDir   string
	Logger   *slog.Logger
	Bus      *events.Client
}

// DBPath returns the SQLite path for this module.
func (o Options) DBPath(id string) string {
	return filepath.Join(o.StateDir, id+".db")
}

// Module is one data-plane service.
type Module interface {
	ID() string
	Handler() http.Handler
	Start(ctx context.Context)
	Close() error
}

// New builds a module by id. Unknown ids return nil.
func New(id string, o Options) (Module, error) {
	switch id {
	case "network":
		return newNetwork(o)
	case "storage":
		return newStorage(o)
	case "activity":
		return newActivity(o)
	case "files":
		return newFiles(o)
	case "transfers":
		return newTransfers(o)
	case "integrations":
		return newIntegrations(o)
	}
	return nil, ErrUnknownModule
}

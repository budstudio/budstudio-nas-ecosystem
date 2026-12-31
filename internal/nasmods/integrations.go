package nasmods

import (
	integrationsmodule "github.com/budstudio/nas-ecosystem/internal/modules/integrations"
)

func newIntegrations(o Options) (*integrationsmodule.Module, error) {
	return integrationsmodule.New(integrationsmodule.Options{
		EtcDir:   o.EtcDir,
		StateDir: o.StateDir,
		Logger:   o.Logger,
		Bus:      o.Bus,
	})
}

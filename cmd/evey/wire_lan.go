package main

import (
	"database/sql"

	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
	"github.com/eveyproject/evey/internal/adapters/driving/grpcapi"
	"github.com/eveyproject/evey/internal/adapters/driving/pluginhost"
	appactivity "github.com/eveyproject/evey/internal/app/activity"
	appplugin "github.com/eveyproject/evey/internal/app/plugin"
	"github.com/eveyproject/evey/internal/config"
	"github.com/eveyproject/evey/internal/domain/plugin"
	"github.com/eveyproject/evey/internal/domain/shared"
)

// wireLanDestinations builds the LAN grant service and hands it to the two
// places that act on it: the broker (FetchLan) and the installer (a new
// permission set at an update drops the grant, audited with no admin).
func wireLanDestinations(cfg *config.Config, db *sql.DB, plugins plugin.PluginRepository, activity *appactivity.CommandService,
	installer *appplugin.InstallerService, host *pluginhost.HostServer, box shared.SecretBox,
) *appplugin.LanDestinationService {
	svc := appplugin.NewLanDestinationService(plugins, postgres.NewPluginLanDestinationRepository(db),
		appplugin.LanWithAutoRevokeHook(grpcapi.NewLanAutoRevokeAuditor(activity)),
		appplugin.LanWithSecretBox(box))
	installer.WithLanGrantRevoker(svc)
	host.WithLanDestinations(svc).
		WithDemoMode(cfg.Server.Demo).
		WithRealIPHeader(cfg.Server.RealIPHeader)
	return svc
}

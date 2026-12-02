package main

import (
	"context"
	"database/sql"
	"log/slog"
	"slices"

	"github.com/eveyproject/evey/internal/adapters/driven/postgres"
	appactivity "github.com/eveyproject/evey/internal/app/activity"
	appautomation "github.com/eveyproject/evey/internal/app/automation"
	appmediarequest "github.com/eveyproject/evey/internal/app/mediarequest"
	appplugin "github.com/eveyproject/evey/internal/app/plugin"
	"github.com/eveyproject/evey/internal/config"
	"github.com/eveyproject/evey/internal/domain/mediarequest"
	"github.com/eveyproject/evey/internal/domain/metadata"
	"github.com/eveyproject/evey/internal/domain/shared"
	"github.com/eveyproject/evey/internal/domain/user"
	eveylogger "github.com/eveyproject/evey/internal/pkg/logger"
)

// tmdbExternalIDs reads a title's IMDb and TVDB ids and its seasons from the
// TMDB detail the enrichment already fetches (and caches).
type tmdbExternalIDs struct{ tmdb metadata.MetadataProvider }

func (t tmdbExternalIDs) ExternalIDs(ctx context.Context, tmdbID string, mt mediarequest.MediaType) (string, string, []int, error) {
	if mt != mediarequest.MediaTypeMovie && mt != mediarequest.MediaTypeTV {
		return "", "", nil, nil
	}
	res, err := t.tmdb.GetByProviderID(ctx, tmdbID, string(mt))
	if err != nil || res == nil {
		return "", "", nil, err
	}
	var seasons []int
	for n := range res.SeasonEpisodeCounts {
		if n > 0 {
			seasons = append(seasons, n)
		}
	}
	slices.Sort(seasons)
	return res.ProviderIDs["imdb"], res.ProviderIDs["thetvdb"], seasons, nil
}

// userNames resolves a requester's user name.
type userNames struct{ users user.UserRepository }

func (u userNames) UserName(ctx context.Context, userID string) string {
	if usr, err := u.users.GetByID(ctx, shared.UserID(userID)); err == nil && usr != nil {
		return usr.Username
	}
	return ""
}

// wireAutomations builds the automation service and subscribes it to every
// event; it shares the LAN dialer, the demo lock and the client-address
// header with the plugin LAN destinations.
func wireAutomations(cfg *config.Config, db *sql.DB, bus shared.EventBus, box shared.SecretBox, tmdb metadata.MetadataProvider,
	users user.UserRepository, requests *postgres.MediaRequestRepository, log *slog.Logger,
) *appautomation.Service {
	repo := postgres.NewAutomationRepository(db)
	svc := appautomation.NewService(repo, repo, log,
		appautomation.WithRequests(requests, requests),
		appautomation.WithExternalIDs(tmdbExternalIDs{tmdb: tmdb}),
		appautomation.WithUserNames(userNames{users: users}),
		appautomation.WithSecretBox(box),
		appautomation.WithDemo(cfg.Server.Demo || cfg.Server.BenchInstance),
		appautomation.WithRealIPHeader(cfg.Server.RealIPHeader),
		appautomation.WithQueue(postgres.NewAutomationQueue(db)),
	)
	svc.Subscribe(bus)
	return svc
}

// wireRequestFulfiller builds the hand-over of approved media requests to
// the plugin the administrator designates. Started with the server (Start):
// it subscribes to the request events then.
func wireRequestFulfiller(cfg *config.Config, db *sql.DB, r *postgres.Repos, infra *infraDeps, waker *appplugin.IdleManager,
	tmdb metadata.MetadataProvider, audit *appactivity.CommandService, log *slog.Logger,
) *appmediarequest.Fulfiller {
	store := postgres.NewMediaRequestFulfillmentRepository(db)
	d := appmediarequest.FulfillerDeps{
		Requests: r.MediaRequest,
		Store:    store,
		Setting:  store,
		Plugins:  r.Plugin,
		Runner:   infra.pluginRunner,
		External: tmdbExternalIDs{tmdb: tmdb},
		Users:    userNames{users: r.User},
		Audit:    audit,
		Demo:     cfg.Server.Demo || cfg.Server.BenchInstance,
		Log:      eveylogger.NewWith(log, "request-fulfiller"),
	}
	if waker != nil {
		d.Waker = waker
	}
	return appmediarequest.NewFulfiller(d)
}

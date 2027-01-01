// Package publishers ports DysonNetwork.Sphere's publisher domain: publisher
// CRUD, memberships, subscriptions, ratings, verified domains, fediverse
// actors, creator rewards and the per-account publishing settings.
package publishers

import (
	"context"
	"log/slog"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"src.solsynth.dev/sosys/lighthouse/internal/social/core"
	"src.solsynth.dev/sosys/lighthouse/internal/social/ports"
	"src.solsynth.dev/sosys/lighthouse/internal/social/store"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/filerefs"
	"src.solsynth.dev/sosys/lighthouse/shared/platform/module"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
)

// ModuleID is the publisher module's registry ID.
const ModuleID = "app.solian.sphere.publishers"

// Permission keys, copied verbatim from DysonNetwork.Shared.Auth.PermissionKeys.
const (
	permCreate          = "publishers.create"
	permUpdate          = "publishers.update"
	permDelete          = "publishers.delete"
	permModerate        = "publishers.moderate"
	permMembersManage   = "publishers.members.manage"
	permInvitesManage   = "publishers.invites.manage"
	permFeaturesManage  = "publishers.features.manage"
	permFediverseManage = "publishers.fediverse.manage"
	permDomainsManage   = "publishers.domains.manage"
	permRewardsSettle   = "publishers.rewards.settle"
	permSubscriptions   = "publishers.subscriptions.manage"
)

// PublisherFeatureFlag constants.
const (
	flagDevelop                = "develop"
	flagFollowRequiresApproval = "followRequiresApproval"
	flagPostsRequireFollow     = "postsRequireFollow"
	minPerkLevel               = 2
)

// Member roles.
const (
	roleViewer  = 25
	roleEditor  = 50
	roleManager = 75
	roleOwner   = 100
)

// Publisher types.
const (
	publisherIndividual     = 0
	publisherOrganizational = 1
	publisherFediverse      = 2
)

// Subscription states and end reasons.
const (
	subscriptionPending  = 0
	subscriptionAccepted = 1
	subscriptionRejected = 2

	endReasonUserLeft           = 0
	endReasonRemovedByPublisher = 1
)

// Domain verification statuses.
const (
	domainPending  = 0
	domainVerified = 1
	domainFailed   = 2
	domainRevoked  = 3
)

// baseRating is the starting rating every publisher has.
const baseRating = 100.0

// Factory returns the publishers module factory.
func Factory() module.Factory[core.Services] {
	return module.Factory[core.Services]{
		ID:             ModuleID,
		Kind:           module.KindFeature,
		DefaultEnabled: true,
		Models: []any{
			store.PublisherEntity{},
			store.PublisherMemberEntity{},
			store.PublisherSubscriptionEntity{},
			store.PublisherFeatureEntity{},
			store.PublisherRatingRecordEntity{},
			store.PublisherVerifiedDomainEntity{},
			store.PublishingSettingsEntity{},
			store.FediverseInstanceEntity{},
			store.FediverseKeyEntity{},
		},
		SQL: []module.SchemaHook{indexHook},
		Capabilities: []string{
			"publishers.create",
			"publishers.members",
			"publishers.features",
			"publishers.rewards",
			"publishers.fediverse",
			"publishers.domains",
			"publishers.subscriptions",
			"publishers.ads",
			"publishers.rating",
			"accounts.publishing-settings",
		},
		New: func() module.Instance[core.Services] { return &instance{} },
	}
}

// indexHook adds the constraints AutoMigrate cannot express. Every column
// comes from the entity definitions, which keep the legacy C# layout exactly.
func indexHook(ctx context.Context, db *gorm.DB) error {
	statements := []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS ix_publishers_name_deleted_at ON publishers (name, deleted_at)`,
		// The WHERE clause keeps soft-deleted rows out of the constraint so
		// removing a domain never blocks re-adding the same one, while active
		// rows still cannot duplicate a (publisher, domain) pair.
		`DROP INDEX IF EXISTS ix_publisher_verified_domains_publisher_id_domain`,
		`CREATE UNIQUE INDEX IF NOT EXISTS ix_publisher_verified_domains_publisher_id_domain ON publisher_verified_domains (publisher_id, domain) WHERE deleted_at IS NULL`,
		`CREATE UNIQUE INDEX IF NOT EXISTS ix_publishing_settings_account_id_deleted_at ON publishing_settings (account_id, deleted_at)`,
	}
	for _, statement := range statements {
		if err := db.WithContext(ctx).Exec(statement).Error; err != nil {
			return err
		}
	}
	return nil
}

type instance struct {
	core       *core.Services
	store      *store.Store
	log        *slog.Logger
	accounts   ports.Accounts
	files      ports.Files
	notify     ports.Notify
	payments   ports.Payments
	domains    ports.Domains
	composer   ports.PostComposer
	federation ports.Federation
	refs       *filerefs.Client
}

func (i *instance) Configure(ctx context.Context, host *module.Host[core.Services]) error {
	i.core = host.Core
	i.store = store.New(host.Core.DB)
	i.log = host.Log
	if i.log == nil {
		i.log = slog.Default()
	}
	refs := filerefs.New(nil, "sphere", i.log.Warn)
	if host.Core != nil && host.Core.Clients != nil {
		refs = filerefs.New(host.Core.Clients.DriveRefs, "sphere", i.log.Warn)
	}
	i.refs = refs
	i.accounts, _ = module.Get[ports.Accounts](host.Ports, ports.PortAccounts)
	i.files, _ = module.Get[ports.Files](host.Ports, ports.PortFiles)
	i.notify, _ = module.Get[ports.Notify](host.Ports, ports.PortNotify)
	i.payments, _ = module.Get[ports.Payments](host.Ports, ports.PortPayments)
	i.domains, _ = module.Get[ports.Domains](host.Ports, ports.PortDomains)
	i.composer, _ = module.Get[ports.PostComposer](host.Ports, ports.PortPostComposer)
	i.federation, _ = module.Get[ports.Federation](host.Ports, ports.PortFederation)

	i.registerPublisherRoutes(host.API)
	i.registerPublicRoutes(host.API)
	i.registerSubscriptionRoutes(host.API)
	i.registerAdminRoutes(host.API)
	i.registerSettingsRoutes(host.API)

	gen.RegisterDyPublisherServiceServer(host.GRPC, &publisherServer{core: host.Core, store: i.store})
	gen.RegisterDyPublisherRatingServiceServer(host.GRPC, &ratingServer{core: host.Core, store: i.store})

	if host.Core.Jobs != nil {
		host.Core.Jobs.Cron("publisher-settlement", "0 0 0 * * ?", func(ctx context.Context) error {
			if err := i.settlePublisherRewards(ctx); err != nil {
				return err
			}
			_, err := i.settlePostAwards(ctx)
			return err
		})
		host.Core.Jobs.Cron("publisher-follow-request-cleanup", "0 0 6 * * ?", func(ctx context.Context) error {
			return i.cleanupExpiredFollowRequests(ctx)
		})
		host.Core.Jobs.Every("publisher-rss-sync", feedSyncInterval, i.syncPublisherFeeds)
	}
	return nil
}

func (i *instance) Stop(context.Context) error { return nil }

func (i *instance) maxTake() int {
	if i.core != nil && i.core.Config != nil && i.core.Config.Security.MaxTake > 0 {
		return i.core.Config.Security.MaxTake
	}
	return 100
}

func (i *instance) requirePermission(key string) gin.HandlerFunc {
	if i.core != nil && i.core.Auth != nil {
		return i.core.Auth.RequirePermission(key)
	}
	return func(c *gin.Context) {
		c.AbortWithStatusJSON(503, gin.H{"code": "SERVICE_UNAVAILABLE", "message": "The permission service is unavailable.", "status": 503})
	}
}

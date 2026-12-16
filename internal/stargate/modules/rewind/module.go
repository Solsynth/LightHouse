// Package rewindmod wires Stargate's DyRewindService provider into the
// fleet's yearly Rewind aggregation. Pulsar (internal/pulsar/modules/rewind)
// owns the entries, the storage and the sharing; Stargate only answers with
// its own per-year account activity.
package rewindmod

import (
	"context"
	"errors"
	"log/slog"

	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"

	"src.solsynth.dev/sosys/lighthouse/shared/platform/module"
	"src.solsynth.dev/sosys/stargate/core"
	"src.solsynth.dev/sosys/stargate/rewind"
)

// Factory returns the compiled module descriptor.
func Factory() module.Factory[core.Services] {
	return module.Factory[core.Services]{
		ID:             "app.solian.id.rewind",
		Kind:           module.KindFeature,
		DefaultEnabled: true,
		Requires:       []string{"app.solian.id.accounts"},
		Capabilities:   []string{"rewind"},
		New:            func() module.Instance[core.Services] { return &instance{} },
	}
}

type instance struct{}

func (i *instance) Configure(_ context.Context, host *module.Host[core.Services]) error {
	if host == nil || host.Core == nil || host.Core.DB == nil {
		return errors.New("rewind: missing host core database")
	}
	gen.RegisterDyRewindServiceServer(host.GRPC, &rewind.Server{
		DB:       host.Core.DB,
		Accounts: host.Core.Store,
		Log:      coreLog(host),
	})
	return nil
}

func (i *instance) Stop(context.Context) error { return nil }

func coreLog(host *module.Host[core.Services]) *slog.Logger {
	if host != nil && host.Core != nil && host.Core.Log != nil {
		return host.Core.Log
	}
	return slog.Default()
}

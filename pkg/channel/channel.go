// Package channel runs a channel module's control-plane session with core:
// module-core's module.Run with module_type "channel", plus what a channel
// declares at registration, its minion connection schema, and its file
// distribution when it distributes files.
package channel

import (
	"context"
	"fmt"
	"maps"

	"github.com/logoscore/logos-golang-channel-core/v3/pkg/distribution"
	"github.com/logoscore/logos-golang-module-core/pkg/lifecycle"
	"github.com/logoscore/logos-golang-module-core/pkg/mgmt"
	"github.com/logoscore/logos-golang-module-core/pkg/module"
	"github.com/logoscore/logos-golang-protocol/protocol"
)

// ModuleType is the module_type every channel registers with.
const ModuleType = protocol.ServiceChannel

// RPCQueue is a channel instance's conventional rpc_queue,
// logos.channel.rpc.<instance>.
func RPCQueue(instance string) string { return module.RPCQueue(ModuleType, instance) }

// Config describes one channel instance's control-plane session.
type Config struct {
	// Config is the module session. Identity.ModuleType defaults to
	// ModuleType; any other value is refused.
	module.Config
	// Connection, when set, is the minion connection schema declared at
	// registration under "connection": what minions are given to reach this
	// channel. Run validates it (protocol.ValidateConnectionSchema).
	Connection *protocol.ConnectionSchema
	// Distribution, when set, makes the instance distribute files (docs:
	// contracts/file-distribution/): Run declares its schema at registration
	// under "distribution", serves distribution.sync and distribution.update
	// into it, and attaches the session's Core (a new client when nil) for
	// its fetches. Handlers may not take those two operations.
	Distribution *distribution.Distributor
}

// Run keeps the channel registered until ctx is cancelled, then deregisters
// and returns nil. It returns an error only for an invalid Config. See
// module.Run.
func Run(ctx context.Context, cfg Config) error {
	switch cfg.Identity.ModuleType {
	case "":
		cfg.Identity.ModuleType = ModuleType
	case ModuleType:
	default:
		return fmt.Errorf("channel: module_type must be %q, got %q", ModuleType, cfg.Identity.ModuleType)
	}
	if cfg.Connection != nil {
		if err := protocol.ValidateConnectionSchema(*cfg.Connection); err != nil {
			return fmt.Errorf("channel: invalid connection schema: %w", err)
		}
		cfg.Options = append([]lifecycle.Option{WithConnection(*cfg.Connection)}, cfg.Options...)
	}
	if d := cfg.Distribution; d != nil {
		handlers := maps.Clone(cfg.Handlers)
		if handlers == nil {
			handlers = map[string]mgmt.HandlerFunc{}
		}
		for typ, h := range d.Handlers() {
			if _, taken := handlers[typ]; taken {
				return fmt.Errorf("channel: Handlers must not take %q: the Distribution serves it", typ)
			}
			handlers[typ] = h
		}
		cfg.Handlers = handlers
		if cfg.Core == nil {
			cfg.Core = lifecycle.NewCoreClient()
		}
		d.Attach(cfg.Core)
		cfg.Options = append([]lifecycle.Option{WithDistribution(d.Schema())}, cfg.Options...)
	}
	return module.Run(ctx, cfg.Config)
}

// WithConnection declares s at registration under "connection", for callers
// driving lifecycle.Client themselves. Run does this from Config.Connection
// after validating s; core refuses a register whose schema is invalid.
func WithConnection(s protocol.ConnectionSchema) lifecycle.Option {
	return lifecycle.WithRegisterField("connection", s)
}

// WithDistribution declares s at registration under "distribution", for
// callers driving lifecycle.Client themselves. Run does this from
// Config.Distribution; core refuses a register whose declaration is invalid.
func WithDistribution(s protocol.DistributionSchema) lifecycle.Option {
	return lifecycle.WithRegisterField(protocol.RegisterFieldDistribution, s)
}

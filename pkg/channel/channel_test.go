package channel

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/logoscore/logos-golang-channel-core/v3/pkg/distribution"
	"github.com/logoscore/logos-golang-module-core/pkg/lifecycle"
	"github.com/logoscore/logos-golang-module-core/pkg/mgmt"
	"github.com/logoscore/logos-golang-module-core/pkg/module"
	"github.com/logoscore/logos-golang-protocol/protocol"
)

func TestRPCQueue(t *testing.T) {
	if got := RPCQueue("http-1"); got != "logos.channel.rpc.http-1" {
		t.Errorf("RPCQueue = %q", got)
	}
}

func config(id lifecycle.Identity) Config {
	// Port 1 refuses connections, so a valid Config sits in its retry backoff.
	return Config{Config: module.Config{AMQPURL: "amqp://guest:guest@127.0.0.1:1/", Identity: id}}
}

func TestRunRefusesOtherModuleType(t *testing.T) {
	cfg := config(lifecycle.Identity{ModuleType: "factory", ModuleName: "http", Instance: "t"})
	if err := Run(context.Background(), cfg); err == nil {
		t.Fatal("Run accepted module_type factory")
	}
}

func TestRunRefusesInvalidConnection(t *testing.T) {
	cfg := config(lifecycle.Identity{ModuleName: "http", Instance: "t"})
	cfg.Connection = &protocol.ConnectionSchema{SchemaVersion: protocol.ConnectionSchemaV2, Version: 0}
	if err := Run(context.Background(), cfg); err == nil {
		t.Fatal("Run accepted an invalid connection schema")
	}
}

func TestRunRefusesDistributionHandlersTaken(t *testing.T) {
	d, err := distribution.New(protocol.DistributionSchema{}, distribution.Options{CoreURL: "http://core.test", HTTPClient: http.DefaultClient})
	if err != nil {
		t.Fatal(err)
	}
	cfg := config(lifecycle.Identity{ModuleName: "http", Instance: "t"})
	cfg.Distribution = d
	cfg.Handlers = map[string]mgmt.HandlerFunc{protocol.TypeDistributionSync: func(context.Context, json.RawMessage) (any, error) { return nil, nil }}
	if err := Run(context.Background(), cfg); err == nil || !strings.Contains(err.Error(), protocol.TypeDistributionSync) {
		t.Fatalf("Run = %v, want the handler refused", err)
	}
}

func TestRunWithDistribution(t *testing.T) {
	d, err := distribution.New(protocol.DistributionSchema{}, distribution.Options{CoreURL: "http://core.test", HTTPClient: http.DefaultClient})
	if err != nil {
		t.Fatal(err)
	}
	cfg := config(lifecycle.Identity{ModuleName: "http", Instance: "t"})
	cfg.Distribution = d
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, cfg) }()
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run = %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
	// Run attached a client of its own: between sessions, a fetch says so.
	if _, err := d.Ask(context.Background(), "3b241101-e2bb-4255-8caf-4136c566a962", protocol.DistributionRecipient{}); !errors.Is(err, lifecycle.ErrNotConnected) {
		t.Fatalf("Ask = %v, want ErrNotConnected", err)
	}
}

func TestRunDefaultsModuleType(t *testing.T) {
	cfg := config(lifecycle.Identity{ModuleName: "http", Instance: "t"})
	cfg.Connection = &protocol.ConnectionSchema{
		SchemaVersion: protocol.ConnectionSchemaV2,
		Version:       1,
		Kinds: map[string]protocol.ConnectionKind{protocol.KindReverseCall: {
			Fields: []protocol.FieldSpec{{Key: "base_url", Num: 1, Type: protocol.FieldURL, Required: true}},
		}},
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, cfg) }()
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run = %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
}

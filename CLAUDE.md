# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

Go SDK (`github.com/logoscore/logos-golang-channel-core/v3`) for building Logos channel modules. Channel modules carry minion traffic between a transport (HTTP, TCP, DNS, etc.) and core while remaining plaintext-blind: they relay sealed frames and never open a minion's message. The one exception is an agentless channel (the SSH module), which acts as the minion with the keys core gives it per call and open (`linkclient`'s `Keys`).

Builds on `github.com/logoscore/logos-golang-module-core`, which holds the control plane every module type shares (`lifecycle`, `module`, `mgmt`, `logstream`, `logging`, base `errors`). Only channel-specific code belongs here. Depends on `github.com/logoscore/logos-golang-protocol` for canonical message types and validation.

## Build & Test

```bash
go build ./...        # build all packages
go test ./...         # run all tests
go test ./pkg/runtime # run tests for a single package
go test -run TestHandleSuccess ./pkg/runtime  # run a single test
go vet ./...          # static analysis
golangci-lint run ./... # lint, as CI runs it
```

No Makefile or task runner — use standard Go tooling. Go version: 1.25.7. CI (`.github/workflows/ci.yml`, the same file in module-core, channel-core, factory-core and the HTTP, TCP and SSH modules; the protocol's adds 32-bit builds) runs `go test ./...` and golangci-lint v2.13.2 with its default linters (no config file) on pushes to `main`, on `v*` tags and on pull requests. The code is kept at 0 issues: fix a finding (an explicit `_ =` with the reason, for a Close whose error says nothing) rather than excluding it.

### Documentation

The contracts this SDK implements are on the docs site (https://logoscore.github.io/logos-docs/, sources in the sibling checkout `../logos-docs`): Channel ↔ Core: HTTP Sync (`syncclient`), Connections (`connclient`, `linkclient`), Agentless Channels, Minion Connection (the schema `pkg/channel` declares), File Distribution (`distribution`), and the guide Writing a Channel, which walks through building one with these packages.

## Architecture

The packages a channel uses are under Control Plane & Errors below: `pkg/channel` (its session with core), `pkg/syncclient`, `pkg/connclient` and `pkg/linkclient` (the three paths to core), `pkg/distribution` (a channel that distributes files), `pkg/errors`. The HTTP, TCP, SSH and Dumbo channels use those alone.

### The profile layer (no channel uses it today)

`pkg/runtime`, `pkg/profile`, `pkg/matcher`, `pkg/transform`, `pkg/resolver`, `pkg/cache` and `pkg/noise` map a transport's fields to and from the sync call by declarative profiles. They are kept and tested, but no channel in the Logos repositories imports them: the HTTP channel packs its own wire format and calls `syncclient` directly.

#### Core Pipeline

The runtime orchestrates a single request through:

1. **Extract** — read fields from a `TransportEnvelope` (transport-specific adapter)
2. **Canonicalize** — build a `protocol.InboundMinionMessage`, validate it
3. **Sync** — send canonical message to Logos via `SyncClient.Sync()`
4. **Write back** — map outbound canonical fields back onto the envelope

Two entrypoints: `runtime.Handle()` (basic) and `runtime.HandleWithProfile()` (profile-aware with field mapping and transforms).

#### Key Interfaces (pkg/runtime/types.go)

- **`TransportEnvelope`** — channel adapters implement this (`GetField`, `SetField`, `SourceKey`). Each transport (HTTP handler, bot webhook, etc.) wraps its native request in this interface.
- **`SyncClient`** — abstraction over Logos communication. `pkg/syncclient.HTTPClient` is the concrete implementation (POST to `/api/channel/sync`).
- **`ProfileStore`** — persistence for transposition profiles. Callers provide their own implementation (in-memory, database, etc.).

#### Transposition Profiles

Profiles define how canonical fields map to/from transport-specific locations. A channel can have multiple profiles; exactly one enabled profile must be the default fallback.

- **`pkg/profile`** — YAML parsing (`ParseYAML`, `ParseYAMLProfiles`), model types, validation (single-profile via `Validate`, cross-profile via `ValidateSet`)
- **`pkg/matcher`** — resolves which profile to use: hint-first (explicit profile ID from transport), then brute-force via `EnabledOrdered` (priority desc, then profile_id asc)
- **`pkg/transform`** — reversible transform pipeline on mapped fields (base64, base64url, prefix, suffix, replace, url_encode/url_decode). `ApplyEncode` runs forward; `ApplyDecode` runs in reverse order for roundtrip correctness.
- **`pkg/resolver`** — extracts values from transport input by `"location:key"` refs (body, header, query, cookie)
- **`pkg/cache`** — thread-safe TTL cache mapping source keys to profile IDs (source affinity)
- **`pkg/noise`** — generates the noise key-value pairs a profile declares (random values added to a transport's fields)

### Control Plane & Errors

- **The link secret** — `syncclient` (every request), `connclient` and `linkclient` (each handshake) send `protocol.HeaderLinkSecret`: module-core's `lifecycle.LinkSecret(instance)`, the secret core gave the instance in its latest register reply (docs: Module Lifecycle, The link secret). Core refuses a request without it, 403 as for an instance not registered.
- **Core's TLS** — `syncclient`, `connclient` and `linkclient` given no `http.Client` use module-core's `coretls.Client()`: core's certificate trusted as `LOGOS_CORE_CA_FILE`, `LOGOS_CORE_CERT_SHA256` or `LOGOS_CORE_TLS_INSECURE` say (a setting that does not read fails the request or the dial, saying which).
- **`pkg/connclient`** — connection sockets to core (`/api/channel/connection`): one WebSocket per persistent minion connection, frames both ways, pings.
- **`pkg/linkclient`** — the control link (`/api/channel/link`): `Run` keeps one WebSocket per channel instance open (403 until registered; reopens backing off 1s to 30s), takes core's `call` frames, runs the channel's `Handler` for each (several at once, bounded by `MaxCalls`, each within its deadline) and answers by request id; `open` frames go to the channel's `Opener` (none: a failure), each within its deadline (30s by default), with `Under`: the id the minion speaks under on the connection (its target's open session's id, else its build's; a channel acting as the minion speaks under it first, one whose minion knows its ids leaves it). Calls and opens to an agentless kind carry `Keys` (`protocol.LinkKeys`): the keys of the call's id or the open's `Under`, which the channel acting as the minion opens and seals with; any other channel gets none and relays frames it cannot read. `Answer` is a minion message (id and sealed data, unpacked from the channel's transport), something else that answered (status and excerpt), or a `Fail`; `Peer` is the IP address the channel connected to, when it knows it without a lookup of its own (not sent with a failure). A call's or open's `Credentials` are the credentials its values name (credential fields), by id (`protocol.FieldCredentials` reads a field's); an `Answer`'s `Logins` say how those the channel tried fared (core marks the one taken valid, and notes each on the target). A call's or open's `Acting` (agentless kinds only) is the task whose identity is in effect for the session (a become: id, command and args, credentials resolved), which a channel acting as the minion takes up again on every connection: it keeps nothing between calls.
- **`pkg/channel`** — `Run(ctx, Config)` is module-core's `module.Run` with module_type `channel` (defaulted; any other is refused), plus `Config.Connection`: the minion connection schema, validated and declared at registration under `connection` (`WithConnection` is the lifecycle option), and `Config.Distribution`: a `distribution.Distributor`, whose schema it declares under `distribution` (`WithDistribution`), whose two operations it adds to `Handlers` (refusing a `Handlers` that takes one), and to which it attaches `Config.Core` (a new client when nil). `RPCQueue(instance)` is `logos.channel.rpc.<instance>`. Management, lifecycle, log streaming and logging come from module-core's packages directly.
- **`pkg/distribution`** — file distribution (docs: contracts/file-distribution): `New(schema, Options)` (the schema checked by `protocol.ValidateDistributionSchema`; `CoreURL` required, a grant's link is a path on it; `HTTPClient` defaults to `coretls.Client()`). `Handlers` serve `distribution.sync` (replaces the set) and `distribution.update` (each strategy whole, added or replacing the one held; removed ids go), applied as they come: core sends only the strategies that serve, each its id and params, one call at a time; a payload that does not read or validate is `validation_failed`. `Strategies`, `Strategy`, `Synced`; `Options.OnChange` gets a `Change` (sync, changed and removed ids) after each call, in the handler (keep it quick: core counts a call unanswered in 10 s failed). `Ask(ctx, id, recipient)` sends `distribution.fetch` through the attached `CoreClient`, with the recipient (who the file is for: core records it with the fetch) cut down to the protocol's limits (`DistributionRecipient.Fit`; a zero one sends none) (`lifecycle.ErrNotConnected` before `Attach` and between sessions) and checks the grant (the file and its link); core's refusals come back as a `*Refusal` with its code (`not_found`, `unknown_instance`, `validation_failed`). `Open` GETs the grant's link (`Link`: a path on `CoreURL`) and returns a body that fails at its end when its size or SHA-256 is not the file's; `Fetch` is both.
- **`pkg/errors`** — channel error codes on module-core's typed error (`Error`, `New`, `Wrap`, `Code` are aliases). Use `coreerrors.New()` / `coreerrors.Wrap()` for consistency. Extract codes with `coreerrors.Code(err)`.

## Conventions

- All packages live under `pkg/`. Import paths follow `github.com/logoscore/logos-golang-channel-core/v3/pkg/<name>`.
- The errors package is imported as `coreerrors` throughout the codebase to avoid collision with the stdlib `errors`.
- Profile validation is two-phase: schema completeness (`Validate`) then set-level constraints (`ValidateSet`).
- Combined field mapping (`CombinedIn`/`CombinedOut`) is an alternative to separate `EncryptedDataIn`/`EncryptedDataOut` fields — profiles use one or the other, not both.

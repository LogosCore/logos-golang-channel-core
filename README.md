# logos-golang-channel-core

Golang foundation SDK for building Logos channel modules.

The control plane every module type shares lives in
[`logos-golang-module-core`](https://github.com/logoscore/logos-golang-module-core):
`lifecycle`, `module`, `mgmt`, `logstream` and `logging`. This SDK builds on
it with what is specific to channels.

## Packages

- `pkg/channel`: `Run(ctx, Config)` runs the channel's control-plane session (module-core's `module.Run` with module_type `channel`) and declares its minion connection schema (`Config.Connection`), and its file distribution (`Config.Distribution`) when it distributes files
- `pkg/distribution`: file distribution (docs: File Distribution): a `Distributor` declares the params a strategy takes, holds the strategies the instance serves, each by its id and params, as core tells it (`distribution.sync`, `distribution.update`), and asks core for a strategy's file for a recipient (`Fetch`: who it is for, which core records with the fetch; core's grant, then its link, the body checked against the file's size and SHA-256; a refusal is a `*Refusal` with core's code)
- `pkg/runtime`: channel runtime orchestrator and core interfaces
- `pkg/profile`: profile model, YAML parsing helpers, semantic validation
- `pkg/matcher`: hint-first profile selection with deterministic fallback resolution
- `pkg/transform`: reusable transform pipeline (`base64`, `base64url`)
- `pkg/resolver`: first-class location resolver helper (`body/header/query/cookie` refs)
- `pkg/cache`: source affinity cache utility (TTL)
- `pkg/connclient`: connection sockets to core (`Dial` a WebSocket to `/api/channel/connection` for each persistent minion connection, with the instance, the connection kind and the minion's address; `Send` and `Receive` frames both ways; pings core's end)
- `pkg/syncclient`: HTTP sync client for Logos (`POST /api/channel/sync`: the minion's ciphertext as the raw body, its ids in `Logos-*` headers; `ReadReply` reads core's 200 or 204 for channels with their own HTTP client)
- `pkg/errors`: channel error codes on module-core's typed error

Core runtime interfaces:

- `TransportEnvelope`: `GetField`, `SetField`, `SourceKey`
- `SyncClient`: canonical sync contract
- `ProfileStore`: list/get/put/delete profile persistence contract

Runtime pipeline entrypoint:

- `Handle(ctx, envelope, channelID) (protocol.OutboundMinionMessage, error)`
- `HandleWithProfile(ctx, envelope, channelID, profile) (protocol.OutboundMinionMessage, error)`
- Performs basic canonical inbound/outbound validation around sync execution.

Matcher resolution:

- `Resolve(ctx, hintProfileID, candidates) (Resolution, error)`
- Returns match metadata (`hint` or `fallback`) and typed errors for ambiguous/not-found outcomes.

## Quick Start

### 1) Test the scaffold

```bash
go test ./...
```

### 2) Wire your channel adapter envelope

Implement `runtime.TransportEnvelope` in your transport layer and populate:

- `mapping.id`: the build id, a lowercase UUID
- `mapping.encrypted_data`: the minion's ciphertext as raw bytes in a Go string (a profile's transforms undo the transport's encoding, e.g. base64, before it goes to core)
- optional `mapping.profile_id`

Then call:

```go
rt := runtime.New(mySyncClient)
out, err := rt.Handle(ctx, envelope, channelID)
```

### 3) Parse and validate profiles

```go
p, err := profile.ParseYAML(data)
if err != nil {
    // invalid YAML or semantic profile error
}
```

## Notes

- Depends on `github.com/logoscore/logos-golang-module-core` and `github.com/logoscore/logos-golang-protocol`.
- See `docs/FOUNDATION-PLAN.md` for broader roadmap details.

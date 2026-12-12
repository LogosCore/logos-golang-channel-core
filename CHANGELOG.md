# Changelog

Patch releases that only take new tags of `logos-golang-protocol` and
`logos-golang-module-core` (v3.2.1 to v3.2.19, v3.4.1, v3.5.1 to v3.5.4,
v3.6.1, v3.8.1 to v3.8.13, v3.9.1 to v3.9.5, v3.11.1, v3.11.2, v3.12.1 to v3.12.3) are not listed: their tags say
which.

## v3.12.0

- **The link secret.** The sync client (every request), the connection
  client and the link client (each handshake) send `Logos-Link-Secret`:
  module-core's `lifecycle.LinkSecret`, read at each request or dial. Core
  takes no request without it. Requires `logos-golang-protocol` v0.78.0 and
  `logos-golang-module-core` v0.5.0.
## v3.11.0

- **Who a file is for.** `Distributor.Ask` and `Fetch` take a `protocol.DistributionRecipient` (an IP address, and details in the channel's own structure, as a log record's attrs: module-core's `logstream.Attrs` builds them), sent with `distribution.fetch` cut down to the protocol's limits (`Fit`); a zero one sends none. Core records every fetch with it. Requires `logos-golang-protocol` v0.72.0.

## v3.10.0

- **File distribution** (docs: contracts/file-distribution): `pkg/distribution`'s `Distributor` holds the strategies the instance serves, each by its id and params, as core tells it (`distribution.sync`, then `distribution.update`: those that came to serve or changed params, those that stopped) and fetches their files (`distribution.fetch`, then the signed link; the body checks the file's size and SHA-256). `channel.Config.Distribution` declares its schema under `distribution` and serves both operations. Requires `logos-golang-protocol` v0.71.0.

## v3.9.0

- **Core over HTTPS with a certificate no system trusts**: the sync, connection and link clients given no `http.Client` use module-core's `coretls.Client()` (v0.3.0): `LOGOS_CORE_CA_FILE`, `LOGOS_CORE_CERT_SHA256`, `LOGOS_CORE_TLS_INSECURE`.

## v3.8.0

- **`linkclient`: a call's and an open's acting.** `Call.Acting` and
  `Open.Acting`: the task whose identity is in effect for the session (a
  become), as core gives it to agentless kinds. Requires
  `logos-golang-protocol` v0.35.0 and `logos-golang-module-core` v0.2.30.

## v3.7.0

- **`linkclient`: credentials and logins.** `Call.Credentials` and
  `Open.Credentials`: the credentials the call's or open's values name
  (credential fields), by id (`protocol.FieldCredentials` reads a field's).
  `Answer.Logins`: how each credential the channel tried fared (core marks
  the one taken valid and notes each on the target). Requires
  `logos-golang-protocol` v0.34.0 and `logos-golang-module-core` v0.2.29.

## v3.6.0

- **Keys for agentless kinds.** `linkclient.Call.Keys`: the keys of the
  call's id, on a call to an agentless kind (a channel that acts as the
  minion opens core's message and seals its answer with them).
  `Open.Under` and `Open.Keys`: the id the minion speaks under on the new
  connection, with its keys for an agentless kind. Requires
  `logos-golang-protocol` v0.32.0 and `logos-golang-module-core` v0.2.27.

## v3.5.0

- **`linkclient` opens** (`bind-persistent`): an `Opener` runs core's open
  frames (none: a failure), each within its deadline (30s by default).
- `linkclient.Answer.Peer`: the IP address the channel connected to; never
  sent with a failure.
- `connclient.Options.OpenRequest` names the open a `bind-persistent`
  socket answers (`Logos-Open-Request`). Requires `logos-golang-protocol`
  v0.26.0.

## v3.4.0

- **`pkg/linkclient`, the control link** (`/api/channel/link`), for
  `bind-call` channels: keeps a channel instance's WebSocket to core open
  (403 until registered; it reopens, backing off), runs the channel's
  `Handler` for each call core sends, several at once, each within its
  deadline, and answers by request id. Requires `logos-golang-protocol`
  v0.24.0 and `logos-golang-module-core` v0.2.21.

## v3.3.1

- golangci-lint at 0 issues (behaviour unchanged), and CI runs it beside the
  tests.

## v3.3.0

- **`pkg/connclient`, connection sockets to core**
  (`/api/channel/connection`): one WebSocket per persistent minion
  connection, its frames carried both ways; `Dial` says the instance, the
  kind and the minion's address, and pings core's end. Requires
  `logos-golang-protocol` v0.23.0 (connection schema v2, fields per kind)
  and `logos-golang-module-core` v0.2.20.

## v3.2.0

- **The minion id is now the build id**: `protocol.InboundMinionMessage.BuildID` / `OutboundMinionMessage.BuildID`, sent as `Logos-Build-Id`; `syncclient.ReadReply` takes the build id. Like v3.1.0, a breaking change in a minor release: core and every channel move together. Requires `logos-golang-protocol` v0.7.0 and `logos-golang-module-core` v0.2.1.

## v3.1.0

The sync call changed with core, so channel-core, core and every channel move
together: the API change below ships in a minor release on purpose, rather
than as a /v4 module path. Requires `logos-golang-protocol` v0.6.0 and
`logos-golang-module-core` v0.2.0.

- **Breaking: the sync call carries raw bytes.** `syncclient.HTTPClient` posts
  the minion's ciphertext as the request body (`application/octet-stream`)
  with `Logos-Message-Id`, `Logos-Minion-Id` and `Logos-Channel-Instance`
  headers, and reads core's 200 (ciphertext) or 204 (nothing for the minion);
  `ReadReply` does the reading for a channel with its own client. It checks
  that the reply names the same minion, and caps the reply at
  `MaxReplyBytes` (16 MiB by default). The runtime hands core the value a
  profile's transforms decode to as bytes, so a profile that decodes base64
  no longer sends text-unsafe bytes through a JSON string, where Go replaced
  them with U+FFFD. Minion ids must be lowercase UUIDs. Requires
  `logos-golang-protocol` v0.6.0 and a core that speaks the raw-body sync.
- **An empty reply is relayed, not refused.** Core's `outbound.minion_message`
  with an empty `encrypted_data` (it has nothing for the minion, which today is
  every reply) passes `protocol.ValidateOutbound`, so the sync client and the
  runtime hand it on instead of failing with `ERR_CANONICAL_INVALID`.
  Requires `logos-golang-protocol` v0.6.0.
- **Inbound message ids are UUIDv4** (`protocol.NewID`), the one id format
  across Logos. They were `<channel instance>-<unix nanoseconds>`: two messages
  in the same clock tick on one instance could share an id, and core treats a
  repeated id as a replay of the first. Requires `logos-golang-protocol`
  v0.6.0.

## v3.0.1

- Requires `logos-golang-module-core` v0.1.2 and `logos-golang-protocol`
  v0.5.0.

## v3.0.0

The control plane every module type shares moved to the new
`github.com/logoscore/logos-golang-module-core`, so other module types (minion
factories) can build on it without this SDK. Import path is now
`github.com/logoscore/logos-golang-channel-core/v3`.

- **Moved to module-core**: `lifecycle`, `module`, `mgmt`, `logstream`,
  `logging`. Import them from `github.com/logoscore/logos-golang-module-core/pkg/<name>`.
  Changes there:
  - `mgmt.NewAMQPConsumer` takes the exchange (`mgmt.RPCExchange(module_type)`).
  - `module.RPCQueue` takes the module type.
  - `module.Run` requires `Identity.ModuleType`.
  - Management replies carry the instance in their source.
- **New `pkg/channel`**: `channel.Run(ctx, channel.Config)` replaces
  `module.Run` for channels. It defaults module_type to `channel` and holds
  `Connection` (formerly `module.Config.Connection`). `channel.WithConnection`
  replaces `lifecycle.WithConnection`, and `channel.RPCQueue(instance)` replaces
  `module.RPCQueue(instance)`.
- **`pkg/errors`**: `Error`, `New`, `Wrap`, `Code` and the shared codes are now
  module-core's (type alias). The channel codes stay here.
- **Removed** the deprecated `pkg/mgmtrpc` and `pkg/amqprpc`.
- Wire behaviour is unchanged: the register payload, `logos.channel.rpc`
  routing and the rpc_queue name stay the same.

## v2.2.0

- **Minion connection schema**: `module.Config.Connection` (validated by `Run`)
  and `lifecycle.WithConnection` declare a `protocol.ConnectionSchema` in
  `module.register` under `connection`.
- Depends on protocol v0.4.0.
- **`string_map` fields** reach management callbacks as `map[string]string`.

## v2.1.0

- **Module management** (`pkg/mgmt`): `Server` built from a
  `protocol.ManagementManifest` (validated at construction) that serves
  `mgmt.config.apply` (stale revisions ignored, absent keys revert to the
  property default, invalid values rejected per key while keeping the previous
  value, changed restart-mode values reported as restart-required),
  `mgmt.action.invoke` (param validation, `timeout_seconds` bound, default 30s,
  dedupe on `invocation_id`) and `mgmt.state.get` (secrets redacted).
  `AMQPConsumer` serves it on the module's `rpc_queue` (exclusive, auto-delete,
  bound to `logos.channel.rpc` with key = instance).
- **Lifecycle** `WithManagement(s)`: `module.register` declares `management`
  and `applied_revision` and applies `config.management` from every register
  ack; `module.heartbeat` sends `applied_revision` and merges status values into
  `metrics`. `BootstrapConfig.Management` holds the apply result. `Run` now
  adopts a changed heartbeat interval on re-register.
- **Module session** (`pkg/module`): `Run(ctx, Config)` keeps an instance
  registered across broker outages — connects, serves `Config.Management` on
  the rpc_queue before registering, heartbeats, deregisters on shutdown, and
  reconnects with exponential backoff (1s → 30s). Session events go to `Config.Logger` (slog; failures at warn). `RPCQueue(instance)` gives
  the conventional `logos.channel.rpc.<instance>`.
- **Live log streaming** (`pkg/logstream`): `Hub` with a ring buffer
  (backlog; keeps whatever the logger produced), leased streams (`mgmt.logs.start` renews, `mgmt.logs.stop`,
  lease expiry), per-stream level filter and rate limit (drops counted),
  batches published to `logos.module.logs`. `Hub.Handler` wraps a
  `slog.Handler`. `mgmt.Server.ServeLogs` dispatches the RPCs and declares the
  `logs` capability; `module.Config.Logs` wires it per broker session.
- **Logging** (`pkg/logging`): `New` builds a module's slog logger in `json`
  (default) or `text`, teed into a `logstream.Hub`; `Headers` logs all HTTP
  headers as a `headers` group.
- **Lifecycle:** `StatusDraining` is deprecated. Heartbeat health is only
  `healthy` / `degraded`; module-specific states such as an admin pause belong
  in the module's management status values.
- Deprecated `pkg/amqprpc` and `pkg/mgmtrpc` in favor of `pkg/mgmt`.

## v2.0.0

- **BREAKING: module path is now `github.com/logoscore/logos-golang-channel-core/v2`.**
  Update imports from `.../logos-golang-channel-core/pkg/...` to
  `.../logos-golang-channel-core/v2/pkg/...`.
- **Module lifecycle client** (`pkg/lifecycle`): module-side client for the
  registration/liveness control-plane contract (`module.register` /
  `module.heartbeat` / `module.deregister`). Provides `Client` with
  `Register`/`Heartbeat`/`Deregister` plus a `Run` loop (register → heartbeat on
  the core-provided interval → graceful deregister on shutdown, with
  re-register on `unknown_instance`/`config_changed`). Transport-agnostic via the
  `Publisher` interface, with a RabbitMQ `AMQPPublisher` (publishes to
  `logos.core.rpc`, reads replies over direct reply-to). Implements
  contracts/module-lifecycle.md and ADR-0003.
- **BREAKING: adopt protocol v0.2.x.** Bumped `logos-golang-protocol` to
  `v0.2.1`. Canonical message types renamed `InboundAgentMessage` →
  `InboundMinionMessage` and `OutboundAgentMessage` → `OutboundMinionMessage`
  (agent → minion terminology); `OutboundMinionMessage` no longer carries a
  `source`. This changes the `runtime.SyncClient` / `ActionHandlerFunc`
  signatures. Lifecycle uses the new control-plane envelope helpers
  (`Envelope`, `ReplyEnvelope`, `NewReply`, `NewErrorReply`, `NewULID`, ...).

## v0.3.0

- Switched profile parsing to `yaml.v3` for robust YAML handling.
- Added profile set validation rules:
  - exactly one enabled `default_fallback`
  - baseline overlap detection for enabled `mapping.profile_id`
- Added tests for profile set validation.

## v0.2.0

- Added matcher resolution contract:
  - `Resolve(...)` + `MatchSource`
  - typed errors for ambiguous/not-found outcomes
- Added profile-aware runtime entrypoint: `HandleWithProfile(...)`.
- Added matcher/runtime tests for new profile-aware flow.

## v0.1.0

- Initial channel-core scaffold:
  - runtime interfaces and sync path
  - profile model/parsing/validation baseline
  - matcher/syncclient/mgmtrpc skeletons

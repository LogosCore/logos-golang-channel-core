// Package distribution is a channel's side of file distribution (docs:
// contracts/file-distribution/): handing out the files operators keep in an
// operation, by their distribution strategies. A Distributor declares the
// params the channel's strategies take, holds the strategies the instance
// serves as core tells it (distribution.sync and distribution.update, served
// on its rpc_queue), each by its id and params alone, and asks core for a
// strategy's file (distribution.fetch), which core grants with a link to it,
// taking one download off, or refuses. What decides a download (on or off,
// the end, the downloads left) stays with core: a strategy the Distributor
// holds is one that serves.
//
// channel.Run takes a Distributor as Config.Distribution: it declares the
// schema at registration, serves the two operations, and lets the
// Distributor call core through the session's CoreClient.
package distribution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	coreerrors "github.com/logoscore/logos-golang-channel-core/v3/pkg/errors"
	"github.com/logoscore/logos-golang-module-core/pkg/coretls"
	"github.com/logoscore/logos-golang-module-core/pkg/lifecycle"
	"github.com/logoscore/logos-golang-module-core/pkg/mgmt"
	"github.com/logoscore/logos-golang-protocol/protocol"
)

// Options configure a Distributor.
type Options struct {
	// CoreURL is core's base URL, http(s)://host[:port], as the sync call's
	// (LOGOS_CORE_BASE_URL): a grant's link is a path on it. Required.
	CoreURL string
	// HTTPClient downloads the files core grants. It needs no timeout of its
	// own: a download is bounded by its context. Defaults to module-core's
	// coretls.Client: core's TLS trust from the environment.
	HTTPClient *http.Client
	// OnChange, when set, is told after each sync and update core sends what
	// it changed, once the set holds it. It runs in the call's handler, which
	// core waits for: keep it quick (core counts a call unanswered in 10
	// seconds failed, and syncs again).
	OnChange func(Change)
}

// Change is what a sync or an update changed in the set.
type Change struct {
	// Sync: core sent the whole set, which replaced what was held.
	Sync bool
	// Changed are the strategies now held as core sent them, by id: all of a
	// sync's, all of an update's (each came to serve, or its params changed).
	Changed []string
	// Removed are the strategies no longer held: an update's removed ones
	// that were held, those a sync left out.
	Removed []string
}

// Distributor holds a channel instance's strategies and fetches their files.
// It is safe for concurrent use.
type Distributor struct {
	schema   protocol.DistributionSchema
	coreURL  string
	http     *http.Client
	onChange func(Change)
	core     atomic.Pointer[lifecycle.CoreClient]

	mu         sync.RWMutex
	strategies map[string]protocol.DistributionStrategy
	synced     bool
}

// New makes a Distributor of schema, the params the channel's strategies
// take (protocol.ValidateDistributionSchema).
func New(schema protocol.DistributionSchema, opts Options) (*Distributor, error) {
	if err := protocol.ValidateDistributionSchema(schema); err != nil {
		return nil, fmt.Errorf("distribution: invalid schema: %w", err)
	}
	u, err := url.Parse(opts.CoreURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("distribution: CoreURL must be core's base URL, http(s)://host[:port]: a grant's link is a path on it")
	}
	if opts.HTTPClient == nil {
		hc, err := coretls.Client()
		if err != nil {
			return nil, fmt.Errorf("distribution: core TLS settings: %w", err)
		}
		opts.HTTPClient = hc
	}
	return &Distributor{
		schema:     schema,
		coreURL:    strings.TrimRight(opts.CoreURL, "/"),
		http:       opts.HTTPClient,
		onChange:   opts.OnChange,
		strategies: map[string]protocol.DistributionStrategy{},
	}, nil
}

// Schema is the declaration the Distributor was made with.
func (d *Distributor) Schema() protocol.DistributionSchema { return d.schema }

// Attach makes Fetch and Ask call core through c. channel.Run attaches its
// session's CoreClient; a channel that drives module.Run itself attaches its
// Config.Core, and serves Handlers.
func (d *Distributor) Attach(c *lifecycle.CoreClient) { d.core.Store(c) }

// Handlers are the operations core sends the instance, by envelope type, for
// module.Config.Handlers.
func (d *Distributor) Handlers() map[string]mgmt.HandlerFunc {
	return map[string]mgmt.HandlerFunc{
		protocol.TypeDistributionSync:   d.handleSync,
		protocol.TypeDistributionUpdate: d.handleUpdate,
	}
}

// Strategies are the strategies the instance serves now, by id.
func (d *Distributor) Strategies() []protocol.DistributionStrategy {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]protocol.DistributionStrategy, 0, len(d.strategies))
	for _, id := range slices.Sorted(maps.Keys(d.strategies)) {
		out = append(out, d.strategies[id])
	}
	return out
}

// Strategy is one strategy the instance serves; false when it holds none of
// that id: one that never served, or stopped (core says no more).
func (d *Distributor) Strategy(id string) (protocol.DistributionStrategy, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	s, ok := d.strategies[id]
	return s, ok
}

// Synced reports whether core has sent the whole set since the Distributor
// was made: before, what it holds is what updates brought alone (core syncs
// an instance right after it registers).
func (d *Distributor) Synced() bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.synced
}

// invalid is a payload refused, as core reads it: validation_failed.
func invalid(op string, err error) error {
	return coreerrors.New(protocol.CodeValidationFailed, op+": "+err.Error())
}

func (d *Distributor) handleSync(_ context.Context, payload json.RawMessage) (any, error) {
	var req protocol.DistributionSyncRequest
	if err := json.Unmarshal(payload, &req); err != nil {
		return nil, invalid(protocol.TypeDistributionSync, err)
	}
	if err := req.Validate(); err != nil {
		return nil, invalid(protocol.TypeDistributionSync, err)
	}
	next := make(map[string]protocol.DistributionStrategy, len(req.Strategies))
	ch := Change{Sync: true, Changed: make([]string, 0, len(req.Strategies))}
	for _, s := range req.Strategies {
		next[s.StrategyID] = s
		ch.Changed = append(ch.Changed, s.StrategyID)
	}
	d.mu.Lock()
	for id := range d.strategies {
		if _, ok := next[id]; !ok {
			ch.Removed = append(ch.Removed, id)
		}
	}
	d.strategies, d.synced = next, true
	d.mu.Unlock()
	d.changed(ch)
	return struct{}{}, nil
}

func (d *Distributor) handleUpdate(_ context.Context, payload json.RawMessage) (any, error) {
	var req protocol.DistributionUpdateRequest
	if err := json.Unmarshal(payload, &req); err != nil {
		return nil, invalid(protocol.TypeDistributionUpdate, err)
	}
	if err := req.Validate(); err != nil {
		return nil, invalid(protocol.TypeDistributionUpdate, err)
	}
	// Core makes one call at a time to an instance: each update applies as
	// it comes, each strategy whole.
	var ch Change
	d.mu.Lock()
	for _, s := range req.Strategies {
		d.strategies[s.StrategyID] = s
		ch.Changed = append(ch.Changed, s.StrategyID)
	}
	for _, id := range req.Removed {
		if _, ok := d.strategies[id]; ok {
			delete(d.strategies, id)
			ch.Removed = append(ch.Removed, id)
		}
	}
	d.mu.Unlock()
	d.changed(ch)
	return struct{}{}, nil
}

func (d *Distributor) changed(ch Change) {
	if d.onChange != nil {
		slices.Sort(ch.Changed)
		slices.Sort(ch.Removed)
		d.onChange(ch)
	}
}

// Refusal is core refusing a fetch: Code is protocol.CodeNotFound (the
// instance has no strategy of that id that serves: it never had one, or the
// strategy stopped; core does not say which), protocol.CodeUnknownInstance
// (the instance is not registered) or protocol.CodeValidationFailed. A
// refusal changes nothing in the set: a strategy that stopped leaves it by
// core's update.
type Refusal struct {
	Code    string
	Message string
}

func (r *Refusal) Error() string { return "core refused the file: " + r.Code + ": " + r.Message }

// refusals are the codes a fetch is refused with; any other error is the
// call's (core not answering, the session between connections).
var refusals = []string{protocol.CodeNotFound, protocol.CodeUnknownInstance, protocol.CodeValidationFailed}

// Ask asks core for strategy id's file for to, who it is for
// (distribution.fetch; core records it with the fetch, cut down to the
// protocol's limits: DistributionRecipient.Fit; a zero one says nothing):
// granted, the file and a link to it (Open); refused, a *Refusal. A grant is
// a download, followed or not. It fails with lifecycle.ErrNotConnected
// between sessions, and before Attach.
func (d *Distributor) Ask(ctx context.Context, id string, to protocol.DistributionRecipient) (protocol.DistributionFetchReply, error) {
	req := protocol.DistributionFetchRequest{StrategyID: id}
	if fit := to.Fit(); fit.Address != "" || len(fit.Details) > 0 {
		req.Recipient = &fit
	}
	if err := req.Validate(); err != nil {
		return protocol.DistributionFetchReply{}, fmt.Errorf("distribution: %w", err)
	}
	core := d.core.Load()
	if core == nil {
		return protocol.DistributionFetchReply{}, lifecycle.ErrNotConnected
	}
	var grant protocol.DistributionFetchReply
	if err := core.Call(ctx, protocol.TypeDistributionFetch, req, &grant); err != nil {
		var ce *coreerrors.Error
		if errors.As(err, &ce) && slices.Contains(refusals, ce.Code) {
			return protocol.DistributionFetchReply{}, &Refusal{Code: ce.Code, Message: ce.Message}
		}
		return protocol.DistributionFetchReply{}, err
	}
	if err := grant.Validate(); err != nil {
		return protocol.DistributionFetchReply{}, fmt.Errorf("distribution: core's grant: %w", err)
	}
	return grant, nil
}

// Link is where grant's link leads: a path on core's address, or an
// absolute URL as it is.
func (d *Distributor) Link(grant protocol.DistributionFetchReply) string {
	if strings.HasPrefix(grant.URL, "/") {
		return d.coreURL + grant.URL
	}
	return grant.URL
}

// Open downloads grant's file: its Body, which the caller closes, fails at
// its end when what came is not the file (its size, its SHA-256), so a
// channel copying it on sees the error before it finishes. A channel that
// needs ranges GETs Link(grant) itself.
func (d *Distributor) Open(ctx context.Context, grant protocol.DistributionFetchReply) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.Link(grant), nil)
	if err != nil {
		return nil, fmt.Errorf("distribution: %w", err)
	}
	resp, err := d.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("distribution: download %s: %w", grant.File.Name, err)
	}
	if resp.StatusCode != http.StatusOK {
		// Nothing of the file came: closing it says nothing more.
		_ = resp.Body.Close()
		return nil, fmt.Errorf("distribution: download %s: core answered %s", grant.File.Name, resp.Status)
	}
	return &checkedBody{body: resp.Body, h: sha256.New(), size: grant.File.Size, sha: grant.File.SHA256}, nil
}

// Download is a granted file being downloaded.
type Download struct {
	// Grant is core's: the file and its link.
	Grant protocol.DistributionFetchReply
	// Body streams the file (Open); the caller closes it.
	Body io.ReadCloser
}

// Fetch asks core for strategy id's file for to and, granted, opens it
// (Ask, then Open). A refusal is a *Refusal. A grant whose download fails is
// still a download taken.
func (d *Distributor) Fetch(ctx context.Context, id string, to protocol.DistributionRecipient) (*Download, error) {
	grant, err := d.Ask(ctx, id, to)
	if err != nil {
		return nil, err
	}
	body, err := d.Open(ctx, grant)
	if err != nil {
		return nil, err
	}
	return &Download{Grant: grant, Body: body}, nil
}

// checkedBody is a file's body that fails at its end when it is not the
// file: more or fewer bytes than its size, or another SHA-256.
type checkedBody struct {
	body io.ReadCloser
	h    hash.Hash
	n    int64
	size int64
	sha  string
}

func (b *checkedBody) Read(p []byte) (int, error) {
	n, err := b.body.Read(p)
	b.h.Write(p[:n])
	b.n += int64(n)
	if b.n > b.size {
		return n, fmt.Errorf("distribution: core sent more than the file's %d bytes", b.size)
	}
	if errors.Is(err, io.EOF) {
		if b.n != b.size {
			return n, fmt.Errorf("distribution: core sent %d bytes of the file's %d", b.n, b.size)
		}
		if got := hex.EncodeToString(b.h.Sum(nil)); got != b.sha {
			return n, fmt.Errorf("distribution: what core sent has SHA-256 %s, the file's is %s", got, b.sha)
		}
	}
	return n, err
}

func (b *checkedBody) Close() error { return b.body.Close() }

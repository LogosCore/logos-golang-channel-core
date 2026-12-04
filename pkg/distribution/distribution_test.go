package distribution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	coreerrors "github.com/logoscore/logos-golang-channel-core/v3/pkg/errors"
	"github.com/logoscore/logos-golang-module-core/pkg/lifecycle"
	"github.com/logoscore/logos-golang-protocol/protocol"
)

var schema = protocol.DistributionSchema{
	Fields:  []protocol.FieldSpec{{Key: "path", Num: 1, Type: protocol.FieldString, Required: true}},
	Summary: []string{"path"},
}

const (
	idA = "3b241101-e2bb-4255-8caf-4136c566a962"
	idB = "7c9e6679-7425-40de-944b-e07fc1f90ae7"
	idC = "16fd2706-8baf-433b-82eb-8c7fada847da"
)

var fileBytes = []byte("the file's bytes")

// theFile is what core's grants serve.
func theFile() protocol.DistributedFile {
	sum := sha256.Sum256(fileBytes)
	return protocol.DistributedFile{Name: "setup.exe", Size: int64(len(fileBytes)), SHA256: hex.EncodeToString(sum[:]), ContentType: "application/octet-stream"}
}

// strategy is one that serves at path, as core sends it.
func strategy(id, path string) protocol.DistributionStrategy {
	return protocol.DistributionStrategy{StrategyID: id, Params: map[string]any{"path": path}}
}

func newDistributor(t *testing.T, opts Options) *Distributor {
	t.Helper()
	if opts.CoreURL == "" {
		opts.CoreURL = "http://core.test:8080"
	}
	if opts.HTTPClient == nil {
		opts.HTTPClient = http.DefaultClient
	}
	d, err := New(schema, opts)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// call serves one operation as the rpc_queue would: its handler, its
// payload as JSON.
func call(t *testing.T, d *Distributor, typ string, payload any) error {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	_, err = d.Handlers()[typ](context.Background(), raw)
	return err
}

func ids(ss []protocol.DistributionStrategy) []string {
	out := []string{}
	for _, s := range ss {
		out = append(out, s.StrategyID)
	}
	return out
}

func pathOf(d *Distributor, id string) any {
	s, ok := d.Strategy(id)
	if !ok {
		return nil
	}
	return s.Params["path"]
}

func TestNewRefuses(t *testing.T) {
	if _, err := New(protocol.DistributionSchema{Fields: []protocol.FieldSpec{{Key: "path", Type: protocol.FieldString}}},
		Options{CoreURL: "http://core.test"}); err == nil || !strings.Contains(err.Error(), "num") {
		t.Errorf("an invalid schema: %v", err)
	}
	for _, u := range []string{"", "core.test:8080", "ftp://core.test", "http://"} {
		if _, err := New(schema, Options{CoreURL: u, HTTPClient: http.DefaultClient}); err == nil {
			t.Errorf("core URL %q: no error", u)
		}
	}
}

func TestSyncAndUpdate(t *testing.T) {
	var changes []Change
	d := newDistributor(t, Options{OnChange: func(c Change) { changes = append(changes, c) }})
	if d.Synced() || len(d.Strategies()) != 0 {
		t.Fatal("a new Distributor holds something")
	}

	// An update before the first sync is taken: core's calls are in order.
	if err := call(t, d, protocol.TypeDistributionUpdate, protocol.DistributionUpdateRequest{
		Strategies: []protocol.DistributionStrategy{strategy(idC, "/c")},
	}); err != nil {
		t.Fatal(err)
	}
	if d.Synced() || pathOf(d, idC) != "/c" {
		t.Fatalf("before a sync: synced %v, %v", d.Synced(), d.Strategies())
	}
	// A sync replaces the set: what it leaves out goes.
	if err := call(t, d, protocol.TypeDistributionSync, protocol.DistributionSyncRequest{
		Strategies: []protocol.DistributionStrategy{strategy(idB, "/b"), strategy(idA, "/a")},
	}); err != nil {
		t.Fatal(err)
	}
	if !d.Synced() || !reflect.DeepEqual(ids(d.Strategies()), []string{idA, idB}) {
		t.Fatalf("after the sync: synced %v, %v", d.Synced(), ids(d.Strategies()))
	}
	want := Change{Sync: true, Changed: []string{idA, idB}, Removed: []string{idC}}
	if len(changes) != 2 || !reflect.DeepEqual(changes[1], want) {
		t.Fatalf("the sync's change: %+v", changes)
	}

	// An update's strategy replaces the one held, whole; a removal of one
	// not held is not reported.
	if err := call(t, d, protocol.TypeDistributionUpdate, protocol.DistributionUpdateRequest{
		Strategies: []protocol.DistributionStrategy{{StrategyID: idA, Params: map[string]any{"path": "/a2"}}},
		Removed:    []string{idC},
	}); err != nil {
		t.Fatal(err)
	}
	if pathOf(d, idA) != "/a2" || pathOf(d, idB) != "/b" {
		t.Errorf("after the update: %v", d.Strategies())
	}
	if got := changes[2]; !reflect.DeepEqual(got, Change{Changed: []string{idA}}) {
		t.Errorf("the update's change: %+v", got)
	}
	// A strategy that stopped goes; one that came to serve is held.
	if err := call(t, d, protocol.TypeDistributionUpdate, protocol.DistributionUpdateRequest{
		Strategies: []protocol.DistributionStrategy{strategy(idC, "/c")}, Removed: []string{idB},
	}); err != nil {
		t.Fatal(err)
	}
	if _, ok := d.Strategy(idB); ok || pathOf(d, idC) != "/c" || !reflect.DeepEqual(changes[3], Change{Changed: []string{idC}, Removed: []string{idB}}) {
		t.Errorf("a removal and a strategy come: %v, %+v", d.Strategies(), changes[3])
	}
	// A sync of nothing: no strategy serves.
	if err := call(t, d, protocol.TypeDistributionSync, protocol.DistributionSyncRequest{}); err != nil {
		t.Fatal(err)
	}
	if len(d.Strategies()) != 0 || !reflect.DeepEqual(changes[4], Change{Sync: true, Changed: []string{}, Removed: []string{idC, idA}}) {
		t.Errorf("an empty sync: %v, %+v", d.Strategies(), changes[4])
	}
}

func TestHandlersRefuseWhatTheyCannotRead(t *testing.T) {
	d := newDistributor(t, Options{})
	for typ, h := range d.Handlers() {
		for _, raw := range []string{`{`, `{"strategies":[{"strategy_id":"x"}]}`} {
			if _, err := h(context.Background(), json.RawMessage(raw)); coreerrors.Code(err) != protocol.CodeValidationFailed {
				t.Errorf("%s of %s: %v", typ, raw, err)
			}
		}
	}
	if err := call(t, d, protocol.TypeDistributionUpdate, protocol.DistributionUpdateRequest{}); coreerrors.Code(err) != protocol.CodeValidationFailed {
		t.Errorf("an update of nothing: %v", err)
	}
	if d.Synced() || len(d.Strategies()) != 0 {
		t.Error("a refused call changed the set")
	}
}

// fakeCore answers distribution.fetch as core would: answer says how.
type fakeCore struct {
	t      *testing.T
	answer func(req protocol.DistributionFetchRequest) (protocol.DistributionFetchReply, string)
	source protocol.Source
}

func (c *fakeCore) Call(_ context.Context, req protocol.Envelope) (protocol.ReplyEnvelope, error) {
	if req.Type != protocol.TypeDistributionFetch {
		c.t.Fatalf("called %s", req.Type)
	}
	c.source = req.Source
	var p protocol.DistributionFetchRequest
	if err := json.Unmarshal(req.Payload, &p); err != nil {
		c.t.Fatal(err)
	}
	grant, code := c.answer(p)
	if code != "" {
		return protocol.NewErrorReply(req, protocol.Source{Service: protocol.ServiceCore}, code, "refused: "+code), nil
	}
	return protocol.NewReply(req, protocol.Source{Service: protocol.ServiceCore}, grant)
}

func TestFetch(t *testing.T) {
	body := fileBytes
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/channel/distribution/"+idA+"/"+idC || r.URL.Query().Get("sig") != "s" {
			http.Error(w, "not signed", http.StatusForbidden)
			return
		}
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	d := newDistributor(t, Options{CoreURL: srv.URL + "/"})
	if _, err := d.Fetch(context.Background(), idA, protocol.DistributionRecipient{}); !errors.Is(err, lifecycle.ErrNotConnected) {
		t.Fatalf("before Attach: %v", err)
	}
	link := "/api/channel/distribution/" + idA + "/" + idC + "?expires=1&sig=s"
	refuse := ""
	var asked string
	var recipient *protocol.DistributionRecipient
	core := &fakeCore{t: t, answer: func(req protocol.DistributionFetchRequest) (protocol.DistributionFetchReply, string) {
		asked, recipient = req.StrategyID, req.Recipient
		if refuse != "" {
			return protocol.DistributionFetchReply{}, refuse
		}
		return protocol.DistributionFetchReply{File: theFile(), URL: link, ExpiresAt: time.Now().Add(10 * time.Minute)}, ""
	}}
	client := lifecycle.NewCoreClient()
	client.Attach(core, protocol.Source{Service: protocol.ServiceChannel, Instance: "dist-1"})
	d.Attach(client)

	// Who it is for goes with the fetch, cut down to the protocol's limits.
	dl, err := d.Fetch(context.Background(), idA, protocol.DistributionRecipient{Address: "2001:DB8::1",
		Details: map[string]any{"uri": "/x", "": "dropped", "headers": map[string]any{"long": strings.Repeat("v", protocol.MaxLogValueBytes+5)}}})
	if err != nil {
		t.Fatal(err)
	}
	long, _ := recipient.Details["headers"].(map[string]any)["long"].(string)
	if recipient == nil || recipient.Address != "2001:db8::1" || len(recipient.Details) != 2 || recipient.Details["uri"] != "/x" ||
		len(long) != protocol.MaxLogValueBytes {
		t.Fatalf("recipient sent: %+v", recipient)
	}
	got, err := io.ReadAll(dl.Body)
	_ = dl.Body.Close()
	if err != nil || string(got) != string(fileBytes) || dl.Grant.File != theFile() || asked != idA || core.source.Instance != "dist-1" {
		t.Fatalf("the download: %q, %v, %+v, asked %s from %+v", got, err, dl.Grant, asked, core.source)
	}
	if want := srv.URL + link; d.Link(dl.Grant) != want {
		t.Errorf("Link = %s, want %s", d.Link(dl.Grant), want)
	}

	// What is not the file fails at its end.
	for name, b := range map[string][]byte{
		"fewer bytes": fileBytes[:3],
		"more bytes":  append([]byte("x"), fileBytes...),
		"other bytes": []byte(strings.ToUpper(string(fileBytes))),
	} {
		body = b
		dl, err := d.Fetch(context.Background(), idA, protocol.DistributionRecipient{})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, err := io.ReadAll(dl.Body); err == nil {
			t.Errorf("%s: read without an error", name)
		}
		_ = dl.Body.Close()
	}
	body = fileBytes

	// A link core does not serve.
	link = "/api/channel/distribution/" + idA + "/" + idC + "?expires=1&sig=other"
	if _, err := d.Fetch(context.Background(), idA, protocol.DistributionRecipient{}); err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("a refused link: %v", err)
	}
	// A zero recipient says nothing: none is sent.
	if recipient != nil {
		t.Errorf("a zero recipient sent as %+v", recipient)
	}

	// Core's refusals; they change nothing held.
	if err := call(t, d, protocol.TypeDistributionSync, protocol.DistributionSyncRequest{
		Strategies: []protocol.DistributionStrategy{strategy(idA, "/a")},
	}); err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{protocol.CodeNotFound, protocol.CodeUnknownInstance, protocol.CodeValidationFailed} {
		refuse = code
		_, err := d.Fetch(context.Background(), idA, protocol.DistributionRecipient{})
		var r *Refusal
		if !errors.As(err, &r) || r.Code != code {
			t.Errorf("refused %s: %v", code, err)
		}
	}
	if pathOf(d, idA) != "/a" {
		t.Error("a refusal changed the set")
	}
	refuse = protocol.CodeInternalError
	if _, err := d.Fetch(context.Background(), idA, protocol.DistributionRecipient{}); err == nil || errors.As(err, new(*Refusal)) {
		t.Errorf("an internal error is no refusal: %v", err)
	}
	refuse = ""

	// A grant that does not read.
	core.answer = func(protocol.DistributionFetchRequest) (protocol.DistributionFetchReply, string) {
		return protocol.DistributionFetchReply{URL: link, ExpiresAt: time.Now()}, ""
	}
	if _, err := d.Ask(context.Background(), idA, protocol.DistributionRecipient{}); err == nil || !strings.Contains(err.Error(), "file") {
		t.Errorf("a grant with no file: %v", err)
	}
	if _, err := d.Ask(context.Background(), "x", protocol.DistributionRecipient{}); err == nil {
		t.Error("an id that is not one: no error")
	}
}

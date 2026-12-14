package service

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// AD1 diagnostic recorder installed by these tests only; production never
// sets the sink/observer fields.
type exposureProbeRecorder struct {
	mu        sync.Mutex
	sink      []exposureAdmissionRejection
	sinkHeld  []bool
	observers []projectionOwner
	obsHeld   []bool
	gateHeld  *atomic.Bool
}

func (r *exposureProbeRecorder) install(surface *ToolSurface) {
	surface.testExposureAdmissionSink = func(rec exposureAdmissionRejection) {
		held := r.gateHeld != nil && r.gateHeld.Load()
		r.mu.Lock()
		r.sink = append(r.sink, rec)
		r.sinkHeld = append(r.sinkHeld, held)
		r.mu.Unlock()
	}
	surface.testAfterExposureAdmission = func(owner projectionOwner) {
		held := r.gateHeld != nil && r.gateHeld.Load()
		r.mu.Lock()
		r.observers = append(r.observers, owner)
		r.obsHeld = append(r.obsHeld, held)
		r.mu.Unlock()
	}
}

func (r *exposureProbeRecorder) reset() {
	r.mu.Lock()
	r.sink, r.sinkHeld, r.observers, r.obsHeld = nil, nil, nil, nil
	r.mu.Unlock()
}

func (r *exposureProbeRecorder) snapshot() ([]exposureAdmissionRejection, []bool, []projectionOwner, []bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]exposureAdmissionRejection(nil), r.sink...),
		append([]bool(nil), r.sinkHeld...),
		append([]projectionOwner(nil), r.observers...),
		append([]bool(nil), r.obsHeld...)
}

func requireSinkRecord(t *testing.T, rec *exposureProbeRecorder, class, site string, sdkPresent bool, count int, valid, live bool) exposureAdmissionRejection {
	t.Helper()
	sink, _, _, _ := rec.snapshot()
	if len(sink) != 1 {
		t.Fatalf("sink records = %d (%+v), want exactly 1 {%s %s}", len(sink), sink, class, site)
	}
	got := sink[0]
	want := exposureAdmissionRejection{Class: class, Site: site, SDKIDPresent: sdkPresent, EpochCount: count, EpochValid: valid, LiveAtLookup: live}
	if got != want {
		// RequestID is server-owned and may be set; compare identity fields.
		g := got
		g.RequestID = ""
		if g != want {
			t.Fatalf("sink record = %+v, want %+v (full %+v)", g, want, got)
		}
	}
	return got
}

func requireRPCCode(t *testing.T, err error, code int) {
	t.Helper()
	rpcErr, ok := err.(*jsonrpc.Error)
	if !ok {
		t.Fatalf("error = %T %v, want *jsonrpc.Error code %d", err, err, code)
	}
	if int(rpcErr.Code) != code {
		t.Fatalf("rpc code = %d, want %d (%v)", rpcErr.Code, code, rpcErr)
	}
}

func TestProgressiveExposureAdmissionControls(t *testing.T) {
	// Row 1 (synthetic, test-only): nil request.
	{
		surface := progressiveToolSurface(t, NewRuntime(), NewMCPServer())
		rec := &exposureProbeRecorder{}
		rec.install(surface)
		t.Cleanup(func() { surface.testExposureAdmissionSink = nil; surface.testAfterExposureAdmission = nil })
		_, err := surface.admitExposureRequest(nil)
		requireRPCCode(t, err, jsonrpc.CodeInvalidRequest)
		requireSinkRecord(t, rec, exposureClassOther, exposureSiteAdmissionNil, false, 0, false, false)
		if _, _, obs, _ := rec.snapshot(); len(obs) != 0 {
			t.Fatalf("nil-request observer records = %d, want 0", len(obs))
		}
	}
	// Row 2: publisher-nil (empty SDK ID, nil publisher projection).
	{
		surface := progressiveToolSurface(t, NewRuntime(), NewMCPServer())
		rec := &exposureProbeRecorder{}
		rec.install(surface)
		t.Cleanup(func() { surface.testExposureAdmissionSink = nil; surface.testAfterExposureAdmission = nil })
		_, err := surface.admitExposureRequest(&mcp.ListToolsRequest{})
		requireRPCCode(t, err, jsonrpc.CodeInternalError)
		requireSinkRecord(t, rec, exposureClassOther, exposureSitePublisherUnavailable, false, 0, false, false)
		if _, _, publisherObs, _ := rec.snapshot(); len(publisherObs) != 0 {
			t.Fatalf("publisher-nil observer records = %d, want 0", len(publisherObs))
		}
	}

	harness := newProgressiveSessionHarness(t)
	sessionID := harness.initialize(t)
	otherSessionID := harness.initialize(t)
	owner := harness.owner(t, sessionID)
	otherOwner := harness.owner(t, otherSessionID)
	rec := &exposureProbeRecorder{}
	rec.install(harness.surface)
	t.Cleanup(func() {
		harness.surface.testExposureAdmissionSink = nil
		harness.surface.testAfterExposureAdmission = nil
	})

	mutateNext := func(fn func(*http.Request)) (restore func()) {
		orig := harness.inbound.next
		harness.inbound.next = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			clone := r.Clone(r.Context())
			clone.Header = r.Header.Clone()
			fn(clone)
			orig.ServeHTTP(w, clone)
		})
		return func() { harness.inbound.next = orig }
	}
	setEpoch := func(values ...string) func(*http.Request) {
		return func(r *http.Request) { r.Header[exposureEpochHeaderName] = values }
	}
	listWith := func(fn func(*http.Request)) progressiveHTTPResponse {
		restore := mutateNext(fn)
		defer restore()
		return harness.send(t, http.MethodPost, sessionID,
			`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`, nil)
	}
	wantInvalid := func(resp progressiveHTTPResponse) {
		if !strings.Contains(string(resp.body), "invalid exposure request") {
			t.Fatalf("body = %s, want invalid exposure request", resp.body)
		}
		if !strings.Contains(string(resp.body), "-32600") {
			t.Fatalf("body = %s, want -32600", resp.body)
		}
	}

	// Valid control: admitted-derived (success + exactly one observer for
	// the target tuple + no sink record).
	rec.reset()
	resp := listWith(func(*http.Request) {})
	if resp.StatusCode != http.StatusOK || strings.Contains(string(resp.body), "invalid exposure request") {
		t.Fatalf("valid tools/list status=%d body=%s", resp.StatusCode, resp.body)
	}
	if sink, _, obs, _ := rec.snapshot(); len(sink) != 0 || len(obs) != 1 || obs[0] != owner {
		t.Fatalf("valid control sink=%+v observers=%+v, want none + [%+v]", sink, obs, owner)
	}

	// Row 3: missing carrier.
	rec.reset()
	wantInvalid(listWith(func(r *http.Request) { r.Header.Del(exposureEpochHeaderName) }))
	requireSinkRecord(t, rec, exposureClassMissingCarrier, exposureSiteAdmissionEpoch, true, 0, false, false)

	// Row 4: invalid carrier (duplicate, then non-canonical).
	rec.reset()
	wantInvalid(listWith(setEpoch("7", "8")))
	requireSinkRecord(t, rec, exposureClassInvalidCarrier, exposureSiteAdmissionEpoch, true, 2, false, false)

	rec.reset()
	wantInvalid(listWith(setEpoch("007")))
	requireSinkRecord(t, rec, exposureClassInvalidCarrier, exposureSiteAdmissionEpoch, true, 1, false, false)

	rec.reset()
	wantInvalid(listWith(setEpoch("0")))
	requireSinkRecord(t, rec, exposureClassInvalidCarrier, exposureSiteAdmissionEpoch, true, 1, false, false)

	// Row 5 (stale-replay synthetic/control only): valid canonical epoch,
	// exact tuple not live.
	rec.reset()
	wantInvalid(listWith(setEpoch(strconv.FormatUint(owner.epoch+1, 10))))
	requireSinkRecord(t, rec, exposureClassTupleMismatch, exposureSiteAdmissionLiveLookup, true, 1, true, false)

	// Exact membership: epoch-1 and wrong-session tuples reject.
	if owner.epoch > 1 {
		rec.reset()
		wantInvalid(listWith(setEpoch(strconv.FormatUint(owner.epoch-1, 10))))
		requireSinkRecord(t, rec, exposureClassTupleMismatch, exposureSiteAdmissionLiveLookup, true, 1, true, false)
	}
	rec.reset()
	wantInvalid(listWith(func(r *http.Request) {
		r.Header.Set(sessionIDHeader, otherSessionID)
		r.Header.Set(exposureEpochHeaderName, strconv.FormatUint(owner.epoch, 10))
	}))
	requireSinkRecord(t, rec, exposureClassTupleMismatch, exposureSiteAdmissionLiveLookup, true, 1, true, false)
	_ = otherOwner
	{
		coord := harness.surface.projectionCoordinator()
		coord.barrier.Lock()
		_, wrongKind := coord.liveOwners[projectionOwner{kind: projectionPublisher, sessionID: sessionID, epoch: owner.epoch}]
		coord.barrier.Unlock()
		if wrongKind {
			t.Fatal("wrong-kind tuple unexpectedly live")
		}
	}

	// Row 8: admitted direct tool absent from the owner projection.
	{
		// Seed the union with a binding exposed only to the other owner.
		_ = harness.send(t, http.MethodPost, otherSessionID,
			`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`, nil)
		bindings := harness.assembly.Catalog().Bindings()
		if len(bindings) == 0 {
			t.Fatal("session assembly has no tool binding to seed union")
		}
		target := logicalToolTarget{serverID: bindings[0].ServerID, rawName: bindings[0].RawName}
		harness.addInterest(otherOwner, target)
		if err := harness.surface.publishOwnerProjection(otherOwner, harness.assembly); err != nil {
			t.Fatalf("publish other owner projection: %v", err)
		}
		proj := harness.projection(owner)
		if proj == nil {
			t.Fatal("owner projection nil after valid list")
		}
		coord := harness.surface.projectionCoordinator()
		coord.barrier.Lock()
		var names []string
		for name := range coord.union {
			if _, ok := proj.byName[name]; !ok {
				names = append(names, name)
			}
		}
		coord.barrier.Unlock()
		sort.Strings(names)
		if len(names) == 0 {
			t.Fatal("no union tool absent from owner projection for row-8 control")
		}
		rec.reset()
		restore := mutateNext(func(*http.Request) {})
		callResp := harness.send(t, http.MethodPost, sessionID,
			fmt.Sprintf(`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":%q,"arguments":{}}}`, names[0]), nil)
		restore()
		wantInvalid(callResp)
		requireSinkRecord(t, rec, exposureClassOther, exposureSiteMiddlewareDirectTool, true, 1, true, true)
		if _, _, obs, _ := rec.snapshot(); len(obs) != 1 || obs[0] != owner {
			t.Fatalf("row-8 observers = %+v, want admitted owner %+v", obs, owner)
		}
	}

	// Merged legacy 6+7: live hit, then ensure publish failure (generation
	// mismatch), one admission_ensure record with LiveAtLookup=true.
	{
		ensureSession := harness.initialize(t)
		ensureOwner := harness.owner(t, ensureSession)
		surface := harness.surface
		coord := surface.projectionCoordinator()
		origAssembly := harness.assembly
		surface.runtime.current.Store(&Assembly{generation: 2})
		coord.barrier.Lock()
		coord.acceptedKnown = true
		coord.acceptedGeneration = 1
		coord.barrier.Unlock()
		t.Cleanup(func() {
			surface.runtime.current.Store(origAssembly)
			coord.barrier.Lock()
			coord.acceptedKnown = true
			coord.acceptedGeneration = origAssembly.generation
			coord.barrier.Unlock()
		})
		rec.reset()
		resp := harness.send(t, http.MethodPost, ensureSession,
			`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`, nil)
		if !strings.Contains(string(resp.body), "exposure unavailable") {
			t.Fatalf("merged-ensure body = %s, want exposure unavailable", resp.body)
		}
		_ = ensureOwner
		requireSinkRecord(t, rec, exposureClassOwnerProjectionError, exposureSiteAdmissionEnsure, true, 1, true, true)
		if _, _, obs, _ := rec.snapshot(); len(obs) != 0 {
			t.Fatalf("merged-ensure observers = %d, want 0", len(obs))
		}
	}
}

func TestProgressiveExposureEpochSnapshotConsistency(t *testing.T) {
	cases := []struct {
		name      string
		header    http.Header
		wantEpoch uint64
		wantCount int
		wantValid bool
	}{
		{"nil-extra", nil, 0, 0, false},
		{"no-epoch-header", http.Header{}, 0, 0, false},
		{"canonical", http.Header{exposureEpochHeaderName: {"42"}}, 42, 1, true},
		{"case-insensitive", http.Header{"x-mcp-bridge-exposure-epoch": {"7"}}, 7, 1, true},
		{"duplicate-values", http.Header{exposureEpochHeaderName: {"7", "7"}}, 0, 2, false},
		{"duplicate-case-keys", http.Header{exposureEpochHeaderName: {"7"}, "X-MCP-BRIDGE-EXPOSURE-EPOCH": {"8"}}, 0, 2, false},
		{"zero", http.Header{exposureEpochHeaderName: {"0"}}, 0, 1, false},
		{"non-canonical-leading-zero", http.Header{exposureEpochHeaderName: {"007"}}, 0, 1, false},
		{"unparsable", http.Header{exposureEpochHeaderName: {"abc"}}, 0, 1, false},
		{"space-padded", http.Header{exposureEpochHeaderName: {" 42"}}, 0, 1, false},
		{"overflow", http.Header{exposureEpochHeaderName: {"18446744073709551616"}}, 0, 1, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := &mcp.ListToolsRequest{}
			if tc.header != nil {
				req.Extra = &mcp.RequestExtra{Header: tc.header}
			}
			epoch, count, valid := exposureEpochSnapshot(req)
			if epoch != tc.wantEpoch || count != tc.wantCount || valid != tc.wantValid {
				t.Fatalf("snapshot = (%d,%d,%t), want (%d,%d,%t)", epoch, count, valid, tc.wantEpoch, tc.wantCount, tc.wantValid)
			}
			wrappedEpoch, wrappedValid := requestExposureEpoch(req)
			if wrappedEpoch != epoch || wrappedValid != valid {
				t.Fatalf("wrapper = (%d,%t), snapshot = (%d,%t)", wrappedEpoch, wrappedValid, epoch, valid)
			}
		})
	}
	if epoch, count, valid := exposureEpochSnapshot(nil); epoch != 0 || count != 0 || valid {
		t.Fatalf("nil snapshot = (%d,%d,%t), want (0,0,false)", epoch, count, valid)
	}
}

// TestProgressiveExposureEarlyFollowUpAdmission is the single AD2 gated
// interleaving. Pre-fix it must RED with exactly one row-5 sink record;
// post-fix (Branch T) the identical choreography must GREEN via the
// success observer for the stamped tuple. Distinct BLOCKED exits are
// setup vs Branch-N non-reproduction vs inconclusive.
func TestProgressiveExposureEarlyFollowUpAdmission(t *testing.T) {
	harness := newProgressiveSessionHarness(t)
	gateHeld := &atomic.Bool{}
	rec := &exposureProbeRecorder{gateHeld: gateHeld}
	rec.install(harness.surface)

	// Capture the stamped tuple the follow-up delegates with (headers on
	// the clone reaching h.next), filtered to requests carrying the epoch.
	var stampedMu sync.Mutex
	var stampedSession string
	var stampedEpochVals []string
	origNext := harness.inbound.next
	harness.inbound.next = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if vals := r.Header.Values(exposureEpochHeaderName); len(vals) > 0 {
			stampedMu.Lock()
			stampedSession = r.Header.Get(sessionIDHeader)
			stampedEpochVals = append([]string(nil), vals...)
			stampedMu.Unlock()
		}
		origNext.ServeHTTP(w, r)
	})

	var blockBHits, bootHits atomic.Int32
	blockBHit := make(chan string, 1)
	blockBRelease := make(chan struct{})
	var blockBReleaseOnce sync.Once
	releaseBlockB := func() { blockBReleaseOnce.Do(func() { close(blockBRelease) }) }

	type bootHitInfo struct{ clientID, sdkID string }
	bootHit := make(chan bootHitInfo, 1)
	bootRelease := make(chan struct{})
	var bootReleaseOnce sync.Once
	releaseBoot := func() { bootReleaseOnce.Do(func() { close(bootRelease) }) }

	// Both gates disarm after their single pre-release hit: re-entries
	// (e.g. post-fix Block-B re-entry by the admitted follow-up) return
	// immediately and never block or re-hit.
	harness.inbound.testBlockBEnrollmentGate = func(issuedID string) {
		if blockBHits.Add(1) > 1 {
			return
		}
		gateHeld.Store(true)
		select {
		case blockBHit <- issuedID:
		default:
		}
		<-blockBRelease
	}
	harness.inbound.testBootstrapEnrollmentGate = func(clientSessionID, sdkSessionID string) {
		if bootHits.Add(1) > 1 {
			return
		}
		gateHeld.Store(true)
		select {
		case bootHit <- bootHitInfo{clientID: clientSessionID, sdkID: sdkSessionID}:
		default:
		}
		<-bootRelease
	}
	defer func() {
		releaseBlockB()
		releaseBoot()
		gateHeld.Store(false)
		harness.inbound.testBlockBEnrollmentGate = nil
		harness.inbound.testBootstrapEnrollmentGate = nil
		harness.inbound.next = origNext
		harness.surface.testExposureAdmissionSink = nil
		harness.surface.testAfterExposureAdmission = nil
	}()

	newAuthedReq := func(body string, sessionID string) (*http.Request, error) {
		req, err := http.NewRequest(http.MethodPost, harness.server.URL+"/mcp", strings.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+sessionTestToken)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if sessionID != "" {
			req.Header.Set(sessionIDHeader, sessionID)
			req.Header.Set("Mcp-Protocol-Version", "2025-11-25")
		}
		return req, nil
	}

	type httpResult struct {
		status int
		id     string
		body   string
		err    error
	}
	doAsync := func(req *http.Request) chan httpResult {
		ch := make(chan httpResult, 1)
		go func() {
			resp, err := harness.client.Do(req)
			if err != nil {
				ch <- httpResult{err: err}
				return
			}
			defer func() { _ = resp.Body.Close() }()
			payload, err := io.ReadAll(resp.Body)
			ch <- httpResult{status: resp.StatusCode, id: resp.Header.Get(sessionIDHeader), body: string(payload), err: err}
		}()
		return ch
	}

	// (1) Initialize goroutine (no sessionID, same bearer token T); await
	// the first Block-B gate hit capturing issuedID.
	initReq, err := newAuthedReq(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"flake-probe","version":"1"}}}`, "")
	if err != nil {
		t.Fatalf("BLOCKED setup: create initialize request: %v", err)
	}
	initDone := doAsync(initReq)
	var issuedID string
	select {
	case issuedID = <-blockBHit:
	case <-time.After(10 * time.Second):
		t.Fatalf("BLOCKED setup: Block-B gate never hit (blockBHits=%d bootHits=%d)", blockBHits.Load(), bootHits.Load())
	}
	if issuedID == "" || blockBHits.Load() != 1 {
		t.Fatalf("BLOCKED setup: Block-B held-window hits=%d issuedID=%q, want 1/non-empty", blockBHits.Load(), issuedID)
	}

	// (2) One follow-up tools/list goroutine presenting issuedID + same
	// bearer token T; await the first bootstrap-gate hit.
	followReq, err := newAuthedReq(`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`, issuedID)
	if err != nil {
		t.Fatalf("BLOCKED setup: create follow-up request: %v", err)
	}
	followDone := doAsync(followReq)
	var hit bootHitInfo
	select {
	case hit = <-bootHit:
	case <-time.After(10 * time.Second):
		t.Fatalf("BLOCKED setup: bootstrap gate never hit (blockBHits=%d bootHits=%d issuedID=%q)", blockBHits.Load(), bootHits.Load(), issuedID)
	}
	sdkSessionID2 := hit.sdkID
	if hit.clientID != issuedID || sdkSessionID2 == "" || sdkSessionID2 == issuedID || bootHits.Load() != 1 {
		t.Fatalf("BLOCKED setup: bootstrap held-window hits=%d client=%q sdkSessionID2=%q issuedID=%q, want 1/distinct/non-empty", bootHits.Load(), hit.clientID, sdkSessionID2, issuedID)
	}
	// Held-window hit counts (scoped to the held window only).
	heldBlockBHits, heldBootHits := blockBHits.Load(), bootHits.Load()

	// (3) Release Block B, then await initialize-handler completion.
	releaseBlockB()
	select {
	case res := <-initDone:
		if res.err != nil || res.status < 200 || res.status >= 300 {
			t.Fatalf("BLOCKED setup: initialize completion status=%d err=%v body=%.200s", res.status, res.err, res.body)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("BLOCKED setup: initialize handler did not complete after Block-B release (issuedID=%q sdkSessionID2=%q)", issuedID, sdkSessionID2)
	}

	// (4) While the bootstrap gate holds, snapshot pre-state.
	harness.inbound.mu.Lock()
	bound, boundExists := harness.inbound.sessions[issuedID]
	epochE1 := bound.epoch
	_, flightPresent := harness.inbound.sdkFlights[issuedID]
	mappedSDK, sdkMapped := harness.inbound.sdkSessions[issuedID]
	harness.inbound.mu.Unlock()
	coord := harness.surface.projectionCoordinator()
	coord.barrier.Lock()
	var liveIssued, liveSDK2 []uint64
	for o := range coord.liveOwners {
		if o.sessionID == issuedID {
			liveIssued = append(liveIssued, o.epoch)
		}
		if o.sessionID == sdkSessionID2 {
			liveSDK2 = append(liveSDK2, o.epoch)
		}
	}
	coord.barrier.Unlock()
	sort.Slice(liveIssued, func(i, j int) bool { return liveIssued[i] < liveIssued[j] })
	sort.Slice(liveSDK2, func(i, j int) bool { return liveSDK2[i] < liveSDK2[j] })
	snapshotOK := boundExists && epochE1 != 0 && flightPresent && !sdkMapped && mappedSDK == "" &&
		len(liveIssued) == 1 && liveIssued[0] == epochE1 && len(liveSDK2) == 0 &&
		heldBlockBHits == 1 && heldBootHits == 1
	t.Logf("AD2 step-4 snapshot: issuedID=%q sdkSessionID2=%q boundExists=%t epochE1=%d flightPresent=%t sdkMapped=%t mappedSDK=%q liveIssued=%v liveSDK2=%v heldBlockBHits=%d heldBootHits=%d transport=httptest-live-server",
		issuedID, sdkSessionID2, boundExists, epochE1, flightPresent, sdkMapped, mappedSDK, liveIssued, liveSDK2, heldBlockBHits, heldBootHits)
	if !snapshotOK {
		t.Fatalf("BLOCKED setup: step-4 snapshot deviation (boundExists=%t epochE1=%d flightPresent=%t sdkMapped=%t mappedSDK=%q liveIssued=%v liveSDK2=%v heldBlockBHits=%d heldBootHits=%d)",
			boundExists, epochE1, flightPresent, sdkMapped, mappedSDK, liveIssued, liveSDK2, heldBlockBHits, heldBootHits)
	}

	// (5) Release the bootstrap gate; await the single follow-up response
	// and read it fully; only then clear the recorder held-window flag.
	releaseBoot()
	var follow httpResult
	select {
	case follow = <-followDone:
	case <-time.After(10 * time.Second):
		t.Fatalf("BLOCKED setup: follow-up no response within bound (issuedID=%q sdkSessionID2=%q epochE1=%d)", issuedID, sdkSessionID2, epochE1)
	}
	gateHeld.Store(false)

	sink, sinkHeld, observers, obsHeld := rec.snapshot()
	stampedMu.Lock()
	stampedSess, stampedVals := stampedSession, append([]string(nil), stampedEpochVals...)
	stampedMu.Unlock()
	var stampedEpoch uint64
	if len(stampedVals) == 1 {
		stampedEpoch, _ = strconv.ParseUint(stampedVals[0], 10, 64)
	}
	rpcInvalid := strings.Contains(follow.body, "invalid exposure request") && strings.Contains(follow.body, "-32600")
	success := follow.err == nil && follow.status >= 200 && follow.status < 300 && !rpcInvalid &&
		strings.Contains(follow.body, `"result"`)
	t.Logf("AD2 outcome: status=%d err=%v body=%.300s sink=%+v sinkHeld=%v observers=%+v obsHeld=%v stamped=(%q,%v,%d) epochE1=%d heldHits=(%d,%d) blockBHitsNow=%d bootHitsNow=%d",
		follow.status, follow.err, follow.body, sink, sinkHeld, observers, obsHeld, stampedSess, stampedVals, stampedEpoch, epochE1, heldBlockBHits, heldBootHits, blockBHits.Load(), bootHits.Load())

	stampedIsTarget := stampedSess == sdkSessionID2 && len(stampedVals) == 1 && stampedEpoch != 0 &&
		stampedVals[0] == strconv.FormatUint(stampedEpoch, 10)
	observerIsStamped := len(observers) == 1 && stampedIsTarget &&
		observers[0].sessionID == stampedSess && observers[0].epoch == stampedEpoch

	// Pre-fix RED closed oracle (Branch T): exactly one row-5 sink record
	// for the stamped tuple, zero observers, both gates hit once held.
	if follow.err == nil && rpcInvalid && len(sink) == 1 && len(sinkHeld) == 1 && sinkHeld[0] &&
		sink[0].Class == exposureClassTupleMismatch && sink[0].Site == exposureSiteAdmissionLiveLookup &&
		sink[0].SDKIDPresent && sink[0].EpochCount == 1 && sink[0].EpochValid && !sink[0].LiveAtLookup &&
		len(observers) == 0 && heldBlockBHits == 1 && heldBootHits == 1 &&
		stampedSess == sdkSessionID2 && stampedEpoch == epochE1 {
		t.Fatalf("RED Branch-T: row-5 tuple_mismatch/admission_live_lookup stamped=(%q,E1=%d) sink=%+v observers=%d snapshotEpochE1=%d liveIssued=%v",
			stampedSess, epochE1, sink[0], len(observers), epochE1, liveIssued)
	}
	// Post-fix GREEN: successful tools/list, exactly one observer ==
	// stamped tuple (sdkSessionID2, E2 != E1), zero sink records.
	if success && len(sink) == 0 && observerIsStamped && len(obsHeld) == 1 && obsHeld[0] &&
		stampedEpoch != epochE1 {
		// Post-release retirement pins: the record epoch is E2, and
		// (issuedID, E1) is retired from liveOwners.
		harness.inbound.mu.Lock()
		postBound, postExists := harness.inbound.sessions[issuedID]
		postEpoch := postBound.epoch
		harness.inbound.mu.Unlock()
		coord2 := harness.surface.projectionCoordinator()
		coord2.barrier.Lock()
		var postLiveIssued, postLiveSDK2 []uint64
		for o := range coord2.liveOwners {
			if o.sessionID == issuedID {
				postLiveIssued = append(postLiveIssued, o.epoch)
			}
			if o.sessionID == sdkSessionID2 {
				postLiveSDK2 = append(postLiveSDK2, o.epoch)
			}
		}
		coord2.barrier.Unlock()
		if !postExists || postEpoch != stampedEpoch || len(postLiveIssued) != 0 ||
			len(postLiveSDK2) != 1 || postLiveSDK2[0] != stampedEpoch {
			t.Fatalf("BLOCKED post-release retirement pin: exists=%t sessions[issuedID].epoch=%d want E2=%d liveIssued=%v want empty liveSDK2=%v want [%d]",
				postExists, postEpoch, stampedEpoch, postLiveIssued, postLiveSDK2, stampedEpoch)
		}
		// (issuedID, E1) replay rejects -32600 row 5.
		rec.reset()
		replayOrigNext := harness.inbound.next
		harness.inbound.next = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			clone := r.Clone(r.Context())
			clone.Header = r.Header.Clone()
			clone.Header.Set(sessionIDHeader, issuedID)
			clone.Header[exposureEpochHeaderName] = []string{strconv.FormatUint(epochE1, 10)}
			replayOrigNext.ServeHTTP(w, clone)
		})
		replayResp := harness.send(t, http.MethodPost, issuedID,
			`{"jsonrpc":"2.0","id":3,"method":"tools/list","params":{}}`, nil)
		harness.inbound.next = replayOrigNext
		if !strings.Contains(string(replayResp.body), "invalid exposure request") ||
			!strings.Contains(string(replayResp.body), "-32600") {
			t.Fatalf("BLOCKED (issuedID,E1) replay body=%s, want -32600 invalid exposure request", replayResp.body)
		}
		requireSinkRecord(t, rec, exposureClassTupleMismatch, exposureSiteAdmissionLiveLookup, true, 1, true, false)
		t.Logf("GREEN Branch-T: observer=%+v == stamped tuple, sink=0, sessions[issuedID].epoch=E2=%d liveIssued=empty replay=(issuedID,E1)=row5", observers[0], stampedEpoch)
		return
	}
	// Non-reproduction (Branch N): snapshot holds yet admitted-derived
	// for the stamped tuple pre-fix (stamped epoch == E1).
	if success && len(sink) == 0 && observerIsStamped && stampedEpoch == epochE1 {
		t.Fatalf("BLOCKED Branch-N non-reproduction: admitted-derived stamped=(%q,%d) observer=%+v sink=0", stampedSess, stampedEpoch, observers[0])
	}
	// Setup BLOCKED: follow-up never reached middleware (transport error,
	// 401/403/503/204/no response) with no admission record.
	if follow.err != nil || follow.status == 0 || follow.status == http.StatusNoContent ||
		follow.status == http.StatusUnauthorized || follow.status == http.StatusForbidden ||
		follow.status == http.StatusServiceUnavailable {
		t.Fatalf("BLOCKED setup: follow-up never reached middleware err=%v status=%d sink=%+v observers=%+v stamped=(%q,%v)",
			follow.err, follow.status, sink, observers, stampedSess, stampedVals)
	}
	t.Fatalf("BLOCKED inconclusive: status=%d body=%.300s sink=%+v sinkHeld=%v observers=%+v obsHeld=%v stamped=(%q,%v,%d) epochE1=%d heldHits=(%d,%d)",
		follow.status, follow.body, sink, sinkHeld, observers, obsHeld, stampedSess, stampedVals, stampedEpoch, epochE1, heldBlockBHits, heldBootHits)
}

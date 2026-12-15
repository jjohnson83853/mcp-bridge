package service

import (
	"bytes"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jjohnson83853/mcp-bridge/internal/observe"
	"github.com/jjohnson83853/mcp-bridge/internal/search"
	"github.com/jjohnson83853/mcp-bridge/internal/storage"
)

func transitionSurface(t *testing.T, store *storage.Store, logger *observe.Logger, metrics *observe.Metrics) *ToolSurface {
	t.Helper()
	surface, err := NewToolSurface(NewRuntime(), ToolSurfaceConfig{
		Model:           search.ModelIdentity{Provider: "p", Model: "m", Dimensions: 4, FormatVersion: "v1"},
		TransitionStore: store,
		Logger:          logger,
		Metrics:         metrics,
	})
	if err != nil {
		t.Fatalf("NewToolSurface: %v", err)
	}
	return surface
}

func transitionOwner(session string, epoch uint64) projectionOwner {
	return projectionOwner{kind: projectionSession, sessionID: session, epoch: epoch}
}

func TestRecordTransitionPostRenameSuppressedAcrossSessions(t *testing.T) {
	directory := t.TempDir()
	store, err := storage.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var stdout, stderr bytes.Buffer
	metrics := observe.NewMetrics(nil)
	surface := transitionSurface(t, store, observe.NewLogger(&stdout, &stderr), metrics)
	ownerOne := transitionOwner("session-one", 1)
	ownerTwo := transitionOwner("session-two", 1)

	surface.recordTransition(ownerOne, "alpha__a")
	// Session two's last tool is also A.
	surface.recordTransition(ownerTwo, "alpha__a")

	// Post-rename directory-sync failure on session one's A->B call.
	store.SetDirectorySyncHookForTest(func(string) error { return errors.New("injected sync failure") })
	surface.recordTransition(ownerOne, "alpha__b")

	prev, transitions, _ := surface.sessionAdjustmentsFor(ownerTwo)
	if prev != "alpha__a" {
		t.Fatalf("session two prev = %q; want alpha__a", prev)
	}
	if got := transitions["alpha__b"]; got != 0 {
		t.Fatalf("uncertain A->B leaked a boost to session two: transitions = %v", transitions)
	}
	if !strings.Contains(stderr.String(), "transition_store_degraded") || !strings.Contains(stderr.String(), `"failure":"write"`) {
		t.Fatalf("stderr = %q; want transition_store_degraded warn with failure=write", stderr.String())
	}
	if strings.Contains(stderr.String(), "rolled_back") || strings.Contains(stderr.String(), "rolled back") {
		t.Fatalf("uncertain commit must never claim rollback: %q", stderr.String())
	}

	// Reconciliation proves the persisted increment; it becomes eligible.
	store.SetDirectorySyncHookForTest(nil)
	if err := store.ReconcileTransitions(); err != nil {
		t.Fatalf("ReconcileTransitions: %v", err)
	}
	_, transitions, _ = surface.sessionAdjustmentsFor(ownerTwo)
	if got := transitions["alpha__b"]; got != 1 {
		t.Fatalf("reconciled A->B boost = %d; want 1, transitions = %v", got, transitions)
	}
}

func TestRecordTransitionPreRenameRollbackAndSelfRepeat(t *testing.T) {
	directory := t.TempDir()
	store, err := storage.Open(directory)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	surface := transitionSurface(t, store, nil, nil)
	owner := transitionOwner("session-one", 1)

	surface.recordTransition(owner, "alpha__a")
	surface.recordTransition(owner, "alpha__a") // self-repeat: no self entry
	if got := store.AckedTransitionsFor("alpha__a"); len(got) != 0 {
		t.Fatalf("self-repeat stored a transition: %v", got)
	}
	surface.recordTransition(owner, "alpha__b")
	if got := store.AckedTransitionsFor("alpha__a")["alpha__b"]; got != 1 {
		t.Fatalf("A->B acked = %d; want 1", got)
	}

	// Pre-rename write failure: the state directory is gone.
	if err := os.RemoveAll(directory); err != nil {
		t.Fatal(err)
	}
	surface.recordTransition(owner, "alpha__c")
	if got := store.AckedTransitionsFor("alpha__b"); len(got) != 0 {
		t.Fatalf("pre-rename failed increment must roll back: %v", got)
	}
	prev, _, _ := surface.sessionAdjustmentsFor(owner)
	if prev != "alpha__c" {
		t.Fatalf("last tool after a successful call = %q; want alpha__c even when persistence failed", prev)
	}
}

func TestToolSurfaceTransitionStartupDistinctions(t *testing.T) {
	t.Run("absent file is silent cold", func(t *testing.T) {
		store, err := storage.Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		var stdout, stderr bytes.Buffer
		metrics := observe.NewMetrics(nil)
		_ = transitionSurface(t, store, observe.NewLogger(&stdout, &stderr), metrics)
		if stderr.Len() != 0 || stdout.Len() != 0 {
			t.Fatalf("absent transitions file must be silent; stdout=%q stderr=%q", stdout.String(), stderr.String())
		}
		recorder := httptest.NewRecorder()
		metrics.Handler().ServeHTTP(recorder, httptest.NewRequest("GET", "/metrics", nil))
		if strings.Contains(recorder.Body.String(), "bridge_transition_store_failures_total 1") {
			t.Fatalf("absent transitions file must not increment the failure counter: %s", recorder.Body.String())
		}
	})
	t.Run("corrupt file warns unusable_file at startup", func(t *testing.T) {
		directory := t.TempDir()
		if err := os.WriteFile(filepath.Join(directory, storage.TransitionsFile), []byte("{broken"), 0o600); err != nil {
			t.Fatal(err)
		}
		store, err := storage.Open(directory)
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		var stdout, stderr bytes.Buffer
		metrics := observe.NewMetrics(nil)
		_ = transitionSurface(t, store, observe.NewLogger(&stdout, &stderr), metrics)
		line := stderr.String()
		for _, want := range []string{`"event":"transition_store_degraded"`, `"operation":"startup"`, `"failure":"unusable_file"`, `"level":"warn"`} {
			if !strings.Contains(line, want) {
				t.Fatalf("stderr = %q; want %s", line, want)
			}
		}
		recorder := httptest.NewRecorder()
		metrics.Handler().ServeHTTP(recorder, httptest.NewRequest("GET", "/metrics", nil))
		if !strings.Contains(recorder.Body.String(), "bridge_transition_store_failures_total 1") {
			t.Fatalf("corrupt startup must increment the failure counter once: %s", recorder.Body.String())
		}
	})
	t.Run("read failure warns read at startup", func(t *testing.T) {
		directory := t.TempDir()
		if err := os.Mkdir(filepath.Join(directory, storage.TransitionsFile), 0o700); err != nil {
			t.Fatal(err)
		}
		store, err := storage.Open(directory)
		if err != nil {
			t.Fatal(err)
		}
		defer store.Close()
		var stdout, stderr bytes.Buffer
		_ = transitionSurface(t, store, observe.NewLogger(&stdout, &stderr), observe.NewMetrics(nil))
		if !strings.Contains(stderr.String(), `"failure":"read"`) || !strings.Contains(stderr.String(), `"operation":"startup"`) {
			t.Fatalf("stderr = %q; want failure=read operation=startup", stderr.String())
		}
	})
}

// TestRecordTransitionUncertainSuppressedInBothSessions is the T4 AC11
// two-session re-confirmation: a post-rename directory-sync failure leaves
// the candidate increment uncertain, so NEITHER observing session (both
// with last tool A, neither having made the failed call) may see a boost
// from it; after reconciliation proves the persisted state, both sessions
// see the acked count. (The acting session's own next acked write would
// legitimately reconcile the uncertain increment first, DC-54, so the
// acting session is not used as an observer here.)
func TestRecordTransitionUncertainSuppressedInBothSessions(t *testing.T) {
	store, err := storage.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var stdout, stderr bytes.Buffer
	surface := transitionSurface(t, store, observe.NewLogger(&stdout, &stderr), observe.NewMetrics(nil))
	actor := transitionOwner("session-actor", 1)
	observerOne := transitionOwner("session-observer-one", 1)
	observerTwo := transitionOwner("session-observer-two", 1)

	surface.recordTransition(actor, "alpha__a")
	surface.recordTransition(observerOne, "alpha__a")
	surface.recordTransition(observerTwo, "alpha__a")

	store.SetDirectorySyncHookForTest(func(string) error { return errors.New("injected sync failure") })
	surface.recordTransition(actor, "alpha__b")

	for name, owner := range map[string]projectionOwner{"observer-one": observerOne, "observer-two": observerTwo} {
		prev, transitions, _ := surface.sessionAdjustmentsFor(owner)
		if prev != "alpha__a" {
			t.Fatalf("%s prev = %q; want alpha__a", name, prev)
		}
		if got := transitions["alpha__b"]; got != 0 {
			t.Fatalf("uncertain A->B leaked a boost to %s: %v", name, transitions)
		}
	}
	if !strings.Contains(stderr.String(), `"failure":"write"`) || strings.Contains(stderr.String(), "rolled_back") {
		t.Fatalf("stderr = %q; want uncertain-commit failure=write and no rollback claim", stderr.String())
	}

	store.SetDirectorySyncHookForTest(nil)
	if err := store.ReconcileTransitions(); err != nil {
		t.Fatalf("ReconcileTransitions: %v", err)
	}
	for name, owner := range map[string]projectionOwner{"observer-one": observerOne, "observer-two": observerTwo} {
		_, transitions, _ := surface.sessionAdjustmentsFor(owner)
		if got := transitions["alpha__b"]; got != 1 {
			t.Fatalf("reconciled A->B boost for %s = %d; want 1: %v", name, got, transitions)
		}
	}
}

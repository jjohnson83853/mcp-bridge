package observe

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// AC31/AC33: bridge_catalog_resources exports the closed kind vocabulary
// static|template, refuses unknown servers and negative counts, and carries
// no name, title, or URI label.
func TestSetCatalogResourcesLifecycle(t *testing.T) {
	m := NewMetrics([]string{"alpha"})
	// AC34: empty server writes both kind series as explicit zeros.
	if !m.SetCatalogResources("alpha", 0, 0) {
		t.Fatal("empty counts rejected")
	}
	// Success sets both kinds.
	if !m.SetCatalogResources("alpha", 3, 0) {
		t.Fatal("known server rejected")
	}
	// AC33: a server id outside the bounded grammar and negative counts are
	// refused.
	if m.SetCatalogResources("bad_server", 1, 0) {
		t.Fatal("invalid server id accepted")
	}
	if m.SetCatalogResources("alpha", -1, 0) || m.SetCatalogResources("alpha", 0, -1) {
		t.Fatal("negative counts accepted")
	}
	// Nil Metrics is a no-op that reports refusal.
	var nilMetrics *Metrics
	if nilMetrics.SetCatalogResources("alpha", 1, 0) {
		t.Fatal("nil metrics accepted")
	}

	recorder := httptest.NewRecorder()
	m.Handler().ServeHTTP(recorder, httptest.NewRequest("GET", "/metrics", nil))
	text := recorder.Body.String()
	if !strings.Contains(text, `bridge_catalog_resources{kind="static",server="alpha"} 3`) {
		t.Fatalf("missing static series in exposition:\n%s", text)
	}
	if !strings.Contains(text, `bridge_catalog_resources{kind="template",server="alpha"} 0`) {
		t.Fatalf("missing explicit template zero in exposition:\n%s", text)
	}
	for _, forbidden := range []string{"uri=", "name=", "title="} {
		if strings.Contains(text, forbidden) && strings.Contains(text[:strings.Index(text, forbidden)+200], "bridge_catalog_resources") {
			t.Fatalf("resource gauge leaked a forbidden label %q", forbidden)
		}
	}
}

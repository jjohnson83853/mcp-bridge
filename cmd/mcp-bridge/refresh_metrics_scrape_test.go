package main

import (
	"bytes"
	"net/http"
	"reflect"
	"strings"
	"testing"

	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"
)

// TestRefreshMetricsScrapeExposition is AC5 row S2: the production
// operations /metrics exposition scraped in-process through the serve.go:316
// forwarding closure. The poll is status-tolerant (probeBody pattern):
// transport/read errors, every non-200 status including transient 429s from
// the shared operations bucket, and 200 bodies without the metric family are
// not-yet outcomes retried inside the bounded waitFor deadline; they never
// fail the test and never pass it. compatibilityMetrics is never called
// here because it t.Fatalf on any non-200. On the successful 200 the poll
// condition captures that body (no second GET, which could draw a 429) and
// the captured exposition is parsed exactly once.
func TestRefreshMetricsScrapeExposition(t *testing.T) {
	_, _, operationsURL, stop := startHTTPLoggingBridgeWithWriter(t, "", &bytes.Buffer{})
	defer stop()

	var captured string
	waitFor(t, "catalog refresh metric exposition", func() bool {
		status, body, ok := probeBody(t, operationsURL+"/metrics")
		if !ok || status != http.StatusOK {
			return false
		}
		if !strings.Contains(body, "bridge_catalog_refresh_total") {
			return false
		}
		captured = body
		return true
	})

	parser := expfmt.NewTextParser(model.LegacyValidation)
	families, err := parser.TextToMetricFamilies(strings.NewReader(captured))
	if err != nil {
		t.Fatalf("parse metrics exposition: %v", err)
	}
	family := families["bridge_catalog_refresh_total"]
	if family == nil {
		t.Fatalf("bridge_catalog_refresh_total family absent from exposition")
	}
	if family.GetType() != dto.MetricType_COUNTER {
		t.Fatalf("bridge_catalog_refresh_total type = %v; want counter", family.GetType())
	}
	wantLabels := map[string]string{"server": "alpha", "outcome": "fresh", "reason": ""}
	for _, metric := range family.GetMetric() {
		labels := map[string]string{}
		for _, pair := range metric.GetLabel() {
			labels[pair.GetName()] = pair.GetValue()
		}
		if !reflect.DeepEqual(labels, wantLabels) {
			continue
		}
		if metric.GetCounter() != nil && metric.GetCounter().GetValue() >= 1 {
			return
		}
	}
	t.Fatalf("no bridge_catalog_refresh_total series with exact labels %v and counter >=1", wantLabels)
}

package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjohnson83853/mcp-bridge/internal/catalog"
	"github.com/jjohnson83853/mcp-bridge/internal/config"
	"github.com/jjohnson83853/mcp-bridge/internal/core"
)

type nameGrammarHarness struct {
	assembly       *Assembly
	client         *mcp.ClientSession
	surface        *ToolSurface
	upstream       *progressiveTestUpstream
	serverID       string
	rawName        string
	publicName     string
	legacyWireName string
}

func newNameGrammarHarness(t *testing.T, serverID, rawName string) *nameGrammarHarness {
	t.Helper()

	definition := core.ToolDefinition{
		RawName:     rawName,
		Description: "wiki read note",
		InputSchema: json.RawMessage(`{"type":"object"}`),
	}
	bridge := core.NewBridge()
	endpoint := "https://upstream.invalid/mcp"
	if err := bridge.Register(serverID, endpoint, []core.ToolDefinition{definition}); err != nil {
		t.Fatalf("register %s/%s: %v", serverID, rawName, err)
	}
	publicName := core.PublicName(serverID, rawName)
	bindingValue, ok := bridge.Binding(publicName)
	if !ok {
		t.Fatalf("registered binding %q is missing", publicName)
	}
	upstream := &progressiveTestUpstream{}
	assembly := &Assembly{
		generation: 1,
		revision:   bridge.Revision(),
		catalog:    bridge,
		servers: map[string]ServerRuntime{
			serverID: {
				ID:        serverID,
				Endpoint:  endpoint,
				Client:    upstream,
				available: true,
				tracker:   &leaseTracker{},
			},
		},
		pins: []core.ResolvedPin{{
			PinnedTool: core.PinnedTool{ServerID: serverID, RawName: rawName},
			Binding:    &bindingValue,
		}},
	}
	runtime := NewRuntime()
	runtime.current.Store(assembly)
	server := NewMCPServer()
	surface := progressiveToolSurface(t, runtime, server)
	coordinator := surface.projectionCoordinator()
	coordinator.barrier.Lock()
	coordinator.acceptedKnown = true
	coordinator.acceptedGeneration = assembly.Generation()
	coordinator.barrier.Unlock()
	if err := surface.Published(assembly); err != nil {
		t.Fatalf("publish %s/%s: %v", serverID, rawName, err)
	}
	token := "client-token"
	inbound := NewInboundHandler(
		NewStreamableHandler(server),
		[][32]byte{sha256.Sum256([]byte(token))},
		InboundOptions{ToolSurface: surface},
	)
	httpServer := httptest.NewServer(inbound)
	t.Cleanup(httpServer.Close)
	client := connectProgressiveDiscoveryClient(t, httpServer, token)
	if _, err := client.ListTools(context.Background(), nil); err != nil {
		t.Fatalf("initialize session tools/list: %v", err)
	}
	if calls := len(upstream.callsSnapshot()); calls != 0 {
		t.Fatalf("fixture setup made %d upstream calls; want zero", calls)
	}

	return &nameGrammarHarness{
		assembly:       assembly,
		client:         client,
		surface:        surface,
		upstream:       upstream,
		serverID:       serverID,
		rawName:        rawName,
		publicName:     publicName,
		legacyWireName: config.WireToolName(serverID, rawName),
	}
}

type observedPublishedNames struct {
	searchResults     []string
	pinnedDescription []string
	exposedDeclared   []string
	sessionToolList   []string
	publisherToolList []string
}

func collectPublishedNames(t *testing.T, harness *nameGrammarHarness) observedPublishedNames {
	t.Helper()
	var observed observedPublishedNames

	searchResult, err := harness.client.CallTool(context.Background(), &mcp.CallToolParams{
		Name:      catalog.ToolSearchTools,
		Arguments: json.RawMessage(`{"query":"wiki"}`),
	})
	if err != nil || searchResult == nil || searchResult.IsError {
		t.Fatalf("search_tools: result=%#v err=%v", searchResult, err)
	}
	var searchPayload struct {
		Results []struct {
			ToolName string `json:"tool_name"`
		} `json:"results"`
	}
	if len(searchResult.Content) != 1 {
		t.Fatalf("search_tools returned %d content blocks; want one", len(searchResult.Content))
	}
	text, ok := searchResult.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("search_tools content type = %T; want text", searchResult.Content[0])
	}
	if err := json.Unmarshal([]byte(text.Text), &searchPayload); err != nil {
		t.Fatalf("decode search_tools payload: %v", err)
	}
	for _, result := range searchPayload.Results {
		observed.searchResults = append(observed.searchResults, result.ToolName)
	}
	if len(observed.searchResults) == 0 {
		t.Fatal("search_tools returned no result for the pinned wiki tool")
	}

	const pinnedClause = "The following tools are already directly declared in your tools list and MUST be invoked directly instead of searching: "
	const pinnedSuffix = ". Unpinned tools remain discoverable through this tool."
	for _, descriptor := range renderBuiltinDescriptors(harness.assembly.pins, 3, 4) {
		if descriptor.Name != catalog.ToolSearchTools {
			continue
		}
		_, section, found := strings.Cut(descriptor.Description, pinnedClause)
		if !found {
			t.Fatalf("search_tools description has no pinned-inventory clause: %q", descriptor.Description)
		}
		section, _, found = strings.Cut(section, pinnedSuffix)
		if !found {
			t.Fatalf("search_tools description has no pinned-inventory suffix: %q", descriptor.Description)
		}
		observed.pinnedDescription = strings.Split(section, ", ")
	}
	if len(observed.pinnedDescription) == 0 {
		t.Fatal("search_tools description has no pinned inventory")
	}

	exposed := mustCallExposeTools(t, harness.client, []string{harness.publicName}, nil)
	if exposed.IsError {
		t.Fatalf("expose_tools failed: %v", structuredResult(exposed))
	}
	observed.exposedDeclared = decodeExposeToolsPayload(t, exposed).Declared

	sessionTools, err := harness.client.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("session tools/list: %v", err)
	}
	observed.sessionToolList = []string{findPinnedDescriptorName(t, sessionTools.Tools, harness)}

	coordinator := harness.surface.projectionCoordinator()
	coordinator.barrier.Lock()
	publisherProjection := coordinator.projections[harness.surface.publisherOwner]
	coordinator.barrier.Unlock()
	publisherPage, err := harness.surface.ownerToolListPage(publisherProjection, "")
	if err != nil {
		t.Fatalf("publisher tools/list: %v", err)
	}
	observed.publisherToolList = []string{findPinnedDescriptorName(t, publisherPage.Tools, harness)}
	return observed
}

func findPinnedDescriptorName(t *testing.T, tools []*mcp.Tool, harness *nameGrammarHarness) string {
	t.Helper()
	for _, tool := range tools {
		if tool.Name == harness.publicName || tool.Name == harness.legacyWireName {
			return tool.Name
		}
	}
	t.Fatalf("tools/list omitted pin %q (legacy spelling %q)", harness.publicName, harness.legacyWireName)
	return ""
}

func TestPublishedNamesMatchGrammar(t *testing.T) {
	harness := newNameGrammarHarness(t, "second_brain", "wiki_read_note")
	observed := collectPublishedNames(t, harness)
	pattern := publicToolNamePattern
	for _, surface := range []struct {
		name  string
		names []string
	}{
		{name: "search_tools results", names: observed.searchResults},
		{name: "search_tools pinned description", names: observed.pinnedDescription},
		{name: "expose_tools declared", names: observed.exposedDeclared},
		{name: "session tools/list pin", names: observed.sessionToolList},
		{name: "publisher tools/list pin", names: observed.publisherToolList},
	} {
		if len(surface.names) == 0 {
			t.Errorf("%s published no tool names", surface.name)
		}
		for _, name := range surface.names {
			if !pattern.MatchString(name) {
				t.Errorf("%s tool_name %q does not match %s", surface.name, name, catalog.PublicToolNamePattern)
			}
			if strings.Contains(name, "second_brain__") {
				t.Errorf("%s leaked rejected semantic spelling %q", surface.name, name)
			}
		}
	}
}

func TestPublishedNamesRoundTripThroughDescribeAndCall(t *testing.T) {
	harness := newNameGrammarHarness(t, "second_brain", "wiki_read_note")
	observed := collectPublishedNames(t, harness)
	assertNamesRoundTrip(t, harness, uniquePublishedNames(observed))

	for _, rawLength := range []int{58, 62} {
		rawName := strings.Repeat("x", rawLength)
		divergenceHarness := newNameGrammarHarness(t, "alpha", rawName)
		assertNamesRoundTrip(t, divergenceHarness, []string{
			"alpha__" + rawName,
			core.PublicName("alpha", rawName),
		})
	}
}

func uniquePublishedNames(observed observedPublishedNames) []string {
	seen := make(map[string]struct{})
	var names []string
	for _, surface := range [][]string{
		observed.searchResults,
		observed.pinnedDescription,
		observed.exposedDeclared,
		observed.sessionToolList,
		observed.publisherToolList,
	} {
		for _, name := range surface {
			if _, exists := seen[name]; exists {
				continue
			}
			seen[name] = struct{}{}
			names = append(names, name)
		}
	}
	return names
}

func assertNamesRoundTrip(t *testing.T, harness *nameGrammarHarness, names []string) {
	t.Helper()
	for _, name := range names {
		arguments, err := json.Marshal(struct {
			ToolName string `json:"tool_name"`
		}{ToolName: name})
		if err != nil {
			t.Fatalf("marshal describe_tool arguments for %q: %v", name, err)
		}
		described, err := harness.client.CallTool(context.Background(), &mcp.CallToolParams{
			Name:      catalog.ToolDescribeTool,
			Arguments: json.RawMessage(arguments),
		})
		if err != nil || described == nil || described.IsError {
			t.Fatalf("describe_tool rejected published name %q: result=%#v err=%v", name, described, err)
		}
		var description map[string]any
		if len(described.Content) != 1 {
			t.Fatalf("describe_tool for %q returned %d content blocks; want one", name, len(described.Content))
		}
		text, ok := described.Content[0].(*mcp.TextContent)
		if !ok {
			t.Fatalf("describe_tool content type = %T; want text", described.Content[0])
		}
		if err := json.Unmarshal([]byte(text.Text), &description); err != nil {
			t.Fatalf("decode describe_tool payload for %q: %v", name, err)
		}
		if got, ok := description["tool_name"].(string); !ok || got != name {
			t.Fatalf("describe_tool tool_name = %v; want unchanged %q", description["tool_name"], name)
		}

		callsBefore := len(harness.upstream.callsSnapshot())
		called, err := progressiveCallTool(t, harness.client, harness.assembly.CatalogRevision(), name, json.RawMessage(`{}`))
		if err != nil || called == nil || called.IsError {
			t.Fatalf("call_tool rejected published name %q: result=%#v err=%v", name, called, err)
		}
		calls := harness.upstream.callsSnapshot()
		if len(calls) != callsBefore+1 {
			t.Fatalf("call_tool for %q dispatched %d calls; want one", name, len(calls)-callsBefore)
		}
		last := calls[len(calls)-1]
		if last.serverID != harness.serverID || last.rawName != harness.rawName {
			t.Fatalf("call_tool for %q dispatched %s/%s; want %s/%s", name, last.serverID, last.rawName, harness.serverID, harness.rawName)
		}
	}
}

func TestConformingNamesUnchanged(t *testing.T) {
	for _, serverID := range []string{"alpha", "rag"} {
		for _, rawName := range []string{"x", strings.Repeat("x", 61)} {
			want := serverID + "__" + rawName
			if got := publishedToolName(serverID, rawName); got != want {
				t.Errorf("publishedToolName(%q, %q) = %q; want %q", serverID, rawName, got, want)
			}
		}
	}
	longName := strings.Repeat("x", 61)
	if got, want := effectiveWireName("alpha", longName), core.PublicName("alpha", longName); got != want {
		t.Errorf("effectiveWireName(alpha, 61-byte name) = %q; want existing hash %q", got, want)
	}
}

func TestSpellingPredicateBoundary(t *testing.T) {
	name57 := strings.Repeat("x", 57)
	name58 := strings.Repeat("x", 58)
	sixtyTwo := strings.Repeat("x", 62)
	ninetyFive := strings.Repeat("x", 95)
	fixtures := []struct {
		serverID      string
		rawName       string
		publishedWant string
		effectiveWant string
	}{
		{serverID: "alpha", rawName: "a", publishedWant: "alpha__a", effectiveWant: "alpha__a"},
		{serverID: "alpha", rawName: name57, publishedWant: "alpha__" + name57, effectiveWant: "alpha__" + name57},
		{serverID: "alpha", rawName: name58, publishedWant: "alpha__" + name58, effectiveWant: "t_zwopitvui7rywuszwxj6g7qcfaew7x637ktp4duhzqu4zwynghsa"},
		{serverID: "alpha", rawName: sixtyTwo, publishedWant: "alpha__" + sixtyTwo, effectiveWant: "t_xmyfp74j4tsh4kxhfba6kku3g7ulyel2jwiucplybafulyvyt2pq"},
		{serverID: "second_brain", rawName: "wiki_read_note", publishedWant: "t_hsvorab65drf37jim3hurew7c6djxtu6emy2r4dpvzsjkxgp6vpq", effectiveWant: "t_hsvorab65drf37jim3hurew7c6djxtu6emy2r4dpvzsjkxgp6vpq"},
		{serverID: "alpha", rawName: ninetyFive, publishedWant: "t_pv5676sx2i5nuyhejb7nrwdeded7pagmus5n3syevljnjzyaqz7q", effectiveWant: "t_pv5676sx2i5nuyhejb7nrwdeded7pagmus5n3syevljnjzyaqz7q"},
		{serverID: "alpha", rawName: "", publishedWant: "t_cpgcjw2uta25dcoml3hluhalrxpzghns5wiec4x5eoerjiayg6za", effectiveWant: "t_cpgcjw2uta25dcoml3hluhalrxpzghns5wiec4x5eoerjiayg6za"},
	}
	for _, fixture := range fixtures {
		published := publishedToolName(fixture.serverID, fixture.rawName)
		effective := effectiveWireName(fixture.serverID, fixture.rawName)
		if published != fixture.publishedWant {
			t.Errorf("publishedToolName(%q, %q) = %q; want %q", fixture.serverID, fixture.rawName, published, fixture.publishedWant)
		}
		if effective != fixture.effectiveWant {
			t.Errorf("effectiveWireName(%q, %q) = %q; want %q", fixture.serverID, fixture.rawName, effective, fixture.effectiveWant)
		}
		if !publicToolNamePattern.MatchString(published) {
			t.Errorf("publishedToolName(%q, %q) = %q; does not match %s", fixture.serverID, fixture.rawName, published, catalog.PublicToolNamePattern)
		}
		if !publicToolNamePattern.MatchString(effective) {
			t.Errorf("effectiveWireName(%q, %q) = %q; does not match %s", fixture.serverID, fixture.rawName, effective, catalog.PublicToolNamePattern)
		}
		wire := config.WireToolName(fixture.serverID, fixture.rawName)
		if fixture.rawName != "" && len(wire) <= 64 && published != effective {
			t.Errorf("spelling predicates diverged below the 64-byte boundary for %q/%q", fixture.serverID, fixture.rawName)
		}
	}
}

package service

import (
	"sort"

	"github.com/jjohnson83853/mcp-bridge/internal/config"
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
	"github.com/jjohnson83853/mcp-bridge/internal/search"
	"github.com/jjohnson83853/mcp-bridge/internal/storage"
)

// fillVectors completes the indexed snapshot with the vectors of the tools that
// have no current one, reusing every stored vector whose tool identity, content
// hash, and model digest still match this run (plan §4.8/§4.9; AC-13).
//
// A failed or unusable embedding pass degrades to that reuse-only set: the
// generation still publishes its exact catalog, and the search layer reports
// the absent vectors instead of serving a vector computed for other text or
// another model.
func (in buildInput) fillVectors(snapshot *storage.Snapshot) *storage.Snapshot {
	documents := missingVectors(snapshot, in.deps.ModelIdentityDigest, in.vocabularyResolver())
	if in.deps.Embed == nil || len(documents) == 0 {
		return snapshot
	}
	embedded, err := in.deps.Embed(documents)
	in.recordDocumentEmbedding(documents, err, embedded)
	if err != nil || len(embedded) == 0 {
		return snapshot
	}
	return mergeVectors(snapshot, in.deps.ModelIdentityDigest, embedded)
}

// recordDocumentEmbedding counts one indexing embedding provider call per
// server partition of the document batch (R8/AD7): each present document
// ServerID records exactly one bridge_embedding_requests_total document
// observation with the pass's outcome, the aggregate standing in only for a
// document lacking a ServerID. A failed or unusable pass records failure and
// never raises coverage; a nil embedder or empty batch makes no call and
// records nothing. Recording is never fatal to the caller.
func (in buildInput) recordDocumentEmbedding(documents []search.Document, err error, embedded []storage.Embedding) {
	if in.deps.Metrics == nil || len(documents) == 0 {
		return
	}
	outcome := observe.EmbeddingOutcomeSuccess
	if err != nil || len(embedded) == 0 {
		outcome = observe.EmbeddingOutcomeFailure
	}
	recorded := make(map[string]bool, len(documents))
	for _, document := range documents {
		server := document.ServerID
		if server == "" {
			server = observe.BridgeServerID
		}
		if recorded[server] {
			continue
		}
		recorded[server] = true
		in.deps.Metrics.RecordEmbeddingRequest(server, observe.EmbeddingKindDocument, outcome)
	}
}

// embeddingCoverage computes, for every server present in the snapshot's
// indexed tool rows, the fraction of rows holding a vector valid for the live
// model identity digest (R8/AC37): the row's content hash matches the indexed
// row's, its digest equals the live digest, and the vector is well-formed.
// A server with zero indexed rows is absent (its gauge reports no series);
// recomputation at the index-change/catalog-refresh/model-change hook makes a
// model change drop stale coverage (AC38) and a failed pass never raise it.
func embeddingCoverage(snapshot *storage.Snapshot, digest string) map[string]float64 {
	if snapshot == nil {
		return nil
	}
	rows := make(map[string]storage.Embedding, len(snapshot.Embeddings))
	for _, row := range snapshot.Embeddings {
		rows[row.ToolIdentity] = row
	}
	totals := make(map[string]int)
	covered := make(map[string]int)
	for _, tool := range snapshot.Tools {
		totals[tool.ServerID]++
		if row, ok := rows[storage.ToolIdentity(tool.ServerID, tool.RawName)]; ok &&
			row.ContentHash == tool.EmbeddingContentHash &&
			row.ModelIdentityDigest == digest &&
			row.Dimensions > 0 && len(row.Vector) == row.Dimensions {
			covered[tool.ServerID]++
		}
	}
	ratios := make(map[string]float64, len(totals))
	for server, total := range totals {
		ratios[server] = float64(covered[server]) / float64(total)
	}
	return ratios
}

// vocabularyResolver resolves the effective vocabulary of the build being
// assembled: from the candidate configuration when this build carries one,
// else from the previous Assembly's recorded per-tool vocabulary.
func (in buildInput) vocabularyResolver() func(serverID, rawName string) []string {
	if in.candidate != nil {
		servers := make(map[string]config.Server, len(in.candidate.Servers))
		for _, server := range in.candidate.Servers {
			servers[server.ID] = server
		}
		return func(serverID, rawName string) []string {
			server, ok := servers[serverID]
			if !ok {
				return nil
			}
			return effectiveVocabulary(server, rawName)
		}
	}
	if in.previous != nil {
		return in.previous.vocabularyFor
	}
	return func(string, string) []string { return nil }
}

// missingVectors lists the indexed tools whose stored vector is not current for
// the model identity of this run, in stable public-name order. Every document
// carries its effective vocabulary (resolved through vocabularyFor) so the
// embedder input and the indexed row hash, which folds the same vocabulary,
// can never diverge.
func missingVectors(snapshot *storage.Snapshot, digest string, vocabularyFor func(serverID, rawName string) []string) []search.Document {
	current := make(map[string]storage.Embedding, len(snapshot.Embeddings))
	for _, row := range snapshot.Embeddings {
		current[row.ToolIdentity] = row
	}
	documents := make([]search.Document, 0, len(snapshot.Tools))
	for _, tool := range snapshot.Tools {
		if row, ok := current[storage.ToolIdentity(tool.ServerID, tool.RawName)]; ok &&
			row.ContentHash == tool.EmbeddingContentHash &&
			row.ModelIdentityDigest == digest &&
			row.Dimensions > 0 && len(row.Vector) == row.Dimensions {
			continue
		}
		var vocabulary []string
		if vocabularyFor != nil {
			vocabulary = vocabularyFor(tool.ServerID, tool.RawName)
		}
		documents = append(documents, search.Document{
			ServerID:    tool.ServerID,
			RawName:     tool.RawName,
			PublicName:  tool.PublicName,
			Description: tool.Description,
			InputSchema: tool.InputSchema,
			Vocabulary:  vocabulary,
		})
	}
	return documents
}

// currentPromptEmbeddings returns only the prompt embedding rows whose model
// digest exactly equals this run's digest. There is no empty-digest bypass:
// a row survives only while its digest equals the current one, mirroring the
// tool Reconcile keep condition. This explicit filter is the prompt analogue
// of Reconcile, applied on every build mode (startup included) before
// retention, completion, and persistence, so a model change can never leave
// a stale prompt vector to be served or persisted.
func currentPromptEmbeddings(embeddings []storage.Embedding, digest string) []storage.Embedding {
	current := make([]storage.Embedding, 0, len(embeddings))
	for _, row := range embeddings {
		if row.ModelIdentityDigest == digest {
			current = append(current, row)
		}
	}
	return current
}

// missingPromptVectors lists the indexed prompts with no current vector
// after the digest filter (identity present, content hash equal, digest
// equal, well-formed vector), as kind-prompt documents whose schema comes
// from the same promptIndexedSchema the stored hash was computed with,
// ordered by PromptIdentity.
func missingPromptVectors(prompts []storage.Prompt, embeddings []storage.Embedding, digest string, maxChars int) []search.Document {
	current := make(map[string]storage.Embedding, len(embeddings))
	for _, row := range currentPromptEmbeddings(embeddings, digest) {
		current[row.ToolIdentity] = row
	}
	documents := make([]search.Document, 0, len(prompts))
	for _, prompt := range prompts {
		if row, ok := current[storage.PromptIdentity(prompt.ServerID, prompt.RawName)]; ok &&
			row.ContentHash == prompt.EmbeddingContentHash &&
			row.ModelIdentityDigest == digest &&
			row.Dimensions > 0 && len(row.Vector) == row.Dimensions {
			continue
		}
		documents = append(documents, search.Document{
			ServerID:    prompt.ServerID,
			RawName:     prompt.RawName,
			PublicName:  prompt.PublicName,
			Description: prompt.Description,
			InputSchema: promptIndexedSchema(prompt.Arguments),
			Kind:        search.KindPrompt,
		})
	}
	sort.Slice(documents, func(i, j int) bool {
		return storage.PromptIdentity(documents[i].ServerID, documents[i].RawName) <
			storage.PromptIdentity(documents[j].ServerID, documents[j].RawName)
	})
	return documents
}

// mergePromptVectors attaches one embedding pass to the indexed prompt rows,
// mirroring mergeVectors: every returned row must describe an indexed
// prompt of this snapshot, for the same content hash and model digest, with
// a self-consistent vector in one shared dimension; otherwise the whole
// pass is refused and the retained set stands. The retained set is the
// digest-filtered one, so a bad pass after a model change keeps the
// filtered rows and never resurrects a stale-digest record. The merged
// prompt snapshot must still validate, so a bad pass can never be persisted
// or served.
func mergePromptVectors(prompts []storage.Prompt, embeddings []storage.Embedding, digest string, embedded []storage.Embedding) []storage.Embedding {
	retained := currentPromptEmbeddings(embeddings, digest)
	indexed := make(map[string]string, len(prompts))
	for _, prompt := range prompts {
		indexed[storage.PromptIdentity(prompt.ServerID, prompt.RawName)] = prompt.EmbeddingContentHash
	}
	merged := make(map[string]storage.Embedding, len(retained)+len(embedded))
	for _, row := range retained {
		merged[row.ToolIdentity] = row
	}
	dimensions := 0
	for _, row := range embedded {
		content, known := indexed[row.ToolIdentity]
		if !known || row.ContentHash != content || row.ModelIdentityDigest != digest {
			return retained
		}
		if row.Dimensions <= 0 || len(row.Vector) != row.Dimensions {
			return retained
		}
		if dimensions == 0 {
			dimensions = row.Dimensions
		} else if row.Dimensions != dimensions {
			return retained
		}
		merged[row.ToolIdentity] = row
	}
	rows := make([]storage.Embedding, 0, len(merged))
	for _, row := range merged {
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ToolIdentity < rows[j].ToolIdentity })

	next := &storage.PromptSnapshot{
		SchemaVersion: storage.PromptSchemaVersion,
		Prompts:       prompts,
		Embeddings:    rows,
	}
	if err := next.Validate(); err != nil {
		return retained
	}
	return rows
}

// mergeVectors attaches one embedding pass to the indexed rows. Every returned
// row must describe an indexed tool of this snapshot, for the same content hash
// and model digest, with a self-consistent vector in one shared dimension;
// otherwise the pass is refused whole and the reuse-only set stands. The merged
// snapshot must still validate, so a bad pass can never be persisted or served.
func mergeVectors(snapshot *storage.Snapshot, digest string, embedded []storage.Embedding) *storage.Snapshot {
	indexed := make(map[string]string, len(snapshot.Tools))
	for _, tool := range snapshot.Tools {
		indexed[storage.ToolIdentity(tool.ServerID, tool.RawName)] = tool.EmbeddingContentHash
	}
	merged := make(map[string]storage.Embedding, len(snapshot.Embeddings)+len(embedded))
	for _, row := range snapshot.Embeddings {
		merged[row.ToolIdentity] = row
	}
	dimensions := 0
	for _, row := range embedded {
		content, known := indexed[row.ToolIdentity]
		if !known || row.ContentHash != content || row.ModelIdentityDigest != digest {
			return snapshot
		}
		if row.Dimensions <= 0 || len(row.Vector) != row.Dimensions {
			return snapshot
		}
		if dimensions == 0 {
			dimensions = row.Dimensions
		} else if row.Dimensions != dimensions {
			return snapshot
		}
		merged[row.ToolIdentity] = row
	}
	rows := make([]storage.Embedding, 0, len(merged))
	for _, row := range merged {
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ToolIdentity < rows[j].ToolIdentity })

	next := *snapshot
	next.Embeddings = rows
	if err := next.Validate(); err != nil {
		return snapshot
	}
	return &next
}

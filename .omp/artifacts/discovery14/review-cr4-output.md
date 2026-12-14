## Code Review Summary

Mode: specification · repair pass 3 — candidate `discovery-enrichment-r4` (r4), answering CR-R3-01..03 with the retained CR-R1/R2 ledger. Sources read at HEAD via bounded reads/greps; no build, test, or LSP run.

Severity: CRITICAL 0 · HIGH 0 · MEDIUM 2 · LOW 1

### Issues

**[MEDIUM][spec-feasibility] CR-R3-01 repair names the wrong settings type.** Evidence: `serve.go:120` binds `settings := holder.settings()` → `config.Command` (`wiring.go:61`); `config.Config.Search` is `map[string]any` (`config.go:75`); only `config.Command.Search` is `config.SearchSettings` (`command.go:39,51`). Confidence HIGH. The design "Budget plumbing" paragraph and T3's serve.go bullet say `serveReloadDepsInput` carries `settings config.Config` and sets `IndexedTextMaxChars: settings.Search.IndexedTextMaxChars` — that field access cannot type-check, and AC5's cmd oracle ("built from settings with `Search.IndexedTextMaxChars=256`") is unwritable as stated. The invariant and oracle are otherwise sound. Fix: carry `settings config.Command` (or `config.SearchSettings`); oracle: `config.Command{Search: config.SearchSettings{IndexedTextMaxChars: 256}}`.

**[MEDIUM][r-ac-coverage-gap] T2's optional-key "report blocked" contingency is the deterministic path.** Evidence: every scalar goes through `readSetting`, which fails `setting_missing` when absent (`command.go:171,177`); the only optional helper is `readOptionalSequence` for host/origin lists (`command.go:130,133,227`). Confidence HIGH. No optional-scalar reader exists at HEAD, so "if optional read cannot reuse existing helpers" always fires while the design treats absent→0 as settled; a literal T2 dispatch stalls. Fix: state that T2 adds `readOptionalSetting` (absence→zero, wrong type still fails closed) beside `readOptionalSequence` and reads `search.indexed_text_max_chars` through it.

**[LOW][lifecycle-hazard] T1 interim state can persist schema-less vectors under v2 identity.** T1 bumps `FormatVersion` to v2 while deliberately leaving provider text at `wiring.go:314` (`RawName+"\n"+Description`); `newEmbeddingProvider` folds FormatVersion into the model digest (`wiring.go:350`), and T1's `missingVectors`/row hash already include the schema (`embedding.go:32-45`, `index.go:24`), so `mergeVectors` accepts. A durable store touched by a T1 binary would hold schema-less vectors under v2 hashes/digest that T2/T3 never re-embed. Section 8's "no persistent state touched" describes the diff, not execution. Confidence MEDIUM. Fix: bump FormatVersion in T2 (the task that renders provider input via the formatter), or state T1 must not run against a live store.

### Open Questions
- AC7's "100k-value enum" may exceed `MaxIndexedSchemaBytes` and thus exercise only the over-cap short-circuit — add an under-cap large-enum case. Confidence MEDIUM.
- T1/T2 leave service/cmd test packages uncompilable until their owners (declared; only `go build ./...` gates it). Confirm no per-commit CI runs `go test ./...`. Confidence LOW.

### Closure Evidence
- CR-R3-02 closed: T2's serve.go scope is now only the `Embed:` argument expression, and `serve.go:307` is exactly that line inside the 300-313 literal.
- CR-R3-03 closed: `serve.go:300-313/307/314` and `search.go:367` withDefaults / `:368` validate verified; the rest of the cited set resolves (search.go 24/71/122/251/268/403/453-458; index.go 15/24; tools.go 33-34/667/683/1747/1776/1807/1814/1818; wiring.go 307/314/329/350; reload.go 24/899; embedding.go 32/60; bm25.go 17; edge_test 116; search_test 931-938; serve_oauth_test 1381/1386/1391; config.go 698/992; bounds.go 122; core.go 229; snapshot.go 83/407; reconcile.go 146-151).
- CR-R3-01 substantively closed: the population oracle runs in `package main` and appears in T3 validation; residual defect is the type error above.
- Caller sweeps complete: 3 non-test `ContentHash` sites, 2 `Document` producers, 1 production `ReloadDeps` literal, 1 production `newBM25Index` + 1 test. AC10(b)'s literal is arithmetically exact (45-byte input → 33-byte prefix + `…` = 36 bytes); every named oracle is matched by its owner's validation command.

### Positive Observations
Single rendering rule with idempotent effective-budget mapping; every task boundary's compile story is stated; AC1 pins >2^53 literal spelling; AC3 layers raw config, cmd mapping, and effective values into separate observable oracles.

### Review Limit
Source-level feasibility only; no builds/tests executed. Provider tolerance at max budget remains an untested, non-blocking unknown (R6/AC11).

### Recommendation
REQUEST CHANGES
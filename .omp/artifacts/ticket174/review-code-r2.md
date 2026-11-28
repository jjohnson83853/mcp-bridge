## Code Review Summary

**Mode:** specification (initial pass) · **Candidate:** `bounded-result-schema-compat-r2` (spec-r2.md) · Reviewed against live source, not just the packet.
**Files reviewed:** 4 packet inputs + `internal/service/{bounded_delivery,direct_execution,tools,result_handle,field_projection}.go`, `internal/observe/{log,envelope}.go`, `docs/logging-contract.md`, `README.md`.
**Total issues:** 7 — CRITICAL 0 · HIGH 1 · MEDIUM 4 · LOW 2.

### Issues

**[HIGH][spec-feasibility] T3/R4 log event cannot be emitted within the declared write paths**
Anchor: `internal/observe/log.go:112` (`logVocabularyViolation = eventMessage(event)==""`), `log.go:350-380` (closed `eventMessage` switch), `envelope.go:259,433` (`addEnvelopeFields` `default: return false`); spec §6 T3 + §10 write paths.
Confidence: HIGH. The observe vocabulary is closed and validated: an unlisted event is replaced by `log_vocabulary_violation` (`log.go:167-181`), and `frame_kind`/`missing_properties` hit the field whitelist's `default:false` (record dropped). So R4's event never appears and AC2/AC7 cannot pass. T3's allowed writes cover only `internal/observe/metrics.go`. Fix: add `internal/observe/log.go`, `internal/observe/envelope.go`, `docs/logging-contract.md` to §10 write paths, and add an AC asserting the entry passes the vocabulary validator.

**[MEDIUM][internal-contradiction] R1 forbids keys that R1(a)/R6/AD1 require verbatim**
Anchor: spec §2 R1 vs §4 AD1/§9; `direct_execution.go:79`.
Confidence: HIGH. R1 bans 13 keys in `structuredContent` unconditionally, yet R1(a) requires the upstream object "no added/removed keys". Any upstream object containing e.g. `is_error` (or the built-in `call_tool` payload containing `projection`, README:543) satisfies one clause and violates the other. Fix: scope the ban to bridge-*injected* keys ("no key absent from the upstream object").

**[MEDIUM][spec-ambiguity] AD1 fit rule conflates two different "mirrorable" notions**
Anchor: spec §4 AD1 vs `field_projection.go:33`, `tools.go:1649-1652`; spec §9(4).
Confidence: HIGH. AD1 includes iff "a JSON object/map", but the parenthetical treats `projectionReasonStructuredContentNotMirrorable` results as absent — those are frequently maps, so the rule would include what §9(4) says to omit. Fix: state the omission predicate separately (not a map, or a projection decision disclosed).

**[MEDIUM][ac-unsatisfiable] R5/AC3 empty-frame guard is unreachable as specified**
Anchor: `bounded_delivery.go:338-365` (`boundedResultPrefix`), `:120-149` (`duplicateResultPrefix`); spec §5 AC3, §6 T4.
Confidence: MEDIUM. R5 fires only when a rendered frame's `Content` is empty and `structuredContent` omitted. For any over-ceiling result the frame `Content` is a non-empty prefix of the >8192-byte serialized payload; the meta envelope is far below the 1536/8192 ceilings, so `Content==""` never occurs. AC3's own fixture ("over-ceiling payload with empty `content[]`") cannot yield the expected error. Fix: pin a reachable predicate/fixture (e.g. unit entry with empty payload) or re-derive R5.

**[MEDIUM][spec-evidence] §3's repo-wide grep claim is false**
Anchor: spec §3 vs `bounded_delivery.go:184-226` and `docs/logging-contract.md:293-296`.
Confidence: HIGH. `paging_required`/`remaining_pages` also occur in `internal/service/bounded_delivery.go` and `docs/logging-contract.md`; README:533-546 describes the wire frame. Fix: correct the citation; re-derive "no docs text pins the envelope location".

**[LOW][design-robustness] Forgettable contract parameter**
Anchor: spec §4 "Signature extension"; grep shows `deliverBoundedResult` wrapper has no production non-test caller.
Confidence: MEDIUM. A nil-default contract silently disables R4 for a proxied tool a call site forgets. Fix: derive the contract inside the bounded entry (or make it a required parameter); the "non-proxied internal uses" justification does not exist (`deliverBoundedResult` is test-only).

**[LOW][spec-hygiene] Revision mismatch & F6 observability detail**
Anchor: spec §1 "revision r1" vs candidate r2; §7 lists `server`/`tool` as `Fields` while `server` is top-level (`envelope.go:22`). Fix: label r2; state top-level vs `Fields` placement.

### Advisory findings disposition
- `stale-citation` — REAL, LOW: `mcp/protocol.go:266` is a module-cache path; the spec labels it "(go-sdk v1.8.0 module source)", but the anchor will not resolve under the repo root.
- `shared-oracle` — FALSE POSITIVE: AC1/AC5/AC6 bind task T1 and AC2/AC7 bind T3, but each AC names a distinct test function; sharing a task ≠ sharing a test. (AC5 re-uses "AC1 assertions" — mild overlap, not a shared test.)
- `ticket-mirror-drift` — FALSE POSITIVE: the ticket now carries "Specification AC ids (spec-r2): AC1…AC7".

### Positive observations
- R2's per-frame key sets match the live renderers exactly (`:184-226`, `:282-292`, `:120-149`).
- AD2's byte-prefix rationale is sound and correctly rejects envelope-in-`content[]`.
- Determinism target confirmed: the fit rule's pinned-max-width convention (`previewSizingMetadata:297`, `resultPageMaxWidth`, `projectionMaximumBudgetHandle`) plus fixed-length handles makes inclusion independent of actual digit widths.
- Owner contract matched (upstream-shaped `structuredContent`, `_meta["mcp-bridge/paging"]`, bridge-side log, AC1 excluded, AC3 bridge-side); non-goals correct; all five frame kinds routed through the same renderers (uniform relocation verified).

**Review limits:** no shell/LSP — spec-r2.md sha256 (`008714…c897fe`) not recomputed; go-sdk `Meta` field not independently re-read.

### Recommendation
REQUEST CHANGES
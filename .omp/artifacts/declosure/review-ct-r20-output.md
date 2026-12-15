### Verdict
REVISE

Spec ID: discovery-enrichment-closure
Revision: r20
Findings by ID: C9

**C9 — MAJOR; high confidence — cross-resource passthrough can retain a reference while deleting its embedded target.**

Sources: `.omp/artifacts/declosure/spec-r20.md:30,106,108,164,252,256`; existing counterexample: `internal/catalog/schema_validation_test.go:176`.

The spec treats every reference whose resolved base differs from its containing resource as external: preserve it, retain no definition, and never fall back. But another resource can reside **inside the same presented document**.

The existing fixture has root `$id=https://example.test/root`, root `$defs.n`, and property `x` with `$id=https://example.test/sub` referencing `https://example.test/root#/$defs/n`. Following the specified algorithm:
- The reference survives as cross-resource passthrough.
- It contributes nothing to the root resource’s retention closure.
- Root definition `n` is pruned, leaving the presented reference without its embedded target.

This violates R11/AC20’s “no dangling `$ref`” invariant and gh20 AC3. The requested T3 cross-resource test explicitly preserves this unsafe classification; it does not establish target resolvability.

**Minimal amendment:** distinguish genuinely external resources from other resources embedded in the presented document. Retain embedded targets transitively using resource-qualified identities, or return original bytes whenever safe retention cannot be established. Reconcile R11, Design, T3, AC20 and AC22. Extend the existing `:176` fixture to assert target resolvability or byte-identical fallback; keep unrelated same-named definitions prunable.

This is a **new instance of the C7/DC-49 no-dangling-reference class**, not reopening the repaired same-resource URI/anchor cases. Earlier-miss reason is unknown.

**Verified closures**
- **DC-51:** operational identity anchors at `:4,158,179,200,206,286,328` consistently identify r20; whole-spec stale-filename grep returned no matches.
- **DC-50/C8:** `:206` now describes historical mentions non-exhaustively.
- **DC-49/C7:** same-resource URI/anchor retention-or-fallback is carried consistently through R11, Design, T3 and AC20/AC22. That closure does not cover C9.
- Owner C1 confirmation remains explicit; unconditional gh18 guarantees are not silently restored.

**Coverage/limits:** Examined ticket correspondence, repair ledger, W09E lifecycle/shared-state contracts, observability and rollback. Independently inspected ranking truncation, both storage publishers and schema fixtures. Observability specifies bounded signals and documented operational exceptions. No third-party imports are proposed. No tests ran, hashes were not recomputed, and implementation/runtime correctness is not claimed.

T3/T4 cannot establish AC20 as written. Amend and renew affected candidate-bound reviews. No approvals or gate records were changed; this verdict grants no execution permission.
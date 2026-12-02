Write **r36: a narrowed, minimal specification** (<= 25,000 bytes, one `specification` string). Read `spec-r35.md` only for the maxObject/verdict definitions; discard its breadth.

# Scope (owner "narrow")
IN SCOPE, exactly two behaviors:
1. **Upstream-error failure delivery.** For a proxied tool whose advertised `outputSchema` is repairable, when the upstream result has `IsError == true`, the bridge returns a result with `IsError: true` and a `structuredContent` that validates against the schema `tools/list` served, carrying bridge attribution (`code:"upstream_tool_error"`, `tool_name` = served name, `server`, `retryable:false`, `execution_state:"executed"`, `message` = bounded 144-escaped-byte prefix) and preserving the full upstream body in `content[]`.
   - Build the real object at delivery; **validate it against the schema; on any validation failure deliver the publication-validated `maxObject` instead** (with the frame's execution_state). One rule, no other fallback.
2. **Suppression.** At publication, if the maximal failure object fails `catalog.ValidateSchema` for every reachable execution_state, the tool does not advertise `outputSchema` (`tools/list` and `describe_tool`). Stored definitions/digests unchanged.

OUT OF SCOPE (state as declared non-goals pointing at the follow-up issue):
- invalid-arguments / dispatch failures; `rejectPinnedCall`; union-only rejections; outer `catalog_changed`/target arms; delivery-internal failure returns; bounded failure frames; the describe interest-lane barrier; the `:305` served-name repair; any test-harness rework beyond AC1/AC2.

# Document shape
- §1 status (<=6 lines): scope, non-goals, supersedes line, one line of owner authorizations.
- §2 requirements R1 (failure delivery), R2 (suppression), R3 (preservation: success path, r4/r9 suites byte-unchanged).
- §3 evidence: only anchors used by the design (<=12 lines).
- §4 design: AD1 (maxObject definition and member set incl. retryable), AD2 (verdict at publication from schema conformance only), AD3 (delivery validate-or-maxObject), AD4 (suppression gate in tools/list + describe from the stored verdict for pinned tools; catalog-only tools unchanged). Include the production touch list (exact files/lines) and the one test seam for the docker fixture.
- §5 acceptance AC1 (docker fixture upstream 403 -> schema-valid S, body preserved, maxObject fallback case with a const-message schema), AC2 (unrepairable fixture not advertised), AC3 (r4/r9 preservation incl. existing pins).
- §6 T1 (one engineer task) + verification commands.
- §7 observability (<=6 lines), §8 release (<=5 lines), §9 critic targets (<=5 bullets), §10 envelope JSON (only the files this narrowed change needs).
- specdd markers for requirements/design/tasks/envelope.

Do not include any per-round history. Return exactly {"specification":"<full text>","handoff":"<short>"}.

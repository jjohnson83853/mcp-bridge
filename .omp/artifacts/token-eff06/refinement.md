BLOCKED — equivalent wording cannot resolve the contract conflicts below. Not a size rejection; a single cycle is plausible after resolution.

Source: jjohnson83853/mcp-bridge#120, .omp/artifacts/token-eff06/issue-120.json, supplied sha256 5d0400534e7fa2ff4a1fc85129df0ac3ba8dd99dea5eb62651ea17bb1780b14a. AC1–7 denote its checkboxes in order; B=What to build, N=Notes. Owner comment IC_kwDOU96IUs8AAAABrocI8Q (2026-11-27) reports 0.8% duplicate characters; its suggested cancellation/long-session restriction is superseded by the user's implement-at-stated-scope direction, not an acceptance threshold.

Dependencies: parent #157; #115 closed/shipped c3f106c per assignment. #116/#117/#119 are shipped context, not additional declared blockers.

Smallest proposed request (unresolved terms retained):
W1: After every upstream execution, compare exact (server, tool, arguments, catalog revision) identity and newly produced result bytes with content already delivered in that session. On a byte-identical repeat, deliver a short bridge-issued reference, bounded preview and already-delivered indication instead of repeating the payload.
W2: Never suppress execution or alter mutating side effects. Identical arguments producing different bytes deliver the new full result, never stale content.
W3: References are session-scoped, unguessable and rejected cross-session; existing ticket-01 retrieval reconstructs their full content. They survive ordinary context compaction, follow ticket-01 expiry policy and return a distinct typed expired error.
W4: Never wrap results that were themselves paged in another indirection layer. Test identical reuse, changed delivery, mutation counts, cross-session rejection, expiry and paging non-nesting. Retain authoritative AC1–7 verbatim by reference.

Bidirectional equivalence/inventory:
Original → rewrite → unchanged obligation
B/N, AC1 ↔ W1: same identity+bytes predicate, reference/preview/notice; eligibility unresolved, not narrowed.
B, AC2 ↔ W2: every call executes, including mutations; delivery-only optimization.
N, AC3 ↔ W2: changed bytes cannot return stale content; “full” unresolved.
B, AC4 ↔ W3: bridge—not transcript—identifier; same isolation/security.
N, AC5 ↔ W3: complete retrieval, compaction survival, same expiry and typed failure; boundaries unresolved.
N, AC6 ↔ W4: same non-nesting prohibition; “paged” unresolved.
AC7 ↔ W4: all six required test classes retained.
No additional outcomes or optional optimization thresholds introduced; unresolved rows prevent certified equivalence.

Decisive evidence/design decisions:
• No source ceiling restriction: retained-over-ceiling-only reuse would narrow AC1. Yet bounded_delivery.go:20-57 passes small results unchanged and retains only large ones; ticket-01 spec R1/AC1 promises that compatibility. Resolve the explicit exception, not silently narrow scope.
• tools.go:1078-1084 adds fresh request_id to each result. Full serialized result bytes therefore differ even for identical upstream bytes. Choose comparison/retrieval byte domain, projection treatment and argument equality; AC1 needs a non-vacuous oracle.
• AC3 “full” delivery must reconcile with the ceiling; AC6 must distinguish original over-ceiling content from preview/page envelopes. Reusing a live handle need not violate fresh handles per new commit (result_handle_test.go:83-119).
• bounded_delivery.go:380-422 uses session+epoch but shares a sessionless publisher namespace; shared reuse cannot establish “same session.” Resolve sessionless eligibility without weakening AC4.
• result_handle.go:116-223,377-395 implements FIFO/caps, pinned creation TTL, result_expired then invalid_handle after marker clearing; eviction is result_evicted. Decide duplicate TTL refresh, expired-match delivery and capacity failure, preserving this policy rather than promising perpetual expiry errors. Compaction must not imply a new session.
These affect AC1/3/5/6 or their boundary tests. No runtime checks or writes performed.
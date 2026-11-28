# 01 — Bounded-result structuredContent satisfies the advertised outputSchema

**What to build:** Past the delivery ceiling (8192 B) the bridge currently substitutes
its own paging envelope for the upstream `structuredContent` while still advertising
the upstream tool's `outputSchema` on `tools/list`, so a client that validates
structured output rejects an otherwise readable call. After this ticket the bounded
path must not deliver a `structuredContent` that the advertised `outputSchema`
rejects, while paging, retrieval and DIRECT-path fidelity are preserved.

**Blocked by:** None — can start immediately.

**Status:** ready-for-agent

- [ ] Bounded frames (preview, page, terminal, duplicate-reference, retrieval) no
      longer deliver a `structuredContent` incompatible with the tool's advertised
      `outputSchema`; envelope fields (`handle`, `total_bytes`, `paging_required`,
      `total_pages`, `remaining_bytes`, `remaining_pages`) leave `structuredContent`.
- [ ] Paging and handle retrieval still work end to end; DIRECT-path (under-ceiling)
      results are unchanged, including upstream `structuredContent` pass-through.
- [ ] The substitution is logged with the tool name and the advertised schema
      properties absent from the delivered envelope (AC2).
- [ ] Hard failure is reserved for the case where neither `content[]` text nor valid
      `structuredContent` is present (AC3). SEP-2106 structured output is preserved
      where the upstream object is available.

**Owner sources:** issue #174; owner cause determination
(`.omp/artifacts/ticket174/owner-cause-comment.md`); selected contract = keep
`structuredContent` upstream-shaped on the bounded path. AC1 (caller-side
fallback/warning) is explicitly out of this repository. Formal ACs, contract
boundaries and design are the planner's.

**Specification AC ids (spec-r13):** AC1, AC2, AC3, AC4, AC5, AC6, AC7, AC8, AC9 — authoritative
text in `.scratch/bounded-result-schema-compat/spec-r13.md` §5 (ACCEPTANCE CRITERIA).

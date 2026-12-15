READY for planner refinement; NOT acceptance certification.
Sources: GH124-128 bodies; HEAD main 5c685b2; GH159 binds .scratch/tool-metadata/spec.md AC1-13; GH123 CLOSED.

Matrix (C=code/assertions present, E=execution evidence still required):
124: C1-4 present (tools.go renderBuiltinDescriptors; TestServeHybridMetadataBuiltinAnnotations). E5,7; item6 PARTIAL: README classification table correct, CHANGELOG Built-in annotations still says open-world/no destructive hint.
125: C1-4 present (upstream ingress, core.ToolMetadata, storage decode, service derivation; tools.go publishes effective metadata + explicit []). Items5-9 require consolidated lifecycle/compatibility/RED-GREEN proof, not plumbing reconstruction. Item10 documentation exists.
126: C1-3,5-6 present. Item4 superseded by #162. Items7-8 E. Item9 PARTIAL: README defaults opening contradicts later unpinned-support paragraph.
127: C1-6 after reconciliation present. Items7-8 E; item9 PARTIAL: README exception introduction and CHANGELOG still say pin-only.
128: all eight remain acceptance obligations; existing artifacts/commit claims are historical, not current certification.

Wording substitutions (owner-backed #138/#162 reconciliation, NOT literal equivalence):
124.1: replace "with conservative open-world classification; no misleading destructive claim is added" with "with explicit destructiveHint:false and openWorldHint:false".
126.4: replace with "Defaults affect only their owning server's pinned tools and eligible unpinned tools, consistently in describe and explicit exposure; other servers, built-ins and generic dispatch remain unaffected. Servers without pins may retain and apply defaults to eligible unpinned tools."
127.1: "Each target must be an accepted candidate tool or configured pin on that same server." 127.3: "unpinned tools" -> "unrelated tools". 127.5: "unknown or non-pin targets" -> "unknown or cross-server targets".
Every other checklist clause maps identically; retain verbatim. Do not alter parent spec.

One closure ticket: reconcile wording/docs; consolidate unchanged original AC1-13 evidence; close only after all gates pass. No production rewrite; #167 excluded. T3 stale: 6be54ae already changed the named test files.
Write set: README.md, CHANGELOG.md; planner-selected acceptance evidence artifact. Conditional test changes only for demonstrated uncovered original AC, through amendment.
Validation: focused TestServeHybridMetadata*, TestProgressiveMetadata*, TestSnapshotV1*, TestSnapshotV2MetadataIntegrity; final: go test ./...; go test -race ./...; go vet ./...; go test -coverpkg=./... -covermode=atomic -coverprofile=coverage.out ./...; go run ./cmd/covcheck. Preserve SOURCE-LINE >=90%, reviews, RED/GREEN references, rollback proof; Gemini observation or exact NOT RUN limitation.
Risks: lifecycle AC-to-test mapping and evidence freshness need integration-owner certification; stale-bound state grants nothing.

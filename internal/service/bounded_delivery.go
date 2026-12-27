package service

import (
	"context"
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jjohnson83853/mcp-bridge/internal/config"
	"github.com/jjohnson83853/mcp-bridge/internal/core"
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
)

const resultPageMaxWidth = uint64(math.MaxUint32)

const projectionRetainedEnvelopeHeadroom = uint64(6)

const pagingMetaKey = "mcp-bridge/paging"

type structuredContentContract struct {
	server             string
	tool               string
	requiredProperties []string
	repairable         bool
	schema             json.RawMessage
	maxObject          map[string]any
	wrapResult         bool
	servedName         string
	executionState     string
}

func emptyContract() structuredContentContract {
	return structuredContentContract{}
}

func outputSchemaContract(server, tool string, schema json.RawMessage) structuredContentContract {
	contract := structuredContentContract{server: server, tool: tool}
	var outputSchema struct {
		Required []string `json:"required"`
	}
	if len(schema) > 0 && json.Unmarshal(schema, &outputSchema) == nil {
		contract.requiredProperties = outputSchema.Required
	}
	return contract
}

func deliverBoundedResult(store *resultStore, result *mcp.CallToolResult, owner resultNamespace, resolve resultOwnerResolver, upstreamCode string, attribution errorAttribution, contract structuredContentContract, projection ...projectionDecision) *mcp.CallToolResult {
	return deliverBoundedResultWithIdentity(store, result, owner, resolve, upstreamCode, nil, attribution, contract, projection...)
}

func deliverBoundedResultWithIdentity(store *resultStore, result *mcp.CallToolResult, owner resultNamespace, resolve resultOwnerResolver, upstreamCode string, identity *resultInvocationIdentity, attribution errorAttribution, contract structuredContentContract, projection ...projectionDecision) *mcp.CallToolResult {
	payload, err := json.Marshal(result)
	if err != nil {
		return errorResultWithAttribution(codeInternalError, "the bridge could not encode the tool result", core.ExecutionUnknown, attribution)
	}
	bounds := store.bounds
	// One shared finalization helper guards every return path below: the
	// tool_is_error/storage stage of bridge_errors_total is recorded exactly
	// once per delivery (R4/AD4, CR7-2). The marshal-error return above the
	// guard records nothing regardless of the input IsError — the bridge-local
	// encode failure replaces the upstream result and no closed stage fits.
	errorServer := attribution.server
	if errorServer == "" {
		errorServer = observe.BridgeServerID
	}
	finalized := false
	recordDelivery := func(retention string) {
		if finalized || store.metrics == nil {
			return
		}
		finalized = true
		if retention != "" {
			// Retention refusal takes precedence over tool_is_error: exactly
			// one increment with the exact result_* code under storage.
			store.metrics.RecordError(errorServer, observe.ErrorStageStorage, retention)
			return
		}
		if result.IsError {
			store.metrics.RecordError(errorServer, observe.ErrorStageToolIsError, observe.ErrorReasonNone)
		}
	}
	var disclosure *projectionDecision
	if len(projection) > 0 {
		decision := projection[0]
		decision.Fields = append([]string(nil), decision.Fields...)
		disclosure = &decision
	}
	var reference any
	if object, ok := result.StructuredContent.(map[string]any); ok && object != nil {
		reference = object
	}
	identityForEntry := resultIdentityForDelivery(identity, owner, projection)
	if uint64(len(payload)) <= bounds.DeliveryCeilingBytes {
		if identity == nil || owner.sessionID == "" || owner.publisher {
			recordDelivery("")
			return result
		}
		if identityForEntry != nil {
			if entry := store.lookupIdentity(owner, resolve, identityForEntry); entry != nil {
				if store.metrics != nil {
					store.metrics.RecordResultReuse("hit")
				}
				if store.logger != nil {
					logPagingEvent(store.logger, "info", "result_reused", "call_tool", "success", map[string]any{"total_bytes": len(entry.payload)})
				}
				recordDelivery("")
				return renderDuplicateReferenceWithSubstitutionLog(entry, attribution, store.logger, store.metrics)
			}
			if store.metrics != nil {
				store.metrics.RecordResultReuse("miss")
			}
		}
		commit := store.commitWithIdentity(owner, resolve, payload, upstreamCode, result.IsError, identityForEntry, reference, contract, identityCommitProjection(identityForEntry, projection)...)
		if store.metrics != nil && commit.retention == "" {
			store.metrics.RecordSmallResultRetained()
		}
		recordDelivery(commit.retention)
		return result
	}

	if owner.sessionID != "" && resolve != nil {
		if _, ok := resolve(owner); !ok {
			retention := "result_namespace_retired"
			if owner.epoch == "" {
				retention = "result_epoch_unresolved"
			}
			recordDelivery(retention)
			return renderResultTerminalWithSubstitutionLog(payload, result.IsError, upstreamCode, retention, bounds, disclosure, reference, attribution, contract, store.logger, store.metrics)
		}
	}
	if identityForEntry != nil {
		if entry := store.lookupIdentity(owner, resolve, identityForEntry); entry != nil {
			if store.metrics != nil {
				store.metrics.RecordResultReuse("hit")
			}
			if store.logger != nil {
				logPagingEvent(store.logger, "info", "result_reused", "call_tool", "success", map[string]any{"total_bytes": len(entry.payload)})
			}
			recordDelivery("")
			return renderDuplicateReferenceWithSubstitutionLog(entry, attribution, store.logger, store.metrics)
		}
		if store.metrics != nil {
			store.metrics.RecordResultReuse("miss")
		}
	}

	commit := store.commitWithIdentity(owner, resolve, payload, upstreamCode, result.IsError, identityForEntry, reference, contract, identityCommitProjection(identityForEntry, projection)...)
	// Post-commit finalization covers every downstream return of this path
	// (retained-result unavailable, preview frame, final terminal) exactly once.
	recordDelivery(commit.retention)
	if commit.handle != "" {
		lookup := store.lookup(commit.handle, owner, resolve, 1)
		if lookup.entry == nil {
			return errorResultWithAttribution(codeInternalError, "the retained tool result is unavailable", core.ExecutionUnknown, attribution)
		}
		if store.logger != nil {
			logPagingEvent(store.logger, "info", "result_paged", "call_tool", "success", map[string]any{"total_bytes": len(payload)})
		}
		frame := renderResultPreview(lookup.entry, attribution)
		recordStructuredContentSubstitution(store.logger, store.metrics, "preview", lookup.entry.contract, lookup.entry.reference, frame.StructuredContent, lookup.entry.projection)
		return frame
	}
	return renderResultTerminalWithSubstitutionLog(payload, result.IsError, upstreamCode, commit.retention, bounds, disclosure, reference, attribution, contract, store.logger, store.metrics)
}

func resultIdentityForDelivery(identity *resultInvocationIdentity, owner resultNamespace, projection []projectionDecision) *resultInvocationIdentity {
	if identity == nil || owner.sessionID == "" || owner.publisher {
		return nil
	}
	if len(projection) > 0 && !projectionDecisionIsZero(projection[0]) {
		return nil
	}
	return identity
}

func projectionDecisionIsZero(decision projectionDecision) bool {
	return !decision.Applied && decision.Entry == "" && decision.Mode == "" && decision.Fields == nil && decision.Reason == "" && !decision.Mutated
}

func identityCommitProjection(identity *resultInvocationIdentity, projection []projectionDecision) []projectionDecision {
	if identity != nil && len(projection) > 0 && projectionDecisionIsZero(projection[0]) {
		return nil
	}
	return projection
}
func pagingMetaMap(metadata map[string]any) map[string]any {
	return map[string]any{pagingMetaKey: metadata}
}

func resultMeasurementBase(reference any, metadata map[string]any, isError bool) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{}},
		StructuredContent: reference,
		Meta:              pagingMetaMap(metadata),
		IsError:           isError,
	}
}

func structuredReferenceForFrame(reference any, contract structuredContentContract, decision *projectionDecision, isError, overDeliveryCeiling bool) any {
	if authoritativeFailureOverCeiling(isError, contract, overDeliveryCeiling) {
		return copyFailureMaxObject(contract)
	}
	if contract.server == "" && contract.tool == "" {
		return reference
	}
	object, ok := reference.(map[string]any)
	if !ok || object == nil || (decision != nil && decision.Mutated) {
		return nil
	}
	return object
}

func authoritativeFailureOverCeiling(isError bool, contract structuredContentContract, overDeliveryCeiling bool) bool {
	return isError && overDeliveryCeiling && contract.repairable && contract.maxObject != nil
}

func repairableFailureFrame(isError bool, contract structuredContentContract) bool {
	return isError && contract.repairable && contract.maxObject != nil
}

func recordStructuredContentSubstitution(logger *observe.Logger, metrics *observe.Metrics, frameKind string, contract structuredContentContract, sourceReference, delivered any, decision *projectionDecision) {
	if contract.tool == "" {
		return
	}
	deliveredObject, isObject := delivered.(map[string]any)
	missing := missingRequiredProperties(contract.requiredProperties, deliveredObject)
	if isObject && len(missing) == 0 {
		return
	}
	omissionReason := "upstream"
	if decision != nil && decision.Mutated {
		omissionReason = "projection"
	} else if !isObject {
		if object, ok := sourceReference.(map[string]any); ok && object != nil {
			omissionReason = "budget"
		}
	}
	if metrics != nil {
		metrics.RecordStructuredContentSubstitution(frameKind)
	}
	if logger != nil {
		logger.Log(observe.Entry{
			Level: "warn", Event: "structured_content_substituted", Server: contract.server,
			Operation: "call_tool", Outcome: "degraded",
			Fields: map[string]any{
				"tool": contract.tool, "frame_kind": frameKind,
				"omission_reason": omissionReason, "missing_properties": missing,
			},
		})
	}
}

func missingRequiredProperties(required []string, delivered map[string]any) []string {
	capacity := len(required)
	if capacity > 32 {
		capacity = 32
	}
	missing := make([]string, 0, capacity)
	for _, property := range required {
		if delivered != nil {
			if _, exists := delivered[property]; exists {
				continue
			}
		}
		index := sort.SearchStrings(missing, property)
		if index < len(missing) && missing[index] == property {
			continue
		}
		if len(missing) == 32 && index == len(missing) {
			continue
		}
		if len(missing) == 32 {
			missing = missing[:31]
		}
		missing = append(missing, "")
		copy(missing[index+1:], missing[index:])
		missing[index] = property
	}
	return missing
}

func renderDuplicateReferenceWithSubstitutionLog(entry *resultEntry, attribution errorAttribution, logger *observe.Logger, metrics *observe.Metrics) *mcp.CallToolResult {
	frame := renderDuplicateReference(entry, attribution)
	recordStructuredContentSubstitution(logger, metrics, "duplicate", entry.contract, entry.reference, frame.StructuredContent, entry.projection)
	return frame
}

func renderResultTerminalWithSubstitutionLog(payload []byte, isError bool, upstreamCode, retention string, bounds config.RetainedResultBounds, decision *projectionDecision, reference any, attribution errorAttribution, contract structuredContentContract, logger *observe.Logger, metrics *observe.Metrics) *mcp.CallToolResult {
	frame := renderResultTerminal(payload, isError, upstreamCode, retention, bounds, decision, reference, attribution, contract)
	recordStructuredContentSubstitution(logger, metrics, "terminal", contract, reference, frame.StructuredContent, decision)
	return frame
}

func resultReferenceFits(reference any, metadata map[string]any, isError bool, upstreamCode string, maxUpstreamCodeBytes, ceiling uint64) bool {
	measured, err := measureResult(resultMeasurementBase(reference, metadata, isError))
	if err != nil {
		return false
	}
	codeWidth := escapedJSONLength(upstreamCode)
	if codeWidth > maxUpstreamCodeBytes {
		return false
	}
	return uint64(measured)+maxUpstreamCodeBytes-codeWidth <= ceiling
}
func guardEmptyBoundedFrame(frame *mcp.CallToolResult, attribution errorAttribution) *mcp.CallToolResult {
	if frame.StructuredContent != nil {
		return frame
	}
	for _, content := range frame.Content {
		text, ok := content.(*mcp.TextContent)
		if ok && text.Text != "" {
			return frame
		}
	}
	return errorResultWithAttribution(codeInternalError, "the bridge could not render the bounded tool result", core.ExecutionUnknown, attribution)
}

func renderDuplicateReference(entry *resultEntry, attribution errorAttribution) *mcp.CallToolResult {
	metadata := map[string]any{
		"already_delivered": true,
		"paging_required":   true,
		"handle":            entry.handle,
		"total_bytes":       uint64(len(entry.payload)),
		"is_error":          entry.isError,
	}
	sizingMetadata := map[string]any{
		"already_delivered": true,
		"paging_required":   true,
		"handle":            entry.handle,
		"total_bytes":       uint64(math.MaxUint64),
		"is_error":          false,
		"upstream_code":     entry.upstreamCode,
	}
	if entry.upstreamCode != "" {
		metadata["upstream_code"] = entry.upstreamCode
	}
	if addProjectionDisclosure(sizingMetadata, entry.projection, entry.upstreamCode, entry.maxUpstreamCodeBytes, entry.previewCeilingBytes) {
		metadata["projection"] = sizingMetadata["projection"]
	}
	overDeliveryCeiling := uint64(len(entry.payload)) > entry.deliveryCeilingBytes
	preserveFailureReference := repairableFailureFrame(entry.isError, entry.contract)
	reference := structuredReferenceForFrame(entry.reference, entry.contract, entry.projection, entry.isError, overDeliveryCeiling)
	fitReference := reference
	if preserveFailureReference {
		fitReference = nil
	}
	content, includesUpstreamCode, includesReference := duplicateResultPrefix(entry.payload, entry.previewCeilingBytes, metadata, sizingMetadata, entry.isError, fitReference)
	if entry.upstreamCode != "" && !includesUpstreamCode {
		delete(metadata, "upstream_code")
	}
	if !includesReference && !preserveFailureReference {
		reference = nil
	}
	return guardEmptyBoundedFrame(&mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: content}},
		StructuredContent: reference,
		Meta:              pagingMetaMap(metadata),
		IsError:           entry.isError,
	}, attribution)
}

func duplicateResultPrefix(payload []byte, ceiling uint64, metadata, sizingMetadata map[string]any, isError bool, reference any) (string, bool, bool) {
	_, includeUpstreamCode := metadata["upstream_code"]
	base := resultMeasurementBase(reference, sizingMetadata, isError)
	measured, err := measureResult(base)
	if err != nil {
		return "", includeUpstreamCode, false
	}
	includesReference := reference != nil
	if uint64(measured) > ceiling && includeUpstreamCode {
		delete(metadata, "upstream_code")
		delete(sizingMetadata, "upstream_code")
		includeUpstreamCode = false
		measured, err = measureResult(base)
	}
	if err == nil && uint64(measured) > ceiling && includesReference {
		base.StructuredContent = nil
		includesReference = false
		measured, err = measureResult(base)
	}
	if err != nil || uint64(measured) > ceiling {
		return "", includeUpstreamCode, includesReference
	}
	actualReference := reference
	if !includesReference {
		actualReference = nil
	}
	actualMeasured, err := measureResult(resultMeasurementBase(actualReference, metadata, isError))
	if err != nil || uint64(actualMeasured) > ceiling {
		return "", includeUpstreamCode, includesReference
	}
	budget := ceiling - uint64(actualMeasured)
	var used uint64
	end := 0
	for offset := 0; offset < len(payload); {
		r, width := utf8.DecodeRune(payload[offset:])
		if r == utf8.RuneError && width == 1 {
			break
		}
		cost := uint64(escapedJSONRuneLength(r))
		if cost > budget-used {
			break
		}
		used += cost
		offset += width
		end = offset
	}
	return string(payload[:end]), includeUpstreamCode, includesReference
}

func renderResultPreview(entry *resultEntry, attribution errorAttribution) *mcp.CallToolResult {
	metadata := map[string]any{
		"paging_required": true,
		"handle":          entry.handle,
		"total_bytes":     uint64(len(entry.payload)),
		"is_error":        entry.isError,
	}
	if entry.upstreamCode != "" {
		metadata["upstream_code"] = entry.upstreamCode
	}
	sizingMetadata := previewSizingMetadata(entry)
	if _, ok := sizingMetadata["projection"]; ok {
		metadata["projection"] = sizingMetadata["projection"]
	}
	overDeliveryCeiling := uint64(len(entry.payload)) > entry.deliveryCeilingBytes
	preserveFailureReference := repairableFailureFrame(entry.isError, entry.contract)
	reference := structuredReferenceForFrame(entry.reference, entry.contract, entry.projection, entry.isError, overDeliveryCeiling)
	fitReference := reference
	if preserveFailureReference {
		fitReference = nil
	} else if !resultReferenceFits(reference, sizingMetadata, entry.isError, entry.upstreamCode, entry.maxUpstreamCodeBytes, entry.previewCeilingBytes) {
		reference = nil
		fitReference = nil
	}
	content := boundedResultPrefix(entry.payload, entry.previewCeilingBytes, sizingMetadata, entry.upstreamCode, entry.maxUpstreamCodeBytes, fitReference, entry.isError)
	return guardEmptyBoundedFrame(&mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: content}},
		StructuredContent: reference,
		Meta:              pagingMetaMap(metadata),
		IsError:           entry.isError,
	}, attribution)
}

func renderResultPage(entry *resultEntry, page int) *mcp.CallToolResult {
	if entry == nil || page < 1 {
		return invalidArgumentsLookup().rejection
	}
	totalPages, start, end := resultPageLayout(entry, page)
	if totalPages == 0 || page > totalPages {
		return invalidArgumentsLookup().rejection
	}
	metadata := map[string]any{
		"handle":          entry.handle,
		"page":            page,
		"total_pages":     totalPages,
		"remaining_pages": totalPages - page,
		"total_bytes":     uint64(len(entry.payload)),
		"remaining_bytes": uint64(len(entry.payload) - end),
		"is_error":        entry.isError,
	}
	if entry.upstreamCode != "" {
		metadata["upstream_code"] = entry.upstreamCode
	}
	addProjectionDisclosure(metadata, entry.projection, entry.upstreamCode, entry.maxUpstreamCodeBytes, entry.deliveryCeilingBytes)
	return &mcp.CallToolResult{
		Content: []mcp.Content{&mcp.TextContent{Text: string(entry.payload[start:end])}},
		Meta:    pagingMetaMap(metadata),
		IsError: entry.isError,
	}
}

func resultPageCount(entry *resultEntry) int {
	total, _, _ := resultPageLayout(entry, 0)
	return total
}

func resultPageLayout(entry *resultEntry, requested int) (total, start, end int) {
	if entry == nil || len(entry.payload) == 0 {
		return 0, 0, 0
	}
	budget, ok := resultEnvelopeContentBudget(pageSizingMetadata(entry), entry.upstreamCode, entry.maxUpstreamCodeBytes, entry.deliveryCeilingBytes)
	if !ok {
		return 0, 0, 0
	}
	for offset := 0; offset < len(entry.payload); {
		total++
		pageStart := offset
		var escapedBytes uint64
		for offset < len(entry.payload) {
			r, width := utf8.DecodeRune(entry.payload[offset:])
			runeBytes := uint64(escapedJSONRuneLength(r))
			if escapedBytes+runeBytes > budget {
				break
			}
			escapedBytes += runeBytes
			offset += width
		}
		if offset == pageStart {
			return 0, 0, 0
		}
		if total == requested {
			start, end = pageStart, offset
		}
	}
	return total, start, end
}

func renderResultTerminal(payload []byte, isError bool, upstreamCode, retention string, bounds config.RetainedResultBounds, decision *projectionDecision, reference any, attribution errorAttribution, contract structuredContentContract) *mcp.CallToolResult {
	sizingMetadata := terminalSizingMetadata(retention, upstreamCode)
	var included []projectionDecision
	if addProjectionDisclosure(sizingMetadata, decision, upstreamCode, bounds.MaxUpstreamCodeBytes, bounds.PreviewCeilingBytes) {
		included = append(included, *decision)
	}
	overDeliveryCeiling := uint64(len(payload)) > bounds.DeliveryCeilingBytes
	preserveFailureReference := repairableFailureFrame(isError, contract)
	reference = structuredReferenceForFrame(reference, contract, decision, isError, overDeliveryCeiling)
	fitReference := reference
	if preserveFailureReference {
		fitReference = nil
	} else if !resultReferenceFits(reference, sizingMetadata, isError, upstreamCode, bounds.MaxUpstreamCodeBytes, bounds.PreviewCeilingBytes) {
		reference = nil
		fitReference = nil
	}

	content := boundedResultPrefix(payload, bounds.PreviewCeilingBytes, sizingMetadata, upstreamCode, bounds.MaxUpstreamCodeBytes, fitReference, isError)
	return guardEmptyBoundedFrame(terminalResult(content, isError, len(payload), retention, upstreamCode, reference, included...), attribution)
}

func terminalResult(content string, isError bool, totalBytes int, retention, upstreamCode string, reference any, projection ...projectionDecision) *mcp.CallToolResult {
	metadata := map[string]any{
		"retention":       retention,
		"execution_state": "executed",
		"total_bytes":     totalBytes,
		"is_error":        isError,
	}
	if upstreamCode != "" {
		metadata["upstream_code"] = upstreamCode
	}
	if len(projection) > 0 {
		metadata["projection"] = projectionDisclosure(projection[0])
	}
	return &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: content}},
		StructuredContent: reference,
		Meta:              pagingMetaMap(metadata),
		IsError:           isError,
	}
}

func previewSizingMetadata(entry *resultEntry) map[string]any {
	metadata := map[string]any{
		"paging_required": true,
		"handle":          entry.handle,
		"total_bytes":     uint64(math.MaxUint64),
		"is_error":        false,
		"upstream_code":   entry.upstreamCode,
	}
	addProjectionDisclosure(metadata, entry.projection, entry.upstreamCode, entry.maxUpstreamCodeBytes, entry.previewCeilingBytes)
	return metadata
}

func pageSizingMetadata(entry *resultEntry) map[string]any {
	metadata := map[string]any{
		"handle":          entry.handle,
		"page":            resultPageMaxWidth,
		"total_pages":     resultPageMaxWidth,
		"remaining_pages": resultPageMaxWidth,
		"total_bytes":     uint64(math.MaxUint64),
		"remaining_bytes": uint64(math.MaxUint64),
		"is_error":        false,
		"upstream_code":   entry.upstreamCode,
	}
	addProjectionDisclosure(metadata, entry.projection, entry.upstreamCode, entry.maxUpstreamCodeBytes, entry.deliveryCeilingBytes)
	return metadata
}

func terminalSizingMetadata(retention, upstreamCode string, projection ...projectionDecision) map[string]any {
	metadata := map[string]any{
		"retention":       "result_aggregate_capacity_exceeded",
		"execution_state": "executed",
		"total_bytes":     uint64(math.MaxUint64),
		"is_error":        false,
		"upstream_code":   upstreamCode,
	}
	if len(projection) > 0 {
		metadata["projection"] = projectionDisclosure(projection[0])
	}
	return metadata
}

func boundedResultPrefix(payload []byte, ceiling uint64, metadata map[string]any, upstreamCode string, maxUpstreamCodeBytes uint64, reference any, isError bool) string {
	measured, err := measureResult(resultMeasurementBase(reference, metadata, isError))
	if err != nil {
		return ""
	}
	codeWidth := escapedJSONLength(upstreamCode)
	if codeWidth > maxUpstreamCodeBytes {
		return ""
	}
	baseBytes := uint64(measured) + maxUpstreamCodeBytes - codeWidth
	if baseBytes >= ceiling {
		return ""
	}
	budget := ceiling - baseBytes
	end := 0
	var used uint64
	for offset := 0; offset < len(payload); {
		r, width := utf8.DecodeRune(payload[offset:])
		cost := uint64(escapedJSONRuneLength(r))
		if used+cost > budget {
			break
		}
		used += cost
		offset += width
		end = offset
	}
	return string(payload[:end])
}

func resultEnvelopeContentBudget(metadata map[string]any, upstreamCode string, maxUpstreamCodeBytes, ceiling uint64) (uint64, bool) {
	measured, err := measureResult(resultMeasurementBase(nil, metadata, false))
	if err != nil {
		return 0, false
	}
	codeWidth := escapedJSONLength(upstreamCode)
	if codeWidth > maxUpstreamCodeBytes {
		return 0, false
	}
	baseBytes := uint64(measured) + maxUpstreamCodeBytes - codeWidth
	if baseBytes >= ceiling {
		return 0, false
	}
	return ceiling - baseBytes, true
}

const projectionMaximumBudgetHandle = "AAAAAAAAAA" + "AAAAAAAAAA" + "AAAAAAAAAA" + "AAAAAAAAAA" + "AAA"

func addProjectionDisclosure(metadata map[string]any, decision *projectionDecision, upstreamCode string, maxUpstreamCodeBytes, ceiling uint64) bool {
	if decision == nil {
		return false
	}
	metadata["projection"] = projectionDisclosure(*decision)
	remaining, ok := resultEnvelopeContentBudget(metadata, upstreamCode, maxUpstreamCodeBytes, ceiling)
	if !ok || remaining <= projectionRetainedEnvelopeHeadroom+escapedJSONLength(upstreamCode) {
		delete(metadata, "projection")
		return false
	}
	return true
}

func projectionFieldsBudget(bounds config.RetainedResultBounds) int {
	decision := projectionDecision{
		Applied: false,
		Entry:   "portainer.docker_proxy /containers/json",
		Mode:    projectionModeFields,
		Fields:  []string{},
		Reason:  projectionReasonStructuredContentNotMirrorable,
	}
	preview := map[string]any{
		"paging_required": true,
		"handle":          projectionMaximumBudgetHandle,
		"total_bytes":     uint64(math.MaxUint64),
		"is_error":        false,
		"upstream_code":   "",
		"projection":      projectionDisclosure(decision),
	}
	page := map[string]any{
		"handle":          projectionMaximumBudgetHandle,
		"page":            resultPageMaxWidth,
		"total_pages":     resultPageMaxWidth,
		"remaining_pages": resultPageMaxWidth,
		"total_bytes":     uint64(math.MaxUint64),
		"remaining_bytes": uint64(math.MaxUint64),
		"is_error":        false,
		"upstream_code":   "",
		"projection":      projectionDisclosure(decision),
	}
	terminal := terminalSizingMetadata("result_aggregate_capacity_exceeded", "", decision)
	budget := 16*67 + 1
	for _, candidate := range []int{
		projectionFieldsBudgetForMetadata(preview, bounds.PreviewCeilingBytes, bounds),
		projectionFieldsBudgetForMetadata(page, bounds.DeliveryCeilingBytes, bounds),
		projectionFieldsBudgetForMetadata(terminal, bounds.PreviewCeilingBytes, bounds),
	} {
		if candidate < budget {
			budget = candidate
		}
	}
	return maxProjectionFieldsBudget(budget)
}

func projectionFieldsBudgetForMetadata(metadata map[string]any, ceiling uint64, bounds config.RetainedResultBounds) int {
	remaining, ok := resultEnvelopeContentBudget(metadata, "", bounds.MaxUpstreamCodeBytes, ceiling)
	if !ok || remaining <= projectionRetainedEnvelopeHeadroom {
		return 0
	}
	fieldBudget := remaining - projectionRetainedEnvelopeHeadroom
	maxInt := int(^uint(0) >> 1)
	if fieldBudget > uint64(maxInt) {
		return maxInt
	}
	return int(fieldBudget)
}

func (t *ToolSurface) boundedCallToolResult(request mcp.Request, result *mcp.CallToolResult, upstreamCode string, attribution errorAttribution, contract structuredContentContract, projection ...projectionDecision) *mcp.CallToolResult {
	return t.boundedCallToolResultWithIdentity(request, result, upstreamCode, nil, attribution, contract, projection...)
}

func (t *ToolSurface) boundedCallToolResultWithIdentity(request mcp.Request, result *mcp.CallToolResult, upstreamCode string, identity *resultInvocationIdentity, attribution errorAttribution, contract structuredContentContract, projection ...projectionDecision) *mcp.CallToolResult {
	if t.cfg.RetainedResults == nil {
		// The no-retained-store wrapper return records tool_is_error exactly
		// once on its own early return; the delegated bounded-delivery path
		// records inside finalization — never both (R4/AD4).
		if result.IsError && t.cfg.Metrics != nil {
			server := attribution.server
			if server == "" {
				server = observe.BridgeServerID
			}
			t.cfg.Metrics.RecordError(server, observe.ErrorStageToolIsError, observe.ErrorReasonNone)
		}
		return result
	}
	t.resultMu.Lock()
	defer t.resultMu.Unlock()
	bounds := t.cfg.RetainedResults()
	upstreamCode = boundedUpstreamCode(upstreamCode, bounds.MaxUpstreamCodeBytes)
	if t.results == nil {
		t.results = newResultStore(bounds, t.logger, t.cfg.Metrics, nil, nil)
	} else {
		t.results.mu.Lock()
		t.results.bounds = bounds
		t.results.mu.Unlock()
	}
	owner, resolve := t.resultOwner(request, true)
	return deliverBoundedResultWithIdentity(t.results, result, owner, resolve, upstreamCode, identity, attribution, contract, projection...)
}

func (t *ToolSurface) sweepRetainedResults() {
	t.resultMu.Lock()
	defer t.resultMu.Unlock()
	if t.results != nil {
		t.results.sweep()
	}
}

// retireRetainedResultNamespace is R7's release-funded retirement trigger.
// A namespace holding no live record completes with zero store effect inside retire.
func (t *ToolSurface) retireRetainedResultNamespace(owner projectionOwner) {
	if owner.kind != projectionSession || owner.epoch == 0 {
		return
	}
	t.resultMu.Lock()
	defer t.resultMu.Unlock()
	if t.results == nil {
		return
	}
	t.results.retire(resultNamespace{
		sessionID: owner.sessionID,
		epoch:     strconv.FormatUint(owner.epoch, 10),
	})
}

func (t *ToolSurface) resultOwner(request mcp.Request, allowUnresolvedEpoch bool) (resultNamespace, resultOwnerResolver) {
	if request == nil || request.GetExtra() == nil || request.GetExtra().Header == nil {
		return publisherResultOwner(t), publisherResultResolver
	}
	sessionID := request.GetExtra().Header.Get(sessionIDHeader)
	if sessionID == "" {
		return publisherResultOwner(t), publisherResultResolver
	}
	owner := resultNamespace{sessionID: sessionID}
	if epoch, ok := requestExposureEpoch(request); ok {
		owner.epoch = strconv.FormatUint(epoch, 10)
	}
	resolve := func(requested resultNamespace) (resultNamespace, bool) {
		if requested != owner || requested.publisher {
			return resultNamespace{}, false
		}
		if requested.epoch == "" && allowUnresolvedEpoch {
			return requested, true
		}
		if requested.epoch == "" {
			return resultNamespace{}, false
		}
		epoch, err := strconv.ParseUint(requested.epoch, 10, 64)
		if err != nil || epoch == 0 {
			return resultNamespace{}, false
		}
		liveOwner := projectionOwner{kind: projectionSession, sessionID: requested.sessionID, epoch: epoch}
		coordinator := t.projectionCoordinator()
		coordinator.barrier.Lock()
		_, live := coordinator.liveOwners[liveOwner]
		coordinator.barrier.Unlock()
		return requested, live
	}
	return owner, resolve
}

func publisherResultOwner(t *ToolSurface) resultNamespace {
	_ = t
	return resultNamespace{publisher: true}
}

func publisherResultResolver(owner resultNamespace) (resultNamespace, bool) {
	return owner, owner.publisher && owner.sessionID == "" && owner.epoch == ""
}

func (t *ToolSurface) retrieveResult(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var input struct {
		Handle json.RawMessage `json:"handle"`
		Page   json.RawMessage `json:"page"`
	}
	if err := decodeStrict(rawArguments(request), &input); err != nil {
		return t.rejectResultRetrieval("invalid_arguments"), nil
	}
	var handle string
	if len(input.Handle) == 0 || json.Unmarshal(input.Handle, &handle) != nil || !validResultHandle(handle) {
		return t.rejectResultRetrieval("invalid_arguments"), nil
	}
	t.resultMu.Lock()
	defer t.resultMu.Unlock()
	if t.results == nil {
		return t.rejectResultRetrieval("invalid_handle"), nil
	}
	owner, resolve := t.resultOwner(request, false)
	lookup := t.results.lookup(handle, owner, resolve, 1)
	if lookup.rejection != nil {
		t.logRetrievalFailure(lookup.code)
		return lookup.rejection, nil
	}
	if lookup.code != "" {
		t.logRetrievalFailure(lookup.code)
		return retrievalCodeResult(lookup.code), nil
	}
	page := 1
	if len(input.Page) > 0 {
		if err := json.Unmarshal(input.Page, &page); err != nil || page < 1 {
			return t.rejectResultRetrieval("invalid_arguments"), nil
		}
	}
	totalPages := resultPageCount(lookup.entry)
	if page > totalPages {
		return t.rejectResultRetrieval("invalid_arguments"), nil
	}
	result := renderResultPage(lookup.entry, page)
	if t.cfg.Metrics != nil {
		t.cfg.Metrics.RecordResultPageServed()
	}
	if t.logger != nil {
		logPagingEvent(t.logger, "info", "result_page_served", "retrieve_result", "success", map[string]any{"page": page, "total_pages": totalPages})
	}
	return result, nil
}

func (t *ToolSurface) rejectResultRetrieval(code string) *mcp.CallToolResult {
	lookup := invalidArgumentsLookup()
	if code == "invalid_handle" {
		lookup = invalidHandleLookup()
	}
	t.logRetrievalFailure(code)
	return lookup.rejection
}

func (t *ToolSurface) logRetrievalFailure(code string) {
	if t.logger == nil {
		return
	}
	message := code
	logPagingEvent(t.logger, "warn", code, "retrieve_result", "error", nil)
	_ = message
}

func retrievalCodeResult(code string) *mcp.CallToolResult {
	message := "result retrieval failed"
	switch code {
	case "result_expired":
		message = "result handle expired"
	case "result_evicted":
		message = "result handle was evicted"
	}
	return errorResult(code, message, core.ExecutionUnknown)
}

func logPagingEvent(logger *observe.Logger, level, event, operation, outcome string, fields map[string]any) {
	logger.Log(observe.Entry{Level: level, Event: event, Operation: operation, Outcome: outcome, Fields: fields})
}

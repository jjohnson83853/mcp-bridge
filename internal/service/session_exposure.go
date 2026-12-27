package service

import (
	"context"
	"sort"
	"strconv"
	"strings"

	"github.com/jjohnson83853/mcp-bridge/internal/auth"
	"github.com/jjohnson83853/mcp-bridge/internal/catalog"
	"github.com/jjohnson83853/mcp-bridge/internal/observe"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const exposureEpochHeaderName = "X-Mcp-Bridge-Exposure-Epoch"

func (t *ToolSurface) registerReceivingMiddleware() {
	t.mu.Lock()
	server := t.server
	if server == nil || t.receivingMiddlewareRegistered {
		t.mu.Unlock()
		return
	}
	t.receivingMiddlewareRegistered = true
	t.mu.Unlock()
	server.AddReceivingMiddleware(t.receivingMiddleware)
}

const (
	exposureClassMissingCarrier       = "missing_carrier"
	exposureClassInvalidCarrier       = "invalid_carrier"
	exposureClassTupleMismatch        = "tuple_mismatch"
	exposureClassOwnerProjectionError = "owner_projection_error"
	exposureClassOther                = "other"
	exposureSiteAdmissionNil          = "admission_nil"
	exposureSitePublisherUnavailable  = "publisher_unavailable"
	exposureSiteAdmissionEpoch        = "admission_epoch"
	exposureSiteAdmissionLiveLookup   = "admission_live_lookup"
	exposureSiteAdmissionEnsure       = "admission_ensure"
	exposureSiteMiddlewareDirectTool  = "middleware_direct_tool"
)

// exposureAdmissionRejection is the AD1 diagnostic sink record. Class is
// the closed-class token; Site is sink/test-only.
type exposureAdmissionRejection struct {
	Class        string
	Site         string
	SDKIDPresent bool
	EpochCount   int
	EpochValid   bool
	LiveAtLookup bool
	RequestID    string
}

func exposureRequestID(request mcp.Request) string {
	if request == nil {
		return ""
	}
	if extra := request.GetExtra(); extra != nil && extra.Header != nil {
		return extra.Header.Get("X-Mcp-Bridge-Internal-Request-Id")
	}
	return ""
}

func (t *ToolSurface) recordExposureRejection(request mcp.Request, class, site string, sdkIDPresent bool, epochCount int, epochValid, liveAtLookup bool) {
	if site != exposureSiteAdmissionNil && t.logger != nil {
		operation := "tools_list"
		if _, ok := request.(*mcp.CallToolRequest); ok {
			operation = "call_tool"
		}
		t.logger.Log(observe.Entry{
			Level: "warn", Event: "exposure_admission_rejected",
			Operation: operation, Outcome: "denied",
			RequestID: exposureRequestID(request),
			Fields: map[string]any{
				"classification": class,
				"sdk_id_present": sdkIDPresent,
				"epoch_count":    epochCount,
			},
		})
	}
	if t.testExposureAdmissionSink == nil {
		return
	}
	t.testExposureAdmissionSink(exposureAdmissionRejection{
		Class: class, Site: site, SDKIDPresent: sdkIDPresent,
		EpochCount: epochCount, EpochValid: epochValid, LiveAtLookup: liveAtLookup,
		RequestID: exposureRequestID(request),
	})
}

func (t *ToolSurface) receivingMiddleware(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, request mcp.Request) (mcp.Result, error) {
		if method == "prompts/list" {
			principal, _ := t.resolvePrincipal(ctx, request)
			result, err := next(ctx, method, request)
			if err != nil || result == nil {
				return result, err
			}
			if list, ok := result.(*mcp.ListPromptsResult); ok && list != nil {
				list.Prompts = t.filterPromptList(principal, list.Prompts)
			}
			return result, nil
		}
		if method == "resources/list" {
			principal, _ := t.resolvePrincipal(ctx, request)
			result, err := next(ctx, method, request)
			if err != nil || result == nil {
				return result, err
			}
			if list, ok := result.(*mcp.ListResourcesResult); ok && list != nil {
				list.Resources = t.filterResourceList(principal, list.Resources)
			}
			return result, nil
		}
		relevant, isList, directTool := t.requiresExposure(method, request)
		if !relevant {
			return next(ctx, method, request)
		}
		principal, _ := t.resolvePrincipal(ctx, request)

		if t.testBeforeExposureAdmission != nil {
			t.testBeforeExposureAdmission()
		}
		projection, err := t.admitExposureRequest(request)
		if err != nil {
			return nil, err
		}
		if directTool != "" {
			if _, visible := projection.byName[directTool]; !visible {
				_, epochCount, epochValid := exposureEpochSnapshot(request)
				sdkPresent := sessionIDOf(request) != ""
				t.recordExposureRejection(request, exposureClassOther, exposureSiteMiddlewareDirectTool, sdkPresent, epochCount, epochValid, sdkPresent)
				return nil, invalidExposureRequest()
			}
		}
		if isList {
			listReq, _ := request.(*mcp.ListToolsRequest)
			cursor := ""
			if listReq != nil && listReq.Params != nil {
				cursor = listReq.Params.Cursor
			}
			result, err := t.ownerToolListPage(projection, cursor, principal)
			if err == nil && result != nil {
				requestID := ""
				if extra := request.GetExtra(); extra != nil && extra.Header != nil {
					requestID = extra.Header.Get("X-Mcp-Bridge-Internal-Request-Id")
				}
				observe.ContributeExposedTools(context.Background(), requestID, len(result.Tools))
			}
			return result, err
		}
		return next(ctx, method, request)
	}
}

func (t *ToolSurface) requiresExposure(method string, request mcp.Request) (relevant, list bool, directTool string) {
	if method == "tools/list" {
		return true, true, ""
	}
	if method != "tools/call" {
		return false, false, ""
	}
	call, ok := request.(*mcp.CallToolRequest)
	if !ok || call == nil || call.Params == nil {
		return false, false, ""
	}
	switch call.Params.Name {
	case catalog.ToolCallTool:
		return false, false, ""
	case catalog.ToolSearchTools, catalog.ToolDescribeTool, catalog.ToolExposeTools, catalog.ToolListCatalog:
		return true, false, ""
	default:
		if t.isProjectedToolName(call.Params.Name) {
			return true, false, call.Params.Name
		}
		return false, false, ""
	}
}

func (t *ToolSurface) isProjectedToolName(name string) bool {
	coordinator := t.projectionCoordinator()
	coordinator.barrier.Lock()
	defer coordinator.barrier.Unlock()
	_, exists := coordinator.union[name]
	return exists
}

func (t *ToolSurface) admitExposureRequest(request mcp.Request) (*toolProjection, error) {
	if request == nil {
		t.recordExposureRejection(request, exposureClassOther, exposureSiteAdmissionNil, false, 0, false, false)
		return nil, invalidExposureRequest()
	}
	if sessionIDOf(request) == "" {
		coordinator := t.projectionCoordinator()
		coordinator.barrier.Lock()
		projection := coordinator.projections[t.publisherOwner]
		coordinator.barrier.Unlock()
		if projection == nil {
			_, epochCount, epochValid := exposureEpochSnapshot(request)
			t.recordExposureRejection(request, exposureClassOther, exposureSitePublisherUnavailable, false, epochCount, epochValid, false)
			return nil, &jsonrpc.Error{
				Code:    jsonrpc.CodeInternalError,
				Message: "exposure unavailable",
			}
		}
		return projection, nil
	}
	epoch, epochCount, valid := exposureEpochSnapshot(request)
	if !valid {
		class := exposureClassInvalidCarrier
		if epochCount == 0 {
			class = exposureClassMissingCarrier
		}
		t.recordExposureRejection(request, class, exposureSiteAdmissionEpoch, true, epochCount, valid, false)
		return nil, invalidExposureRequest()
	}
	sessionID := sessionIDOf(request)
	if sessionID == "" {
		return nil, invalidExposureRequest()
	}
	owner := projectionOwner{kind: projectionSession, sessionID: sessionID, epoch: epoch}
	coordinator := t.projectionCoordinator()
	coordinator.barrier.Lock()
	_, live := coordinator.liveOwners[owner]
	coordinator.barrier.Unlock()
	if !live {
		t.recordExposureRejection(request, exposureClassTupleMismatch, exposureSiteAdmissionLiveLookup, true, epochCount, valid, false)
		return nil, invalidExposureRequest()
	}
	projection, err := t.ensureOwnerProjection(owner)
	if err != nil {
		t.recordExposureRejection(request, exposureClassOwnerProjectionError, exposureSiteAdmissionEnsure, true, epochCount, valid, true)
		if rpcErr, ok := err.(*jsonrpc.Error); ok {
			return nil, rpcErr
		}
		return nil, &jsonrpc.Error{
			Code:    jsonrpc.CodeInternalError,
			Message: "exposure unavailable",
		}
	}
	if t.testAfterExposureAdmission != nil {
		t.testAfterExposureAdmission(owner)
	}
	return projection, nil
}

// exposureEpochSnapshot is the ONLY derivation of epoch/count/validity.
func exposureEpochSnapshot(request mcp.Request) (epoch uint64, count int, valid bool) {
	if request == nil {
		return 0, 0, false
	}
	extra := request.GetExtra()
	if extra == nil || extra.Header == nil {
		return 0, 0, false
	}
	value := ""
	for name, values := range extra.Header {
		if !strings.EqualFold(name, exposureEpochHeaderName) {
			continue
		}
		for _, candidate := range values {
			count++
			value = candidate
		}
	}
	if count != 1 {
		return 0, count, false
	}
	epoch, err := strconv.ParseUint(value, 10, 64)
	if err != nil || epoch == 0 || strconv.FormatUint(epoch, 10) != value {
		return 0, count, false
	}
	return epoch, count, true
}

func requestExposureEpoch(request mcp.Request) (uint64, bool) {
	epoch, _, valid := exposureEpochSnapshot(request)
	return epoch, valid
}

func invalidExposureRequest() error {
	return &jsonrpc.Error{Code: jsonrpc.CodeInvalidRequest, Message: "invalid exposure request"}
}

func (t *ToolSurface) ensureOwnerProjection(owner projectionOwner) (*toolProjection, error) {
	coordinator := t.projectionCoordinator()
	for {
		coordinator.barrier.Lock()
		if _, live := coordinator.liveOwners[owner]; !live {
			coordinator.barrier.Unlock()
			return nil, invalidExposureRequest()
		}
		if projection := coordinator.projections[owner]; projection != nil {
			coordinator.barrier.Unlock()
			return projection, nil
		}
		coordinator.barrier.Unlock()

		if assembly := t.runtime.Current(); assembly != nil {
			if err := t.publishOwnerProjection(owner, assembly); err != nil {
				return nil, err
			}
			continue
		}

		coordinator.publicationMu.Lock()
		coordinator.barrier.Lock()
		if _, live := coordinator.liveOwners[owner]; !live {
			coordinator.barrier.Unlock()
			coordinator.publicationMu.Unlock()
			return nil, invalidExposureRequest()
		}
		if projection := coordinator.projections[owner]; projection != nil {
			coordinator.barrier.Unlock()
			coordinator.publicationMu.Unlock()
			return projection, nil
		}
		if t.runtime.Current() != nil {
			coordinator.barrier.Unlock()
			coordinator.publicationMu.Unlock()
			continue
		}
		topKDefault, topKMax := t.searchBounds()
		projection, err := prepareProjection(owner, nil, 0, nil, nil, topKDefault, topKMax)
		var delta registryDelta
		if err == nil {
			delta, err = coordinator.replaceProjectionLocked(owner, projection)
		}
		coordinator.barrier.Unlock()
		if err == nil {
			t.applyRegistryDelta(delta)
		}
		coordinator.publicationMu.Unlock()
		if err != nil {
			return nil, err
		}
	}
}

func (t *ToolSurface) ownerToolListPage(projection *toolProjection, cursor string, principals ...*auth.Principal) (*mcp.ListToolsResult, error) {
	var principal *auth.Principal
	if len(principals) > 0 {
		principal = principals[0]
	}
	tools := make([]*mcp.Tool, 0, len(t.builtinTools)+len(projection.tools))
	tools = append(tools, t.builtinTools...)
	for _, tool := range projection.tools {
		if t.cfg.Policy.Enabled {
			projected, ok := projection.byName[tool.Name]
			if !ok || projected.binding == nil || !t.allowsTool(principal, projected.binding.ServerID, projected.binding.RawName) {
				continue
			}
		}
		tools = append(tools, tool)
	}
	sort.Slice(tools, func(i, j int) bool {
		return tools[i].Name < tools[j].Name
	})

	pageSize := t.pageSize
	if pageSize <= 0 {
		pageSize = mcp.DefaultPageSize
	}
	total := len(tools)
	offset := 0
	if cursor != "" {
		var err error
		offset, err = decodeAndValidateCursor(t.processSecret, cursor, projection.owner.epoch, projection.generation, pageSize, total)
		if err != nil {
			return nil, err
		}
	}
	end := offset + pageSize
	if end > total {
		end = total
	}
	pageItems := tools[offset:end]
	nextCursor := ""
	if end < total {
		nextCursor = encodeCursor(t.processSecret, projection.owner.epoch, projection.generation, uint64(end))
	}
	return &mcp.ListToolsResult{Cacheable: mcp.Cacheable{TTLMs: 0, CacheScope: "private"}, Tools: pageItems, NextCursor: nextCursor}, nil
}

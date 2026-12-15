package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/jjohnson83853/mcp-bridge/internal/observe"
)

// Presentation-only schema normalization (R11-R13, DC-15/DC-16/DC-32/DC-38/
// DC-41/DC-45/DC-49/DC-52). The stored schema remains byte-identical and is
// the sole basis for validation, indexing and dispatch; this transform runs
// only at describe_tool and tools/list descriptor presentation sites. Any
// doubt degrades to the original bytes with a bounded fallback reason in
// {cycle, oversize, error, budget}.
const (
	schemaNormMaxInputBytes     = 1 << 20
	schemaNormMaxOutputBytes    = 512 << 10
	schemaNormMaxDefsEntries    = 64
	schemaNormMaxExpansionDepth = 16
	schemaNormMaxExpansionNodes = 8192
	schemaNormMaxExpansionBytes = 512 << 10
)

// Fallback reasons (DC-38): the complete closed set.
const (
	schemaFallbackCycle    = "cycle"
	schemaFallbackOversize = "oversize"
	schemaFallbackError    = "error"
	schemaFallbackBudget   = "budget"
)

type normFailure struct{ reason string }

func (e *normFailure) Error() string { return e.reason }

func failNorm(reason string) error { return &normFailure{reason: reason} }

// schemaNormalizationFallbackCounter is the process-scoped counter hook for
// whole-schema normalization fallbacks, mirroring the observe log-violation
// binding. A nil hook disables counting; presentation still falls back.
var schemaNormalizationFallbackCounter atomic.Pointer[func(operation, reason string)]

// BindSchemaNormalizationFallbackCounter installs the fallback counter hook.
// Passing nil clears the binding.
func BindSchemaNormalizationFallbackCounter(counter func(operation, reason string)) {
	if counter == nil {
		schemaNormalizationFallbackCounter.Store(nil)
		return
	}
	schemaNormalizationFallbackCounter.Store(&counter)
}

func reportSchemaNormalizationFallback(operation, reason string) {
	if counter := schemaNormalizationFallbackCounter.Load(); counter != nil {
		(*counter)(operation, reason)
	}
}

// presentedSchemaWithLogger normalizes raw for presentation and, on
// whole-schema fallback, reports the counter hook and — when logger is
// non-nil — emits the debug schema_normalization_fallback record (stdout
// lane) with Fields failure=<reason>. The returned bytes are presented
// bytes only; the stored schema is never modified. This is the
// logger-bearing form the tools/list descriptor producer uses (DC-58).
func presentedSchemaWithLogger(operation string, raw []byte, logger *observe.Logger) []byte {
	presented, reason := normalizeSchemaForPresentation(raw)
	if reason != "" {
		reportSchemaNormalizationFallback(operation, reason)
		if logger != nil {
			logger.Log(observe.Entry{
				Level:     "debug",
				Event:     "schema_normalization_fallback",
				Operation: operation,
				Outcome:   "degraded",
				Fields:    map[string]any{"failure": reason},
			})
		}
	}
	return presented
}

// presentedSchema normalizes raw for presentation at a descriptor site and
// reports any whole-schema fallback to the counter hook only. Callers
// without a logger use this nil-logger form.
func presentedSchema(operation string, raw []byte) []byte {
	return presentedSchemaWithLogger(operation, raw, nil)
}

// presentSchema normalizes raw for presentation and, on whole-schema
// fallback, emits the debug schema_normalization_fallback record (stdout
// lane) in addition to the counter hook. The returned bytes are presented
// bytes only; the stored schema is never modified.
func (t *ToolSurface) presentSchema(operation string, raw []byte) []byte {
	var logger *observe.Logger
	if t != nil {
		logger = t.logger
	}
	return presentedSchemaWithLogger(operation, raw, logger)
}

func isSingleSchemaKey(key string) bool {
	switch key {
	case "items", "additionalProperties", "additionalItems", "propertyNames",
		"contains", "not", "if", "then", "else",
		"unevaluatedProperties", "unevaluatedItems", "contentSchema":
		return true
	}
	return false
}

func isSchemaMapKey(key string) bool {
	switch key {
	case "properties", "patternProperties", "dependentSchemas", "$defs", "definitions":
		return true
	}
	return false
}

func isSchemaArrayKey(key string) bool {
	switch key {
	case "anyOf", "oneOf", "allOf", "prefixItems":
		return true
	}
	return false
}

// Instance-data keywords hold values, not schemas: never transformed.
func isInstanceDataKey(key string) bool {
	switch key {
	case "default", "const", "examples", "enum":
		return true
	}
	return false
}

func escapePointerSegment(seg string) string {
	seg = strings.ReplaceAll(seg, "~", "~0")
	return strings.ReplaceAll(seg, "/", "~1")
}

func unescapePointerSegment(seg string) string {
	if unescaped, err := url.PathUnescape(seg); err == nil {
		seg = unescaped
	}
	seg = strings.ReplaceAll(seg, "~1", "/")
	return strings.ReplaceAll(seg, "~0", "~")
}

func resolveSchemaID(base, idRef string) string {
	idRef = strings.SplitN(idRef, "#", 2)[0]
	if base == "" {
		return idRef
	}
	baseURL, err := url.Parse(base)
	if err != nil || baseURL.Scheme == "" {
		return idRef
	}
	refURL, err := url.Parse(idRef)
	if err != nil {
		return idRef
	}
	resolved := baseURL.ResolveReference(refURL)
	resolved.Fragment = ""
	return resolved.String()
}

type schemaResourceInfo struct {
	id   string
	path string
	node any
}

type schemaRefIndex struct {
	rootRes    *schemaResourceInfo
	byID       map[string]*schemaResourceInfo
	nodeRes    map[string]*schemaResourceInfo
	nodeByPath map[string]any
	anchors    map[*schemaResourceInfo]map[string][]string
	allAnchors map[string][]string
	defsCount  int
}

// buildSchemaRefIndex walks root assigning JSON-Pointer paths and recording
// resources ($id boundaries), anchors and union $defs cardinality. When
// schemaOnly is set, only schema positions are walked (instance-data and
// unknown-keyword subtrees are opaque); otherwise the whole tree is walked
// (retention collection must see references under unknown keywords).
func buildSchemaRefIndex(root any, schemaOnly bool) *schemaRefIndex {
	idx := &schemaRefIndex{
		byID:       map[string]*schemaResourceInfo{},
		nodeRes:    map[string]*schemaResourceInfo{},
		nodeByPath: map[string]any{},
		anchors:    map[*schemaResourceInfo]map[string][]string{},
		allAnchors: map[string][]string{},
	}
	idx.rootRes = &schemaResourceInfo{id: "", path: "", node: root}
	idx.walk(root, "", idx.rootRes, schemaOnly, idx)
	return idx
}

func (idx *schemaRefIndex) walk(v any, path string, current *schemaResourceInfo, schemaOnly bool, self *schemaRefIndex) {
	self.nodeByPath[path] = v
	res := current
	if m, ok := v.(map[string]any); ok {
		if idValue, ok := m["$id"].(string); ok {
			resolved := resolveSchemaID(current.id, idValue)
			if existing, exists := self.byID[resolved]; exists && resolved != "" {
				res = existing
			} else {
				res = &schemaResourceInfo{id: resolved, path: path, node: v}
				if resolved != "" {
					self.byID[resolved] = res
				}
				if path == "" {
					self.rootRes = res
				}
			}
		}
		self.nodeRes[path] = res
		if defs, ok := m["$defs"].(map[string]any); ok {
			self.defsCount += len(defs)
		}
		for _, anchorKey := range []string{"$anchor", "$dynamicAnchor"} {
			if anchor, ok := m[anchorKey].(string); ok && anchor != "" {
				if self.anchors[res] == nil {
					self.anchors[res] = map[string][]string{}
				}
				self.anchors[res][anchor] = append(self.anchors[res][anchor], path)
				self.allAnchors[anchor] = append(self.allAnchors[anchor], path)
			}
		}
		for key, child := range m {
			childPath := path + "/" + escapePointerSegment(key)
			switch {
			case schemaOnly && isInstanceDataKey(key):
				// Opaque instance data.
			case schemaOnly && !isSingleSchemaKey(key) && !isSchemaMapKey(key) && !isSchemaArrayKey(key):
				// Unknown keyword subtree: not a schema position.
			case isSchemaMapKey(key) || !schemaOnly:
				if childMap, ok := child.(map[string]any); ok && schemaOnly {
					for entryKey, entryValue := range childMap {
						self.walk(entryValue, childPath+"/"+escapePointerSegment(entryKey), res, schemaOnly, self)
					}
				} else {
					self.walk(child, childPath, res, schemaOnly, self)
				}
			default:
				self.walk(child, childPath, res, schemaOnly, self)
			}
		}
		return
	}
	self.nodeRes[path] = res
	if arr, ok := v.([]any); ok {
		for i, elem := range arr {
			self.walk(elem, path+"/"+strconv.Itoa(i), res, schemaOnly, self)
		}
	}
}

func pointerLookup(root any, pointer string) (any, bool) {
	if pointer == "" {
		return root, true
	}
	if !strings.HasPrefix(pointer, "/") {
		return nil, false
	}
	current := root
	for _, rawSeg := range strings.Split(pointer[1:], "/") {
		seg := unescapePointerSegment(rawSeg)
		switch node := current.(type) {
		case map[string]any:
			next, ok := node[seg]
			if !ok {
				return nil, false
			}
			current = next
		case []any:
			index, err := strconv.Atoi(seg)
			if err != nil || index < 0 || index >= len(node) {
				return nil, false
			}
			current = node[index]
		default:
			return nil, false
		}
	}
	return current, true
}

// resolveRef classifies ref against the index. external=true means the
// reference genuinely targets a different document (passthrough, no
// retention). A non-nil error means an in-document reference that cannot be
// established (whole-schema fallback, reason error, DC-49).
func (idx *schemaRefIndex) resolveRef(ref string, fromRes *schemaResourceInfo) (targetPath string, targetRes *schemaResourceInfo, external bool, err error) {
	base, frag, _ := strings.Cut(ref, "#")
	var res *schemaResourceInfo
	switch {
	case base == "":
		res = fromRes
	default:
		var resolved string
		if fromRes.id == "" {
			parsed, parseErr := url.Parse(base)
			if parseErr != nil || parsed.Scheme == "" {
				return "", nil, true, nil
			}
			resolved = base
		} else {
			resolved = resolveSchemaID(fromRes.id, base)
		}
		if found, ok := idx.byID[resolved]; ok {
			res = found
		} else if resolved == fromRes.id && fromRes.id != "" {
			res = fromRes
		} else {
			return "", nil, true, nil
		}
	}
	if res == nil {
		res = idx.rootRes
	}
	switch {
	case frag == "":
		return res.path, res, false, nil
	case strings.HasPrefix(frag, "/"):
		if _, ok := pointerLookup(res.node, frag); !ok {
			return "", nil, false, errUnresolvableRef
		}
		canonical := res.path
		for _, rawSeg := range strings.Split(frag[1:], "/") {
			canonical += "/" + escapePointerSegment(unescapePointerSegment(rawSeg))
		}
		return canonical, res, false, nil
	default:
		name := frag
		if unescaped, uerr := url.PathUnescape(frag); uerr == nil {
			name = unescaped
		}
		paths := idx.anchors[res][name]
		if len(paths) == 0 {
			return "", nil, false, errUnresolvableRef
		}
		return paths[0], res, false, nil
	}
}

var errUnresolvableRef = &normFailure{reason: schemaFallbackError}

func cloneNormValue(v any) any {
	switch value := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(value))
		for k, elem := range value {
			out[k] = cloneNormValue(elem)
		}
		return out
	case []any:
		out := make([]any, len(value))
		for i, elem := range value {
			out[i] = cloneNormValue(elem)
		}
		return out
	default:
		return v
	}
}

func countNormNodes(v any) int {
	switch value := v.(type) {
	case map[string]any:
		total := 1
		for _, elem := range value {
			total += countNormNodes(elem)
		}
		return total
	case []any:
		total := 1
		for _, elem := range value {
			total += countNormNodes(elem)
		}
		return total
	default:
		return 1
	}
}

type schemaNormalizer struct {
	idx   *schemaRefIndex
	nodes int
	bytes int
}

// charge materializes one inlined/collapsed copy against the expansion-work
// budget (DC-45): only inlined/collapsed copies are charged, never
// untouched passthrough nodes.
func (n *schemaNormalizer) charge(node any) error {
	n.nodes += countNormNodes(node)
	if encoded, err := json.Marshal(node); err == nil {
		n.bytes += len(encoded)
	}
	if n.nodes > schemaNormMaxExpansionNodes || n.bytes > schemaNormMaxExpansionBytes {
		return failNorm(schemaFallbackBudget)
	}
	return nil
}

func (n *schemaNormalizer) resourceAt(path string) *schemaResourceInfo {
	if res, ok := n.idx.nodeRes[path]; ok && res != nil {
		return res
	}
	return n.idx.rootRes
}

// norm transforms one schema-position value at origPath in the ORIGINAL
// tree. depth is the current $ref expansion depth; active holds original
// target paths currently being expanded (cycle detection).
func (n *schemaNormalizer) norm(v any, path string, depth int, active map[string]bool) (any, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return v, nil
	}
	if len(m) == 1 {
		if refValue, ok := m["$ref"].(string); ok {
			return n.inlineRef(refValue, path, depth, active)
		}
	}
	out := make(map[string]any, len(m))
	for key, child := range m {
		childPath := path + "/" + escapePointerSegment(key)
		switch {
		case isInstanceDataKey(key):
			out[key] = cloneNormValue(child)
		case isSingleSchemaKey(key):
			normalized, err := n.normSchemaChild(child, childPath, depth, active)
			if err != nil {
				return nil, err
			}
			out[key] = normalized
		case isSchemaMapKey(key):
			childMap, isMap := child.(map[string]any)
			if !isMap {
				out[key] = cloneNormValue(child)
				continue
			}
			normalizedMap := make(map[string]any, len(childMap))
			for entryKey, entryValue := range childMap {
				normalized, err := n.normSchemaChild(entryValue, childPath+"/"+escapePointerSegment(entryKey), depth, active)
				if err != nil {
					return nil, err
				}
				normalizedMap[entryKey] = normalized
			}
			out[key] = normalizedMap
		case isSchemaArrayKey(key):
			childArr, isArr := child.([]any)
			if !isArr {
				out[key] = cloneNormValue(child)
				continue
			}
			normalizedArr := make([]any, len(childArr))
			for i, elem := range childArr {
				normalized, err := n.normSchemaChild(elem, childPath+"/"+strconv.Itoa(i), depth, active)
				if err != nil {
					return nil, err
				}
				normalizedArr[i] = normalized
			}
			out[key] = normalizedArr
		default:
			out[key] = cloneNormValue(child)
		}
	}
	return n.applyCompositions(out)
}

func (n *schemaNormalizer) normSchemaChild(v any, path string, depth int, active map[string]bool) (any, error) {
	switch v.(type) {
	case map[string]any:
		return n.norm(v, path, depth, active)
	default:
		return cloneNormValue(v), nil
	}
}

func (n *schemaNormalizer) inlineRef(ref string, path string, depth int, active map[string]bool) (any, error) {
	fromRes := n.resourceAt(path)
	targetPath, _, external, err := n.idx.resolveRef(ref, fromRes)
	if err != nil {
		return nil, err
	}
	if external {
		return map[string]any{"$ref": ref}, nil
	}
	if active[targetPath] {
		return nil, failNorm(schemaFallbackCycle)
	}
	if depth+1 > schemaNormMaxExpansionDepth {
		return nil, failNorm(schemaFallbackBudget)
	}
	targetNode, ok := n.idx.nodeByPath[targetPath]
	if !ok {
		return nil, failNorm(schemaFallbackError)
	}
	if err := n.charge(targetNode); err != nil {
		return nil, err
	}
	active[targetPath] = true
	defer delete(active, targetPath)
	return n.norm(targetNode, targetPath, depth+1, active)
}

func isNullBranch(m map[string]any) bool {
	if len(m) != 1 {
		return false
	}
	typeValue, ok := m["type"].(string)
	return ok && typeValue == "null"
}

func hasNullType(arr []any) bool {
	for _, elem := range arr {
		if s, ok := elem.(string); ok && s == "null" {
			return true
		}
	}
	return false
}

// applyCompositions performs the trivial-wrapper and nullable-collapse
// transforms on an already-normalized schema object. Outer siblings win
// over branch keys; derived nullable:true wins over the non-null branch.
func (n *schemaNormalizer) applyCompositions(m map[string]any) (any, error) {
	for _, key := range []string{"anyOf", "oneOf"} {
		if arr, ok := m[key].([]any); ok && len(arr) == 0 {
			delete(m, key)
		}
	}
	for _, key := range []string{"anyOf", "oneOf", "allOf"} {
		arr, ok := m[key].([]any)
		if !ok || len(arr) != 1 {
			continue
		}
		branch, ok := arr[0].(map[string]any)
		if !ok {
			continue
		}
		if err := n.charge(branch); err != nil {
			return nil, err
		}
		merged := make(map[string]any, len(branch)+len(m))
		for k, v := range branch {
			merged[k] = v
		}
		for k, v := range m {
			if k != key {
				merged[k] = v
			}
		}
		m = merged
	}
	for _, key := range []string{"anyOf", "oneOf"} {
		arr, ok := m[key].([]any)
		if !ok || len(arr) != 2 {
			continue
		}
		left, leftOK := arr[0].(map[string]any)
		right, rightOK := arr[1].(map[string]any)
		if !leftOK || !rightOK {
			continue
		}
		var branch map[string]any
		switch {
		case isNullBranch(left) && !isNullBranch(right):
			branch = right
		case isNullBranch(right) && !isNullBranch(left):
			branch = left
		default:
			continue
		}
		if err := n.charge(branch); err != nil {
			return nil, err
		}
		result := make(map[string]any, len(branch)+len(m))
		for k, v := range branch {
			result[k] = v
		}
		switch typeValue := result["type"].(type) {
		case string:
			if typeValue != "null" {
				result["type"] = []any{typeValue, "null"}
			}
		case []any:
			if !hasNullType(typeValue) {
				extended := make([]any, len(typeValue), len(typeValue)+1)
				copy(extended, typeValue)
				result["type"] = append(extended, "null")
			}
		}
		if _, hasNullable := m["nullable"]; !hasNullable {
			result["nullable"] = true
		}
		for k, v := range m {
			if k != key {
				result[k] = v
			}
		}
		m = result
	}
	return m, nil
}

type defsBlockInfo struct {
	blockPath string
	entries   map[string]string // entry name -> entry path
}

// collectDefsBlocks lists every $defs block in a presented tree with entry
// paths, for per-resource retention pruning (DC-41/DC-52).
func collectDefsBlocks(root any) []defsBlockInfo {
	var blocks []defsBlockInfo
	var visit func(v any, path string)
	visit = func(v any, path string) {
		switch node := v.(type) {
		case map[string]any:
			if defs, ok := node["$defs"].(map[string]any); ok {
				block := defsBlockInfo{blockPath: path + "/$defs", entries: map[string]string{}}
				for name := range defs {
					block.entries[name] = block.blockPath + "/" + escapePointerSegment(name)
				}
				blocks = append(blocks, block)
			}
			for key, child := range node {
				if isInstanceDataKey(key) {
					continue
				}
				visit(child, path+"/"+escapePointerSegment(key))
			}
		case []any:
			for i, elem := range node {
				visit(elem, path+"/"+strconv.Itoa(i))
			}
		}
	}
	visit(root, "")
	return blocks
}

func owningDefsEntry(blocks []defsBlockInfo, targetPath string) string {
	best := ""
	for _, block := range blocks {
		for _, entryPath := range block.entries {
			if targetPath == entryPath || strings.HasPrefix(targetPath, entryPath+"/") {
				if len(entryPath) > len(best) {
					best = entryPath
				}
			}
		}
	}
	return best
}

// retainPresentedDefs computes the transitive per-resource $defs retention
// closure over the presented tree (DC-41): roots are references outside
// $defs entries; closure follows references inside retained entries,
// including passthrough and unknown-keyword subtrees. Any remaining
// in-document reference that cannot be established (including $dynamicRef
// anchors, DC-49) fails the whole presentation with reason error.
func retainPresentedDefs(root any) (map[string]bool, error) {
	idx := buildSchemaRefIndex(root, false)
	blocks := collectDefsBlocks(root)
	retained := map[string]bool{}
	entryPaths := map[string]bool{}
	for _, block := range blocks {
		for _, entryPath := range block.entries {
			entryPaths[entryPath] = true
		}
	}
	for {
		added := false
		err := collectPresentedRefs(root, "", idx.rootRes, idx, blocks, entryPaths, retained, &added)
		if err != nil {
			return nil, err
		}
		if !added {
			return retained, nil
		}
	}
}

func collectPresentedRefs(v any, path string, current *schemaResourceInfo, idx *schemaRefIndex, blocks []defsBlockInfo, entryPaths map[string]bool, retained map[string]bool, added *bool) error {
	switch node := v.(type) {
	case map[string]any:
		res := current
		if nodeRes, ok := idx.nodeRes[path]; ok && nodeRes != nil {
			res = nodeRes
		}
		if refValue, ok := node["$ref"].(string); ok {
			if err := markRefRetained(refValue, res, idx, blocks, retained, added); err != nil {
				return err
			}
		}
		if dynValue, ok := node["$dynamicRef"].(string); ok {
			if err := markDynamicRefRetained(dynValue, idx, blocks, retained, added); err != nil {
				return err
			}
		}
		for key, child := range node {
			if isInstanceDataKey(key) {
				// Instance data is not a schema reference (DC-41 roots are
				// schema references only).
				continue
			}
			childPath := path + "/" + escapePointerSegment(key)
			if entryPaths[childPath] && !retained[childPath] {
				continue
			}
			if err := collectPresentedRefs(child, childPath, res, idx, blocks, entryPaths, retained, added); err != nil {
				return err
			}
		}
	case []any:
		for i, elem := range node {
			if err := collectPresentedRefs(elem, path+"/"+strconv.Itoa(i), current, idx, blocks, entryPaths, retained, added); err != nil {
				return err
			}
		}
	}
	return nil
}

func markRefRetained(ref string, fromRes *schemaResourceInfo, idx *schemaRefIndex, blocks []defsBlockInfo, retained map[string]bool, added *bool) error {
	targetPath, _, external, err := idx.resolveRef(ref, fromRes)
	if err != nil {
		return err
	}
	if external {
		return nil
	}
	if entry := owningDefsEntry(blocks, targetPath); entry != "" && !retained[entry] {
		retained[entry] = true
		*added = true
	}
	return nil
}

func markDynamicRefRetained(ref string, idx *schemaRefIndex, blocks []defsBlockInfo, retained map[string]bool, added *bool) error {
	_, frag, _ := strings.Cut(ref, "#")
	if strings.HasPrefix(frag, "/") {
		return markRefRetained(ref, idx.rootRes, idx, blocks, retained, added)
	}
	name := frag
	if unescaped, err := url.PathUnescape(frag); err == nil {
		name = unescaped
	}
	paths := idx.allAnchors[name]
	if len(paths) == 0 {
		return failNorm(schemaFallbackError)
	}
	// Dynamic anchors are scope-dependent: retain every anchor def with
	// this name so no dynamic resolution can dangle (DC-49).
	for _, anchorPath := range paths {
		if entry := owningDefsEntry(blocks, anchorPath); entry != "" && !retained[entry] {
			retained[entry] = true
			*added = true
		}
	}
	return nil
}

func prunePresentedDefs(v any, path string, retained map[string]bool) any {
	switch node := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(node))
		for key, child := range node {
			childPath := path + "/" + escapePointerSegment(key)
			if isInstanceDataKey(key) {
				out[key] = cloneNormValue(child)
				continue
			}
			if key == "$defs" {
				defsMap, ok := child.(map[string]any)
				if !ok {
					out[key] = cloneNormValue(child)
					continue
				}
				kept := make(map[string]any, len(defsMap))
				for entryName, entryValue := range defsMap {
					entryPath := childPath + "/" + escapePointerSegment(entryName)
					if retained[entryPath] {
						kept[entryName] = prunePresentedDefs(entryValue, entryPath, retained)
					}
				}
				if len(kept) > 0 {
					out[key] = kept
				}
				continue
			}
			out[key] = prunePresentedDefs(child, childPath, retained)
		}
		return out
	case []any:
		out := make([]any, len(node))
		for i, elem := range node {
			out[i] = prunePresentedDefs(elem, path+"/"+strconv.Itoa(i), retained)
		}
		return out
	default:
		return v
	}
}

func normFailureReason(err error) string {
	var failure *normFailure
	if errors.As(err, &failure) {
		return failure.reason
	}
	return schemaFallbackError
}

// normalizeSchemaForPresentation returns presentation bytes for raw plus a
// fallback reason ("" on success). On any fallback the returned bytes are
// the original raw bytes verbatim (DC-15/DC-38).
func normalizeSchemaForPresentation(raw []byte) ([]byte, string) {
	if len(raw) == 0 {
		return raw, ""
	}
	if len(raw) > schemaNormMaxInputBytes {
		return raw, schemaFallbackOversize
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var root any
	if err := decoder.Decode(&root); err != nil {
		return raw, schemaFallbackError
	}
	if decoder.More() {
		return raw, schemaFallbackError
	}
	if _, isObject := root.(map[string]any); !isObject {
		return raw, ""
	}
	idx := buildSchemaRefIndex(root, true)
	if idx.defsCount > schemaNormMaxDefsEntries {
		return raw, schemaFallbackOversize
	}
	normalizer := &schemaNormalizer{idx: idx}
	presented, err := normalizer.norm(root, "", 0, map[string]bool{})
	if err != nil {
		return raw, normFailureReason(err)
	}
	retained, err := retainPresentedDefs(presented)
	if err != nil {
		return raw, normFailureReason(err)
	}
	pruned := prunePresentedDefs(presented, "", retained)
	if reflect.DeepEqual(pruned, root) {
		// No transform fired: present the stored bytes verbatim rather
		// than a re-encoding (strongest form of DC-15 equality).
		if len(raw) > schemaNormMaxOutputBytes {
			return raw, schemaFallbackOversize
		}
		return raw, ""
	}
	encoded, err := json.Marshal(pruned)
	if err != nil {
		return raw, schemaFallbackError
	}
	if len(encoded) > schemaNormMaxOutputBytes {
		return raw, schemaFallbackOversize
	}
	if len(encoded) == 0 {
		return raw, ""
	}
	return encoded, ""
}

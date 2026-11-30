package catalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/big"
	"net/url"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/jsonschema-go/jsonschema"
)

func ValidateSchema(schemaJSON, instanceJSON string) error {
	_, resolved, err := resolveSchemaWithDocument(schemaJSON)
	if err != nil {
		return err
	}
	instance, err := decodeExactInstance(instanceJSON)
	if err != nil {
		return err
	}
	if err := resolved.Validate(instance); err != nil {
		return fmt.Errorf("invalid instance: %w", err)
	}
	return nil
}

// ValidateSchemaDocument reports whether a JSON Schema document is a resolvable
// schema. It is the admission check applied wherever a stored tool schema is
// about to be used - the describe validation status and the call admission -
// because only a resolvable schema can decide whether arguments are sound.
func ValidateSchemaDocument(schemaJSON string) error {
	_, err := resolveSchema(schemaJSON)
	return err
}

// ValidateSchemaStructure reports whether a JSON Schema document is structurally
// valid in the pinned dialect, without requiring its references to resolve. It
// is the durable catalog's admission check: a schema the bridge cannot resolve
// is still searchable and describable, and the catalog must serve it verbatim
// before and after a restart (plan §4.4, §4.5, §4.9, AC-10), which requires
// storage to retain it. Resolvability is demanded only where a schema is
// actually applied to arguments.
func ValidateSchemaStructure(schemaJSON string) error {
	_, err := decodeSchema(schemaJSON)
	return err
}

func decodeSchema(schemaJSON string) (*jsonschema.Schema, error) {
	var schema jsonschema.Schema
	if err := json.Unmarshal([]byte(schemaJSON), &schema); err != nil {
		return nil, fmt.Errorf("decode JSON Schema: %w", err)
	}
	return &schema, nil
}

func resolveSchema(schemaJSON string) (*jsonschema.Resolved, error) {
	_, resolved, err := resolveSchemaWithDocument(schemaJSON)
	return resolved, err
}

func exactNumbers(value any) (any, error) {
	switch typed := value.(type) {
	case json.Number:
		text := typed.String()
		exact, ok := new(big.Rat).SetString(text)
		if !ok {
			return nil, fmt.Errorf("invalid JSON number")
		}
		if exact.IsInt() {
			integer := new(big.Int).Set(exact.Num())
			if integer.IsInt64() {
				return integer.Int64(), nil
			}
			if integer.Sign() > 0 && integer.BitLen() <= 64 {
				return integer.Uint64(), nil
			}
		}
		// jsonschema-go recognizes numbers only through Go's numeric kinds, so
		// a bare json.Number is validated as a string. Fractions and
		// out-of-range integers must become float64 for sound type checks.
		// Conversion is only used where it cannot lose information a check
		// depends on: below 2^53 a double still resolves every integer, and
		// larger non-integral values keep their exact decimal form so numeric
		// bounds remain exact. Literals outside float64 range stay raw and are
		// then rejected by type rather than silently rounding.
		fraction, err := typed.Float64()
		if err != nil {
			return typed, nil
		}
		if exact.IsInt() || math.Abs(fraction) < 1<<53 {
			return fraction, nil
		}
		return typed, nil
	case []any:
		result := make([]any, len(typed))
		for i, item := range typed {
			converted, err := exactNumbers(item)
			if err != nil {
				return nil, err
			}
			result[i] = converted
		}
		return result, nil
	case map[string]any:
		result := make(map[string]any, len(typed))
		for key, item := range typed {
			converted, err := exactNumbers(item)
			if err != nil {
				return nil, err
			}
			result[key] = converted
		}
		return result, nil
	default:
		return value, nil
	}
}

func resolveSchemaWithDocument(schemaJSON string) (*jsonschema.Schema, *jsonschema.Resolved, error) {
	schema, err := decodeSchema(schemaJSON)
	if err != nil {
		return nil, nil, err
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve JSON Schema: %w", err)
	}
	return schema, resolved, nil
}

func decodeExactInstance(instanceJSON string) (any, error) {
	decoder := json.NewDecoder(bytes.NewBufferString(instanceJSON))
	decoder.UseNumber()
	var instance any
	if err := decoder.Decode(&instance); err != nil {
		return nil, fmt.Errorf("decode instance: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("trailing JSON value")
		}
		return nil, fmt.Errorf("decode trailing instance data: %w", err)
	}
	instance, err := exactNumbers(instance)
	if err != nil {
		return nil, err
	}
	return instance, nil
}

type catalogDialectKind uint8

const (
	dialectDraft7 catalogDialectKind = iota
	dialect2020
)

type catalogDialect struct {
	kind         catalogDialectKind
	resources    map[string]*jsonschema.Schema
	anchors      map[anchorKey]*jsonschema.Schema
	rootResource *jsonschema.Schema
}

type positionVerdict struct {
	kind    int
	pointer string
}

const (
	verdictNone = iota
	verdictOffending
	verdictOmitted
)

type anchorKey struct {
	resource string
	name     string
}

// FirstInvalidPropertyPath returns a value-free pointer only when one instance
// position can be shown to own the schema rejection under the effective dialect.
func FirstInvalidPropertyPath(schemaJSON, instanceJSON string) (string, bool) {
	root, resolved, err := resolveSchemaWithDocument(schemaJSON)
	if err != nil {
		return "", false
	}
	instance, err := decodeExactInstance(instanceJSON)
	if err != nil {
		return "", false
	}
	dialect := effectiveDialect(root)
	dialect.resources, dialect.anchors, dialect.rootResource = resourceIndex(root)
	verdict := decideContainer(resolved, root, root, dialect, instance, "", []*jsonschema.Schema{root})
	if verdict.kind != verdictOffending || verdict.pointer == "" {
		return "", false
	}
	return verdict.pointer, true
}

func effectiveDialect(root *jsonschema.Schema) catalogDialect {
	dialect := catalogDialect{kind: dialect2020}
	switch schemaFieldString(root, "Schema") {
	case "http://json-schema.org/draft-07/schema#", "https://json-schema.org/draft-07/schema#":
		dialect.kind = dialectDraft7
	}
	return dialect
}

func keywordApplies(schema *jsonschema.Schema, dialect catalogDialect, keyword string) bool {
	if dialect.kind == dialectDraft7 && schemaFieldString(schema, "Ref") != "" && keyword != "Ref" {
		return false
	}
	switch keyword {
	case "PrefixItems":
		return dialect.kind == dialect2020
	case "ItemsArray", "AdditionalItems":
		return dialect.kind == dialectDraft7
	default:
		return true
	}
}

func decideContainer(resolved *jsonschema.Resolved, root, schema *jsonschema.Schema, dialect catalogDialect, containerValue any, prefix string, chain []*jsonschema.Schema) positionVerdict {
	resourceChain := appendUniqueSchemas(nil, chain)
	return decideContainerWithResourceChain(resolved, root, schema, dialect, containerValue, prefix, chain, resourceChain)
}

func decideContainerWithResourceChain(resolved *jsonschema.Resolved, root, schema *jsonschema.Schema, dialect catalogDialect, containerValue any, prefix string, chain, resourceChain []*jsonschema.Schema) positionVerdict {
	if len(chain) == 0 && schema != nil {
		chain = []*jsonschema.Schema{schema}
		resourceChain = appendUniqueSchemas(resourceChain, chain)
	}
	expanded, expandable := expandPositionSet(chain, dialect, dialect.resources, dialect.anchors, dialect.rootResource, root.Schema, resourceChain)
	terminal := !expandable
	if !expandable {
		expanded = chain
	}
	active := flattenAllOf(dedupeNodes(expanded), dialect)
	if len(active) == 0 {
		if terminal {
			return positionVerdict{kind: verdictOmitted}
		}
		return positionVerdict{kind: verdictNone}
	}
	contextChain := appendUniqueSchemas(resourceChain, active)
	if !representable(active, dialect) {
		terminal = true
	}
	confined := singlePositionConfinedKeywords(active, dialect, containerValue, root.Schema)
	containerMismatch := false
	for _, node := range active {
		if keywordMismatch(node, containerValue, dialect) {
			containerMismatch = true
		}
	}
	claims := make(map[string]string)
	addClaim := func(key, pointer string) {
		if _, exists := claims[key]; !exists {
			claims[key] = pointer
		}
	}

	object, isObject := containerValue.(map[string]any)
	array, isArray := containerValue.([]any)
	keys := make([]string, 0, len(object))
	if isObject {
		for key := range object {
			keys = append(keys, key)
		}
		sort.Strings(keys)
	} else if isArray {
		keys = make([]string, len(array))
		for index := range array {
			keys[index] = strconv.Itoa(index)
		}
	}

	if isObject {
		for _, node := range active {
			forEachSchemaString(node, "Required", func(required string) bool {
				if _, present := object[required]; !present {
					addClaim(required, pointerJoin(prefix, required))
				}
				return true
			})
			if !falsyAdditionalProperties(node) {
				continue
			}
			for _, key := range keys {
				if !coveredProperty(node, key) {
					addClaim(key, pointerJoin(prefix, key))
				}
			}
		}
	}

	for _, key := range keys {
		var value any
		if isObject {
			value = object[key]
		} else {
			index, _ := strconv.Atoi(key)
			value = array[index]
		}
		var constraints []*jsonschema.Schema
		if isArray {
			constraints = arrayPositionConstraints(active, dialect, key)
		} else {
			constraints = positionConstraints(active, dialect, key)
		}
		if len(constraints) == 0 {
			continue
		}
		positionSet, expandable := expandPositionSet(constraints, dialect, dialect.resources, dialect.anchors, dialect.rootResource, root.Schema, contextChain)
		if !expandable {
			terminal = true
			continue
		}
		positionSet = dedupeNodes(positionSet)
		if len(positionSet) == 0 {
			terminal = true
			continue
		}
		if !representable(positionSet, dialect) {
			terminal = true
		}
		childPrefix := pointerJoin(prefix, key)
		childResourceChain := appendUniqueSchemas(contextChain, positionSet)
		child := decideContainerWithResourceChain(resolved, root, firstSchema(positionSet), dialect, value, childPrefix, positionSet, childResourceChain)
		if child.kind == verdictOmitted {
			terminal = true
			continue
		}
		if confined {
			continue
		}
		if child.kind == verdictOffending {
			addClaim(key, child.pointer)
			continue
		}
		fails, candidate := validatePosition(resolved, root, value, positionSet, dialect)
		if !candidate {
			terminal = true
			continue
		}
		if fails {
			addClaim(key, childPrefix)
		}
	}

	if terminal {
		return positionVerdict{kind: verdictOmitted}
	}
	if len(claims) > 1 {
		return positionVerdict{kind: verdictOmitted}
	}
	if containerMismatch && prefix == "" {
		return positionVerdict{kind: verdictNone}
	}
	if confined {
		return positionVerdict{kind: verdictNone}
	}
	for _, pointer := range claims {
		return positionVerdict{kind: verdictOffending, pointer: pointer}
	}
	if containerMismatch && prefix != "" {
		return positionVerdict{kind: verdictOffending, pointer: prefix}
	}
	return positionVerdict{kind: verdictNone}
}

func keywordMismatch(schema *jsonschema.Schema, value any, dialect catalogDialect) bool {
	if schema == nil || !keywordApplies(schema, dialect, "Type") {
		return false
	}
	typeConstraint := false
	typeMatches := false
	forEachSchemaString(schema, "Types", func(schemaType string) bool {
		typeConstraint = true
		if matchesJSONType(value, schemaType) {
			typeMatches = true
		}
		return true
	})
	if schemaType := schemaFieldString(schema, "Type"); schemaType != "" {
		typeConstraint = true
		if matchesJSONType(value, schemaType) {
			typeMatches = true
		}
	}
	if typeConstraint && !typeMatches {
		return true
	}
	if schemaFieldPresent(schema, "Enum") {
		enum := schemaFieldValue(schema, "Enum")
		if enum.IsValid() && enum.Kind() == reflect.Slice {
			matches := false
			for index := range enum.Len() {
				if equalJSONValue(value, enum.Index(index).Interface()) {
					matches = true
					break
				}
			}
			if !matches {
				return true
			}
		}
	}
	if schemaFieldPresent(schema, "Const") && !equalJSONValue(value, schemaFieldInterface(schema, "Const")) {
		return true
	}
	if schemaFieldPresent(schema, "MultipleOf") || schemaFieldPresent(schema, "Minimum") || schemaFieldPresent(schema, "Maximum") || schemaFieldPresent(schema, "ExclusiveMinimum") || schemaFieldPresent(schema, "ExclusiveMaximum") {
		if number, ok := numberRat(value); ok {
			for _, check := range []struct {
				field string
				bad   func(int) bool
			}{
				{"Minimum", func(cmp int) bool { return cmp < 0 }},
				{"Maximum", func(cmp int) bool { return cmp > 0 }},
				{"ExclusiveMinimum", func(cmp int) bool { return cmp <= 0 }},
				{"ExclusiveMaximum", func(cmp int) bool { return cmp >= 0 }},
			} {
				if bound, present := schemaNumber(schema, check.field); present && check.bad(number.Cmp(bound)) {
					return true
				}
			}
			if multiple, present := schemaNumber(schema, "MultipleOf"); present && multiple.Sign() > 0 {
				quotient := new(big.Rat).Quo(number, multiple)
				if quotient.Denom().Cmp(big.NewInt(1)) != 0 {
					return true
				}
			}
		}
	}
	if text, ok := value.(string); ok {
		length := big.NewRat(int64(utf8.RuneCountInString(text)), 1)
		if bound, present := schemaNumber(schema, "MinLength"); present && length.Cmp(bound) < 0 {
			return true
		}
		if bound, present := schemaNumber(schema, "MaxLength"); present && length.Cmp(bound) > 0 {
			return true
		}
		if pattern := schemaFieldString(schema, "Pattern"); pattern != "" {
			matched, err := regexp.MatchString(pattern, text)
			if err == nil && !matched {
				return true
			}
		}
	}
	if items, ok := value.([]any); ok {
		length := big.NewRat(int64(len(items)), 1)
		if bound, present := schemaNumber(schema, "MinItems"); present && length.Cmp(bound) < 0 {
			return true
		}
		if bound, present := schemaNumber(schema, "MaxItems"); present && length.Cmp(bound) > 0 {
			return true
		}
	}
	if properties, ok := value.(map[string]any); ok {
		length := big.NewRat(int64(len(properties)), 1)
		if bound, present := schemaNumber(schema, "MinProperties"); present && length.Cmp(bound) < 0 {
			return true
		}
		if bound, present := schemaNumber(schema, "MaxProperties"); present && length.Cmp(bound) > 0 {
			return true
		}
	}
	return false
}

func matchesJSONType(value any, schemaType string) bool {
	switch schemaType {
	case "null":
		return value == nil
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	case "string":
		_, ok := value.(string)
		return ok
	case "number":
		return isJSONNumber(value)
	case "integer":
		return isJSONInteger(value)
	default:
		return false
	}
}

func isJSONNumber(value any) bool {
	switch value.(type) {
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return true
	default:
		return false
	}
}

func isJSONInteger(value any) bool {
	switch number := value.(type) {
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return true
	case float32:
		return math.Trunc(float64(number)) == float64(number)
	case float64:
		return math.Trunc(number) == number
	default:
		return false
	}
}

func falsyAdditionalProperties(schema *jsonschema.Schema) bool {
	additional := schemaFieldSchema(schema, "AdditionalProperties")
	not := schemaFieldValue(additional, "Not")
	return not.IsValid() && not.Kind() == reflect.Ptr && !not.IsNil() && not.Elem().IsZero()
}

func flattenAllOf(chain []*jsonschema.Schema, dialect catalogDialect) []*jsonschema.Schema {
	result := make([]*jsonschema.Schema, 0, len(chain))
	var visit func(*jsonschema.Schema)
	visit = func(schema *jsonschema.Schema) {
		if schema == nil {
			return
		}
		result = append(result, schema)
		if keywordApplies(schema, dialect, "AllOf") {
			forEachSchemaField(schema, "AllOf", func(branch *jsonschema.Schema) bool {
				visit(branch)
				return true
			})
		}
	}
	for _, schema := range chain {
		visit(schema)
	}
	return result
}

func positionConstraints(chain []*jsonschema.Schema, dialect catalogDialect, key string) []*jsonschema.Schema {
	constraints := make([]*jsonschema.Schema, 0, len(chain))
	for _, schema := range chain {
		if schema == nil {
			continue
		}
		if child := schemaFieldMapSchema(schema, "Properties", key); child != nil && keywordApplies(schema, dialect, "Properties") {
			constraints = append(constraints, child)
		}
		covered := schemaFieldMapSchema(schema, "Properties", key) != nil
		for _, pattern := range schemaFieldMapKeys(schema, "PatternProperties") {
			if keywordApplies(schema, dialect, "PatternProperties") && regexpMatch(pattern, key) {
				if child := schemaFieldMapSchema(schema, "PatternProperties", pattern); child != nil {
					constraints = append(constraints, child)
					covered = true
				}
			}
		}
		if !covered && keywordApplies(schema, dialect, "AdditionalProperties") && !falsyAdditionalProperties(schema) {
			if child := schemaFieldSchema(schema, "AdditionalProperties"); child != nil {
				constraints = append(constraints, child)
			}
		}
	}
	return constraints
}

func arrayPositionConstraints(chain []*jsonschema.Schema, dialect catalogDialect, key string) []*jsonschema.Schema {
	index, err := strconv.Atoi(key)
	if err != nil || index < 0 {
		return nil
	}
	constraints := make([]*jsonschema.Schema, 0, len(chain))
	for _, schema := range chain {
		if schema == nil {
			continue
		}
		if dialect.kind == dialectDraft7 {
			if index < schemaFieldSliceLen(schema, "ItemsArray") {
				if child := schemaFieldSchemaAt(schema, "ItemsArray", index); child != nil {
					constraints = append(constraints, child)
				}
			} else if child := schemaFieldSchema(schema, "AdditionalItems"); child != nil && schemaFieldPresent(schema, "AdditionalItems") {
				constraints = append(constraints, child)
			}
			if child := schemaFieldSchema(schema, "Items"); child != nil && keywordApplies(schema, dialect, "Items") {
				constraints = append(constraints, child)
			}
			continue
		}
		if index < schemaFieldSliceLen(schema, "PrefixItems") {
			if child := schemaFieldSchemaAt(schema, "PrefixItems", index); child != nil {
				constraints = append(constraints, child)
			}
		} else if child := schemaFieldSchema(schema, "Items"); child != nil {
			constraints = append(constraints, child)
		}
	}
	return constraints
}

func singlePositionConfinedKeywords(chain []*jsonschema.Schema, dialect catalogDialect, value any, docDialectDecl string) bool {
	object, isObject := value.(map[string]any)
	var dependent []*jsonschema.Schema
	for _, schema := range chain {
		if !isObject || schema == nil {
			continue
		}
		if propertyNames := schemaFieldSchema(schema, "PropertyNames"); propertyNames != nil && keywordApplies(schema, dialect, "PropertyNames") {
			for key := range object {
				if fails, candidate := validatePosition(nil, nil, key, []*jsonschema.Schema{propertyNames}, dialect, docDialectDecl); !candidate || fails {
					return true
				}
			}
		}
		dependencies := schemaFieldValue(schema, "DependentRequired")
		if dependencies.IsValid() && dependencies.Kind() == reflect.Map && keywordApplies(schema, dialect, "DependentRequired") {
			iter := dependencies.MapRange()
			for iter.Next() {
				trigger := iter.Key().String()
				if _, present := object[trigger]; !present {
					continue
				}
				for _, required := range stringSlice(iter.Value()) {
					if _, present := object[required]; !present {
						return true
					}
				}
			}
		}
		dependentSchemas := schemaFieldValue(schema, "DependentSchemas")
		if dependentSchemas.IsValid() && dependentSchemas.Kind() == reflect.Map && keywordApplies(schema, dialect, "DependentSchemas") {
			iter := dependentSchemas.MapRange()
			for iter.Next() {
				if _, present := object[iter.Key().String()]; present {
					child := iter.Value()
					if child.Kind() == reflect.Ptr && !child.IsNil() {
						dependent = append(dependent, child.Interface().(*jsonschema.Schema))
					}
				}
			}
		}
	}
	if len(dependent) == 0 {
		return false
	}
	fails, candidate := validatePosition(nil, nil, value, dependent, dialect, docDialectDecl)
	return !candidate || fails
}

func validatePosition(resolved *jsonschema.Resolved, root *jsonschema.Schema, value any, parts []*jsonschema.Schema, dialect catalogDialect, docDialectDecl ...string) (bool, bool) {
	if len(parts) == 0 || !representable(parts, dialect) {
		return false, false
	}
	declaration := ""
	if len(docDialectDecl) != 0 {
		declaration = docDialectDecl[0]
	} else if root != nil {
		declaration = root.Schema
	}
	hasRoot := false
	other := make([]*jsonschema.Schema, 0, len(parts))
	for _, part := range parts {
		if part == root && root != nil {
			hasRoot = true
		} else {
			other = append(other, part)
		}
	}
	fails := false
	if hasRoot {
		if resolved == nil || resolved.Validate(value) != nil {
			fails = true
		}
	}
	if len(other) != 0 {
		if !referenceFree(other) {
			return false, false
		}
		candidate, err := conjoin(other, declaration).Resolve(nil)
		if err != nil {
			return false, false
		}
		if candidate.Validate(value) != nil {
			fails = true
		}
	}
	return fails, true
}

func conjoin(parts []*jsonschema.Schema, docDialectDecl string) *jsonschema.Schema {
	return &jsonschema.Schema{Schema: docDialectDecl, AllOf: parts}
}

func expandPositionSet(collected []*jsonschema.Schema, dialect catalogDialect, resources map[string]*jsonschema.Schema, anchors map[anchorKey]*jsonschema.Schema, rootResource *jsonschema.Schema, docDialectDecl string, referenceChain []*jsonschema.Schema) ([]*jsonschema.Schema, bool) {
	expanded := make([]*jsonschema.Schema, 0, len(collected))
	for _, schema := range collected {
		visited := make(map[*jsonschema.Schema]bool)
		steps := 0
		if !expandSchema(schema, referenceChain, dialect, resources, anchors, rootResource, docDialectDecl, visited, &steps, &expanded) {
			return nil, false
		}
	}
	return expanded, true
}

func expandSchema(schema *jsonschema.Schema, chain []*jsonschema.Schema, dialect catalogDialect, resources map[string]*jsonschema.Schema, anchors map[anchorKey]*jsonschema.Schema, rootResource *jsonschema.Schema, docDialectDecl string, visited map[*jsonschema.Schema]bool, steps *int, expanded *[]*jsonschema.Schema) bool {
	if schema == nil {
		return false
	}
	ref := schemaFieldString(schema, "Ref")
	if ref == "" {
		*expanded = append(*expanded, schema)
		return true
	}
	if visited[schema] {
		return false
	}
	(*steps)++
	if *steps > 16 {
		return false
	}
	visited[schema] = true
	nextChain := append(chain, schema)
	target, ok := dereference(ref, schema, nextChain, resources, anchors, rootResource)
	if !ok || !expandSchema(target, nextChain, dialect, resources, anchors, rootResource, docDialectDecl, visited, steps, expanded) {
		delete(visited, schema)
		return false
	}
	if dialect.kind == dialect2020 && hasApplicableSiblings(schema, dialect) {
		*expanded = append(*expanded, siblingNode(schema, docDialectDecl))
	}
	delete(visited, schema)
	return true
}

func siblingNode(node *jsonschema.Schema, docDialectDecl string) *jsonschema.Schema {
	copy := *node
	setSchemaFieldString(&copy, "Ref", "")
	setSchemaFieldString(&copy, "Schema", docDialectDecl)
	return &copy
}

func hasApplicableSiblings(schema *jsonschema.Schema, dialect catalogDialect) bool {
	for _, field := range []string{"Type", "Types", "Enum", "Const", "MultipleOf", "Minimum", "Maximum", "ExclusiveMinimum", "ExclusiveMaximum", "MinLength", "MaxLength", "Pattern", "MinItems", "MaxItems", "UniqueItems", "PrefixItems", "Items", "ItemsArray", "AdditionalItems", "Required", "MinProperties", "MaxProperties", "Properties", "PatternProperties", "AdditionalProperties", "PropertyNames", "DependentRequired", "DependentSchemas", "AllOf", "AnyOf", "OneOf", "Not", "If", "Then", "Else", "UnevaluatedProperties", "UnevaluatedItems"} {
		if keywordApplies(schema, dialect, field) && schemaFieldPresent(schema, field) {
			return true
		}
	}
	return false
}

func dedupeNodes(expanded []*jsonschema.Schema) []*jsonschema.Schema {
	seen := make(map[*jsonschema.Schema]struct{}, len(expanded))
	result := make([]*jsonschema.Schema, 0, len(expanded))
	for _, schema := range expanded {
		if _, exists := seen[schema]; exists {
			continue
		}
		seen[schema] = struct{}{}
		result = append(result, schema)
	}
	return result
}

func representable(parts []*jsonschema.Schema, dialect catalogDialect) bool {
	for _, schema := range parts {
		if !representableSchema(schema, dialect) {
			return false
		}
	}
	return true
}

func representableSchema(schema *jsonschema.Schema, dialect catalogDialect) bool {
	if schema == nil {
		return true
	}
	value := reflect.ValueOf(schema).Elem()
	typeOf := value.Type()
	for index := range value.NumField() {
		field := typeOf.Field(index).Name
		if !schemaFieldPresent(schema, field) {
			continue
		}
		if field == "Extra" {
			extra := value.Field(index)
			if extra.Kind() != reflect.Map || extra.Type().Key().Kind() != reflect.String {
				return false
			}
			entries := extra.MapRange()
			for entries.Next() {
				if !inertAnnotationKey(entries.Key().String()) {
					return false
				}
			}
			continue
		}
		if !allowedSchemaField(field) {
			return false
		}
		if field == "Defs" || field == "Definitions" || !keywordApplies(schema, dialect, field) {
			continue
		}
		if schemaChildField(field) && !forEachSchemaField(schema, field, func(child *jsonschema.Schema) bool {
			return representableSchema(child, dialect)
		}) {
			return false
		}
	}
	return true
}

func allowedSchemaField(field string) bool {
	switch field {
	case "Schema", "ID", "Ref", "Anchor", "Title", "Description", "Default", "Examples", "Comment", "Format", "ReadOnly", "WriteOnly", "Deprecated", "Defs", "Definitions", "ContentEncoding", "ContentMediaType", "Type", "Types", "Enum", "Const", "MultipleOf", "Minimum", "Maximum", "ExclusiveMinimum", "ExclusiveMaximum", "MinLength", "MaxLength", "Pattern", "MinItems", "MaxItems", "UniqueItems", "PrefixItems", "Items", "ItemsArray", "AdditionalItems", "Required", "MinProperties", "MaxProperties", "Properties", "PatternProperties", "AdditionalProperties", "PropertyNames", "DependentRequired", "DependentSchemas", "AllOf", "AnyOf", "OneOf", "Not", "If", "Then", "Else":
		return true
	default:
		return false
	}
}

// inertAnnotationKey reports whether an Extra key is a documented inert annotation.
// The only member today is x-mcp-header; an x-mcp- prefix alone is not sufficient.
func inertAnnotationKey(key string) bool {
	switch key {
	case "x-mcp-header":
		return true
	default:
		return false
	}
}

func schemaChildField(field string) bool {
	switch field {
	case "Properties", "PatternProperties", "AdditionalProperties", "AdditionalItems", "PropertyNames", "Items", "ItemsArray", "PrefixItems", "AllOf", "AnyOf", "OneOf", "Not", "If", "Then", "Else", "DependentSchemas":
		return true
	default:
		return false
	}
}

func referenceFree(parts []*jsonschema.Schema) bool {
	var visit func(*jsonschema.Schema) bool
	visit = func(schema *jsonschema.Schema) bool {
		if schema == nil {
			return true
		}
		if schemaFieldString(schema, "Ref") != "" || schemaFieldString(schema, "DynamicRef") != "" || schemaFieldString(schema, "RecursiveRef") != "" {
			return false
		}
		if !forEachSchemaChild(schema, func(child *jsonschema.Schema) bool {
			return visit(child)
		}) {
			return false
		}
		return true
	}
	for _, schema := range parts {
		if !visit(schema) {
			return false
		}
	}
	return true
}

func resourceIndex(root *jsonschema.Schema) (map[string]*jsonschema.Schema, map[anchorKey]*jsonschema.Schema, *jsonschema.Schema) {
	resources := make(map[string]*jsonschema.Schema)
	anchors := make(map[anchorKey]*jsonschema.Schema)
	var visit func(*jsonschema.Schema, string, *jsonschema.Schema)
	visit = func(schema *jsonschema.Schema, parentURI string, parentRoot *jsonschema.Schema) {
		if schema == nil {
			return
		}
		resourceURI := parentURI
		resourceRoot := parentRoot
		if id := schemaFieldString(schema, "ID"); id != "" {
			if resolvedID := resolveResourceURI(parentURI, id); resolvedID != "" {
				resourceURI = resolvedID
				resourceRoot = schema
				resources[resourceURI] = schema
			}
		}
		if schema == root && resourceRoot == nil {
			resourceRoot = root
			resources[resourceURI] = root
		}
		for _, name := range []string{schemaFieldString(schema, "Anchor"), schemaFieldString(schema, "DynamicAnchor")} {
			if name != "" {
				anchors[anchorKey{resource: resourceURI, name: name}] = schema
			}
		}
		forEachSchemaChild(schema, func(child *jsonschema.Schema) bool {
			visit(child, resourceURI, resourceRoot)
			return true
		})
	}
	visit(root, "", nil)
	return resources, anchors, root
}

func dereference(ref string, from *jsonschema.Schema, chain []*jsonschema.Schema, resources map[string]*jsonschema.Schema, anchors map[anchorKey]*jsonschema.Schema, rootResource *jsonschema.Schema) (*jsonschema.Schema, bool) {
	if len(chain) == 0 || chain[len(chain)-1] != from {
		chain = append(chain, from)
	}
	resourceRoot := rootResource
	resourceURI := ""
	for _, schema := range chain {
		id := schemaFieldString(schema, "ID")
		if id == "" {
			continue
		}
		resourceURI = resolveResourceURI(resourceURI, id)
		if resourceURI == "" {
			return nil, false
		}
		if indexed := resources[resourceURI]; indexed != nil {
			resourceRoot = indexed
		} else {
			resourceRoot = schema
		}
	}
	if resourceRoot == nil {
		return nil, false
	}
	parsed, err := url.Parse(ref)
	if err != nil {
		return nil, false
	}
	base := &url.URL{}
	if resourceURI != "" {
		base, err = url.Parse(resourceURI)
		if err != nil {
			return nil, false
		}
	}
	resolved := base.ResolveReference(parsed)
	resolved.Fragment = ""
	resolved.RawFragment = ""
	targetURI := resolved.String()
	if parsed.Scheme == "" && parsed.Host == "" && parsed.Path == "" {
		targetURI = resourceURI
	} else if resourceURI == "" || targetURI != resourceURI {
		return nil, false
	}
	fragment := parsed.Fragment
	if fragment == "" {
		return resourceRoot, true
	}
	if strings.HasPrefix(fragment, "/") {
		return schemaAtPointer(resourceRoot, fragment)
	}
	anchor := anchors[anchorKey{resource: resourceURI, name: fragment}]
	return anchor, anchor != nil
}

func resolveResourceURI(parent, id string) string {
	parsed, err := url.Parse(id)
	if err != nil {
		return ""
	}
	if parsed.IsAbs() {
		parsed.Fragment = ""
		parsed.RawFragment = ""
		return parsed.String()
	}
	if parent == "" {
		return ""
	}
	base, err := url.Parse(parent)
	if err != nil {
		return ""
	}
	resolved := base.ResolveReference(parsed)
	resolved.Fragment = ""
	resolved.RawFragment = ""
	return resolved.String()
}

func schemaAtPointer(root *jsonschema.Schema, pointer string) (*jsonschema.Schema, bool) {
	if root == nil {
		return nil, false
	}
	if pointer == "" {
		return root, true
	}
	if !strings.HasPrefix(pointer, "/") {
		return nil, false
	}
	segments := strings.Split(pointer[1:], "/")
	current := root
	for index := 0; index < len(segments); index++ {
		name, ok := unescapePointerSegment(segments[index])
		if !ok {
			return nil, false
		}
		switch name {
		case "$defs", "definitions", "properties", "patternProperties", "dependentSchemas":
			index++
			if index >= len(segments) {
				return nil, false
			}
			key, valid := unescapePointerSegment(segments[index])
			if !valid {
				return nil, false
			}
			field := ""
			switch name {
			case "$defs":
				field = "Defs"
			case "definitions":
				field = "Definitions"
			case "properties":
				field = "Properties"
			case "patternProperties":
				field = "PatternProperties"
			case "dependentSchemas":
				field = "DependentSchemas"
			}
			current = schemaFieldMapSchema(current, field, key)
		case "allOf", "anyOf", "oneOf", "prefixItems", "items":
			if name == "items" {
				if child := schemaFieldSchema(current, "Items"); child != nil {
					current = child
					continue
				}
			}
			index++
			if index >= len(segments) {
				return nil, false
			}
			position, valid := schemaArrayIndex(segments[index])
			if !valid {
				return nil, false
			}
			field := ""
			switch name {
			case "allOf":
				field = "AllOf"
			case "anyOf":
				field = "AnyOf"
			case "oneOf":
				field = "OneOf"
			case "prefixItems":
				field = "PrefixItems"
			case "items":
				field = "ItemsArray"
			}
			if position >= schemaFieldSliceLen(current, field) {
				return nil, false
			}
			current = schemaFieldSchemaAt(current, field, position)
		case "additionalProperties", "additionalItems", "propertyNames", "not", "if", "then", "else", "unevaluatedProperties", "unevaluatedItems", "contains", "contentSchema":
			field := ""
			switch name {
			case "additionalProperties":
				field = "AdditionalProperties"
			case "additionalItems":
				field = "AdditionalItems"
			case "propertyNames":
				field = "PropertyNames"
			case "not":
				field = "Not"
			case "if":
				field = "If"
			case "then":
				field = "Then"
			case "else":
				field = "Else"
			case "unevaluatedProperties":
				field = "UnevaluatedProperties"
			case "unevaluatedItems":
				field = "UnevaluatedItems"
			case "contains":
				field = "Contains"
			case "contentSchema":
				field = "ContentSchema"
			}
			current = schemaFieldSchema(current, field)
		default:
			return nil, false
		}
		if current == nil {
			return nil, false
		}
	}
	return current, true
}

func schemaArrayIndex(text string) (int, bool) {
	if text == "" || (len(text) > 1 && text[0] == '0') {
		return 0, false
	}
	for _, r := range text {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	index, err := strconv.Atoi(text)
	return index, err == nil
}

func unescapePointerSegment(segment string) (string, bool) {
	var builder strings.Builder
	for index := 0; index < len(segment); index++ {
		if segment[index] != '~' {
			builder.WriteByte(segment[index])
			continue
		}
		if index+1 >= len(segment) {
			return "", false
		}
		index++
		switch segment[index] {
		case '0':
			builder.WriteByte('~')
		case '1':
			builder.WriteByte('/')
		default:
			return "", false
		}
	}
	return builder.String(), true
}

func escapePointerSegment(segment string) string {
	segment = strings.ReplaceAll(segment, "~", "~0")
	return strings.ReplaceAll(segment, "/", "~1")
}

func pointerJoin(prefix, segment string) string {
	return prefix + "/" + escapePointerSegment(segment)
}

func coveredProperty(schema *jsonschema.Schema, key string) bool {
	if schemaFieldMapSchema(schema, "Properties", key) != nil {
		return true
	}
	for _, pattern := range schemaFieldMapKeys(schema, "PatternProperties") {
		if regexpMatch(pattern, key) {
			return true
		}
	}
	return false
}

func regexpMatch(pattern, value string) bool {
	matched, err := regexp.MatchString(pattern, value)
	return err == nil && matched
}

var schemaChildFields = [...]string{
	"Properties", "PatternProperties", "Defs", "Definitions", "DependentSchemas",
	"AdditionalProperties", "AdditionalItems", "PropertyNames", "Items", "UnevaluatedProperties", "UnevaluatedItems", "Contains", "Not", "If", "Then", "Else", "ContentSchema",
	"ItemsArray", "PrefixItems", "AllOf", "AnyOf", "OneOf",
}

func forEachSchemaChild(schema *jsonschema.Schema, visit func(*jsonschema.Schema) bool) bool {
	for _, field := range schemaChildFields {
		if !forEachSchemaField(schema, field, visit) {
			return false
		}
	}
	return true
}

func firstSchema(schemas []*jsonschema.Schema) *jsonschema.Schema {
	if len(schemas) == 0 {
		return nil
	}
	return schemas[0]
}

func schemaFieldValue(schema *jsonschema.Schema, name string) reflect.Value {
	if schema == nil {
		return reflect.Value{}
	}
	return reflect.ValueOf(schema).Elem().FieldByName(name)
}

func schemaFieldPresent(schema *jsonschema.Schema, name string) bool {
	field := schemaFieldValue(schema, name)
	return field.IsValid() && !field.IsZero()
}

func schemaFieldString(schema *jsonschema.Schema, name string) string {
	field := schemaFieldValue(schema, name)
	if field.IsValid() && field.Kind() == reflect.String {
		return field.String()
	}
	return ""
}

func setSchemaFieldString(schema *jsonschema.Schema, name, value string) {
	field := schemaFieldValue(schema, name)
	if field.IsValid() && field.CanSet() && field.Kind() == reflect.String {
		field.SetString(value)
	}
}

func schemaFieldInterface(schema *jsonschema.Schema, name string) any {
	field := schemaFieldValue(schema, name)
	if !field.IsValid() {
		return nil
	}
	for field.Kind() == reflect.Ptr || field.Kind() == reflect.Interface {
		if field.IsNil() {
			return nil
		}
		field = field.Elem()
	}
	if !field.CanInterface() {
		return nil
	}
	return field.Interface()
}

func forEachSchemaString(schema *jsonschema.Schema, name string, visit func(string) bool) bool {
	field := schemaFieldValue(schema, name)
	if !field.IsValid() || field.Kind() != reflect.Slice {
		return true
	}
	for index := range field.Len() {
		if field.Index(index).Kind() == reflect.String && !visit(field.Index(index).String()) {
			return false
		}
	}
	return true
}

func schemaFieldSliceLen(schema *jsonschema.Schema, name string) int {
	field := schemaFieldValue(schema, name)
	if field.IsValid() && (field.Kind() == reflect.Slice || field.Kind() == reflect.Array) {
		return field.Len()
	}
	return 0
}

func schemaFieldSchemaAt(schema *jsonschema.Schema, name string, index int) *jsonschema.Schema {
	field := schemaFieldValue(schema, name)
	if !field.IsValid() || (field.Kind() != reflect.Slice && field.Kind() != reflect.Array) || index < 0 || index >= field.Len() {
		return nil
	}
	item := field.Index(index)
	if item.Kind() != reflect.Ptr || item.IsNil() {
		return nil
	}
	child, _ := item.Interface().(*jsonschema.Schema)
	return child
}

func forEachSchemaField(schema *jsonschema.Schema, name string, visit func(*jsonschema.Schema) bool) bool {
	field := schemaFieldValue(schema, name)
	if !field.IsValid() {
		return true
	}
	switch field.Kind() {
	case reflect.Map:
		iter := field.MapRange()
		for iter.Next() {
			item := iter.Value()
			if item.Kind() == reflect.Ptr && !item.IsNil() {
				child, ok := item.Interface().(*jsonschema.Schema)
				if ok && !visit(child) {
					return false
				}
			}
		}
	case reflect.Slice, reflect.Array:
		for index := range field.Len() {
			item := field.Index(index)
			if item.Kind() == reflect.Ptr && !item.IsNil() {
				child, ok := item.Interface().(*jsonschema.Schema)
				if ok && !visit(child) {
					return false
				}
			}
		}
	case reflect.Ptr:
		if !field.IsNil() {
			if child, ok := field.Interface().(*jsonschema.Schema); ok {
				return visit(child)
			}
		}
	}
	return true
}

func schemaFieldSchema(schema *jsonschema.Schema, name string) *jsonschema.Schema {
	field := schemaFieldValue(schema, name)
	if !field.IsValid() || field.Kind() != reflect.Ptr || field.IsNil() {
		return nil
	}
	child, _ := field.Interface().(*jsonschema.Schema)
	return child
}

func schemaFieldMapSchema(schema *jsonschema.Schema, name, key string) *jsonschema.Schema {
	field := schemaFieldValue(schema, name)
	if !field.IsValid() || field.Kind() != reflect.Map || field.Type().Key().Kind() != reflect.String {
		return nil
	}
	item := field.MapIndex(reflect.ValueOf(key).Convert(field.Type().Key()))
	if !item.IsValid() || item.Kind() != reflect.Ptr || item.IsNil() {
		return nil
	}
	child, _ := item.Interface().(*jsonschema.Schema)
	return child
}

func schemaFieldMapKeys(schema *jsonschema.Schema, name string) []string {
	field := schemaFieldValue(schema, name)
	if !field.IsValid() || field.Kind() != reflect.Map || field.Type().Key().Kind() != reflect.String {
		return nil
	}
	keys := make([]string, 0, field.Len())
	iter := field.MapRange()
	for iter.Next() {
		keys = append(keys, iter.Key().String())
	}
	sort.Strings(keys)
	return keys
}

func schemaNumber(schema *jsonschema.Schema, name string) (*big.Rat, bool) {
	field := schemaFieldValue(schema, name)
	if !field.IsValid() {
		return nil, false
	}
	for field.Kind() == reflect.Ptr || field.Kind() == reflect.Interface {
		if field.IsNil() {
			return nil, false
		}
		field = field.Elem()
	}
	if !field.CanInterface() {
		return nil, false
	}
	return numberRat(field.Interface())
}

func numberRat(value any) (*big.Rat, bool) {
	if value == nil {
		return nil, false
	}
	switch number := value.(type) {
	case int:
		return new(big.Rat).SetInt64(int64(number)), true
	case int8:
		return new(big.Rat).SetInt64(int64(number)), true
	case int16:
		return new(big.Rat).SetInt64(int64(number)), true
	case int32:
		return new(big.Rat).SetInt64(int64(number)), true
	case int64:
		return new(big.Rat).SetInt64(number), true
	case uint:
		return new(big.Rat).SetInt(new(big.Int).SetUint64(uint64(number))), true
	case uint8:
		return new(big.Rat).SetInt64(int64(number)), true
	case uint16:
		return new(big.Rat).SetInt64(int64(number)), true
	case uint32:
		return new(big.Rat).SetInt64(int64(number)), true
	case uint64:
		return new(big.Rat).SetInt(new(big.Int).SetUint64(number)), true
	case float32:
		text := strconv.FormatFloat(float64(number), 'g', -1, 32)
		rat, ok := new(big.Rat).SetString(text)
		return rat, ok
	case float64:
		text := strconv.FormatFloat(number, 'g', -1, 64)
		rat, ok := new(big.Rat).SetString(text)
		return rat, ok
	default:
		return nil, false
	}
}

func equalJSONValue(left, right any) bool {
	if leftNumber, ok := numberRat(left); ok {
		rightNumber, rightOK := numberRat(right)
		return rightOK && leftNumber.Cmp(rightNumber) == 0
	}
	leftMap, leftIsMap := left.(map[string]any)
	rightMap, rightIsMap := right.(map[string]any)
	if leftIsMap || rightIsMap {
		if !leftIsMap || !rightIsMap || len(leftMap) != len(rightMap) {
			return false
		}
		for key, value := range leftMap {
			other, exists := rightMap[key]
			if !exists || !equalJSONValue(value, other) {
				return false
			}
		}
		return true
	}
	leftArray, leftIsArray := left.([]any)
	rightArray, rightIsArray := right.([]any)
	if leftIsArray || rightIsArray {
		if !leftIsArray || !rightIsArray || len(leftArray) != len(rightArray) {
			return false
		}
		for index := range leftArray {
			if !equalJSONValue(leftArray[index], rightArray[index]) {
				return false
			}
		}
		return true
	}
	return reflect.DeepEqual(left, right)
}

func stringSlice(value reflect.Value) []string {
	for value.IsValid() && (value.Kind() == reflect.Ptr || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return nil
		}
		value = value.Elem()
	}
	if value.IsValid() && value.Kind() == reflect.Slice && value.Type().Elem().Kind() == reflect.String {
		return value.Interface().([]string)
	}
	return nil
}

func appendUniqueSchemas(base, additions []*jsonschema.Schema) []*jsonschema.Schema {
	result := make([]*jsonschema.Schema, 0, len(base)+len(additions))
	result = append(result, base...)
	for _, schema := range additions {
		found := false
		for _, existing := range result {
			if existing == schema {
				found = true
				break
			}
		}
		if !found {
			result = append(result, schema)
		}
	}
	return result
}

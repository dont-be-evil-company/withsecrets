package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	intPattern   = regexp.MustCompile(`^[+-]?\d+$`)
	floatPattern = regexp.MustCompile(`^[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?$`)
)

const (
	// maxShapeDepth is the deepest object or array nesting inference will walk.
	maxShapeDepth = 32
	// maxShapeNodes bounds the number of shape nodes in one variable.
	maxShapeNodes = 4096
	// maxUnionVariants bounds a single union. Inference fails instead of truncating.
	maxUnionVariants = 32
	// maxStructuredBytes bounds a structured secret before it is parsed.
	maxStructuredBytes = 1 << 20
	// maxSafeInteger matches JavaScript Number.isSafeInteger.
	maxSafeInteger int64 = 9007199254740991
)

var (
	errInvalidJSON    = errors.New("invalid JSON")
	errTrailingJSON   = errors.New("trailing JSON content")
	errJSONObject     = errors.New("expected a JSON object")
	errJSONArray      = errors.New("expected a JSON array")
	errInvalidYAML    = errors.New("invalid YAML")
	errTrailingYAML   = errors.New("trailing YAML content")
	errInvalidTOML    = errors.New("invalid TOML")
	errTOMLInteger    = errors.New("TOML integer is outside the safe integer range")
	errInvalidINI     = errors.New("invalid INI")
	errBool           = errors.New("cannot parse bool")
	errInt            = errors.New("cannot parse int")
	errFloat          = errors.New("cannot parse float")
	errNesting        = errors.New("schema nesting limit exceeded")
	errShapeSize      = errors.New("schema size limit exceeded")
	errUnionLimit     = errors.New("schema union limit exceeded")
	errValueSize      = errors.New("structured value exceeds size limit")
	errYAMLMerge      = errors.New("YAML merge keys are not supported")
	errYAMLAliasCycle = errors.New("YAML alias cycle")
)

// opaqueValue is a decoded value that has no JSON-compatible shape, such as a
// TOML date. Inference records it as unknown rather than guessing a primitive.
type opaqueValue struct{}

// InferShape builds a normalized shape from an already decoded value.
// Primitive payloads are classified only by their Go type. Literal values are
// never part of the result.
func InferShape(value any) (SchemaShape, error) {
	budget := &shapeBudget{}
	shape, err := inferAt(value, 1, budget)
	if err != nil {
		return SchemaShape{}, err
	}
	return shape, nil
}

// InferVariableShape parses value with the canonical withsecrets type and
// infers its shape. Parsing accepts the same inputs as the TypeScript loader.
// Failures name the problem and do not include the secret payload.
func InferVariableShape(value, variableType string) (SchemaShape, error) {
	canonical, err := CanonicalType(variableType)
	if err != nil {
		return SchemaShape{}, err
	}
	if canonical == "" {
		canonical = "string"
	}
	if structuredType(canonical) && len(value) > maxStructuredBytes {
		return SchemaShape{}, errValueSize
	}

	switch canonical {
	case "string":
		return SchemaShape{Kind: ShapeString}, nil
	case "bool":
		if _, err := parseBoolValue(value); err != nil {
			return SchemaShape{}, err
		}
		return SchemaShape{Kind: ShapeBoolean}, nil
	case "int":
		if err := parseIntString(value); err != nil {
			return SchemaShape{}, err
		}
		return SchemaShape{Kind: ShapeNumber}, nil
	case "float":
		if err := parseFloatString(value); err != nil {
			return SchemaShape{}, err
		}
		return SchemaShape{Kind: ShapeNumber}, nil
	case "json-object":
		decoded, err := parseJSONValue(value)
		if err != nil {
			return SchemaShape{}, err
		}
		object, ok := decoded.(map[string]any)
		if !ok {
			return SchemaShape{}, errJSONObject
		}
		return InferShape(object)
	case "json-array":
		decoded, err := parseJSONValue(value)
		if err != nil {
			return SchemaShape{}, err
		}
		items, ok := decoded.([]any)
		if !ok {
			return SchemaShape{}, errJSONArray
		}
		return InferShape(items)
	case "yaml":
		decoded, err := parseYAMLValue(value)
		if err != nil {
			return SchemaShape{}, err
		}
		return InferShape(decoded)
	case "toml":
		decoded, err := parseTOMLValue(value)
		if err != nil {
			return SchemaShape{}, err
		}
		return InferShape(decoded)
	case "ini":
		decoded, err := parseINIValue(value)
		if err != nil {
			return SchemaShape{}, err
		}
		return InferShape(decoded)
	default:
		return SchemaShape{}, fmt.Errorf("invalid type %q", variableType)
	}
}

func structuredType(canonical string) bool {
	switch canonical {
	case "json-object", "json-array", "yaml", "toml", "ini":
		return true
	default:
		return false
	}
}

func parseBoolValue(value string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "true", "1":
		return true, nil
	case "false", "0":
		return false, nil
	default:
		return false, errBool
	}
}

func parseIntString(value string) error {
	trimmed := strings.TrimSpace(value)
	if !intPattern.MatchString(trimmed) {
		return errInt
	}
	n, err := strconv.ParseInt(trimmed, 10, 64)
	if err != nil || n > maxSafeInteger || n < -maxSafeInteger {
		return errInt
	}
	return nil
}

func parseFloatString(value string) error {
	trimmed := strings.TrimSpace(value)
	if !floatPattern.MatchString(trimmed) {
		return errFloat
	}
	n, err := strconv.ParseFloat(trimmed, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return errFloat
	}
	return nil
}

type shapeBudget struct {
	nodes int
}

func (b *shapeBudget) take(depth int) error {
	if depth > maxShapeDepth {
		return errNesting
	}
	b.nodes++
	if b.nodes > maxShapeNodes {
		return errShapeSize
	}
	return nil
}

func inferAt(value any, depth int, budget *shapeBudget) (SchemaShape, error) {
	if err := budget.take(depth); err != nil {
		return SchemaShape{}, err
	}
	switch v := value.(type) {
	case nil:
		return SchemaShape{Kind: ShapeNull}, nil
	case string:
		return SchemaShape{Kind: ShapeString}, nil
	case bool:
		return SchemaShape{Kind: ShapeBoolean}, nil
	case json.Number, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return SchemaShape{Kind: ShapeNumber}, nil
	case opaqueValue:
		return SchemaShape{Kind: ShapeUnknown}, nil
	case []any:
		return inferArray(v, depth, budget)
	case map[string]any:
		return inferObject(v, depth, budget)
	default:
		if shape, ok := inferStructuredScalar(v); ok {
			return shape, nil
		}
		return SchemaShape{}, fmt.Errorf("unsupported value of type %T", value)
	}
}

func inferArray(items []any, depth int, budget *shapeBudget) (SchemaShape, error) {
	if len(items) == 0 {
		unknown := SchemaShape{Kind: ShapeUnknown}
		return SchemaShape{Kind: ShapeArray, Items: &unknown}, nil
	}
	elements := make([]SchemaShape, 0, len(items))
	for _, item := range items {
		shape, err := inferAt(item, depth+1, budget)
		if err != nil {
			return SchemaShape{}, err
		}
		elements = append(elements, shape)
	}
	unified, err := unifyShapes(elements)
	if err != nil {
		return SchemaShape{}, err
	}
	return SchemaShape{Kind: ShapeArray, Items: &unified}, nil
}

func inferObject(props map[string]any, depth int, budget *shapeBudget) (SchemaShape, error) {
	if len(props) == 0 {
		return SchemaShape{Kind: ShapeObject}, nil
	}
	properties := make(map[string]SchemaShape, len(props))
	keys := make([]string, 0, len(props))
	for key := range props {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		shape, err := inferAt(props[key], depth+1, budget)
		if err != nil {
			return SchemaShape{}, err
		}
		properties[key] = shape
	}
	return SchemaShape{Kind: ShapeObject, Properties: properties}, nil
}

// unifyShapes flattens, drops empty-array noise, and deduplicates.
// An empty array does not erase a populated array at the same depth: unknown[]
// is discarded when a sibling array of that depth already has an element type.
// Distinct object shapes stay distinct.
func unifyShapes(shapes []SchemaShape) (SchemaShape, error) {
	flat := flattenShapes(shapes)
	flat = dropVacuousArrays(flat)
	if len(flat) == 0 {
		return SchemaShape{Kind: ShapeUnknown}, nil
	}
	sort.Slice(flat, func(i, j int) bool {
		ri, rj := shapeRank(flat[i]), shapeRank(flat[j])
		if ri != rj {
			return ri < rj
		}
		return flat[i].fingerprint() < flat[j].fingerprint()
	})
	deduped := make([]SchemaShape, 0, len(flat))
	prev := ""
	for _, shape := range flat {
		fp := shape.fingerprint()
		if len(deduped) > 0 && fp == prev {
			continue
		}
		prev = fp
		deduped = append(deduped, shape)
	}
	if len(deduped) == 1 {
		return deduped[0], nil
	}
	if len(deduped) > maxUnionVariants {
		return SchemaShape{}, errUnionLimit
	}
	return SchemaShape{Kind: ShapeUnion, Variants: deduped}, nil
}

func flattenShapes(shapes []SchemaShape) []SchemaShape {
	out := make([]SchemaShape, 0, len(shapes))
	var walk func(SchemaShape)
	walk = func(shape SchemaShape) {
		if shape.Kind == ShapeUnion {
			for _, variant := range shape.Variants {
				walk(variant)
			}
			return
		}
		out = append(out, shape)
	}
	for _, shape := range shapes {
		walk(shape)
	}
	return out
}

// vacuousArrayDepth reports the nesting depth of an array whose only element
// information is unknown, such as [] or [[]].
func vacuousArrayDepth(shape SchemaShape) (int, bool) {
	if shape.Kind != ShapeArray || shape.Items == nil {
		return 0, false
	}
	depth := 1
	current := shape
	for current.Items != nil && current.Items.Kind == ShapeArray {
		depth++
		current = *current.Items
	}
	if current.Items != nil && current.Items.Kind == ShapeUnknown {
		return depth, true
	}
	return 0, false
}

func arrayDepth(shape SchemaShape) (int, bool) {
	if shape.Kind != ShapeArray || shape.Items == nil {
		return 0, false
	}
	depth := 1
	current := shape
	for current.Items != nil && current.Items.Kind == ShapeArray {
		depth++
		current = *current.Items
	}
	return depth, true
}

func dropVacuousArrays(shapes []SchemaShape) []SchemaShape {
	informative := map[int]struct{}{}
	for _, shape := range shapes {
		depth, isArray := arrayDepth(shape)
		if !isArray {
			continue
		}
		if _, vacuous := vacuousArrayDepth(shape); vacuous {
			continue
		}
		informative[depth] = struct{}{}
	}
	if len(informative) == 0 {
		return shapes
	}
	kept := make([]SchemaShape, 0, len(shapes))
	for _, shape := range shapes {
		depth, vacuous := vacuousArrayDepth(shape)
		if vacuous {
			if _, ok := informative[depth]; ok {
				continue
			}
		}
		kept = append(kept, shape)
	}
	if len(kept) == 0 {
		return shapes
	}
	return kept
}

func shapeRank(shape SchemaShape) int {
	switch shape.Kind {
	case ShapeNumber:
		return 0
	case ShapeString:
		return 1
	case ShapeBoolean:
		return 2
	case ShapeNull:
		return 3
	case ShapeObject:
		return 4
	case ShapeArray:
		return 5
	case ShapeUnknown:
		return 6
	default:
		return 7
	}
}

func (s SchemaShape) fingerprint() string {
	var b strings.Builder
	s.writeFingerprint(&b)
	return b.String()
}

func (s SchemaShape) writeFingerprint(b *strings.Builder) {
	b.WriteString(string(s.Kind))
	switch s.Kind {
	case ShapeObject:
		keys := make([]string, 0, len(s.Properties))
		for key := range s.Properties {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			b.WriteByte('{')
			b.WriteString(strconv.Quote(key))
			b.WriteByte(':')
			s.Properties[key].writeFingerprint(b)
			b.WriteByte('}')
		}
	case ShapeArray:
		b.WriteByte('[')
		if s.Items != nil {
			s.Items.writeFingerprint(b)
		}
		b.WriteByte(']')
	case ShapeUnion:
		b.WriteByte('(')
		for i, variant := range s.Variants {
			if i > 0 {
				b.WriteByte('|')
			}
			variant.writeFingerprint(b)
		}
		b.WriteByte(')')
	}
}

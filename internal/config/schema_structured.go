package config

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"strings"
	"time"

	toml "github.com/pelletier/go-toml/v2"
	yaml "gopkg.in/yaml.v3"
)

// JSON numbers are always a number shape. The TypeScript loader uses JSON.parse,
// which produces a number rather than a bigint.

func parseJSONValue(value string) (any, error) {
	dec := json.NewDecoder(strings.NewReader(value))
	dec.UseNumber()
	var decoded any
	if err := dec.Decode(&decoded); err != nil {
		return nil, errInvalidJSON
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, errTrailingJSON
	}
	return decoded, nil
}

// YAML inference follows the YAML 1.2 core schema used by the TypeScript yaml
// parser. gopkg.in/yaml.v3 still accepts YAML 1.1 booleans such as yes/no and
// tags unquoted timestamps, so scalars are reclassified from their source text.
// !!binary is unknown. Merge keys fail inference instead of inventing a shape.
//
// A numeric mapping key keeps its YAML source text. That can differ from
// JavaScript's String(number) for hex and octal keys.

func parseYAMLValue(value string) (any, error) {
	dec := yaml.NewDecoder(strings.NewReader(value))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		return nil, errInvalidYAML
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return nil, errTrailingYAML
		}
		return nil, errInvalidYAML
	}
	if doc.Kind == yaml.DocumentNode {
		if len(doc.Content) == 0 {
			return nil, nil
		}
		if len(doc.Content) != 1 {
			return nil, errTrailingYAML
		}
		return decodeYAMLNode(doc.Content[0], 1, map[*yaml.Node]struct{}{})
	}
	return decodeYAMLNode(&doc, 1, map[*yaml.Node]struct{}{})
}

func decodeYAMLNode(node *yaml.Node, depth int, stack map[*yaml.Node]struct{}) (any, error) {
	if node == nil {
		return nil, errInvalidYAML
	}
	if depth > maxShapeDepth {
		return nil, errNesting
	}
	switch node.Kind {
	case yaml.AliasNode:
		if node.Alias == nil {
			return nil, errInvalidYAML
		}
		if _, seen := stack[node.Alias]; seen {
			return nil, errYAMLAliasCycle
		}
		stack[node.Alias] = struct{}{}
		defer delete(stack, node.Alias)
		return decodeYAMLNode(node.Alias, depth, stack)
	case yaml.ScalarNode:
		return decodeYAMLScalar(node), nil
	case yaml.SequenceNode:
		items := make([]any, 0, len(node.Content))
		for _, child := range node.Content {
			item, err := decodeYAMLNode(child, depth+1, stack)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		return items, nil
	case yaml.MappingNode:
		if len(node.Content)%2 != 0 {
			return nil, errInvalidYAML
		}
		props := make(map[string]any, len(node.Content)/2)
		for i := 0; i < len(node.Content); i += 2 {
			keyNode := node.Content[i]
			if keyNode.ShortTag() == "!!merge" || (keyNode.Value == "<<" && keyNode.ShortTag() != "!!str") {
				return nil, errYAMLMerge
			}
			keyValue, err := decodeYAMLNode(keyNode, depth+1, stack)
			if err != nil {
				return nil, err
			}
			child, err := decodeYAMLNode(node.Content[i+1], depth+1, stack)
			if err != nil {
				return nil, err
			}
			props[yamlKeyName(keyNode, keyValue)] = child
		}
		return props, nil
	case yaml.DocumentNode:
		if len(node.Content) != 1 {
			return nil, errInvalidYAML
		}
		return decodeYAMLNode(node.Content[0], depth, stack)
	default:
		return nil, errInvalidYAML
	}
}

func decodeYAMLScalar(node *yaml.Node) any {
	raw := node.Value
	switch node.ShortTag() {
	case "!!str":
		return raw
	case "!!binary":
		return opaqueValue{}
	case "!!int", "!!float":
		return yamlNumber(raw)
	case "!!null":
		return nil
	case "!!bool":
		if boolean, ok := yamlBool(raw); ok {
			return boolean
		}
		// yaml.v3 tags YAML 1.1 words such as yes/on as bool. Core schema keeps them as strings.
		return raw
	case "!!timestamp":
		// Core schema does not parse timestamps, so the TypeScript loader returns the text.
		return raw
	default:
		return resolveYAMLCore(raw)
	}
}

func resolveYAMLCore(raw string) any {
	if raw == "" || raw == "~" || raw == "null" || raw == "Null" || raw == "NULL" {
		return nil
	}
	if boolean, ok := yamlBool(raw); ok {
		return boolean
	}
	if yamlInt(raw) || yamlFloat(raw) {
		return yamlNumber(raw)
	}
	return raw
}

func yamlBool(raw string) (bool, bool) {
	switch raw {
	case "true", "True", "TRUE":
		return true, true
	case "false", "False", "FALSE":
		return false, true
	default:
		return false, false
	}
}

func yamlInt(raw string) bool {
	switch {
	case strings.HasPrefix(raw, "0x"), strings.HasPrefix(raw, "0X"):
		return yamlHex.MatchString(raw)
	case strings.HasPrefix(raw, "0o"), strings.HasPrefix(raw, "0O"):
		return yamlOct.MatchString(raw)
	default:
		return yamlDec.MatchString(raw)
	}
}

func yamlFloat(raw string) bool {
	return yamlFloatDec.MatchString(raw) || yamlInf.MatchString(raw) || yamlNaN.MatchString(raw)
}

func yamlNumber(raw string) any {
	if yamlNaN.MatchString(raw) || yamlInf.MatchString(raw) {
		return float64(0)
	}
	return int64(0)
}

func yamlKeyName(node *yaml.Node, decoded any) string {
	if node.Kind == yaml.ScalarNode && node.ShortTag() == "!!str" {
		return node.Value
	}
	switch value := decoded.(type) {
	case nil:
		return "null"
	case bool:
		if value {
			return "true"
		}
		return "false"
	default:
		if node.Kind == yaml.ScalarNode {
			return node.Value
		}
		return ""
	}
}

// TOML inference uses the tables, arrays, strings, booleans, and numbers the
// TypeScript loader returns. Dates and times are unknown: smol-toml returns
// Date for civil dates and datetimes, which is not a string, number, or
// boolean. Integers outside the JavaScript safe range fail inference because
// smol-toml rejects them.

func parseTOMLValue(value string) (any, error) {
	dec := toml.NewDecoder(strings.NewReader(value))
	var decoded any
	if err := dec.Decode(&decoded); err != nil {
		return nil, errInvalidTOML
	}
	return normalizeTOML(decoded)
}

func normalizeTOML(value any) (any, error) {
	switch v := value.(type) {
	case nil, string, bool, float32, float64:
		return v, nil
	case int:
		return normalizeTOMLInt(int64(v))
	case int64:
		return normalizeTOMLInt(v)
	case uint64:
		if v > uint64(maxSafeInteger) {
			return nil, errTOMLInteger
		}
		return v, nil
	case time.Time, toml.LocalDate, toml.LocalTime, toml.LocalDateTime:
		return opaqueValue{}, nil
	case []any:
		items := make([]any, len(v))
		for i, item := range v {
			next, err := normalizeTOML(item)
			if err != nil {
				return nil, err
			}
			items[i] = next
		}
		return items, nil
	case map[string]any:
		props := make(map[string]any, len(v))
		for key, item := range v {
			next, err := normalizeTOML(item)
			if err != nil {
				return nil, err
			}
			props[key] = next
		}
		return props, nil
	default:
		return nil, errInvalidTOML
	}
}

func normalizeTOMLInt(value int64) (any, error) {
	if value > maxSafeInteger || value < -maxSafeInteger {
		return nil, errTOMLInteger
	}
	return value, nil
}

func inferStructuredScalar(value any) (SchemaShape, bool) {
	switch value.(type) {
	case time.Time, toml.LocalDate, toml.LocalTime, toml.LocalDateTime, opaqueValue:
		return SchemaShape{Kind: ShapeUnknown}, true
	default:
		return SchemaShape{}, false
	}
}

// INI inference follows the ini package's default decode. Sections become
// objects, key[] entries become arrays, and the unquoted tokens true, false,
// and null become boolean and null. Other unquoted values stay strings.
// Dotted section names are nested the same way. Lines the ini package skips
// are skipped here too.

func parseINIValue(value string) (any, error) {
	out := map[string]any{}
	section := out
	for _, line := range iniBreaks.Split(value, -1) {
		if line == "" || iniComment.MatchString(line) {
			continue
		}
		if sectionMatch := iniSection.FindStringSubmatch(line); sectionMatch != nil {
			name := iniUnsafeString(sectionMatch[1])
			if name == "__proto__" {
				section = map[string]any{}
				continue
			}
			next, ok := out[name].(map[string]any)
			if !ok {
				if _, exists := out[name]; exists {
					return nil, errInvalidINI
				}
				next = map[string]any{}
				out[name] = next
			}
			section = next
			continue
		}
		pair := iniPair.FindStringSubmatch(line)
		if pair == nil {
			continue
		}
		keyRaw := iniUnsafeString(pair[1])
		isArray := len(keyRaw) > 2 && strings.HasSuffix(keyRaw, "[]")
		key := keyRaw
		if isArray {
			key = keyRaw[:len(keyRaw)-2]
		}
		if key == "__proto__" {
			continue
		}
		var decoded any = true
		if pair[2] != "" {
			decoded = coerceINI(iniUnsafe(pair[3]))
		}
		if isArray {
			switch existing := section[key].(type) {
			case nil:
				if _, ok := section[key]; !ok {
					section[key] = []any{}
				} else {
					section[key] = []any{existing}
				}
			case []any:
			default:
				section[key] = []any{existing}
			}
		}
		if array, ok := section[key].([]any); ok {
			section[key] = append(array, decoded)
			continue
		}
		section[key] = decoded
	}
	if err := nestINISections(out); err != nil {
		return nil, err
	}
	return out, nil
}

func nestINISections(out map[string]any) error {
	keys := make([]string, 0, len(out))
	for key := range out {
		keys = append(keys, key)
	}
	remove := make([]string, 0)
	for _, key := range keys {
		child, ok := out[key].(map[string]any)
		if !ok {
			continue
		}
		parts := splitINISections(key)
		parent := out
		atRoot := true
		leaf := parts[len(parts)-1]
		parts = parts[:len(parts)-1]
		name := strings.ReplaceAll(leaf, `\.`, ".")
		for _, part := range parts {
			if part == "__proto__" {
				continue
			}
			next, exists := parent[part]
			if !exists {
				created := map[string]any{}
				parent[part] = created
				parent = created
				atRoot = false
				continue
			}
			nested, isMap := next.(map[string]any)
			if !isMap {
				return errInvalidINI
			}
			parent = nested
			atRoot = false
		}
		if atRoot && name == leaf {
			continue
		}
		parent[name] = child
		remove = append(remove, key)
	}
	for _, key := range remove {
		delete(out, key)
	}
	return nil
}

func splitINISections(value string) []string {
	sections := make([]string, 0, 2)
	last := 0
	for i := 0; i < len(value); i++ {
		if value[i] != '.' {
			continue
		}
		if i > 0 && value[i-1] == '\\' {
			continue
		}
		sections = append(sections, value[last:i])
		last = i + 1
	}
	sections = append(sections, value[last:])
	return sections
}

func iniUnsafe(val string) any {
	val = strings.TrimSpace(val)
	if !iniQuoted(val) {
		return unescapeINI(val)
	}
	parsed := val
	if strings.HasPrefix(val, "'") {
		parsed = val[1 : len(val)-1]
	}
	dec := json.NewDecoder(bytes.NewReader([]byte(parsed)))
	var out any
	if err := dec.Decode(&out); err == nil {
		var extra any
		if err := dec.Decode(&extra); err == io.EOF {
			return out
		}
	}
	if strings.HasPrefix(val, "'") {
		return parsed
	}
	return val
}

func iniUnsafeString(val string) string {
	switch value := iniUnsafe(val).(type) {
	case string:
		return value
	default:
		return strings.TrimSpace(val)
	}
}

func coerceINI(value any) any {
	text, ok := value.(string)
	if !ok {
		return value
	}
	switch text {
	case "true":
		return true
	case "false":
		return false
	case "null":
		return nil
	default:
		return text
	}
}

func unescapeINI(val string) string {
	var b strings.Builder
	escaped := false
	for _, c := range val {
		if escaped {
			if c == '\\' || c == ';' || c == '#' {
				b.WriteRune(c)
			} else {
				b.WriteByte('\\')
				b.WriteRune(c)
			}
			escaped = false
			continue
		}
		if c == ';' || c == '#' {
			break
		}
		if c == '\\' {
			escaped = true
			continue
		}
		b.WriteRune(c)
	}
	if escaped {
		b.WriteByte('\\')
	}
	return strings.TrimSpace(b.String())
}

func iniQuoted(val string) bool {
	if len(val) < 2 {
		return false
	}
	return (strings.HasPrefix(val, `"`) && strings.HasSuffix(val, `"`)) ||
		(strings.HasPrefix(val, "'") && strings.HasSuffix(val, "'"))
}

var (
	yamlDec      = regexp.MustCompile(`^[-+]?[0-9]+$`)
	yamlHex      = regexp.MustCompile(`^0x[0-9a-fA-F]+$`)
	yamlOct      = regexp.MustCompile(`^0o[0-7]+$`)
	yamlFloatDec = regexp.MustCompile(`^[-+]?(?:[0-9]+\.?[0-9]*|\.[0-9]+)(?:[eE][-+]?[0-9]+)?$`)
	yamlInf      = regexp.MustCompile(`^[-+]?\.(?:inf|Inf|INF)$`)
	yamlNaN      = regexp.MustCompile(`^\.(?:nan|NaN|NAN)$`)
	iniComment   = regexp.MustCompile(`^\s*[;#]`)
	iniSection   = regexp.MustCompile(`^\[([^\]]*)\]\s*$`)
	iniPair      = regexp.MustCompile(`^([^=]+)(=(.*))?$`)
	iniBreaks    = regexp.MustCompile(`\r\n|\n|\r`)
)

package config

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// ShapeKind is the language-independent kind of a resolved value.
// Generated TypeScript uses this structure and never the raw secret.
type ShapeKind string

const (
	ShapeString  ShapeKind = "string"
	ShapeNumber  ShapeKind = "number"
	ShapeBoolean ShapeKind = "boolean"
	ShapeNull    ShapeKind = "null"
	ShapeObject  ShapeKind = "object"
	ShapeArray   ShapeKind = "array"
	ShapeUnion   ShapeKind = "union"
	ShapeUnknown ShapeKind = "unknown"
)

// SchemaDocument is the `ws schema` document. It describes every environment
// after inheritance, provider resolution, and path expansion. Primitive secret
// values are not part of this document. Variable names and object property
// names are, and those names can themselves be sensitive.
type SchemaDocument struct {
	Environments map[string]SchemaEnvironment `json:"environments"`
}

// SchemaEnvironment is the set of variables observed for one environment.
// The set is the variables that resolved at generation time, not an open index
// of every name a provider might add later.
type SchemaEnvironment struct {
	Variables map[string]SchemaVariable `json:"variables"`
}

// SchemaVariable is one resolved environment variable.
// Type is the canonical withsecrets type and remains available for
// documentation and for deserialization. Shape is the recursive structure
// used to generate TypeScript.
type SchemaVariable struct {
	Type        string      `json:"type"`
	Description string      `json:"description,omitempty"`
	Shape       SchemaShape `json:"shape"`
}

// SchemaShape is one node of a resolved value. Every variable has a shape,
// including primitives. Object property order is not significant.
type SchemaShape struct {
	Kind       ShapeKind              `json:"kind"`
	Properties map[string]SchemaShape `json:"properties,omitempty"`
	Items      *SchemaShape           `json:"items,omitempty"`
	Variants   []SchemaShape          `json:"variants,omitempty"`
}

// ResolvedEnvironment is the effective value of one environment.
// Values are consumed by shape inference and must not be serialized.
type ResolvedEnvironment struct {
	Values        map[string]string
	DeclaringKeys map[string]string
}

// BuildSchema infers a structural document from resolved environments.
// names in resolved that are not in environments are ignored. Every environment
// in environments is emitted, including one whose resolved variable set is empty.
func BuildSchema(environments map[string]Environment, resolved map[string]ResolvedEnvironment) (SchemaDocument, error) {
	names := make([]string, 0, len(environments))
	for name := range environments {
		names = append(names, name)
	}
	sort.Strings(names)

	doc := SchemaDocument{Environments: make(map[string]SchemaEnvironment, len(names))}
	for _, name := range names {
		res := resolved[name]
		envSchema, err := BuildEnvironmentSchema(name, environments[name], res.Values, res.DeclaringKeys)
		if err != nil {
			return SchemaDocument{}, err
		}
		doc.Environments[name] = envSchema
	}
	return doc, nil
}

// BuildEnvironmentSchema infers one environment from its resolved variables.
// declaringKeys maps a resolved name to the ws.yaml key that produced it,
// which is how wildcard and path mappings pick up their type and description.
func BuildEnvironmentSchema(envName string, env Environment, values, declaringKeys map[string]string) (SchemaEnvironment, error) {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	variables := make(map[string]SchemaVariable, len(keys))
	for _, key := range keys {
		declaring := ""
		if declaringKeys != nil {
			declaring = declaringKeys[key]
		}
		typ, description := variableSchemaMeta(env, key, declaring)
		shape, err := InferVariableShape(values[key], typ)
		if err != nil {
			return SchemaEnvironment{}, inferenceError(envName, key, values[key], err)
		}
		variables[key] = SchemaVariable{
			Type:        typ,
			Description: description,
			Shape:       shape,
		}
	}
	return SchemaEnvironment{Variables: variables}, nil
}

func variableSchemaMeta(env Environment, resolvedKey, declaringKey string) (string, string) {
	typ, description := VariableMeta(env, resolvedKey, declaringKey)
	if typ == "" {
		return "string", description
	}
	canonical, err := CanonicalType(typ)
	if err != nil || canonical == "" {
		return "string", description
	}
	return canonical, description
}

func inferenceError(envName, variable, value string, err error) error {
	wrapped := fmt.Errorf("failed to infer schema for environment %q, variable %q: %w", envName, variable, err)
	redacted := redactSecret(wrapped.Error(), value)
	if redacted == wrapped.Error() {
		return wrapped
	}
	return errors.New(redacted)
}

// redactSecret removes a resolved payload from an error string.
// Short values are left alone so they cannot erase ordinary error words.
func redactSecret(message, value string) string {
	if len(value) < 8 || !strings.Contains(message, value) {
		return message
	}
	return strings.ReplaceAll(message, value, "[redacted]")
}

// VariableMeta returns the type and description to emit for a resolved variable.
// declaringKey is the YAML key that produced the name. A direct entry wins when
// it is the declaring key. Type is empty when the value stays a string.
func VariableMeta(env Environment, resolvedKey, declaringKey string) (string, string) {
	key := declaringKey
	if key == "" {
		key = resolvedKey
	}
	item, ok := env.Env[key]
	if !ok {
		item, ok = env.Env[resolvedKey]
		if !ok {
			return "", ""
		}
	}
	return publicType(item.Type), strings.TrimSpace(item.Description)
}

func publicType(t string) string {
	if t == "" || t == "string" {
		return ""
	}
	return t
}

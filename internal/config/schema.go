package config

import (
	"sort"
	"strings"
)

// SchemaVariable is one declared environment variable in `ws schema` output.
// Type is omitted when it is string. Description is omitted when empty.
type SchemaVariable struct {
	Type        string `json:"type,omitempty"`
	Description string `json:"description,omitempty"`
}

// SchemaDocument builds the `ws schema` document from a loaded config.
// Inheritance is already applied by LoadSecretsConfig. Path mappings are not
// properties: they set dynamic, and any non-string type they declare is listed
// in dynamicTypes so generators can widen the index signature. The "*" key is
// skipped. Declared variable names still appear.
func SchemaDocument(cfg *SecretsConfig) map[string]any {
	names := make([]string, 0, len(cfg.Environments))
	for name := range cfg.Environments {
		names = append(names, name)
	}
	sort.Strings(names)

	doc := make(map[string]any, len(names))
	for _, name := range names {
		env := cfg.Environments[name]
		keys := make([]string, 0, len(env.Env))
		for key := range env.Env {
			keys = append(keys, key)
		}
		sort.Strings(keys)

		obj := make(map[string]any, len(keys)+2)
		dynamic := false
		typeSet := map[string]struct{}{}
		for _, key := range keys {
			item := env.Env[key]
			if item.IsPathMapping() {
				dynamic = true
				if item.Type != "" && item.Type != "string" {
					typeSet[item.Type] = struct{}{}
				}
				continue
			}
			if key == "*" {
				continue
			}
			obj[key] = SchemaVariable{
				Type:        publicType(item.Type),
				Description: strings.TrimSpace(item.Description),
			}
		}
		if dynamic {
			obj["dynamic"] = true
			if len(typeSet) > 0 {
				types := make([]string, 0, len(typeSet))
				for t := range typeSet {
					types = append(types, t)
				}
				sort.Strings(types)
				obj["dynamicTypes"] = types
			}
		}
		doc[name] = obj
	}
	return doc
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

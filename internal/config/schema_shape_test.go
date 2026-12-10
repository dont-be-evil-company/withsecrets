package config

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestInferPrimitives(t *testing.T) {
	shape, err := InferVariableShape("hello", "string")
	require.NoError(t, err)
	require.Equal(t, ShapeString, shape.Kind)

	shape, err = InferVariableShape("TRUE", "boolean")
	require.NoError(t, err)
	require.Equal(t, ShapeBoolean, shape.Kind)

	shape, err = InferVariableShape("0", "bool")
	require.NoError(t, err)
	require.Equal(t, ShapeBoolean, shape.Kind)

	shape, err = InferVariableShape("-12", "int")
	require.NoError(t, err)
	require.Equal(t, ShapeNumber, shape.Kind)

	shape, err = InferVariableShape("8080", "number")
	require.NoError(t, err)
	require.Equal(t, ShapeNumber, shape.Kind)

	shape, err = InferVariableShape("1.5", "float")
	require.NoError(t, err)
	require.Equal(t, ShapeNumber, shape.Kind)

	shape, err = InferVariableShape("1e2", "float")
	require.NoError(t, err)
	require.Equal(t, ShapeNumber, shape.Kind)

	_, err = InferVariableShape("yes", "bool")
	require.ErrorIs(t, err, errBool)
	require.NotContains(t, err.Error(), "yes")

	_, err = InferVariableShape("1.5", "int")
	require.ErrorIs(t, err, errInt)

	_, err = InferVariableShape("1e309", "float")
	require.ErrorIs(t, err, errFloat)
}

func TestInferJSONObjectDoesNotEmitLiterals(t *testing.T) {
	raw := `{
	  "password": "secret-password",
	  "port": 5432
	}`
	shape, err := InferVariableShape(raw, "json-object")
	require.NoError(t, err)
	encoded, err := json.Marshal(shape)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "secret-password")
	require.NotContains(t, string(encoded), "5432")
	require.Equal(t, ShapeString, shape.Properties["password"].Kind)
	require.Equal(t, ShapeNumber, shape.Properties["port"].Kind)
}

func TestInferNestedJSON(t *testing.T) {
	raw := `{
	  "database": {
	    "host": "localhost",
	    "port": 5432,
	    "ssl": true,
	    "replicas": [{ "host": "replica-1", "port": 5432 }]
	  },
	  "features": ["search", "analytics"],
	  "retryDelays": [100, 200, 500],
	  "fallback": null
	}`
	shape, err := InferVariableShape(raw, "json-object")
	require.NoError(t, err)
	db := shape.Properties["database"]
	require.Equal(t, ShapeString, db.Properties["host"].Kind)
	require.Equal(t, ShapeNumber, db.Properties["port"].Kind)
	require.Equal(t, ShapeBoolean, db.Properties["ssl"].Kind)
	replicas := db.Properties["replicas"]
	require.Equal(t, ShapeArray, replicas.Kind)
	require.Equal(t, ShapeObject, replicas.Items.Kind)
	require.Equal(t, ShapeString, replicas.Items.Properties["host"].Kind)
	require.Equal(t, ShapeNumber, replicas.Items.Properties["port"].Kind)
	require.Equal(t, ShapeString, shape.Properties["features"].Items.Kind)
	require.Equal(t, ShapeNumber, shape.Properties["retryDelays"].Items.Kind)
	require.Equal(t, ShapeNull, shape.Properties["fallback"].Kind)
}

func TestInferArrays(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want ShapeKind
		item SchemaShape
	}{
		{name: "numbers", raw: `[1, 2, 3]`, item: SchemaShape{Kind: ShapeNumber}},
		{name: "strings", raw: `["a", "b"]`, item: SchemaShape{Kind: ShapeString}},
		{name: "bools", raw: `[true, false]`, item: SchemaShape{Kind: ShapeBoolean}},
		{name: "empty", raw: `[]`, item: SchemaShape{Kind: ShapeUnknown}},
		{name: "nulls", raw: `[null, null]`, item: SchemaShape{Kind: ShapeNull}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			shape, err := InferVariableShape(tc.raw, "json-array")
			require.NoError(t, err)
			require.Equal(t, ShapeArray, shape.Kind)
			require.Equal(t, tc.item.Kind, shape.Items.Kind)
		})
	}

	mixed, err := InferVariableShape(`[1, "a"]`, "json-array")
	require.NoError(t, err)
	require.Equal(t, ShapeUnion, mixed.Items.Kind)
	require.Equal(t, []ShapeKind{ShapeNumber, ShapeString}, variantKinds(mixed.Items.Variants))

	nullable, err := InferVariableShape(`[1, null]`, "json-array")
	require.NoError(t, err)
	require.Equal(t, []ShapeKind{ShapeNumber, ShapeNull}, variantKinds(nullable.Items.Variants))

	matrix, err := InferVariableShape(`[[1], [2, 3]]`, "json-array")
	require.NoError(t, err)
	require.Equal(t, ShapeArray, matrix.Items.Kind)
	require.Equal(t, ShapeNumber, matrix.Items.Items.Kind)

	objects, err := InferVariableShape(`[{"id": 1}, {"id": 2}]`, "json-array")
	require.NoError(t, err)
	require.Equal(t, ShapeObject, objects.Items.Kind)
	require.Equal(t, ShapeNumber, objects.Items.Properties["id"].Kind)
}

func TestInferHeterogeneousObjectsStaySeparate(t *testing.T) {
	raw := `[
	  {"host": "primary", "port": 5432},
	  {"host": "secondary", "readonly": true}
	]`
	shape, err := InferVariableShape(raw, "json-array")
	require.NoError(t, err)
	require.Equal(t, ShapeUnion, shape.Items.Kind)
	require.Len(t, shape.Items.Variants, 2)
	require.Equal(t, ShapeNumber, shape.Items.Variants[0].Properties["port"].Kind)
	require.NotContains(t, shape.Items.Variants[0].Properties, "readonly")
	require.Equal(t, ShapeBoolean, shape.Items.Variants[1].Properties["readonly"].Kind)
	require.NotContains(t, shape.Items.Variants[1].Properties, "port")
}

func TestInferNestedHeterogeneous(t *testing.T) {
	raw := `{
	  "matrix": [[1, 2], [3, 4]],
	  "nullable": [null, {"items": [{"enabled": true}]}]
	}`
	shape, err := InferVariableShape(raw, "json-object")
	require.NoError(t, err)
	require.Equal(t, ShapeNumber, shape.Properties["matrix"].Items.Items.Kind)
	nullable := shape.Properties["nullable"].Items
	require.Equal(t, ShapeUnion, nullable.Kind)
	require.Equal(t, ShapeNull, nullable.Variants[0].Kind)
	require.Equal(t, ShapeBoolean, nullable.Variants[1].Properties["items"].Items.Properties["enabled"].Kind)
}

func TestEmptyArrayDoesNotErasePopulatedSibling(t *testing.T) {
	shape, err := InferVariableShape(`[[1], [], [2, 3]]`, "json-array")
	require.NoError(t, err)
	require.Equal(t, ShapeArray, shape.Items.Kind)
	require.Equal(t, ShapeNumber, shape.Items.Items.Kind)

	deeper, err := InferVariableShape(`[[[1]], [[]]]`, "json-array")
	require.NoError(t, err)
	require.Equal(t, ShapeNumber, deeper.Items.Items.Items.Kind)

	kept, err := InferVariableShape(`[[1], [[]]]`, "json-array")
	require.NoError(t, err)
	require.Equal(t, ShapeUnion, kept.Items.Kind)
}

func TestInferEmptyObject(t *testing.T) {
	shape, err := InferVariableShape(`{}`, "json-object")
	require.NoError(t, err)
	require.Equal(t, ShapeObject, shape.Kind)
	require.Empty(t, shape.Properties)
}

func TestInferDeterministicRegardlessOfOrder(t *testing.T) {
	first, err := InferVariableShape(`{"b": true, "a": {"z": 1, "y": "no"}}`, "json-object")
	require.NoError(t, err)
	second, err := InferVariableShape(`{"a": {"y": "no", "z": 1}, "b": true}`, "json-object")
	require.NoError(t, err)
	require.Equal(t, first.fingerprint(), second.fingerprint())
	left, err := json.Marshal(first)
	require.NoError(t, err)
	right, err := json.Marshal(second)
	require.NoError(t, err)
	require.Equal(t, string(left), string(right))

	arrayA, err := InferVariableShape(`["a", 1, null]`, "json-array")
	require.NoError(t, err)
	arrayB, err := InferVariableShape(`[null, "a", 1]`, "json-array")
	require.NoError(t, err)
	require.Equal(t, arrayA.fingerprint(), arrayB.fingerprint())
	require.Equal(t, []ShapeKind{ShapeNumber, ShapeString, ShapeNull}, variantKinds(arrayA.Items.Variants))
}

func TestInferUnusualPropertyNames(t *testing.T) {
	raw := `{
	  "a b": 1,
	  "quote\"here": true,
	  "line\nbreak": null,
	  "slash\\path": "x",
	  "名前": "y"
	}`
	shape, err := InferVariableShape(raw, "json-object")
	require.NoError(t, err)
	require.Equal(t, ShapeNumber, shape.Properties["a b"].Kind)
	require.Equal(t, ShapeBoolean, shape.Properties["quote\"here"].Kind)
	require.Equal(t, ShapeNull, shape.Properties["line\nbreak"].Kind)
	require.Equal(t, ShapeString, shape.Properties["slash\\path"].Kind)
	require.Equal(t, ShapeString, shape.Properties["名前"].Kind)
}

func TestInferJSONRejectsWrongShapesAndTrailingContent(t *testing.T) {
	_, err := InferVariableShape(`[]`, "json-object")
	require.ErrorIs(t, err, errJSONObject)
	_, err = InferVariableShape(`{"a":1}`, "json-array")
	require.ErrorIs(t, err, errJSONArray)
	_, err = InferVariableShape(`{"a":1}{"b":2}`, "json-object")
	require.ErrorIs(t, err, errTrailingJSON)
	_, err = InferVariableShape(`{`, "json-object")
	require.ErrorIs(t, err, errInvalidJSON)

	secret := `{"password":"super-secret-value"}`
	_, err = InferVariableShape(secret, "json-array")
	require.Error(t, err)
	require.NotContains(t, err.Error(), "super-secret-value")
	require.NotContains(t, err.Error(), "password")
}

func TestInferResourceLimits(t *testing.T) {
	_, err := InferVariableShape(strings.Repeat("[", 40)+strings.Repeat("]", 40), "json-array")
	require.ErrorIs(t, err, errNesting)
	require.NotContains(t, err.Error(), "[")

	var b strings.Builder
	b.WriteByte('[')
	for i := 0; i < maxUnionVariants+2; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`{"k`)
		b.WriteString(strings.Repeat("x", i))
		b.WriteString(`":1}`)
	}
	b.WriteByte(']')
	_, err = InferVariableShape(b.String(), "json-array")
	require.ErrorIs(t, err, errUnionLimit)
	require.NotContains(t, err.Error(), `"k`)

	oversized := `{"a":"` + strings.Repeat("z", maxStructuredBytes) + `"}`
	_, err = InferVariableShape(oversized, "json-object")
	require.ErrorIs(t, err, errValueSize)
	require.NotContains(t, err.Error(), "zzz")
}

func TestInferYAMLTOMLAndINI(t *testing.T) {
	yamlShape, err := InferVariableShape("beta: true\ncount: 2\nname: hi\nwhen: 2020-01-02\nyes: yes\n", "yaml")
	require.NoError(t, err)
	require.Equal(t, ShapeBoolean, yamlShape.Properties["beta"].Kind)
	require.Equal(t, ShapeNumber, yamlShape.Properties["count"].Kind)
	require.Equal(t, ShapeString, yamlShape.Properties["name"].Kind)
	require.Equal(t, ShapeString, yamlShape.Properties["when"].Kind)
	require.Equal(t, ShapeString, yamlShape.Properties["yes"].Kind)

	tomlShape, err := InferVariableShape("title = \"hi\"\nport = 1\nflag = true\n", "toml")
	require.NoError(t, err)
	require.Equal(t, ShapeString, tomlShape.Properties["title"].Kind)
	require.Equal(t, ShapeNumber, tomlShape.Properties["port"].Kind)
	require.Equal(t, ShapeBoolean, tomlShape.Properties["flag"].Kind)

	tomlDate, err := InferVariableShape("when = 2020-01-02T03:04:05Z\n", "toml")
	require.NoError(t, err)
	require.Equal(t, ShapeUnknown, tomlDate.Properties["when"].Kind)

	iniShape, err := InferVariableShape("[db]\nhost=localhost\nenabled=true\nitems[]=a\nitems[]=b\n", "ini")
	require.NoError(t, err)
	require.Equal(t, ShapeString, iniShape.Properties["db"].Properties["host"].Kind)
	require.Equal(t, ShapeBoolean, iniShape.Properties["db"].Properties["enabled"].Kind)
	require.Equal(t, ShapeString, iniShape.Properties["db"].Properties["items"].Items.Kind)

	dotted, err := InferVariableShape("[db.pool]\nsize=2\n", "ini")
	require.NoError(t, err)
	require.Equal(t, ShapeString, dotted.Properties["db"].Properties["pool"].Properties["size"].Kind)

	quoted, err := InferVariableShape("q = '123'\ns = \"true\"\n", "ini")
	require.NoError(t, err)
	require.Equal(t, ShapeNumber, quoted.Properties["q"].Kind)
	require.Equal(t, ShapeBoolean, quoted.Properties["s"].Kind)

	_, err = InferVariableShape("title = \"hi\"\nport = ", "toml")
	require.ErrorIs(t, err, errInvalidTOML)
	require.NotContains(t, err.Error(), "hi")

	_, err = InferVariableShape("big = 9007199254740993\n", "toml")
	require.ErrorIs(t, err, errTOMLInteger)
	require.NotContains(t, err.Error(), "9007199254740993")
}

func TestBuildEnvironmentSchemaUsesDeclaringKey(t *testing.T) {
	env := Environment{Env: map[string]EnvItem{
		"*":    {Type: "json-object", Description: "bulk"},
		"PORT": {Type: "int", Description: "Listen port"},
	}}
	values := map[string]string{
		"PORT":     "8080",
		"DATABASE": `{"host":"db.internal","password":"super-secret-value"}`,
	}
	declaring := map[string]string{"PORT": "PORT", "DATABASE": "*"}
	built, err := BuildEnvironmentSchema("prod", env, values, declaring)
	require.NoError(t, err)
	require.Equal(t, "int", built.Variables["PORT"].Type)
	require.Equal(t, "Listen port", built.Variables["PORT"].Description)
	require.Equal(t, ShapeNumber, built.Variables["PORT"].Shape.Kind)
	require.Equal(t, "json-object", built.Variables["DATABASE"].Type)
	require.Equal(t, "bulk", built.Variables["DATABASE"].Description)
	require.Equal(t, ShapeString, built.Variables["DATABASE"].Shape.Properties["host"].Kind)

	encoded, err := json.Marshal(built)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "super-secret-value")
	require.NotContains(t, string(encoded), "db.internal")
	require.NotContains(t, string(encoded), "8080")

	_, err = BuildEnvironmentSchema("prod", env, map[string]string{"DATABASE": "[]"}, declaring)
	require.Error(t, err)
	require.ErrorIs(t, err, errJSONObject)
	require.Contains(t, err.Error(), `environment "prod"`)
	require.Contains(t, err.Error(), `variable "DATABASE"`)
	require.NotContains(t, err.Error(), "[]")
}

func variantKinds(variants []SchemaShape) []ShapeKind {
	kinds := make([]ShapeKind, len(variants))
	for i, variant := range variants {
		kinds[i] = variant.Kind
	}
	return kinds
}

package spec

import (
	"net/url"
	"os"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"go.yaml.in/yaml/v3"
)

const (
	openAPIFile    = "openapi/collector.v1.yaml"
	apiOpenAPIFile = "openapi/api.v1.yaml"
)

func TestOpenAPIMetaSchema(t *testing.T) {
	const metaSchema = "https://spec.openapis.org/oas/3.1/schema/2026-11-05"
	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()
	compiler.UseRegexpEngine(compilePattern)
	raw := readFile(t, "openapi/testdata/schema-2026-11-05.json")
	if err := compiler.AddResource(metaSchema, decodeFixture(t, raw)); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile(metaSchema)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{openAPIFile, apiOpenAPIFile} {
		if err := schema.Validate(readOpenAPIFile(t, file)); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
	}
}

func TestOpenAPISchemaReferences(t *testing.T) {
	doc := readOpenAPI(t)
	if doc["openapi"] != "3.1.0" {
		t.Fatalf("OpenAPI version = %v, want 3.1.0", doc["openapi"])
	}
	base, err := url.Parse(specBaseURL + openAPIFile)
	if err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(schemaLoader{os.DirFS(".")})
	compiler.UseRegexpEngine(compilePattern)

	var count int
	var checkRefs func(any)
	checkRefs = func(value any) {
		switch value := value.(type) {
		case map[string]any:
			for key, entry := range value {
				if key != "$ref" {
					checkRefs(entry)
					continue
				}
				count++
				ref, ok := entry.(string)
				if !ok || ref == "" {
					t.Fatalf("invalid OpenAPI $ref %v", entry)
				}
				target, err := base.Parse(ref)
				if err != nil {
					t.Fatalf("parse OpenAPI $ref %q: %v", ref, err)
				}
				if _, err := compiler.Compile(target.String()); err != nil {
					t.Fatalf("resolve OpenAPI $ref %q: %v", ref, err)
				}
			}
		case []any:
			for _, entry := range value {
				checkRefs(entry)
			}
		}
	}
	checkRefs(doc)
	if count < 3 {
		t.Fatalf("found %d OpenAPI $refs, want at least three payload schema references", count)
	}
}

func readOpenAPI(t *testing.T) map[string]any {
	t.Helper()
	return readOpenAPIFile(t, openAPIFile)
}

func readOpenAPIFile(t *testing.T, file string) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := yaml.Unmarshal(readFile(t, file), &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

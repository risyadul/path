package spec

import (
	"maps"
	"slices"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func TestConformancePropertyKeys(t *testing.T) {
	for _, kind := range []string{KindEvent, KindElement} {
		t.Run(kind, func(t *testing.T) {
			live, err := schemaForKind(kind)
			if err != nil {
				t.Fatal(err)
			}
			strict, err := schemaForKind(conformanceKind(kind))
			if err != nil {
				t.Fatal(err)
			}

			// Inspect the explicit allowlist without inheriting live properties.
			allowlist := *strict
			allowlist.Ref = nil
			want := make(map[string]*objectKeys)
			got := make(map[string]*objectKeys)
			collectPropertyKeys(live, "", want)
			collectPropertyKeys(&allowlist, "", got)

			for path, liveObject := range want {
				strictObject := got[path]
				if strictObject == nil {
					t.Errorf("conformance is missing object path %q", path)
					continue
				}
				if !maps.Equal(strictObject.keys, liveObject.keys) {
					t.Errorf("conformance keys at %q = %v, live keys = %v", path,
						slices.Sorted(maps.Keys(strictObject.keys)), slices.Sorted(maps.Keys(liveObject.keys)))
				}
				if !strictObject.excludesExtras {
					t.Errorf("conformance allows unknown keys at %q", path)
				}
			}
			for path := range got {
				if _, ok := want[path]; !ok {
					t.Errorf("conformance has an extra object path %q", path)
				}
			}
		})
	}
}

type objectKeys struct {
	keys           map[string]bool
	excludesExtras bool
}

func collectPropertyKeys(schema *jsonschema.Schema, path string, paths map[string]*objectKeys) {
	if schema == nil {
		return
	}
	unevaluated := schema.UnevaluatedProperties
	excludesExtras := unevaluated != nil && unevaluated.Bool != nil && !*unevaluated.Bool
	if len(schema.Properties) != 0 || excludesExtras {
		object := paths[path]
		if object == nil {
			object = &objectKeys{keys: make(map[string]bool)}
			paths[path] = object
		}
		object.excludesExtras = object.excludesExtras || excludesExtras
		for key, child := range schema.Properties {
			object.keys[key] = true
			collectPropertyKeys(child, path+jsonPointer([]string{key}), paths)
		}
	}
	collectPropertyKeys(schema.Ref, path, paths)
	for _, branch := range schema.AllOf {
		collectPropertyKeys(branch, path, paths)
	}
	collectPropertyKeys(schema.Then, path, paths)
	collectPropertyKeys(schema.Else, path, paths)
	for _, item := range schema.PrefixItems {
		collectPropertyKeys(item, path+"/*", paths)
	}
	collectPropertyKeys(schema.Items2020, path+"/*", paths)
}

package httpapi_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"go.yaml.in/yaml/v3"
)

const contractDir = "../../../contracts/openapi"

// The contract is split by domain. v1.yaml indexes every path and component, so generated
// client types keep one name per component. A definition the index misses would be inlined or
// renamed, so every key in a domain file must have exactly its own index entry.
func TestContractIndexCoversEveryDomainFile(t *testing.T) {
	var root struct {
		Paths      map[string]map[string]string         `yaml:"paths"`
		Components map[string]map[string]map[string]any `yaml:"components"`
	}
	readYAML(t, filepath.Join(contractDir, "v1.yaml"), &root)

	indexed := map[string]string{}
	for path, entry := range root.Paths {
		indexed[entry["$ref"]] = "path " + path
	}
	for kind, entries := range root.Components {
		for name, entry := range entries {
			if ref, ok := entry["$ref"].(string); ok {
				indexed[ref] = kind + " " + name
			}
		}
	}

	want := map[string]string{}
	files, err := filepath.Glob(filepath.Join(contractDir, "paths", "*.yaml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("path files = %v, %v", files, err)
	}
	for _, file := range files {
		var paths map[string]any
		readYAML(t, file, &paths)
		for path := range paths {
			pointer := strings.NewReplacer("~", "~0", "/", "~1").Replace(path)
			want[fmt.Sprintf("./paths/%s#/%s", filepath.Base(file), pointer)] = "path " + path
		}
	}
	files, err = filepath.Glob(filepath.Join(contractDir, "components", "*.yaml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("component files = %v, %v", files, err)
	}
	for _, file := range files {
		var kinds map[string]map[string]any
		readYAML(t, file, &kinds)
		for kind, entries := range kinds {
			for name := range entries {
				want[fmt.Sprintf("./components/%s#/%s/%s", filepath.Base(file), kind, name)] = kind + " " + name
			}
		}
	}

	for ref, label := range want {
		if indexed[ref] != label {
			t.Errorf("%s needs the v1.yaml entry %q, has %q", ref, label, indexed[ref])
		}
	}
	for ref, label := range indexed {
		if _, ok := want[ref]; !ok {
			t.Errorf("v1.yaml entry %s points at %s, which no domain file defines", label, ref)
		}
	}
}

func TestContractLoadsAndValidates(t *testing.T) {
	loader := openapi3.NewLoader()
	loader.IsExternalRefsAllowed = true
	doc, err := loader.LoadFromFile(filepath.Join(contractDir, "v1.yaml"))
	if err != nil {
		t.Fatalf("load contract: %v", err)
	}
	if err := doc.Validate(t.Context()); err != nil {
		t.Fatalf("contract is invalid: %v", err)
	}
}

func readYAML(t *testing.T, path string, out any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(raw, out); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

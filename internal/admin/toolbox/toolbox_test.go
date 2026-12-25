package toolbox

import (
	"slices"
	"testing"
)

func TestEachToolIsWhole(t *testing.T) {
	tools, err := Listed()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, tool := range tools {
		name := tool.Text("name")
		if name == "" || seen[name] {
			t.Errorf("a tool is named %q twice, or by nothing", name)
		}
		seen[name] = true
		if tool.Text("title") == "" || tool.Text("description") == "" || tool.In("annotations") == nil {
			t.Errorf("%s lacks its title, its description or its annotations", name)
		}
		schema := tool.In("inputSchema")
		if schema == nil || schema.Text("type") != "object" || schema.In("properties") == nil {
			t.Errorf("%s takes no object", name)
			continue
		}
		required, _ := schema.Get("required").([]any)
		for _, one := range required {
			if argument, _ := one.(string); !schema.In("properties").Has(argument) {
				t.Errorf("%s requires %v, which it does not describe", name, one)
			}
		}
		if keys := slices.Collect(tool.Keys()); !slices.Equal(keys, []string{"name", "title", "description", "inputSchema", "annotations"}) {
			t.Errorf("%s has %v", name, keys)
		}
	}
	if len(seen) < 50 {
		t.Errorf("%d tools are listed", len(seen))
	}
}

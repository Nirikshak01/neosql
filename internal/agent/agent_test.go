package agent

import "testing"

func TestToolDefinitions_NoApplyTool(t *testing.T) {
	defs := ToolDefinitions()
	expected := map[string]bool{
		"list_sources":   false,
		"describe":       false,
		"query":          false,
		"propose_change": false,
	}

	for _, d := range defs {
		name := d.Function.Name
		if name == "apply" || name == "apply_change" {
			t.Fatalf("SECURITY VIOLATION: apply tool %q must NEVER be exposed to the model", name)
		}
		if _, ok := expected[name]; !ok {
			t.Fatalf("unexpected tool in model tool list: %q", name)
		}
		expected[name] = true
	}

	for name, seen := range expected {
		if !seen {
			t.Fatalf("missing expected tool %q", name)
		}
	}
}

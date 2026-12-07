package main

import (
	"strings"
	"testing"
)

// TestMCPArgs: a call of the MCP tool stands for find's
// own command line — options first, the words as one argument, which
// find takes as its words.
func TestMCPArgs(t *testing.T) {
	for _, c := range []struct {
		words, query string
		page         int
		want         string
	}{
		{"QuotaLedger 73519", "", 0, "find|QuotaLedger 73519"},
		{"x", "path:pkg kind:func", 2, "--query|path:pkg kind:func|--page|2|find|x"},
		{"", "path:pkg", 1, "--query|path:pkg|find"},
	} {
		if got := strings.Join(mcpArgs(c.words, c.query, c.page), "|"); got != c.want {
			t.Errorf("mcpArgs(%q, %q, %d) = %q, want %q", c.words, c.query, c.page, got, c.want)
		}
	}
}

// TestMCPTool_DescribesItsParameters: the one tool says what to pass for
// every parameter it has.
func TestMCPTool_DescribesItsParameters(t *testing.T) {
	props := mcpTool["inputSchema"].(map[string]any)["properties"].(map[string]any)
	for _, p := range []string{"words", "query", "page"} {
		d, _ := props[p].(map[string]any)["description"].(string)
		if d == "" {
			t.Errorf("parameter %s has no description", p)
		}
	}
	if !strings.Contains(props["words"].(map[string]any)["description"].(string), "sentence") {
		t.Errorf("words does not say how a sentence is taken")
	}
}

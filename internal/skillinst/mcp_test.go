package skillinst

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// TestInstall_TheMCPServer_AskedOnItsOwn: with --agent
// claude (the skill written unasked, as there is none) the MCP server is shown and asked about apart from the skill,
// the hook and the plugin; answering yes to it alone sets its one key in
// ~/.claude.json, keeps every other key there, and records it in the
// list, where it is not counted as a skill. Update rewrites it for a new
// command and leaves out one the person took out.
func TestInstall_TheMCPServer_AskedOnItsOwn(t *testing.T) {
	f := newFixture(t)
	cj := f.file(".claude.json")
	os.WriteFile(cj, []byte(`{"numStartups": 3, "mcpServers": {"other": {"type": "stdio", "command": "x"}}, "projects": {"/r": {"allowedTools": []}}}`), 0o644)
	e := f.pluginEnv("n\nn\ny\n") // add the hook? n — add the plugin? n — add the MCP server? y
	e.MCPCommand = "/opt/a/giraffe"
	if c := Install(e, Options{Agent: "claude", HasAgent: true}); c != 0 {
		t.Fatal(c, f.err.String())
	}
	out := f.out.String()
	if !strings.Contains(out, "Add the MCP server?") || !strings.Contains(out, "plugin not written") {
		t.Errorf("install did not ask about the MCP server on its own:\n%s", out)
	}
	var c struct {
		NumStartups int                        `json:"numStartups"`
		Projects    map[string]json.RawMessage `json:"projects"`
		MCPServers  map[string]struct {
			Type    string   `json:"type"`
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	b, _ := os.ReadFile(cj)
	if json.Unmarshal(b, &c) != nil || c.NumStartups != 3 || c.Projects["/r"] == nil || c.MCPServers["other"].Command != "x" {
		t.Fatalf("~/.claude.json lost the person's keys:\n%s", b)
	}
	if g := c.MCPServers[MCPServer]; g.Type != "stdio" || g.Command != "/opt/a/giraffe" || strings.Join(g.Args, " ") != "mcp" {
		t.Errorf("the server's entry:\n%s", b)
	}
	if st := mcpState(f.home, "/opt/a/giraffe"); st != PluginCurrent {
		t.Errorf("state after install = %v", st)
	}
	mcps := 0
	for _, e := range Load(f.cfg).Entries {
		if e.IsMCP() {
			mcps++
		}
	}
	if mcps != 1 {
		t.Errorf("install list = %+v", Load(f.cfg).Entries)
	}
	if n := NotCurrent(f.cfg, skillText); n != 0 {
		t.Errorf("the server's entry counts as a stale skill: %d", n)
	}

	e = f.pluginEnv("y\n")
	e.LSPCommand = ""
	e.MCPCommand = "/opt/b/giraffe"
	if c := Update(e); c != 0 {
		t.Fatal(c, f.err.String())
	}
	if st := mcpState(f.home, "/opt/b/giraffe"); st != PluginCurrent {
		t.Errorf("state after update = %v\n%s", st, f.out.String())
	}

	b, _ = os.ReadFile(cj)
	var m map[string]any
	json.Unmarshal(b, &m)
	delete(m["mcpServers"].(map[string]any), MCPServer)
	b, _ = json.Marshal(m)
	os.WriteFile(cj, b, 0o644)
	f.out.Reset()
	e = f.pluginEnv("y\n")
	e.LSPCommand = ""
	e.MCPCommand = "/opt/c/giraffe"
	Update(e)
	if strings.Contains(f.out.String(), "MCP server") {
		t.Errorf("update put back a server the person removed:\n%s", f.out.String())
	}
}

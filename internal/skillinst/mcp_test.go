package skillinst

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// TestInstall_TheMCPServer_WhenNamed: with --agent claude
// --experimental mcp the server is shown and written without a question,
// and nothing else experimental is: its one key is set in
// ~/.claude.json, every other key there kept, and it is recorded in the
// list as experimental, where it is not counted as a skill. Update rewrites it for a new
// command and leaves out one the person took out.
func TestInstall_TheMCPServer_WhenNamed(t *testing.T) {
	f := newFixture(t)
	cj := f.file(".claude.json")
	os.WriteFile(cj, []byte(`{"numStartups": 3, "mcpServers": {"other": {"type": "stdio", "command": "x"}}, "projects": {"/r": {"allowedTools": []}}}`), 0o644)
	e := f.pluginEnv("")
	e.MCPCommand = "/opt/a/giraffe"
	if c := Install(e, Options{Agent: "claude", HasAgent: true, Experimental: Experiments{MCP: true}}); c != 0 {
		t.Fatal(c, f.err.String())
	}
	out := f.out.String()
	if strings.Contains(out, "[y/n]") || !strings.Contains(out, "experimental: the MCP server has not been shown to be used") ||
		strings.Contains(out, "hook") || exists(f.file(".claude/plugins")) {
		t.Errorf("install asked, wrote more than the server, or did not say it is experimental:\n%s", out)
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
		if e.IsMCP() && e.Experimental {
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

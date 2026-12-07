package skillinst

import (
	"bufio"
	"os"
	"strings"
	"testing"
)

// noPrompt is a terminal that fails the test when install reads an
// answer from it.
type noPrompt struct{ t *testing.T }

func (n noPrompt) Read([]byte) (int, error) {
	n.t.Error("install read an answer")
	return 0, os.ErrClosed
}

// fullEnv has everything install could write: the skill and its
// companion, a hook command, a language server, an MCP server and the
// dp plugin's skill.
func (f *fixture) fullEnv(answers string) *Env {
	e := f.pluginEnv(answers)
	e.Companions = []Companion{{Name: "list-declarations", Text: companionText}}
	e.MCPCommand = "/opt/a/giraffe"
	e.DPGo = dpText
	return e
}

// TestInstall_NoFlag_TheSkillsAlone: without --experimental install
// writes find-code and list-declarations, records them, asks nothing and
// reads no answer, and writes nothing else into the home — no hook, no
// plugin, no MCP server.
func TestInstall_NoFlag_TheSkillsAlone(t *testing.T) {
	f := newFixture(t)
	e := f.fullEnv("")
	e.In = bufio.NewReader(noPrompt{t})
	if c := Install(e, Options{Agent: "claude", HasAgent: true}); c != 0 {
		t.Fatal(c, f.err.String())
	}
	if strings.Contains(f.out.String(), "[y/n]") || strings.Contains(f.out.String(), "experimental") {
		t.Errorf("install asked or spoke of an experiment:\n%s", f.out.String())
	}
	var written []string
	walk(f.home, func(p string) { written = append(written, strings.TrimPrefix(p, f.home+"/")) })
	if strings.Join(written, " ") != ".claude/skills/find-code/SKILL.md .claude/skills/list-declarations/SKILL.md" {
		t.Errorf("written into the home: %v", written)
	}
	if !Load(f.cfg).Has(f.file(".claude/skills/find-code/SKILL.md")) {
		t.Errorf("the skill is not recorded: %+v", Load(f.cfg).Entries)
	}
}

// TestParseOptions_Experimental: --experimental takes hook, mcp and dp,
// alone, comma-separated or repeated; anything else, all included, is an
// error that names the known ones.
func TestParseOptions_Experimental(t *testing.T) {
	for _, c := range []struct {
		args []string
		want Experiments
	}{
		{[]string{"--experimental", "hook"}, Experiments{Hook: true}},
		{[]string{"--experimental", "mcp"}, Experiments{MCP: true}},
		{[]string{"--experimental", "dp"}, Experiments{DP: true}},
		{[]string{"--experimental", "hook,mcp"}, Experiments{Hook: true, MCP: true}},
		{[]string{"--experimental", "hook", "--experimental", "dp"}, Experiments{Hook: true, DP: true}},
		{nil, Experiments{}},
	} {
		o, err := ParseOptions(c.args)
		if err != nil || o.Experimental != c.want {
			t.Errorf("%v: %+v %v", c.args, o.Experimental, err)
		}
	}
	for _, bad := range [][]string{{"--experimental", "lsp"}, {"--experimental", "all"}, {"--experimental", "hook,x"}, {"--experimental"}, {"--hook"}, {"--mcp"}, {"--dp"}} {
		_, err := ParseOptions(bad)
		if err == nil {
			t.Errorf("%v: no error", bad)
			continue
		}
		if len(bad) == 2 && !strings.Contains(err.Error(), "known: hook, mcp, dp") {
			t.Errorf("%v: %v", bad, err)
		}
	}
	if _, err := ParseOptions([]string{"--help"}); err != ErrHelp {
		t.Errorf("--help: %v", err)
	}
	if !strings.Contains(InstallHelp, "Experimental (not shown to be used):") || strings.Contains(InstallHelp, "lsp") {
		t.Errorf("install help:\n%s", InstallHelp)
	}
}

// TestInstall_EachExperiment: each name writes what it names and nothing
// else experimental, without a question; several together write each.
func TestInstall_EachExperiment(t *testing.T) {
	type got struct{ hook, mcp, dp, lsp bool }
	check := func(x Experiments) got {
		f := newFixture(t)
		e := f.fullEnv("")
		e.In = bufio.NewReader(noPrompt{t})
		if c := Install(e, Options{Agent: "claude", HasAgent: true, Experimental: x}); c != 0 {
			t.Fatal(c, f.err.String())
		}
		var g got
		for _, en := range Load(f.cfg).Entries {
			switch {
			case en.IsHook():
				g.hook = en.Experimental
			case en.IsMCP():
				g.mcp = en.Experimental
			case en.Plugin == DPPluginKey:
				g.dp = en.Experimental
			case en.Plugin == PluginKey:
				g.lsp = true
			}
		}
		if n := strings.Count(f.out.String(), "experimental: "); n != countTrue(x) {
			t.Errorf("%+v: %d experimental lines:\n%s", x, n, f.out.String())
		}
		return g
	}
	for _, c := range []struct {
		x    Experiments
		want got
	}{
		{Experiments{Hook: true}, got{hook: true}},
		{Experiments{MCP: true}, got{mcp: true}},
		{Experiments{DP: true}, got{dp: true}},
		{Experiments{Hook: true, MCP: true}, got{hook: true, mcp: true}},
		{Experiments{Hook: true, MCP: true, DP: true}, got{hook: true, mcp: true, dp: true}},
	} {
		if g := check(c.x); g != c.want {
			t.Errorf("%+v: %+v", c.x, g)
		}
	}
}

func countTrue(x Experiments) int {
	n := 0
	for _, b := range []bool{x.Hook, x.MCP, x.DP} {
		if b {
			n++
		}
	}
	return n
}

// TestUpdateAndUninstall_AnEarlierList: a list an earlier giraffe wrote,
// recording a hook, the language server plugin and the MCP server
// without the experimental mark, is updated — the hook and the server
// rewritten for this giraffe and marked experimental, the plugin left
// and named — and then uninstalled completely.
func TestUpdateAndUninstall_AnEarlierList(t *testing.T) {
	f := newFixture(t)
	old := f.fullEnv("")
	old.Command, old.MCPCommand, old.LSPCommand = "/old/giraffe map", "/old/giraffe", "/old/giraffe"
	old.write([]string{f.file(".claude/skills/find-code/SKILL.md")}, false)
	old.writeHooks([]string{f.file(".claude/settings.json")})
	old.writePluginAndRecord()
	old.writeMCPAndRecord()
	list := Load(f.cfg)
	for i := range list.Entries {
		list.Entries[i].Experimental = false // as the earlier giraffe recorded them
	}
	list.Save()

	e := f.fullEnv("y\n")
	if c := Update(e); c != 0 {
		t.Fatal(c, f.err.String())
	}
	out := f.out.String()
	if b, _ := os.ReadFile(f.file(".claude/settings.json")); !strings.Contains(string(b), cmdA) {
		t.Errorf("the hook was not rewritten:\n%s\n%s", b, out)
	}
	if mcpState(f.home, "/opt/a/giraffe") != PluginCurrent {
		t.Errorf("the MCP server was not rewritten:\n%s", out)
	}
	if pluginState(f.home, "/old/giraffe", langsTS) != PluginCurrent || !strings.Contains(out, "not offered any more") {
		t.Errorf("the language server plugin was rewritten or not named:\n%s", out)
	}
	for _, en := range Load(f.cfg).Entries {
		if (en.IsHook() || en.IsMCP()) && !en.Experimental {
			t.Errorf("not marked experimental: %+v", en)
		}
	}
	if c := Uninstall(f.fullEnv("")); c != 0 {
		t.Fatal(c, f.err.String())
	}
	if n := len(Load(f.cfg).Entries); n != 0 {
		t.Errorf("%d entries left: %+v", n, Load(f.cfg).Entries)
	}
	if pluginState(f.home, "/old/giraffe", langsTS) != PluginAbsent || mcpState(f.home, "/opt/a/giraffe") != PluginAbsent {
		t.Error("a plugin or the server is still there")
	}
	if b, _ := os.ReadFile(f.file(".claude/settings.json")); strings.Contains(string(b), "giraffe") {
		t.Errorf("settings still name giraffe:\n%s", b)
	}
	var left []string
	walk(f.file(".claude/skills"), func(p string) { left = append(left, p) })
	if len(left) > 0 {
		t.Errorf("skills left: %v", left)
	}
}

// walk calls fn with every regular file under root, in lexical order.
func walk(root string, fn func(string)) {
	ents, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, en := range ents {
		p := root + "/" + en.Name()
		if en.IsDir() {
			walk(p, fn)
		} else {
			fn(p)
		}
	}
}

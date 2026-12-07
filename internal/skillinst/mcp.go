package skillinst

import (
	"encoding/json"
	"path/filepath"
)

// The MCP server: `giraffe install` gives Claude Code an
// MCP server, `giraffe mcp`, whose one tool, find, is giraffe find and
// describes itself — what it finds, when to use it, what to pass. It is a
// user-scope server, the kind `claude mcp add --scope user` records: one
// key under "mcpServers" in ~/.claude.json,
//
//	"giraffe": {"type": "stdio", "command": "<this giraffe>", "args": ["mcp"], "env": {}}
//
// That file is the person's and Claude Code's: giraffe sets its one key
// and leaves every other byte's meaning alone, as it does with a hook and
// the plugin. Nothing goes into CLAUDE.md or AGENTS.md. Claude Code only.

const (
	// MCPServer is the server's name in "mcpServers", and so the prefix
	// of its tool's name, mcp__giraffe__find.
	MCPServer = "giraffe"
	// MCPKey is how the install list records the server.
	MCPKey = "mcpServers." + MCPServer
)

// mcpFile is where Claude Code keeps its user-scope MCP servers.
func mcpFile(home string) string { return filepath.Join(home, ".claude.json") }

// mcpEntry is the server's entry for the giraffe at command.
func mcpEntry(command string) json.RawMessage {
	o := &object{vals: map[string]json.RawMessage{}}
	o.set("type", jsonString("stdio"))
	o.set("command", jsonString(command))
	o.set("args", json.RawMessage(`["mcp"]`))
	o.set("env", json.RawMessage(`{}`))
	return o.marshal()
}

// mcpState is how ~/.claude.json stands against the server this giraffe
// would write: absent, another command, or this one.
func mcpState(home, command string) PluginState {
	c, err := readObject(mcpFile(home))
	if err != nil {
		return PluginAbsent
	}
	servers, err := parseObject(c.vals["mcpServers"])
	if err != nil {
		return PluginAbsent
	}
	have, ok := servers.vals[MCPServer]
	if !ok {
		return PluginAbsent
	}
	var a, b any
	if json.Unmarshal(have, &a) == nil && json.Unmarshal(mcpEntry(command), &b) == nil && equalJSON(a, b) {
		return PluginCurrent
	}
	return PluginOther
}

func equalJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// writeMCP sets the server's key in ~/.claude.json.
func writeMCP(home, command string) error {
	f := mcpFile(home)
	c, err := readObject(f)
	if err != nil {
		return err
	}
	servers, err := parseObject(c.vals["mcpServers"])
	if err != nil {
		return err
	}
	servers.set(MCPServer, mcpEntry(command))
	c.set("mcpServers", servers.marshal())
	return writeFile(f, indent(c.marshal()))
}

// mcpOffered reports whether this install would offer the server: for
// Claude Code, at the person's own (global) scope, with a command to run.
func (env *Env) mcpOffered(o Options, agents []Agent) bool {
	if env.MCPCommand == "" || o.HasPath || o.Local {
		return false
	}
	if o.HasAgent {
		return o.Agent == "claude"
	}
	_, ok := Find(agents, "claude")
	return ok
}

// showMCP prints what writing the server would do and reports whether
// there is anything to write.
func (env *Env) showMCP() bool {
	switch mcpState(env.Home, env.MCPCommand) {
	case PluginCurrent:
		env.printf("Claude Code already has giraffe's MCP server (%s)\n", MCPServer)
		return false
	case PluginOther:
		env.printf("giraffe will rewrite its MCP server for Claude Code (%s) to run\n  %s mcp\n", MCPServer, env.MCPCommand)
	default:
		env.printf("giraffe will add an MCP server for Claude Code (%s): its tool find runs\n  %s mcp\n", MCPServer, env.MCPCommand)
		env.printf("setting its one key in\n  %s (\"mcpServers\".%q)\n  (nothing else in that file changes)\n", mcpFile(env.Home), MCPServer)
	}
	return true
}

// writeMCPAndRecord writes the server and records it in the list.
func (env *Env) writeMCPAndRecord() int {
	if err := writeMCP(env.Home, env.MCPCommand); err != nil {
		env.fail("the MCP server was not written: %v", err)
		return 1
	}
	list := Load(env.CfgDir)
	list.SetMCP(mcpFile(env.Home), env.MCPCommand)
	env.printf("wrote the MCP server %s to %s\n", MCPServer, mcpFile(env.Home))
	if err := list.Save(); err != nil {
		env.fail("the install list could not be written: %v", err)
		return 1
	}
	return 0
}

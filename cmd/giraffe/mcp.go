package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"sync"
)

// giraffe mcp: an MCP server over stdio with one
// tool, find, that is giraffe find. The tool describes itself — what it
// finds and when to use it, and per parameter what to pass — the way an
// MCP tool can and a command in Bash cannot.
//
// Each call runs this same binary as giraffe [--query q] [--page n] find
// <words> in the server's directory (the session's, where the client
// starts it), so the answer is exactly find's page, under find's own
// limits and log, and the server holds no store between calls. Requests
// are read one per line (MCP's stdio transport) and answered one at a
// time; anything but initialize, ping, tools/list and tools/call is
// answered "method not found", and notifications are dropped.

// mcpProtocol is the protocol version answered when the client asks for
// none; otherwise the client's own is echoed.
const mcpProtocol = "2025-06-18"

// mcpTool is find's whole definition as the client lists it.
var mcpTool = map[string]any{
	"name": "find",
	"description": "Finds code in this repository and answers in the same step: where a name is defined, " +
		"what calls a function or uses a constant or variable, what a function calls, what implements an interface, " +
		"which file or directory handles something, whether a name, value or text exists at all. " +
		"Each result is one line, name:<name> kind:<kind> path:<path> line:<A>-<B>, with its source line under it, " +
		"and under that its callers: (file:line in the calling declaration), uses: or calls:. " +
		"line:A-B is the declaration's whole extent: read exactly those lines, not the whole file. " +
		"A word no name, doc comment or path holds is looked up in the files' text, and the answer says where it occurs or that it occurs nowhere. " +
		"Use it every time you are about to look for code, before grep, find, ls or an Explore agent, and again for each next thing you look for.",
	"inputSchema": map[string]any{
		"type": "object",
		"properties": map[string]any{
			"words": map[string]any{
				"type": "string",
				"description": "The names, values or paths to find, separated by spaces, e.g. `QuotaLedger 73519 internal/billing`. " +
					"Each word is searched on its own and the entries that hold several of them come first, so put every word you would try into one call. " +
					"A word matches where a part of a name, doc comment or path begins (Ledger finds QuotaLedger and Client.QuotaLedger); a number matches as a whole number. " +
					"For what implements an interface, pass the interface, then its method names. " +
					"A sentence is also accepted and taken as its words: the punctuation at their edges and words like the, of and in are dropped, " +
					"and names, numbers and paths are answered first; but its other words are searched too and fill the page, so names give the better answer.",
			},
			"query": map[string]any{
				"type": "string",
				"description": "optional, narrows the answer by the attributes result lines print, as space-separated attr:value pairs, " +
					"e.g. `path:internal/billing`, `kind:func`, `callers:Flush` (declarations that call Flush). " +
					"path:, callers: and calls: match a substring, the others exactly. With no words, lists that place in file order.",
			},
			"page": map[string]any{
				"type":        "integer",
				"description": "optional, the page of the same answer to show (default 1); the answer says when there are more and how many.",
			},
		},
		"additionalProperties": false,
	},
	"annotations": map[string]any{"title": "Find code", "readOnlyHint": true, "openWorldHint": false},
}

type mcpMsg struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// runMCP serves MCP on standard input and output until input ends.
func runMCP(ctx context.Context) int {
	out := bufio.NewWriter(os.Stdout)
	var mu sync.Mutex
	reply := func(id json.RawMessage, result any, code int, msg string) {
		m := map[string]any{"jsonrpc": "2.0", "id": id}
		if msg != "" {
			m["error"] = map[string]any{"code": code, "message": msg}
		} else {
			m["result"] = result
		}
		b, _ := json.Marshal(m)
		mu.Lock()
		out.Write(append(b, '\n'))
		out.Flush()
		mu.Unlock()
	}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 1<<16), 1<<24)
	for in.Scan() {
		var m mcpMsg
		if json.Unmarshal(bytes.TrimSpace(in.Bytes()), &m) != nil || len(m.ID) == 0 || m.Method == "" {
			continue // a notification, a response, or not JSON
		}
		switch m.Method {
		case "initialize":
			var p struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			json.Unmarshal(m.Params, &p)
			if p.ProtocolVersion == "" {
				p.ProtocolVersion = mcpProtocol
			}
			reply(m.ID, map[string]any{
				"protocolVersion": p.ProtocolVersion,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "giraffe", "version": version()},
			}, 0, "")
		case "ping":
			reply(m.ID, map[string]any{}, 0, "")
		case "tools/list":
			reply(m.ID, map[string]any{"tools": []any{mcpTool}}, 0, "")
		case "tools/call":
			res, err := mcpCall(ctx, m.Params)
			if err != nil {
				reply(m.ID, nil, -32602, err.Error())
			} else {
				reply(m.ID, res, 0, "")
			}
		default:
			reply(m.ID, nil, -32601, "method not found: "+m.Method)
		}
	}
	return 0
}

// mcpCall runs one call of find and returns its page as the tool's
// result; a call find refuses comes back with isError and find's message.
func mcpCall(ctx context.Context, raw json.RawMessage) (any, error) {
	var p struct {
		Name      string `json:"name"`
		Arguments struct {
			Words string `json:"words"`
			Query string `json:"query"`
			Page  int    `json:"page"`
		} `json:"arguments"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	if p.Name != "find" {
		return nil, errors.New("unknown tool: " + p.Name + "; the one tool is find")
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	argv := mcpArgs(p.Arguments.Words, p.Arguments.Query, p.Arguments.Page)
	cmd := exec.CommandContext(ctx, self, argv...)
	var o, e bytes.Buffer
	cmd.Stdout, cmd.Stderr = &o, &e
	runErr := cmd.Run()
	text := o.String()
	if runErr != nil {
		if text != "" && e.Len() > 0 {
			text += "\n"
		}
		text += e.String()
	}
	return map[string]any{
		"content": []any{map[string]any{"type": "text", "text": text}},
		"isError": runErr != nil,
	}, nil
}

// mcpArgs is the find command line a call stands for.
func mcpArgs(words, query string, page int) []string {
	var argv []string
	if query != "" {
		argv = append(argv, "--query", query)
	}
	if page > 1 {
		argv = append(argv, "--page", strconv.Itoa(page))
	}
	argv = append(argv, "find")
	if words != "" {
		argv = append(argv, words)
	}
	return argv
}

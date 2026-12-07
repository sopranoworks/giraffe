package typescript

import (
	sitter "github.com/tree-sitter/go-tree-sitter"
)

// node is one tree-sitter node, copied out of the C tree once per file
// (mirror) so the walk that follows makes no cgo call per question it
// asks. kind is the node's own kind as the grammar names it after
// aliasing ("identifier", "class_declaration", "{"); field is the field
// its parent holds it under, "" for none.
type node struct {
	kind       string
	field      string
	start, end uint32 // byte offsets
	row, erow  uint32 // 0-based start and end rows
	ecol       uint32 // end column, to tell a node ending at a line's start
	named      bool
	missing    bool
	parent     int32
	children   []int32
}

// tree is a mirrored parse: nodes in pre-order, nodes[0] the root, and
// leaves — every node with no children and some width, in source order:
// the tokens the call-site scan and the doc-comment search read, the
// same under every grammar whose lexer is the same (grammar/README.md).
type tree struct {
	nodes  []node
	leaves []int32
	src    []byte
}

// mirror copies root's tree into Go: one cursor walk, a kind and field
// name lookup per distinct id rather than per node.
func mirror(root *sitter.Node, lang *sitter.Language, src []byte) *tree {
	t := &tree{src: src}
	kinds := make(map[uint16]string)
	fields := make(map[uint16]string)
	kindOf := func(id uint16) string {
		k, ok := kinds[id]
		if !ok {
			k = lang.NodeKindForId(id)
			kinds[id] = k
		}
		return k
	}
	fieldOf := func(id uint16) string {
		if id == 0 {
			return ""
		}
		f, ok := fields[id]
		if !ok {
			f = lang.FieldNameForId(id)
			fields[id] = f
		}
		return f
	}
	c := root.Walk()
	defer c.Close()
	stack := []int32{-1}
	for {
		n := c.Node()
		sp, ep := n.StartPosition(), n.EndPosition()
		parent := stack[len(stack)-1]
		idx := int32(len(t.nodes))
		t.nodes = append(t.nodes, node{
			kind:    kindOf(n.KindId()),
			field:   fieldOf(c.FieldId()),
			start:   uint32(n.StartByte()),
			end:     uint32(n.EndByte()),
			row:     uint32(sp.Row),
			erow:    uint32(ep.Row),
			ecol:    uint32(ep.Column),
			named:   n.IsNamed(),
			missing: n.IsMissing(),
			parent:  parent,
		})
		if parent >= 0 {
			t.nodes[parent].children = append(t.nodes[parent].children, idx)
		}
		if c.GotoFirstChild() {
			stack = append(stack, idx)
			continue
		}
		if t.nodes[idx].end > t.nodes[idx].start {
			t.leaves = append(t.leaves, idx)
		}
		for !c.GotoNextSibling() {
			if !c.GotoParent() {
				return t
			}
			stack = stack[:len(stack)-1]
		}
	}
}

// text is n's source text.
func (t *tree) text(n int32) string {
	return string(t.src[t.nodes[n].start:t.nodes[n].end])
}

// child returns n's first child held under field, or -1.
func (t *tree) child(n int32, field string) int32 {
	for _, c := range t.nodes[n].children {
		if t.nodes[c].field == field {
			return c
		}
	}
	return -1
}

// childKind returns n's first child of kind, or -1.
func (t *tree) childKind(n int32, kind string) int32 {
	for _, c := range t.nodes[n].children {
		if t.nodes[c].kind == kind {
			return c
		}
	}
	return -1
}

// lastRow is the 0-based row n's last character is on: its end row,
// unless n ends exactly at a line's start, when the line before.
func (t *tree) lastRow(n int32) uint32 {
	nd := t.nodes[n]
	if nd.ecol == 0 && nd.erow > nd.row {
		return nd.erow - 1
	}
	return nd.erow
}

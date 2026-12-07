// Package skill carries the giraffe skill's text. SKILL.md here is the
// one source: the binary embeds it for `giraffe install` and `giraffe
// update`.
package skill

import _ "embed"

// Text is SKILL.md exactly as it is in the repository.
//
//go:embed SKILL.md
var Text []byte

// DPGo is the /dp:go skill exactly as it is in the repository:
// the procedure a person types for a task, with
// giraffe at the steps where finding existing code is the point.
//
//go:embed dp-go/SKILL.md
var DPGo []byte

// ListDeclarations is the second skill giraffe install writes beside
// find-code: its name and description say what
// `giraffe dump` gives, for when the work needs every declaration, or
// the same list at two revisions, rather than one thing found.
//
//go:embed list-declarations/SKILL.md
var ListDeclarations []byte

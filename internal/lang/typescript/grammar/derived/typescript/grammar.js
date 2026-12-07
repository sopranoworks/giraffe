// Layer 3 for the TypeScript dialect: the full grammar (layers 1 and 2)
// with the cut derive.js makes. regenerate.sh copies this directory next
// to the patched upstream sources; the paths are relative so the CLI's
// built-in JavaScript runtime can resolve them.
const full = require('../../src/tree-sitter-typescript/typescript/grammar.js');
module.exports = require('../common/derive.js')(full, 'giraffe_typescript');

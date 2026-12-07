// Layer 3 for the TSX dialect; see ../typescript/grammar.js.
const full = require('../../src/tree-sitter-typescript/tsx/grammar.js');
module.exports = require('../common/derive.js')(full, 'giraffe_tsx');

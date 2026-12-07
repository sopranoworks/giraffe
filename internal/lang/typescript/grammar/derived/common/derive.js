// Layer 3: giraffe's cut of the full grammar (README.md). It overrides
// rules through tree-sitter's grammar inheritance; the full grammar's
// files are not edited.
//
// What is kept is what giraffe reads: the statements a declaration can
// be, class, interface and enum bodies and their members' headers,
// namespaces and modules, and binding names; and, for files with errors,
// import statements and declarations' parameter lists. What is cut is
// read as a balanced run of tokens: function and method bodies,
// initialisers, type annotations and aliases, heritage clauses, type
// parameters and arguments, decorator arguments, template substitutions,
// JSX expressions, and every statement that is not a declaration or an
// import.
//
// A run is not a bag of tokens. It alternates operands and operators,
// as JavaScript does, because the lexer depends on the position:
//   - `/` after an operand divides; anywhere else it opens a regular
//     expression (regex);
//   - in TSX, `<` where an operand starts opens a JSX element, whose
//     text is lexed as JSX text;
//   - automatic semicolon insertion (upstream's external scanner) is
//     asked for only where a declaration can end: after an operand.
// Strings, template literals and their `${…}`, comments, regular
// expressions and JSX text are upstream's tokens, so they are skipped
// exactly and brackets balance.

const RESERVED = [
  'break', 'case', 'catch', 'class', 'const', 'continue', 'debugger', 'default', 'delete', 'do', 'else', 'export',
  'extends', 'false', 'finally', 'for', 'function', 'if', 'import', 'in', 'instanceof', 'new', 'null', 'return',
  'super', 'switch', 'this', 'throw', 'true', 'try', 'typeof', 'var', 'void', 'while', 'with',
];

// words after which an operand starts (a regular expression may follow)
const OP_WORDS = ['return', 'typeof', 'case', 'do', 'else', 'in', 'instanceof', 'new', 'delete', 'throw',
  'extends', 'as', 'satisfies', 'yield', 'await'];
const OPERAND_WORDS = RESERVED.filter((w) => !OP_WORDS.includes(w));
// the reserved words an expression at declaration level can hold outside brackets
const E_WORDS = ['this', 'super', 'null', 'true', 'false', 'import', 'void'];

// punctuation that is an operator; `/` and `/=` are added only after an operand
const OPS = ['.', '?.', ':', '?', '=>', '=', '+=', '-=', '*=', '%=', '**=', '<<=', '>>=', '>>>=', '&=', '^=', '|=',
  '&&=', '||=', '??=', '+', '-', '*', '%', '**', '<<', '>>', '>>>', '<', '>', '<=', '>=', '==', '!=', '===', '!==',
  '&&', '||', '??', '&', '|', '^', '!', '~', '...', '@'];

// in a type: operators and the words that take a type after them
const TYPE_OPS = ['|', '&', '=>', '.', '?', ':', '...', '-', '+'];
const TYPE_OP_WORDS = ['extends', 'keyof', 'typeof', 'infer', 'is', 'asserts', 'readonly', 'unique', 'new',
  'abstract'];

// inside `<…>`: everything but what begins with `>`
const ANGLE_PUNCT = ['.', '?.', ':', '?', '=>', '=', ',', '|', '&', '+', '-', '...'];

module.exports = function derive(full, name) {
  const tsx = name.endsWith('tsx');
  return grammar(full, {
    name,

    // the supertypes that are cut are no longer choices of named rules
    supertypes: $ => [$.statement, $.declaration],

    // the named precedences the rules that remain use
    precedences: $ => [
      ['declaration', 'literal'],
      ['member', 'object'],
      [$.construct_signature, $._property_name],
    ],

    conflicts: $ => [
      [$.class_static_block, $._property_name],
      [$._e_run],
      [$.class_declaration, $._class_unit],
      [$.function_declaration, $._function_unit],
      [$.generator_function_declaration, $._function_unit],
    ].concat(tsx ? [
      [$.jsx_namespace_name, $._angle_item],
      [$.jsx_member_expression, $._angle_item],
      [$.jsx_opening_element, $._angle_item],
      [$.jsx_opening_element, $.jsx_self_closing_element, $._angle_item],
      [$.jsx_keyword_identifier, $._angle_item],
    ] : []),

    rules: {
      // ---- statements ----------------------------------------------------

      // import statements keep upstream's structure: a broken one (an
      // unclosed `{` at the top of a file) then ends in a local error
      // instead of reading the rest of the file as tokens
      statement: $ => choice(
        $.export_statement,
        $.import_statement,
        $.declaration,
        $.other_statement,
      ),

      // Any statement that is not a declaration: a run ending at `;` or an
      // automatic semicolon. It cannot begin with a word that begins a
      // declaration.
      other_statement: $ => choice(
        ';',
        seq($._s_items, $._semicolon),
      ),

      declaration: $ => choice(
        $.function_declaration,
        $.generator_function_declaration,
        $.class_declaration,
        $.lexical_declaration,
        $.variable_declaration,
        $.function_signature,
        $.abstract_class_declaration,
        $.module,
        prec('declaration', $.internal_module),
        $.type_alias_declaration,
        $.enum_declaration,
        $.interface_declaration,
        $.ambient_declaration,
      ),

      export_statement: $ => choice(
        seq(
          'export',
          choice(
            seq('*', $._from_clause),
            seq($.namespace_export, $._from_clause),
            seq($.export_clause, $._from_clause),
            $.export_clause,
          ),
          optional($.import_attribute),
          $._semicolon,
        ),
        seq(
          repeat(field('decorator', $.decorator)),
          'export',
          choice(
            field('declaration', $.declaration),
            seq('default', choice(
              field('declaration', $.declaration),
              seq(field('value', $._e_items), $._semicolon),
            )),
          ),
        ),
        seq('export', 'type', $.export_clause, optional($._from_clause), $._semicolon),
        seq('export', 'type', '*', $._from_clause, $._semicolon),
        seq('export', 'type', $.namespace_export, $._from_clause, $._semicolon),
        seq('export', '=', $._e_items, $._semicolon),
        seq('export', 'as', 'namespace', $.identifier, $._semicolon),
        seq('export', 'import', $.identifier, '=', choice($.identifier, $.nested_identifier), $._semicolon),
      ),

      import_attribute: $ => seq(choice('with', 'assert'), $._brace_group),

      // ---- declarations: bodies, parameters, types -----------------------

      function_declaration: $ => prec.right('declaration', seq(
        optional('async'),
        'function',
        field('name', $.identifier),
        $._call_signature,
        field('body', $._block),
        optional($._automatic_semicolon),
      )),

      generator_function_declaration: $ => prec.right('declaration', seq(
        optional('async'),
        'function',
        '*',
        field('name', $.identifier),
        $._call_signature,
        field('body', $._block),
        optional($._automatic_semicolon),
      )),

      method_definition: $ => prec.left(seq(
        optional($.accessibility_modifier),
        optional('static'),
        optional($.override_modifier),
        optional('readonly'),
        optional('async'),
        optional(choice('get', 'set', '*')),
        field('name', $._property_name),
        optional('?'),
        $._call_signature,
        field('body', $._block),
      )),

      class_static_block: $ => seq('static', optional($._automatic_semicolon), field('body', $._block)),

      _call_signature: $ => seq(
        field('type_parameters', optional($.type_parameters)),
        field('parameters', $.formal_parameters),
        field('return_type', optional($.type_annotation)),
      ),

      // A declaration's parameters keep their structure, so a signature
      // whose `)` is missing (`function f(a: T {`) ends in one missing
      // token, not in the rest of the file read as a group; each
      // parameter's type and default are runs.
      formal_parameters: $ => seq('(', optional(seq(commaSep1($._parameter), optional(','))), ')'),
      _parameter: $ => choice(
        seq(
          repeat($.decorator),
          optional($.accessibility_modifier), optional($.override_modifier), optional('readonly'),
          choice(
            $.identifier, $._destructuring_pattern, 'this',
            // a modifier's word as a parameter's name: `(override: T)`
            alias(choice('override', 'readonly', 'public', 'private', 'protected'), $.identifier),
          ),
          optional('?'),
          optional($.type_annotation),
          optional($._initializer),
        ),
        seq(repeat($.decorator), '...', choice($.identifier, $._destructuring_pattern), optional($.type_annotation)),
      ),
      type_parameters: $ => $._angle_group,
      type_arguments: $ => $._angle_group,

      type_annotation: $ => seq(':', $._t_items),

      type_alias_declaration: $ => seq(
        'type',
        field('name', $._type_identifier),
        field('type_parameters', optional($.type_parameters)),
        '=',
        field('value', $._t_items),
        $._semicolon,
      ),

      extends_type_clause: $ => seq('extends', commaSep1($._t_items)),
      implements_clause: $ => seq('implements', commaSep1($._t_items)),
      extends_clause: $ => seq('extends', commaSep1($._e_items)),

      index_signature: $ => seq(
        optional(seq(optional(choice('-', '+')), 'readonly')),
        '[',
        field('name', $.identifier),
        ':',
        $._t_items,
        ']',
        field('type', $.type_annotation),
      ),

      ambient_declaration: $ => seq(
        'declare',
        choice(
          $.declaration,
          seq('global', $.statement_block),
          seq('module', '.', alias($.identifier, $.property_identifier), ':', $._t_items, $._semicolon),
        ),
      ),

      _initializer: $ => seq('=', field('value', $._e_items)),

      computed_property_name: $ => seq('[', $._enc_items, ']'),

      decorator: $ => seq(
        '@',
        choice(
          seq(
            $.identifier,
            repeat(seq('.', choice($.identifier, ...RESERVED))),
            optional($._angle_group),
            optional($._paren_group),
          ),
          $._paren_group,
        ),
      ),

      // binding names: an identifier or a destructuring pattern of them
      _binding: $ => choice($.identifier, $._destructuring_pattern, $.rest_pattern),
      array_pattern: $ => seq('[', commaSep(optional(choice($._binding, $.assignment_pattern))), ']'),
      rest_pattern: $ => seq('...', choice($.identifier, $._destructuring_pattern)),
      pair_pattern: $ => seq(
        field('key', choice(
          alias(choice($.identifier, $._reserved_identifier), $.property_identifier), $.string, $.number,
        )),
        ':',
        field('value', choice($._binding, $.assignment_pattern)),
      ),
      assignment_pattern: $ => seq(field('left', $._binding), '=', field('right', $._e_items)),
      object_assignment_pattern: $ => seq(
        field('left', choice(
          alias(choice($._reserved_identifier, $.identifier), $.shorthand_property_identifier_pattern),
          $._destructuring_pattern,
        )),
        '=',
        field('right', $._e_items),
      ),

      template_substitution: $ => seq('${', optional($._p_items), '}'),

      ...(tsx ? {
        jsx_expression: $ => seq('{', optional($._p_items), '}'),
      } : {}),

      // ---- balanced runs ---------------------------------------------------

      _block: $ => seq('{', optional($._g_items), '}'),
      _paren_group: $ => seq('(', optional($._p_items), ')'),
      _bracket_group: $ => seq('[', optional($._p_items), ']'),
      _brace_group: $ => seq('{', optional($._g_items), '}'),
      _angle_group: $ => seq('<', repeat1($._angle_item), '>'),

      _angle_item: $ => choice(
        $.identifier, $.private_property_identifier, ...RESERVED, ...OP_WORDS.filter((w) => !RESERVED.includes(w)),
        ...TYPE_OP_WORDS.filter((w) => !RESERVED.includes(w) && !OP_WORDS.includes(w)),
        ...ANGLE_PUNCT,
        $.number, $.string, $.template_string,
        $._paren_group, $._bracket_group, $._brace_group, $._angle_group,
      ),

      // G: a body or a brace group (statements, object literals); P: a
      // parenthesised or bracketed group, where `;` cannot occur — except a
      // `for (…;…;…)` head, which G reads as a unit. Neither holds
      // `export`, which no body can: a body left open by a missing `}`
      // ends there in an error, not at the end of the file.
      ...family('g', true, tsx),
      ...family('p', false, tsx),
      _for_head: $ => seq('for', optional('await'), '(', optional($._g_items), ')'),
      _member: $ => choice(
        seq('.', choice($.identifier, $.private_property_identifier, ...RESERVED, ...OP_WORDS)),
        seq('?.', choice($.identifier, $.private_property_identifier, ...RESERVED, ...OP_WORDS,
          $._paren_group, $._bracket_group)),
      ),

      // S: a statement that is not a declaration, up to `;` or an automatic
      // semicolon; it cannot begin with a word that begins a declaration
      _s_items: $ => choice(
        seq($._s_lead, $._g_run, repeat($._s_mid_run)),
        seq($._s_run, repeat($._s_mid_run)),
      ),
      _s_mid_run: $ => seq($._s_mid, $._g_run),
      _s_lead: _ => repeat1(choice(...OPS.filter((o) => o !== '@' && (!tsx || o !== '<') && o !== '.' && o !== '?.'), ...OP_WORDS, ',')),
      _s_mid: $ => seq(choice($._s_mid_ops, ...(tsx ? ['<'] : []), '/', '/='), repeat($._s_ops)),
      _s_mid_ops: _ => choice(...OPS.filter((o) => o !== '!' && (!tsx || o !== '<') && o !== '.' && o !== '?.'), ...OP_WORDS, ','),
      _s_ops: _ => choice(...OPS.filter((o) => (!tsx || o !== '<') && o !== '.' && o !== '?.'), ...OP_WORDS, ','),
      _s_run: $ => seq($._s_first, repeat(choice($._g_cont, '!'))),
      _s_first: $ => choice(
        $.identifier, $.private_property_identifier,
        ...OPERAND_WORDS.filter((w) => !['export', 'function', 'class', 'const', 'var', 'enum', 'for', 'import'].includes(w)),
        $._for_head, $.number, $.string, $.template_string, $.regex,
        seq('import', choice($._paren_group, $._member)), // import(…), import.meta
        $._paren_group, $._bracket_group, $._brace_group,
        '++', '--',
        ...(tsx ? [$.jsx_element, $.jsx_self_closing_element] : []),
      ),

      // E: an expression at declaration level (an initialiser, a heritage
      // clause, an export's value): no top-level `,` or `;`, no `{` after
      // an operand, functions and classes as units
      _e_items: $ => seq(optional($._e_lead), $._e_run, repeat(seq($._e_mid, $._e_run))),
      _e_lead: $ => repeat1($._e_ops),
      // `!` after an operand is a non-null assertion, not an operator
      _e_mid: $ => seq(choice($._e_mid_ops, '<', '/', '/='), repeat($._e_ops)),
      _e_mid_ops: _ => choice(...OPS.filter((o) => !['<', '@', '!', '.', '?.'].includes(o)), ...OP_WORDS),
      _e_ops: _ => choice(...OPS.filter((o) => !['<', '@', '.', '?.'].includes(o)), ...OP_WORDS),
      _e_run: $ => seq($._e_first, repeat(choice($._e_cont, $._e_cont_angle, $._e_as_const, '!', $._member))),
      _e_first: $ => choice(
        $._e_cont, $.regex, $._brace_group, $._function_unit, $._class_unit, $._angle_group,
        ...(tsx ? [$.jsx_element, $.jsx_self_closing_element] : []),
      ),
      _e_cont: $ => choice(
        $.identifier, $.private_property_identifier,
        ...E_WORDS, 'async',
        $.number, $.string, $.template_string,
        $._paren_group, $._bracket_group,
        '++', '--',
      ),
      _e_as_const: _ => seq('as', 'const'),
      // type arguments after an operand: `new Map<K, V>()`, `f<T>(x)`; a
      // `<` that does not close is less-than
      _e_cont_angle: $ => prec.dynamic(1, $._angle_group),
      _function_unit: $ => prec.dynamic(-1, seq(
        optional('async'), 'function', optional('*'), optional($.identifier), $._call_signature, $._block,
      )),
      _class_unit: $ => prec.dynamic(-1, seq(
        'class', optional($._type_identifier), optional($.type_parameters),
        optional($.class_heritage), $.class_body,
      )),

      // E without a top-level `:` (a computed property name, which an
      // index signature `[key: T]` must not read as)
      _enc_items: $ => seq(optional($._enc_lead), $._e_run, repeat(seq($._enc_mid, $._e_run))),
      _enc_lead: $ => repeat1($._enc_ops),
      _enc_mid: $ => seq(choice($._enc_mid_ops, '<', '/', '/='), repeat($._enc_ops)),
      _enc_mid_ops: _ => choice(...OPS.filter((o) => ![':', '<', '@', '!', '.', '?.'].includes(o)), ...OP_WORDS),
      _enc_ops: _ => choice(...OPS.filter((o) => ![':', '<', '@', '.', '?.'].includes(o)), ...OP_WORDS),

      // T: a type: no top-level `,`, `;`, `=`, `>`, no `{` after an operand
      _t_items: $ => seq(optional($._t_lead), $._t_run, repeat(seq($._t_lead, $._t_run))),
      _t_lead: $ => repeat1($._t_ops),
      _t_ops: _ => choice(...TYPE_OPS, ...TYPE_OP_WORDS),
      _t_run: $ => seq($._t_first, repeat($._t_cont)),
      _t_first: $ => choice(
        $.identifier, ...RESERVED.filter((w) => !TYPE_OP_WORDS.includes(w)),
        $.number, $.string, $.template_string,
        $._paren_group, $._bracket_group, $._brace_group, $._angle_group,
      ),
      _t_cont: $ => choice($._bracket_group, $._angle_group, $._paren_group),
    },
  });
};

// family returns the rules of one run kind, named _<p>_…: an
// alternation of operand runs and operators, `/` and `/=` only after an
// operand, a regular expression only where an operand starts. semi says
// whether `;` is an operator in it.
function family(p, semi, tsx) {
  const r = (n) => ($) => $['_' + p + '_' + n];
  const words = OPERAND_WORDS.filter((w) => w !== 'export' && !(semi && w === 'for'));
  // `.` and `?.` are not operators here but part of a member access,
  // whose name may be any word (`options.export`, `x?.default`)
  const ops = (bang) => [
    ...OPS.filter((o) => (bang || o !== '!') && (!tsx || o !== '<') && o !== '.' && o !== '?.'),
    ...OP_WORDS, ',', ...(semi ? [';'] : []),
  ];
  return {
    ['_' + p + '_items']: $ => choice(
      seq(r('lead')($), repeat(r('pair')($)), optional(r('run')($))),
      seq(repeat1(r('pair')($)), optional(r('run')($))),
      r('run')($),
    ),
    ['_' + p + '_pair']: $ => seq(r('run')($), r('mid')($)),
    ['_' + p + '_run']: $ => seq(r('first')($), repeat(choice(r('cont')($), '!'))),
    ['_' + p + '_lead']: $ => repeat1(r('ops')($)),
    // In TSX a `<` where an operand starts opens JSX, or type parameters
    // (`<T,>(x) => x`); elsewhere it is an operator. `!` right after an
    // operand is a non-null assertion: `x! / 2` divides.
    ['_' + p + '_mid']: $ => seq(choice(r('mid_ops')($), ...(tsx ? ['<'] : []), '/', '/='), repeat(r('ops')($))),
    ['_' + p + '_mid_ops']: _ => choice(...ops(false)),
    ['_' + p + '_ops']: _ => choice(...ops(true)),
    ['_' + p + '_first']: $ => choice(
      r('cont')($), $.regex,
      ...(tsx ? [$.jsx_element, $.jsx_self_closing_element, $._angle_group] : []),
    ),
    ['_' + p + '_cont']: $ => choice(
      $.identifier, $.private_property_identifier, ...words,
      $.number, $.string, $.template_string,
      $._paren_group, $._bracket_group, $._brace_group,
      '++', '--', $._member,
      ...(semi ? [$._for_head] : []),
    ),
  };
}

function commaSep(rule) {
  return optional(commaSep1(rule));
}

function commaSep1(rule) {
  return seq(rule, repeat(seq(',', rule)));
}

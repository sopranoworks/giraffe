The equivalence sample: a fixed set of files whose
declarations and call sites under giraffe's derived grammar must equal
the full grammar's, recorded in full.golden.json.

- boundaries.ts, boundaries.tsx: written for this test: the places where
  expressions and types meet declarations.

`go test -tags giraffe_full -run TestEquivalenceFull -update` rewrites
full.golden.json from the full grammar (after ../../grammar/regenerate.sh).

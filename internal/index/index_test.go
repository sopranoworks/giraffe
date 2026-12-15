package index

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	bolt "go.etcd.io/bbolt"

	"github.com/sopranoworks/giraffe/internal/entry"
)

func TestStore_BuildAndQuery_RoundTrip(t *testing.T) {
	root := t.TempDir()
	s, err := createStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer closeStore(t, s)

	changes := []fileChange{
		{
			Path: "internal/retry/retry.go", ModTime: 111, Size: 222,
			Entries: []entry.Entry{
				{
					Path: "internal/retry/retry.go", Name: "Retry", Kind: "func",
					Project: "giraffe", Scope: "exported", Exported: true, Doc: "Retry retries with backoff.",
					Position: []entry.Position{{Name: "module", Value: "internal/retry"}},
				},
				{
					Path: "internal/retry/retry.go", Name: "policyImpl", Kind: "type",
					Project: "giraffe", Scope: "package", Exported: false,
					Position: []entry.Position{{Name: "module", Value: "internal/retry"}},
				},
			},
		},
		{
			Path: "main.go", ModTime: 333, Size: 444,
			Entries: []entry.Entry{{Path: "main.go", Name: "main", Kind: "func", Project: "giraffe"}},
		},
	}
	if _, err := s.commit(changes, nil, cacheBlobs{}, commitBulk); err != nil {
		t.Fatal(err)
	}

	got := allEntries(s)
	if len(got) != 3 {
		t.Fatalf("All() returned %d entries, want 3", len(got))
	}
	byName := make(map[string]entry.Entry, len(got))
	for _, e := range got {
		byName[e.Name] = e
	}
	if byName["Retry"].Doc != "Retry retries with backoff." {
		t.Errorf("Retry.Doc = %q", byName["Retry"].Doc)
	}
	if len(byName["Retry"].Position) != 1 || byName["Retry"].Position[0].Value != "internal/retry" {
		t.Errorf("Retry.Position = %#v", byName["Retry"].Position)
	}
	if byName["policyImpl"].Exported {
		t.Error("policyImpl should not be Exported")
	}

	rec, ok := s.fileRecord("internal/retry/retry.go")
	if !ok {
		t.Fatal("expected a files record for internal/retry/retry.go")
	}
	if rec.ModTime != 111 || rec.Size != 222 {
		t.Errorf("fileRecord = %+v, want ModTime=111 Size=222", rec)
	}
	if len(rec.EntryIDs) != 2 {
		t.Errorf("expected 2 entry ids for internal/retry/retry.go, got %d", len(rec.EntryIDs))
	}

	// Candidates narrows to entries whose Name could contain the word —
	// the trigram posting list, not a scan.
	var candidateNames []string
	for e := range s.Candidates("retry") {
		candidateNames = append(candidateNames, e.Name)
	}
	if len(candidateNames) != 1 || candidateNames[0] != "Retry" {
		t.Errorf("Candidates(retry) = %v, want [Retry]", candidateNames)
	}
	var noCandidates int
	for range s.Candidates("zzznomatch") {
		noCandidates++
	}
	if noCandidates != 0 {
		t.Errorf("Candidates(zzznomatch) returned %d entries, want 0", noCandidates)
	}
}

// TestOpenStore_MissingStoreIsNotAnError mirrors the old cache's "nothing
// generated yet" case: a store that has never been built is not an
// error, readOnly or not.
func TestOpenStore_MissingStoreIsNotAnError(t *testing.T) {
	root := t.TempDir()
	if _, ok, err := openStore(root, true); err != nil || ok {
		t.Fatalf("openStore(readOnly) on a missing store = ok=%v err=%v, want ok=false err=nil", ok, err)
	}
}

// TestOpenStore_NotABoltFileIsDiscarded (carried over to the
// binary store): a file that does not even open as a bbolt
// database — a previous giraffe version's text cache sitting at the
// same path, or on-disk corruption — is discarded and rebuilt from
// scratch, never partially recovered.
func TestOpenStore_NotABoltFileIsDiscarded(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, Dir, cacheDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, storeFilename), []byte("not a bolt file\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, ok, err := openStore(root, true); err != nil || ok {
		t.Fatalf("openStore(readOnly) on a garbage file = ok=%v err=%v, want ok=false err=nil", ok, err)
	}
	s, err := createStore(root)
	if err != nil {
		t.Fatalf("createStore after a garbage file should succeed by discarding it: %v", err)
	}
	closeStore(t, s)
}

// TestOpenStore_SchemaMismatchIsDiscarded: a store written under a
// different schema version is treated exactly like an unreadable one —
// discarded, never migrated.
func TestOpenStore_SchemaMismatchIsDiscarded(t *testing.T) {
	root := t.TempDir()
	s, err := createStore(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket(bucketMeta).Put(keySchemaVersion, []byte("stale-version"))
	}); err != nil {
		t.Fatal(err)
	}
	closeStore(t, s)

	if _, ok, err := openStore(root, true); err != nil || ok {
		t.Fatalf("openStore(readOnly) on a stale schema = ok=%v err=%v, want ok=false err=nil", ok, err)
	}
	fresh, ok, err := openStore(root, false)
	if err != nil || !ok {
		t.Fatalf("openStore(readWrite) after a stale schema = ok=%v err=%v, want ok=true err=nil (rebuilt)", ok, err)
	}
	defer closeStore(t, fresh)
	if len(allEntries(fresh)) != 0 {
		t.Error("expected the rebuilt store to be empty — nothing was written to it yet")
	}
}

// TestStore_DeterministicOutput (restated for a bbolt file:
// not for merging, but so the same tree provably produces the
// same result): building the same logical content twice, in the same
// process or a fresh one, must not depend on Go's randomised map
// iteration order — checked here by feeding build the same maps twice
// (constructed fresh each time, so any accidental reliance on a
// particular map's internal iteration order would show up as flakiness
// across repeated runs of this test, not just a single comparison).
func TestStore_DeterministicOutput(t *testing.T) {
	build := func(root string) []byte {
		s, err := createStore(root)
		if err != nil {
			t.Fatal(err)
		}
		changes := []fileChange{
			{Path: "b.go", ModTime: 2, Size: 20, Entries: []entry.Entry{{Path: "b.go", Name: "B", Kind: "func"}}},
			{Path: "a.go", ModTime: 1, Size: 10, Entries: []entry.Entry{{Path: "a.go", Name: "A", Kind: "func"}}},
			{Path: "c.go", ModTime: 3, Size: 30, Entries: []entry.Entry{{Path: "c.go", Name: "Station", Kind: "type"}}},
		}
		caches := cacheBlobs{enum: []byte("enum-blob"), writeEnum: true}
		if _, err := s.commit(changes, nil, caches, commitBulk); err != nil {
			t.Fatal(err)
		}
		closeStore(t, s)
		b, err := os.ReadFile(filepath.Join(root, Dir, cacheDir, storeFilename))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	b1 := build(t.TempDir())
	b2 := build(t.TempDir())
	if len(b1) != len(b2) {
		t.Fatalf("store files differ in size: %d vs %d bytes", len(b1), len(b2))
	}
	for i := range b1 {
		if b1[i] != b2[i] {
			t.Fatalf("store files differ at byte %d", i)
		}
	}
}

// manyChanges builds n distinct single-entry fileChanges — enough of them,
// on a fresh store, to span several bbolt pages (the default page size is
// 4KiB; one entry's own encoding is on the order of 100 bytes), which is
// what TestStore_BulkFillPercent_FewerLeafPages below needs to actually
// exercise a page-fill difference rather than fit in one page regardless.
func manyChanges(n int) []fileChange {
	changes := make([]fileChange, n)
	for i := 0; i < n; i++ {
		path := fmt.Sprintf("pkg%03d/file%03d.go", i/20, i)
		changes[i] = fileChange{
			Path: path, ModTime: int64(i), Size: int64(i),
			Entries: []entry.Entry{{Path: path, Name: fmt.Sprintf("Symbol%03d", i), Kind: "func", Project: "giraffe"}},
		}
	}
	return changes
}

// TestStore_BulkFillPercent_FewerLeafPages: a first
// build (commitBulk) packs bbolt's leaf pages fuller than a
// differential-style build (commitDifferential) would, for the same
// content. Checked here via bbolt's own Bucket.Stats() (leaf
// bytes actually allocated), not the store file's overall size: bbolt
// grows a file in coarse steps, so a fixture small enough for a unit
// test to run quickly can easily fit inside one such step either way and
// show no file-size difference at all despite a real difference in how
// full the pages bbolt actually wrote are underneath — LeafAlloc reports
// that directly.
func TestStore_BulkFillPercent_FewerLeafPages(t *testing.T) {
	changes := manyChanges(3000)

	leafAllocOf := func(mode commitMode) int {
		root := t.TempDir()
		s, err := createStore(root)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.commit(changes, nil, cacheBlobs{}, mode); err != nil {
			t.Fatal(err)
		}
		defer closeStore(t, s)
		var alloc int
		_ = s.db.View(func(tx *bolt.Tx) error {
			alloc = tx.Bucket(bucketEntries).Stats().LeafAlloc
			return nil
		})
		return alloc
	}

	bulkAlloc := leafAllocOf(commitBulk)
	differentialAlloc := leafAllocOf(commitDifferential)
	if bulkAlloc >= differentialAlloc {
		t.Errorf("commitBulk entries bucket LeafAlloc (%d bytes) is not smaller than commitDifferential (%d bytes), want smaller", bulkAlloc, differentialAlloc)
	}
}

// TestStore_BulkFillPercent_SameContent: commitMode only changes how full
// bbolt packs its pages, never what is actually stored — both modes must
// read back identically.
func TestStore_BulkFillPercent_SameContent(t *testing.T) {
	changes := manyChanges(50)

	entriesFor := func(mode commitMode) []entry.Entry {
		root := t.TempDir()
		s, err := createStore(root)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.commit(changes, nil, cacheBlobs{}, mode); err != nil {
			t.Fatal(err)
		}
		defer closeStore(t, s)
		return allEntries(s)
	}

	bulkEntries := entriesFor(commitBulk)
	nonBulkEntries := entriesFor(commitDifferential)
	if len(bulkEntries) != len(nonBulkEntries) || len(bulkEntries) != 50 {
		t.Fatalf("got %d bulk / %d non-bulk entries, want 50 each", len(bulkEntries), len(nonBulkEntries))
	}
	byName := make(map[string]entry.Entry, len(nonBulkEntries))
	for _, e := range nonBulkEntries {
		byName[e.Name] = e
	}
	for _, e := range bulkEntries {
		other, ok := byName[e.Name]
		if !ok || other.Path != e.Path {
			t.Errorf("bulk entry %+v has no matching non-bulk entry", e)
		}
	}
}

// DocText survives the store with its line breaks.
func TestEncodeEntry_DocTextKeepsItsLines(t *testing.T) {
	e := entry.Entry{Path: "a.go", Name: "A", Kind: "func", Doc: "A does x.", DocText: "A does x.\nThen\ty."}
	got, err := decodeEntry(encodeEntry(e))
	if err != nil {
		t.Fatal(err)
	}
	if got.DocText != "A does x.\nThen y." {
		t.Errorf("DocText = %q", got.DocText)
	}
}

// Test survives the store.
func TestEncodeEntry_TestRoundTrips(t *testing.T) {
	for _, want := range []bool{true, false} {
		got, err := decodeEntry(encodeEntry(entry.Entry{Path: "a_test.go", Name: "TestA", Kind: "func", Test: want}))
		if err != nil {
			t.Fatal(err)
		}
		if got.Test != want {
			t.Errorf("Test = %v, want %v", got.Test, want)
		}
	}
}

// TestStore_CallersFollowTheFileThatCalls: a call in
// file A is a fact about a name declared in B, held under the name.
// Changing A rewrites A's calls record and the callers lists of the
// names A called before and calls now — and nothing of B's: B's entries
// and B's own calls record are not among the keys touched. Deleting A
// removes its sites; a name nobody calls any more loses its key.
func TestStore_CallersFollowTheFileThatCalls(t *testing.T) {
	root := t.TempDir()
	s, err := createStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer closeStore(t, s)

	b := fileChange{Path: "b.go", ModTime: 1, Size: 1,
		Entries: []entry.Entry{{Path: "b.go", Name: "Totalize", Kind: "func", Project: "p"}},
		Calls:   []entry.Call{{Path: "b.go", Name: "helper", Line: 9}}}
	a := fileChange{Path: "a.go", ModTime: 1, Size: 1,
		Entries: []entry.Entry{{Path: "a.go", Name: "Run", Kind: "func", Project: "p"}},
		Calls: []entry.Call{
			{Path: "a.go", Name: "Totalize", Line: 12, Via: "tallies"},
			{Path: "a.go", Name: "Totalize", Line: 30, Via: "bk"},
			{Path: "a.go", Name: "helper", Line: 13},
		}}
	if _, err := s.commit([]fileChange{a, b}, nil, cacheBlobs{}, commitBulk); err != nil {
		t.Fatal(err)
	}
	if got := s.Callers("Totalize"); len(got) != 2 || got[0].Line != 12 || got[0].Via != "tallies" || got[1].Line != 30 {
		t.Fatalf("Callers(Totalize) = %+v, want a.go:12 via tallies then a.go:30", got)
	}
	if got := s.Callers("helper"); len(got) != 2 || got[0].Path != "a.go" || got[1].Path != "b.go" {
		t.Fatalf("Callers(helper) = %+v, want a.go:13 then b.go:9 (path order)", got)
	}
	if got := s.callsOf("a.go"); len(got) != 3 {
		t.Fatalf("callsOf(a.go) = %+v, want a's three calls", got)
	}

	// a.go changes: it no longer calls helper, and calls Totalize from
	// one new place.
	a2 := fileChange{Path: "a.go", ModTime: 2, Size: 2,
		Entries: a.Entries,
		Calls:   []entry.Call{{Path: "a.go", Name: "Totalize", Line: 40, Via: "tallies"}}}
	keys, err := s.commit([]fileChange{a2}, nil, cacheBlobs{}, commitDifferential)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Callers("Totalize"); len(got) != 1 || got[0].Line != 40 {
		t.Errorf("after a.go changed, Callers(Totalize) = %+v, want only a.go:40", got)
	}
	if got := s.Callers("helper"); len(got) != 1 || got[0].Path != "b.go" {
		t.Errorf("after a.go changed, Callers(helper) = %+v, want only b.go:9 — b's site untouched", got)
	}
	// a's entry (1), a's file record, a's calls record, the two callers
	// lists a touched (Totalize, helper), a's name trigrams and next_id:
	// on the order of ten, never b's.
	if keys == 0 || keys > 12 {
		t.Errorf("KeysWritten = %d, want a's own keys only", keys)
	}
	if got := s.callsOf("b.go"); len(got) != 1 {
		t.Errorf("b's calls record changed with a: %+v", got)
	}

	// a.go deleted: nothing calls Totalize any more, and its key is gone
	// (absent and empty are one fact).
	if _, err := s.commit(nil, []string{"a.go"}, cacheBlobs{}, commitDifferential); err != nil {
		t.Fatal(err)
	}
	if got := s.Callers("Totalize"); got != nil {
		t.Errorf("after a.go deleted, Callers(Totalize) = %+v, want none", got)
	}
	if got := s.callsOf("a.go"); got != nil {
		t.Errorf("after a.go deleted, callsOf(a.go) = %+v, want none", got)
	}
	_ = s.db.View(func(tx *bolt.Tx) error {
		c := tx.Bucket(bucketCallers).Cursor()
		if k, v := c.Seek(callersPrefix("Totalize")); k != nil && bytes.HasPrefix(k, callersPrefix("Totalize")) {
			t.Errorf("callers key for Totalize still present after its last caller went: %q=%q", k, v)
		}
		return nil
	})
}

// TestEncodeCalls_RoundTrip: the one-fact-one-line encoding both
// buckets share survives a round trip, in the stored order — Text
// included, sanitized the same way any other field
// is if it holds a literal tab.
func TestEncodeCalls_RoundTrip(t *testing.T) {
	in := []entry.Call{
		{Path: "station.go", Name: "Totalize", Line: 2140, Via: "tallies", Text: "m.tallies.Totalize(len(c.consignments))"},
		{Path: "internal/shop/accounting.go", Name: "Totalize", Line: 117, Via: "Tallies", Text: "ms.supplier.Tallies().Totalize()"},
		{Path: "internal/shop/box.go", Name: "Open", Line: 5, Via: "b", Text: "b.Open()", In: "Box.Close", Self: true},
		{Path: "x.go", Name: "Totalize", Line: 1, Text: "a\tb"}, // a literal tab, folded to a space by sanitize
	}
	want := append([]entry.Call(nil), in...)
	want[3].Text = "a b"
	out := decodeCalls(encodeCalls(in))
	if len(out) != len(want) {
		t.Fatalf("round trip: %+v", out)
	}
	for i := range want {
		if out[i] != want[i] {
			t.Errorf("call %d = %+v, want %+v", i, out[i], want[i])
		}
	}
	if decodeCalls(nil) != nil || len(encodeCalls(nil)) != 0 {
		t.Error("empty in, nil out, both ways")
	}
}

// TestStore_Reaches: one pass over the callers bucket
// counts, per name, the files that call it and the files that call or
// use it; a file whose every site of the name is in a test is in
// neither.
func TestStore_Reaches(t *testing.T) {
	root := t.TempDir()
	s, err := createStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer closeStore(t, s)
	changes := []fileChange{
		{Path: "a.go", ModTime: 1, Size: 1, Calls: []entry.Call{
			{Path: "a.go", Name: "Run", Line: 3}, {Path: "a.go", Name: "Run", Line: 9}, {Path: "a.go", Name: "Limit", Line: 4, Use: true}}},
		{Path: "b.go", ModTime: 1, Size: 1, Calls: []entry.Call{
			{Path: "b.go", Name: "Run", Line: 5}, {Path: "b.go", Name: "Limit", Line: 6}}},
		{Path: "b_test.go", ModTime: 1, Size: 1, Calls: []entry.Call{
			{Path: "b_test.go", Name: "Run", Line: 7, Test: true}, {Path: "b_test.go", Name: "Only", Line: 8, Test: true}}},
	}
	if _, err := s.commit(changes, nil, cacheBlobs{}, commitBulk); err != nil {
		t.Fatal(err)
	}
	got := s.Reaches()
	if r := got["Run"]; r.Calls != 2 || r.Sites != 2 {
		t.Errorf("Run: %+v, want 2 calling files (a.go, b.go; not the test)", r)
	}
	if r := got["Limit"]; r.Calls != 1 || r.Sites != 2 {
		t.Errorf("Limit: %+v, want 1 calling file and 2 calling or using", r)
	}
	if _, ok := got["Only"]; ok {
		t.Errorf("a name only a test calls is in Reaches: %+v", got["Only"])
	}
}

// Owner, Signature, Params and Extends round-trip.
func TestEncodeEntry_SignatureRoundTrips(t *testing.T) {
	e := entry.Entry{Path: "A.scala", Name: "f", Kind: "def", Owner: "A.B", Signature: "def f(x: Int): Unit", Params: "(Int)", Extends: []string{"X", "Y[Z]"}}
	got, err := decodeEntry(encodeEntry(e))
	if err != nil {
		t.Fatal(err)
	}
	if got.Owner != e.Owner || got.Signature != e.Signature || got.Params != e.Params || strings.Join(got.Extends, "|") != "X|Y[Z]" {
		t.Errorf("got %+v", got)
	}
	if got, _ := decodeEntry(encodeEntry(entry.Entry{Name: "g"})); got.Extends != nil {
		t.Errorf("no parents decodes as nil, got %q", got.Extends)
	}
}

// Role round-trips.
func TestEncodeEntry_RoleRoundTrips(t *testing.T) {
	for _, role := range []string{entry.RoleCall, entry.RoleValue, entry.RoleData, entry.RoleType, entry.RoleSingleton} {
		got, err := decodeEntry(encodeEntry(entry.Entry{Name: "widget", Kind: "val", Role: role}))
		if err != nil || got.Role != role {
			t.Errorf("role %q: got %q, err %v", role, got.Role, err)
		}
	}
	got, err := decodeEntry(encodeEntry(entry.Entry{Name: "widget", Kind: "def", Owner: "widgets", OwnerIsPackage: true}))
	if err != nil || !got.OwnerIsPackage || got.Member() {
		t.Errorf("a package owner: got %+v, err %v", got, err)
	}
}

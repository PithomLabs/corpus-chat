package knowledge

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBudgetErrorFits(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "notes.md"), []byte("# notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Build(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.BudgetError(); err != nil {
		t.Fatalf("small corpus refused: %v", err)
	}
}

func TestBudgetErrorExceeded(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "big.md"), []byte(strings.Repeat("x", 3000)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "small.md"), []byte("y\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "skip.txt"), []byte{'x', 0, 'y'}, 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Build(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	c.Report.Budget = Budget{MaxPromptTokens: 10, ReservedCompletionTokens: 0}
	err = c.BudgetError()
	if err == nil {
		t.Fatal("over-budget corpus accepted")
	}
	var over *BudgetExceeded
	if !errors.As(err, &over) {
		t.Fatalf("err = %T %v, want *BudgetExceeded", err, err)
	}
	msg := err.Error()
	for _, want := range []string{"conservative estimate", "prompt budget", "largest sources", "big.md", "excluded", "binary/non-text content"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message missing %q:\n%s", want, msg)
		}
	}
	if len(over.Largest) == 0 || over.Largest[0].Path != "big.md" {
		t.Fatalf("largest = %+v", over.Largest)
	}
	if len(over.Excluded) != 1 || over.Excluded[0].Path != "skip.txt" {
		t.Fatalf("excluded = %+v", over.Excluded)
	}
}

func TestEmptyErrorListsExclusions(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "big.txt"), []byte(strings.Repeat("x", 20)), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Build(dir, 10)
	if err != nil {
		t.Fatal(err)
	}
	err = c.EmptyError()
	if err == nil {
		t.Fatal("empty corpus accepted")
	}
	var empty *EmptyCorpus
	if !errors.As(err, &empty) {
		t.Fatalf("err = %T %v, want *EmptyCorpus", err, err)
	}
	for _, want := range []string{"0 files", "big.txt", "file exceeds 10-byte cap"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("message missing %q:\n%s", want, err.Error())
		}
	}
}

func TestEmptyErrorAllowsIngestedCorpus(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "notes.md"), []byte("# notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Build(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.EmptyError(); err != nil {
		t.Fatalf("non-empty corpus refused: %v", err)
	}
}

func TestExclusionSummaryCountsReasons(t *testing.T) {
	got := ExclusionSummary([]Exclusion{
		{Path: "a", Reason: "file exceeds 10-byte cap"},
		{Path: "b", Reason: "binary/non-text content"},
		{Path: "c", Reason: "file exceeds 10-byte cap"},
	})
	want := "3 excluded (1 binary/non-text content; 2 file exceeds 10-byte cap)"
	if got != want {
		t.Fatalf("summary = %q, want %q", got, want)
	}
}

func TestEmptyCorpusErrorCapsListAtTen(t *testing.T) {
	var excluded []Exclusion
	for i := 0; i < 12; i++ {
		excluded = append(excluded, Exclusion{Path: "f", Reason: "file exceeds 10-byte cap"})
	}
	msg := (&EmptyCorpus{Excluded: excluded}).Error()
	if n := strings.Count(msg, "    - "); n != 10 {
		t.Fatalf("listed %d exclusions, want 10:\n%s", n, msg)
	}
	if !strings.Contains(msg, "... and 2 more") {
		t.Fatalf("message missing truncation note:\n%s", msg)
	}
}

func TestLargestSourcesOrdering(t *testing.T) {
	c := &Corpus{Records: Records{Records: []Record{
		{Path: "b", Bytes: 10}, {Path: "a", Bytes: 10}, {Path: "c", Bytes: 30},
	}}}
	got := c.LargestSources(2)
	if len(got) != 2 || got[0].Path != "c" || got[1].Path != "a" {
		t.Fatalf("largest = %+v", got)
	}
}

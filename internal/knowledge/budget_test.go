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
	for _, want := range []string{"conservative estimate", "prompt budget", "largest sources", "big.md"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message missing %q:\n%s", want, msg)
		}
	}
	if len(over.Largest) == 0 || over.Largest[0].Path != "big.md" {
		t.Fatalf("largest = %+v", over.Largest)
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

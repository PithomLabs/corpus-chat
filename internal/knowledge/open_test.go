package knowledge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHasArtifacts(t *testing.T) {
	dir := t.TempDir()
	if HasArtifacts(dir) {
		t.Fatal("empty dir reported as an artifact corpus")
	}
	writeCorpus(t, dir)
	if !HasArtifacts(dir) {
		t.Fatal("valid artifact dir not detected")
	}
	if err := os.Remove(filepath.Join(dir, "source-map.json")); err != nil {
		t.Fatal(err)
	}
	if HasArtifacts(dir) {
		t.Fatal("incomplete artifact dir reported complete")
	}
}

func TestOpenRefusesPartialArtifacts(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Open(dir, 0); err == nil || !strings.Contains(err.Error(), "partial corpus artifacts") {
		t.Fatalf("err = %v, want partial-artifact refusal", err)
	}
}

func TestOpenAutoDetects(t *testing.T) {
	artifacts := t.TempDir()
	writeCorpus(t, artifacts)
	c, mode, err := Open(artifacts, 0)
	if err != nil || mode != ModeArtifacts || c == nil {
		t.Fatalf("artifacts: c=%v mode=%q err=%v", c, mode, err)
	}

	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "notes.md"), []byte("# notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, mode, err = Open(folder, 0)
	if err != nil || mode != ModeFolder || c == nil {
		t.Fatalf("folder: c=%v mode=%q err=%v", c, mode, err)
	}
	if c.Manifest.FrameworkContractKind != "unpinned-folder" {
		t.Fatalf("manifest = %+v", c.Manifest)
	}

	if _, _, err := Open(filepath.Join(folder, "missing"), 0); err == nil {
		t.Fatal("missing path accepted")
	}
	file := filepath.Join(folder, "notes.md")
	if _, _, err := Open(file, 0); err == nil {
		t.Fatal("regular file accepted as input")
	}
}

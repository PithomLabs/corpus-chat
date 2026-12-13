package knowledge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// writeCorpus writes a minimal valid corpus and returns the pack.
func writeCorpus(t *testing.T, dir string) []byte {
	t.Helper()
	pack := []byte("# header\n<<<SOURCE id=S0001 path=a.txt authority=unclassified module=root digest=sha256:aa bytes=4 lines=1>>>\nhi\n<<<END SOURCE S0001>>>\n")
	digest := Digest(pack)
	write := func(name string, v any) {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("manifest.json", map[string]any{
		"schema": 1, "framework_repository": "example/repo",
		"framework_commit": "abc123", "framework_contract": "none",
		"framework_contract_kind": "unpinned-worktree", "corpus_digest": digest,
	})
	write("records.json", map[string]any{
		"pin": map[string]any{"commit": "abc123", "contract": "none"},
		"records": []any{map[string]any{
			"id": "S0001", "path": "a.txt", "authority": "unclassified",
			"digest": "sha256:aa", "bytes": 4, "lines": 1}},
	})
	write("source-map.json", map[string]any{
		"pack_digest": digest,
		"sources": map[string]any{"S0001": map[string]any{
			"path": "a.txt", "digest": "sha256:aa", "file_lines": 1, "pack_start_line": 2}},
	})
	write("context-report.json", map[string]any{
		"pin": "abc123", "files": 1, "bytes": len(pack),
		"estimate":    map[string]any{"method": "ceil(bytes/3)", "tokens": (len(pack) + 2) / 3},
		"budget":      map[string]any{"max_prompt_tokens": 3800000, "reserved_completion_tokens": 64000},
		"pack_sha256": digest,
	})
	if err := os.WriteFile(filepath.Join(dir, "framework-context.txt"), pack, 0o644); err != nil {
		t.Fatal(err)
	}
	return pack
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	writeCorpus(t, dir)
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if c.Manifest.FrameworkCommit != "abc123" || len(c.Pack) == 0 || c.Report.Files != 1 {
		t.Fatalf("corpus = %+v", c)
	}
}

func TestLoadRejectsTamperedEstimate(t *testing.T) {
	dir := t.TempDir()
	writeCorpus(t, dir)
	p := filepath.Join(dir, "context-report.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	doc["estimate"].(map[string]any)["tokens"] = 1
	tampered, _ := json.Marshal(doc)
	if err := os.WriteFile(p, tampered, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("tampered estimate accepted")
	}
}

func TestLoadRefusesTamperedPack(t *testing.T) {
	dir := t.TempDir()
	writeCorpus(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "framework-context.txt"), []byte("tampered\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("tampered pack accepted")
	}
}

func TestLoadRefusesRecordMismatch(t *testing.T) {
	dir := t.TempDir()
	writeCorpus(t, dir)
	raw, err := os.ReadFile(filepath.Join(dir, "records.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	doc["records"].([]any)[0].(map[string]any)["path"] = "different.txt"
	tampered, _ := json.Marshal(doc)
	if err := os.WriteFile(filepath.Join(dir, "records.json"), tampered, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("record/source-map mismatch accepted")
	}
}

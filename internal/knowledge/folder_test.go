package knowledge

// Folder-source tests: walk, exclusions, determinism and pack round-trip.

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildFolder(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, content string) {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("docs/a.md", "# A\n")
	write("code/main.go", "package main\n")
	write("code/main_test.go", "package main\n")
	write("notes/no-newline.txt", "a\nb")
	write("empty.txt", "")
	write("zz-after-empty.md", "after\n")
	write("secret/.env", "SECRET=1\n")
	write("bin.dat", "\x00\x01")
	write("node_modules/pkg/x.js", "x\n")
	write(".git/config", "[core]\n")
	write("big.txt", strings.Repeat("x", 200))
	write("image.png", string([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 'x', 'x'}))
	write("photo.jpg", string([]byte{0xff, 0xd8, 0xff, 0xe0, 'J', 'F', 'I', 'F'}))
	write("utf16.txt", string([]byte{0xff, 0xfe, 'h', 0, 'i', 0}))
	if err := os.Symlink("docs/a.md", filepath.Join(dir, "link.md")); err != nil {
		t.Fatal(err)
	}

	c, err := Build(dir, 100)
	if err != nil {
		t.Fatal(err)
	}
	if c.Manifest.FrameworkCommit != "unpinned" || c.Manifest.FrameworkContractKind != "unpinned-folder" {
		t.Fatalf("manifest = %+v", c.Manifest)
	}
	paths := map[string]bool{}
	for _, r := range c.Records.Records {
		paths[r.Path] = true
		if r.Authority != "unclassified" {
			t.Fatalf("%s authority = %q", r.Path, r.Authority)
		}
	}
	for _, want := range []string{"docs/a.md", "code/main.go", "code/main_test.go", "notes/no-newline.txt", "empty.txt", "zz-after-empty.md"} {
		if !paths[want] {
			t.Errorf("%s not included", want)
		}
	}
	for _, notWant := range []string{"secret/.env", "bin.dat", "node_modules/pkg/x.js", ".git/config", "link.md", "big.txt", "image.png", "photo.jpg", "utf16.txt"} {
		if paths[notWant] {
			t.Errorf("%s must not be included", notWant)
		}
	}
	reasons := map[string]bool{}
	for _, e := range c.Records.Excluded {
		reasons[e.Reason] = true
	}
	for _, want := range []string{"secret-shaped path (never ingested)", "binary/non-text content", "symlink not followed",
		"non-text extension (image/media/archive/binary)", "UTF-16 text is not supported (convert to UTF-8)"} {
		if !reasons[want] {
			t.Errorf("missing exclusion reason %q in %v", want, reasons)
		}
	}
	// The empty source must not shift the mapping of later sources.
	for p, want := range map[string]string{
		"notes/no-newline.txt": "a\nb",
		"zz-after-empty.md":    "after\n",
		"docs/a.md":            "# A\n",
	} {
		got, ok := c.FileText(p)
		if !ok || got != want {
			t.Fatalf("%s round-trip: ok=%v got=%q want=%q", p, ok, got, want)
		}
	}

	// Determinism, then change detection.
	again, err := Build(dir, 100)
	if err != nil {
		t.Fatal(err)
	}
	if again.Manifest.CorpusDigest != c.Manifest.CorpusDigest {
		t.Fatal("folder build is not deterministic")
	}
	write("docs/a.md", "# A changed\n")
	changed, err := Build(dir, 100)
	if err != nil {
		t.Fatal(err)
	}
	if changed.Manifest.CorpusDigest == c.Manifest.CorpusDigest {
		t.Fatal("content change did not change the corpus digest")
	}
}

func TestBuildFolderDefaultCapAdmitsLargeFile(t *testing.T) {
	// Default cap is 5 MiB: a 3 MiB file (over the old 2 MiB cap) must be
	// ingested, and a 6 MiB file excluded with the cap named in its reason.
	dir := t.TempDir()
	write := func(name string, size int) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Repeat("x", size)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("mid.txt", 3<<20)
	write("big.txt", 6<<20)
	c, err := Build(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]bool{}
	for _, r := range c.Records.Records {
		paths[r.Path] = true
	}
	if !paths["mid.txt"] {
		t.Errorf("3 MiB file not ingested under default cap: %+v", c.Records.Excluded)
	}
	if paths["big.txt"] {
		t.Error("6 MiB file ingested over the default cap")
	}
	found := false
	for _, e := range c.Records.Excluded {
		if e.Path == "big.txt" && e.Reason == "file exceeds 5242880-byte cap" {
			found = true
		}
	}
	if !found {
		t.Errorf("big.txt exclusion reason not recorded: %+v", c.Records.Excluded)
	}
	if err := c.EmptyError(); err != nil {
		t.Errorf("corpus with an ingested file refused as empty: %v", err)
	}
}

func TestSecretShapedNames(t *testing.T) {
	hostile := []string{
		".env", ".ENV", ".env.local", "prod.env", "credentials.json",
		"secrets.yaml", "secret.yaml", "service-account.json", "id_ecdsa", ".netrc",
		"store.p12", "cert.pfx", "app.jks", "app.keystore", "server.pem", "server.key", "db.dsn",
	}
	for _, name := range hostile {
		if !secretShapedPath(name) {
			t.Errorf("%s not treated as secret", name)
		}
	}
	for _, name := range []string{"main.go", "envoy.go", "environment.md", "secretary.go", "docs/guide.md"} {
		if secretShapedPath(name) {
			t.Errorf("%s wrongly treated as secret", name)
		}
	}
}

func TestReadBounded(t *testing.T) {
	if data, err := readBounded(strings.NewReader("12345"), 5); err != nil || string(data) != "12345" {
		t.Fatalf("data=%q err=%v", data, err)
	}
	if _, err := readBounded(strings.NewReader("123456"), 5); !errIsTooLarge(err) {
		t.Fatalf("err = %v, want too large", err)
	}
}

func TestExcludedDirectoryRecorded(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "node_modules", "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "node_modules", "pkg", "x.js"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "keep.md"), []byte("# k\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Build(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range c.Records.Excluded {
		if strings.HasPrefix(e.Path, "node_modules") && e.Reason == "excluded directory" {
			found = true
		}
	}
	if !found {
		t.Fatalf("directory exclusion not recorded: %+v", c.Records.Excluded)
	}
}

func TestLateNulExcluded(t *testing.T) {
	dir := t.TempDir()
	data := append(bytes.Repeat([]byte("t"), 9000), 0)
	if err := os.WriteFile(filepath.Join(dir, "late.txt"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Build(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Records.Records) != 0 {
		t.Fatalf("late NUL ingested: %+v", c.Records.Records)
	}
}

func TestFileTextEdgeCases(t *testing.T) {
	dir := t.TempDir()
	files := map[string][]byte{
		"crlf.txt":      []byte("a\r\nb\r\n"),
		"lone-cr.txt":   []byte("a\rb\r"),
		"empty.txt":     {},
		"trailing.txt":  []byte("a\n\n\n"),
		"nonewline.txt": []byte("a\nb"),
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c, err := Build(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range files {
		got, ok := c.FileText(name)
		if !ok || got != string(want) {
			t.Fatalf("%s: ok=%v got=%q want=%q", name, ok, got, want)
		}
	}
}

func TestBuildFolderNotADirectory(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Build(f, 0); err == nil {
		t.Fatal("regular file accepted as a folder")
	}
}

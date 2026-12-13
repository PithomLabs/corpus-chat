// Package knowledge loads and verifies a text corpus, from a source folder or
// from a prebuilt artifact directory.
package knowledge

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Manifest is the generated source lock.
type Manifest struct {
	Schema                int    `json:"schema"`
	FrameworkRepository   string `json:"framework_repository"`
	FrameworkCommit       string `json:"framework_commit"`
	FrameworkContract     string `json:"framework_contract"`
	FrameworkContractKind string `json:"framework_contract_kind"`
	CorpusDigest          string `json:"corpus_digest"`
}

// Record is one included source file.
type Record struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	Authority string `json:"authority"`
	Kind      string `json:"kind,omitempty"`
	Digest    string `json:"digest"`
	Bytes     int64  `json:"bytes"`
	Lines     int    `json:"lines"`
}

// Records is the normalized record document.
type Records struct {
	Pin struct {
		Commit   string `json:"commit"`
		Contract string `json:"contract"`
	} `json:"pin"`
	Records  []Record    `json:"records"`
	Excluded []Exclusion `json:"excluded,omitempty"`
}

// Exclusion records a skipped path and the reason.
type Exclusion struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// SourceMapEntry locates one source inside the pack.
type SourceMapEntry struct {
	Path          string `json:"path"`
	Digest        string `json:"digest"`
	FileLines     int    `json:"file_lines"`
	PackStartLine int    `json:"pack_start_line"`
}

// SourceMap resolves source IDs to pack lines.
type SourceMap struct {
	PackDigest string                    `json:"pack_digest"`
	Sources    map[string]SourceMapEntry `json:"sources"`
}

// Estimate is the conservative preflight token estimate.
type Estimate struct {
	Method string `json:"method"`
	Tokens int    `json:"tokens"`
}

// Budget is the configured context budget.
type Budget struct {
	MaxPromptTokens          int `json:"max_prompt_tokens"`
	ReservedCompletionTokens int `json:"reserved_completion_tokens"`
}

// Report is the context report.
type Report struct {
	Pin        string   `json:"pin"`
	Files      int      `json:"files"`
	Bytes      int64    `json:"bytes"`
	Estimate   Estimate `json:"estimate"`
	Budget     Budget   `json:"budget"`
	PackSHA256 string   `json:"pack_sha256"`
}

// Corpus is the verified pinned knowledge.
type Corpus struct {
	Dir       string
	Pack      []byte
	Manifest  Manifest
	Records   Records
	SourceMap SourceMap
	Report    Report
}

// Digest returns the canonical sha256:<hex> form.
func Digest(b []byte) string {
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// FileText reconstructs one source file's exact text from the pack,
// disambiguating the trailing newline via the recorded byte count.
func (c *Corpus) FileText(p string) (string, bool) {
	var rec *Record
	for i := range c.Records.Records {
		if c.Records.Records[i].Path == p {
			rec = &c.Records.Records[i]
			break
		}
	}
	if rec == nil {
		return "", false
	}
	entry, ok := c.SourceMap.Sources[rec.ID]
	if !ok || rec.Lines == 0 {
		if rec.Bytes == 0 {
			return "", true
		}
		return "", false
	}
	start := entry.PackStartLine - 1
	lines := strings.Split(string(c.Pack), "\n")
	if start < 0 || start+rec.Lines > len(lines) {
		return "", false
	}
	text := strings.Join(lines[start:start+rec.Lines], "\n")
	if int64(len(text))+1 == rec.Bytes {
		text += "\n"
	}
	if int64(len(text)) != rec.Bytes {
		return "", false
	}
	return text, true
}

func readJSON(dir, name string, v any) error {
	raw, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return fmt.Errorf("knowledge: read %s: %w", name, err)
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("knowledge: parse %s: %w", name, err)
	}
	return nil
}

// Load reads and cross-validates every corpus artifact in dir. It refuses on
// any digest mismatch: a stale or edited corpus is never served.
func Load(dir string) (*Corpus, error) {
	c := &Corpus{Dir: dir}
	if err := readJSON(dir, "manifest.json", &c.Manifest); err != nil {
		return nil, err
	}
	if err := readJSON(dir, "records.json", &c.Records); err != nil {
		return nil, err
	}
	if err := readJSON(dir, "source-map.json", &c.SourceMap); err != nil {
		return nil, err
	}
	if err := readJSON(dir, "context-report.json", &c.Report); err != nil {
		return nil, err
	}
	pack, err := os.ReadFile(filepath.Join(dir, "framework-context.txt"))
	if err != nil {
		return nil, fmt.Errorf("knowledge: read framework-context.txt: %w", err)
	}
	c.Pack = pack
	digest := Digest(pack)
	switch {
	case c.Manifest.CorpusDigest != digest:
		return nil, fmt.Errorf("knowledge: manifest corpus_digest %s != pack %s", c.Manifest.CorpusDigest, digest)
	case c.SourceMap.PackDigest != digest:
		return nil, fmt.Errorf("knowledge: source-map pack_digest %s != pack %s", c.SourceMap.PackDigest, digest)
	case c.Report.PackSHA256 != digest:
		return nil, fmt.Errorf("knowledge: context-report pack_sha256 %s != pack %s", c.Report.PackSHA256, digest)
	}
	if c.Manifest.FrameworkCommit != c.Records.Pin.Commit {
		return nil, fmt.Errorf("knowledge: manifest commit %s != records pin %s", c.Manifest.FrameworkCommit, c.Records.Pin.Commit)
	}
	if c.Manifest.FrameworkContract != c.Records.Pin.Contract {
		return nil, fmt.Errorf("knowledge: manifest contract %s != records contract %s", c.Manifest.FrameworkContract, c.Records.Pin.Contract)
	}
	// Never trust the artifact's own inventory: recompute from the pack.
	if want := (len(pack) + 2) / 3; c.Report.Estimate.Tokens != want {
		return nil, fmt.Errorf("knowledge: context-report estimate %d != recomputed %d", c.Report.Estimate.Tokens, want)
	}
	if c.Report.Files != len(c.Records.Records) {
		return nil, fmt.Errorf("knowledge: context-report files %d != records %d", c.Report.Files, len(c.Records.Records))
	}
	if c.Report.Bytes != int64(len(pack)) {
		return nil, fmt.Errorf("knowledge: context-report bytes %d != pack %d", c.Report.Bytes, int64(len(pack)))
	}
	if len(c.SourceMap.Sources) != len(c.Records.Records) {
		return nil, fmt.Errorf("knowledge: source-map has %d sources, records has %d", len(c.SourceMap.Sources), len(c.Records.Records))
	}
	for _, rec := range c.Records.Records {
		entry, ok := c.SourceMap.Sources[rec.ID]
		if !ok {
			return nil, fmt.Errorf("knowledge: record %s (%s) missing from source map", rec.ID, rec.Path)
		}
		if entry.Path != rec.Path || entry.Digest != rec.Digest || entry.FileLines != rec.Lines {
			return nil, fmt.Errorf("knowledge: record %s inconsistent with source map", rec.ID)
		}
	}
	return c, nil
}

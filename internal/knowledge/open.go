package knowledge

// Input auto-detection: one path is either a prebuilt artifact directory or a
// source folder to build. Zero-friction startup without silent guessing.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Input modes reported at startup.
const (
	ModeArtifacts = "artifacts"
	ModeFolder    = "folder"
)

// artifactFiles is the complete generated artifact set.
var artifactFiles = []string{
	"manifest.json", "records.json", "source-map.json",
	"context-report.json", "framework-context.txt",
}

// artifactState reports how many artifacts exist and which are missing.
func artifactState(dir string) (int, []string) {
	found := 0
	var missing []string
	for _, f := range artifactFiles {
		if fi, err := os.Stat(filepath.Join(dir, f)); err == nil && !fi.IsDir() {
			found++
		} else {
			missing = append(missing, f)
		}
	}
	return found, missing
}

// HasArtifacts reports whether dir holds the complete generated artifact set.
func HasArtifacts(dir string) bool {
	found, _ := artifactState(dir)
	return found == len(artifactFiles)
}

// Open auto-detects the input: prebuilt artifacts when the complete set is
// present, otherwise a source folder. A partial artifact set is refused rather
// than silently ingested as text.
func Open(input string, maxFileBytes int64) (*Corpus, string, error) {
	fi, err := os.Stat(input)
	if err != nil {
		return nil, "", fmt.Errorf("knowledge: %s: %w", input, err)
	}
	if !fi.IsDir() {
		return nil, "", fmt.Errorf("knowledge: %s is not a directory (want a corpus artifact dir or a source folder)", input)
	}
	found, missing := artifactState(input)
	switch {
	case found == len(artifactFiles):
		c, err := Load(input)
		return c, ModeArtifacts, err
	case found > 0:
		return nil, "", fmt.Errorf("knowledge: partial corpus artifacts in %s (missing %s); provide all five or none",
			input, strings.Join(missing, ", "))
	default:
		c, err := Build(input, maxFileBytes)
		return c, ModeFolder, err
	}
}

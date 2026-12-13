package web

import (
	"io/fs"
	"strings"
	"testing"
)

// TestStaticAssetsCarryNoSecrets proves the browser bundle never contains the
// server key, the provider origin or credential shapes.
func TestStaticAssetsCarryNoSecrets(t *testing.T) {
	err := fs.WalkDir(FS, ".", func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		raw, rerr := FS.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		for _, forbidden := range []string{"SUBQ_API_KEY", "api.subq.ai", "Bearer ", "sk-"} {
			if strings.Contains(string(raw), forbidden) {
				t.Errorf("%s contains %q", p, forbidden)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

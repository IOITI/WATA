package backtests

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/IOITI/wata/internal/reference"
)

func TestARunIsKnownByTheCodeThatDecidesIt(t *testing.T) {
	reference.Each(t, "digests", func(c struct {
		Tree   map[string]string
		Digest string
	}) error {
		root := t.TempDir()
		for name, content := range c.Tree {
			path := filepath.Join(root, name)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				return err
			}
		}
		if digest := Digest(root); digest != c.Digest {
			return reference.Different("the digest", digest, c.Digest)
		}
		return nil
	})
}

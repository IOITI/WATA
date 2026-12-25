package release

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/IOITI/wata/internal/release/shipped"
)

// The compose file and the install name what a deploy looks for: the pin of each image, the folder where the console leaves what
// it asks, the configuration whose changes are checked.
func TestTheDeploysFilesNameWhatItLooksFor(t *testing.T) {
	read := func(name string) string {
		content, err := os.ReadFile(filepath.Join("..", "..", "deploy", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(content)
	}
	compose, install, at := read("docker-compose.yml"), read("install_package.sh"), layout{base: "/app/wata"}
	pinned := map[string]string{imageVariable(backups): "wata-backup", toolsVariable: "wata-base"}
	for _, s := range shipped.Services {
		pinned[imageVariable(s.Container)] = "wata-base"
	}
	for variable, image := range pinned {
		if line := "    image: ${" + variable + ":-" + image + ":latest}\n"; strings.Count(compose, line) != 1 {
			t.Errorf("the compose file has no %q", line)
		}
	}
	if found := strings.Count(compose, "${WATA_IMAGE_"); found != len(pinned) {
		t.Errorf("the compose file has %d pins, and a deploy knows %d", found, len(pinned))
	}
	for _, line := range []string{
		"DirectoryNotEmpty=" + filepath.Join(append([]string{at.base}, requestsIn...)...), "PathChanged=" + at.config(),
		`PINS_FILE="\$APP_BASE` + strings.TrimPrefix(at.pins(), at.base) + `"`,
	} {
		if !strings.Contains(install, line+"\n") {
			t.Errorf("the install does not say %q", line)
		}
	}
}

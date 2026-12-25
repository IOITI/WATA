package release

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/release/shipped"
)

var imageID = regexp.MustCompile(`^[0-9a-f]{12,64}$`)

// manifest is what an image runs, asked of it once and kept by its id.
func (h *host) manifest(ctx context.Context, id string) (*pyjson.Object, error) {
	name := strings.ReplaceAll(id, "sha256:", "")
	if !imageID.MatchString(name) {
		return nil, refusef("Not an image id: %s", pytext.Repr(id))
	}
	path := filepath.Join(h.at.manifests(), name+".json")
	if kept, err := os.ReadFile(path); err == nil {
		if value, err := pyjson.Unmarshal(kept); err == nil {
			found, _ := value.(*pyjson.Object)
			return found, nil
		}
	}
	found, err := h.docker.manifest(ctx, id)
	if err != nil {
		return nil, err
	}
	return found, write(path, pyjson.MustMarshal(found, pyjson.Style{SortKeys: true}))
}

// fingerprint is what a container runs of an image, nil when the image holds no program of its service.
func fingerprint(manifest *pyjson.Object, container string) *deploy.Fingerprint {
	entry, platform := manifest.In("containers").In(container).In("go"), manifest.In("platform")
	if entry == nil {
		return nil
	}
	found := &deploy.Fingerprint{
		Code: entry.Text("code"), Files: map[string]string{},
		Libraries: entry.Text("libraries"), Distributions: map[string]string{},
		Platform:     platform.Text("go_digest"),
		PlatformSaid: "Go " + strings.TrimPrefix(orDash(platform.Get("go")), "go") + ", Node " + orDash(platform.Get("node")),
	}
	for _, path := range entry.List("files") {
		path, _ := path.(string)
		found.Files[path] = manifest.In("files").Text(path)
	}
	for name, version := range entry.In("distributions").All() {
		found.Distributions[name] = pytext.Str(version)
	}
	return found
}

func orDash(value any) string {
	if !pyjson.Truthy(value) {
		return "-"
	}
	return pytext.Str(value)
}

// backupsFingerprint is the one of the backups' image, which is made of two files of a release's folder. There is none of a
// release that is not known, or not there any more.
func (l layout) backupsFingerprint(version string) *deploy.Fingerprint {
	if version == "" {
		return nil
	}
	found := &deploy.Fingerprint{Files: map[string]string{}}
	var parts [][]byte
	for _, name := range []string{"pg_backup.Dockerfile", "pg_backup.sh"} {
		content, err := os.ReadFile(filepath.Join(l.compose(version), name))
		if err != nil {
			return nil //nolint:nilerr // not known, which is what a plan says of it
		}
		path := "deploy/" + name
		found.Files[path] = shipped.Digest(content)
		parts = append(parts, []byte(path+"="+found.Files[path]))
	}
	found.Code = shipped.Digest(parts...)
	return found
}

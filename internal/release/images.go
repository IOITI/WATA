package release

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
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

// fingerprint is what a container runs of an image, in one language, nil when the image holds nothing of it.
func fingerprint(manifest *pyjson.Object, container, language string) *deploy.Fingerprint {
	if language == deploy.Both {
		return ofBoth(fingerprint(manifest, container, deploy.Python), fingerprint(manifest, container, deploy.Go))
	}
	entry, platform := manifest.In("containers").In(container), manifest.In("platform")
	digest, said := "digest", "Python "+pytext.Str(platform.Get("python"))
	if language == deploy.Go {
		entry, digest, said = entry.In("go"), "go_digest", "Go "+strings.TrimPrefix(orDash(platform.Get("go")), "go")
	}
	if entry == nil {
		return nil
	}
	found := &deploy.Fingerprint{
		Code: entry.Text("code"), Files: map[string]string{},
		Libraries: entry.Text("libraries"), Distributions: map[string]string{},
		Platform: platform.Text(digest), PlatformSaid: said + ", Node " + orDash(platform.Get("node")),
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

// ofBoth is what a container that runs in both languages runs: a change of either is one of it. There is none unless both
// are there.
func ofBoth(python, golang *deploy.Fingerprint) *deploy.Fingerprint {
	if python == nil || golang == nil {
		return nil
	}
	found := &deploy.Fingerprint{
		Code: python.Code + "+" + golang.Code, Files: maps.Clone(python.Files),
		Libraries: python.Libraries + "+" + golang.Libraries, Distributions: maps.Clone(python.Distributions),
		Platform: python.Platform + "+" + golang.Platform, PlatformSaid: python.PlatformSaid + "; " + golang.PlatformSaid,
	}
	maps.Copy(found.Files, golang.Files)
	maps.Copy(found.Distributions, golang.Distributions)
	return found
}

func orDash(value any) string {
	if !pyjson.Truthy(value) {
		return "-"
	}
	return pytext.Str(value)
}

// languageOf is the language that a container was made to run in, by its environment.
func languageOf(container *pyjson.Object) string {
	for _, language := range []string{deploy.Go, deploy.Both} {
		if slices.Contains(container.In("Config").List("Env"), any("WATA_RUNTIME="+language)) {
			return language
		}
	}
	return deploy.Python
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
		found.Files[path] = digest(content)
		parts = append(parts, []byte(path+"="+found.Files[path]))
	}
	found.Code = digest(parts...)
	return found
}

// digest is the one the manifests have.
func digest(parts ...[]byte) string {
	var all []byte
	for _, part := range parts {
		all = append(append(all, part...), 0)
	}
	sum := sha256.Sum256(all)
	return hex.EncodeToString(sum[:])[:16]
}

package admin

import (
	"fmt"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/IOITI/wata/internal/web"
)

// kinds are those of the files of the console's build that Go names by the machine it runs on, or not at all.
var kinds = map[string]string{
	".ico": "image/x-icon", ".map": "application/json", ".txt": "text/plain; charset=utf-8", ".webmanifest": "application/manifest+json", ".woff2": "font/woff2",
}

// pages are the console's own files, as its build left them in a folder: one page, which draws every address by itself,
// and what it is made of.
type pages struct{ folder *os.Root }

// openPages gives nil when the console was not built.
func openPages(folder string) *pages {
	if _, err := os.Stat(filepath.Join(folder, "index.html")); err != nil {
		return nil
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		return nil
	}
	return &pages{root}
}

// notAPage are the addresses that never are one: the API's, the MCP endpoint's, and those where a client looks for a
// server that authorises, which there is not.
func notAPage(address string) bool {
	first, _, _ := strings.Cut(address, "/")
	return first == "api" || first == "mcp" || first == ".well-known"
}

type addressed struct {
	Path string `path:"path"`
}

// page answers an address: with the file of that name, or with the one page.
func (p *pages) page(_ *http.Request, in *addressed) (any, error) {
	if notAPage(in.Path) {
		return nil, web.Refuse(http.StatusNotFound, "Not found")
	}
	// Asked again each time: kept, a page of before would ask for the files of its own build, which a deploy replaced. The
	// names of those change with what they hold.
	const again = "no-cache"
	if name := path.Clean("/" + in.Path)[1:]; name != "" {
		if file := p.file(name, again); file != nil {
			return file, nil
		}
	}
	if file := p.file("index.html", again); file != nil {
		return file, nil
	}
	return nil, web.Refuse(http.StatusNotFound, "Not found")
}

// asset answers with a file the page is made of.
func (p *pages) asset(_ *http.Request, in *addressed) (any, error) {
	if file := p.file(path.Join("assets", path.Clean("/"+in.Path)), ""); file != nil {
		return file, nil
	}
	return nil, web.Refuse(http.StatusNotFound, "Not Found")
}

func (p *pages) file(name, keep string) http.Handler {
	about, err := p.folder.Stat(name)
	if err != nil || !about.Mode().IsRegular() {
		return nil
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		file, err := p.folder.Open(name)
		if err != nil {
			http.Error(w, "", http.StatusNotFound)
			return
		}
		defer func() { _ = file.Close() }()
		kind := kinds[filepath.Ext(name)]
		if kind == "" {
			kind = mime.TypeByExtension(filepath.Ext(name))
		}
		w.Header().Set("Content-Type", kind)
		w.Header().Set("ETag", fmt.Sprintf(`"%x-%x"`, about.ModTime().UnixNano(), about.Size()))
		if keep != "" {
			w.Header().Set("Cache-Control", keep)
		}
		http.ServeContent(w, r, name, about.ModTime(), file)
	})
}

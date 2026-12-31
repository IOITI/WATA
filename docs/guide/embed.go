// Package guide is WATA's guide, as the console's program holds it: the contents (README.md), the pages and their pictures.
// Who reads them is internal/admin/docs, and what is known of them is in docs/notes/guide.md.
package guide

import "embed"

// Files are the guide's, at their places in this folder.
//
//go:embed README.md */*.md pictures
var Files embed.FS

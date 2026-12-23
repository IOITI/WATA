package program

import (
	"os"
	"path/filepath"
	"strings"
)

// Root is the folder WATA is installed in, /app in its image: the one that the program's own folder is in, or, for one
// built elsewhere, the one it is run from.
func Root() string {
	if program, err := os.Executable(); err == nil {
		if root := filepath.Dir(filepath.Dir(program)); versionIn(root) != "" {
			return root
		}
	}
	here, err := os.Getwd()
	if err != nil {
		return "/app"
	}
	return here
}

// Version is WATA's, "unknown" where nothing says it.
func Version() string {
	if version := versionIn(Root()); version != "" {
		return version
	}
	return "unknown"
}

func versionIn(root string) string {
	version, _ := os.ReadFile(filepath.Join(root, "VERSION"))
	return strings.TrimSpace(string(version))
}

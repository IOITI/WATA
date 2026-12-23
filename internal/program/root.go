package program

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/IOITI/wata/internal/config"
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

// Config reads the configuration of a program that may run without one: nil where WATA_CONFIG_PATH names none.
func Config() (*config.Config, error) {
	path := os.Getenv("WATA_CONFIG_PATH")
	if path == "" {
		return nil, nil
	}
	return config.Load(path)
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

// Beside is the path of another of WATA's programs: they are built and kept together.
func Beside(name string) (string, error) {
	own, err := os.Executable()
	if err != nil {
		return "", err
	}
	if own, err = filepath.EvalSymlinks(own); err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(own), name), nil
}

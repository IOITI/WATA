package release

import (
	"errors"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/deploy"
	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
)

// toolsVariable is the image of the server's own commands (watatool), which are no container's.
const toolsVariable = "WATA_IMAGE_TOOLS"

var notInAName = regexp.MustCompile(`[^A-Z0-9]`)

// imageVariable is the compose variable of a container's image: trader1's is WATA_IMAGE_TRADER1.
func imageVariable(container string) string {
	return "WATA_IMAGE_" + notInAName.ReplaceAllString(strings.ToUpper(container), "_")
}

// languageVariable is the one of the language its service runs in. Both are in one image: the way back from Go needs no
// other.
func languageVariable(container string) string {
	return "WATA_RUNTIME_" + notInAName.ReplaceAllString(strings.ToUpper(container), "_")
}

// pins are what images.env says: the image each container runs, and its language when it is not Python.
type pins struct{ *pyjson.Object }

// image is the one a container is pinned to, "" when it is to none.
func (p pins) image(container string) string { return p.Text(imageVariable(container)) }

// language is the one a container is pinned to: Python, the compose file's own, unless it says another.
func (p pins) language(container string) string {
	// One that is empty says nothing, to compose either.
	if language := p.Text(languageVariable(container)); language != "" {
		return language
	}
	return deploy.Python
}

// speak pins a container to a language, "" to leave it the one it has.
func (p pins) speak(container, language string) {
	switch variable := languageVariable(container); language {
	case "":
	case deploy.Python:
		p.Delete(variable) // the compose file's own
	default:
		p.Set(variable, language)
	}
}

// readPins reads them, in the order of the file. There are none where there is no file.
func readPins(path string) (pins, error) {
	found := pins{&pyjson.Object{}}
	lines, err := linesOf(path)
	if errors.Is(err, fs.ErrNotExist) {
		return found, nil
	}
	for _, line := range lines {
		line = pytext.Strip(line)
		if name, value, is := strings.Cut(line, "="); is && !strings.HasPrefix(line, "#") {
			found.Set(pytext.Strip(name), pytext.Strip(value))
		}
	}
	return found, err
}

func (p pins) write(path string) error {
	text := "# The image each container runs, and its language, written by watadeploy: compose reads it after /app/wata/.env.\n" +
		"# Change it with watadeploy (apply, rollback, runtime), never by hand while one runs.\n"
	for _, name := range slices.Sorted(p.Keys()) {
		text += name + "=" + p.Text(name) + "\n"
	}
	return write(path, []byte(text))
}

// linesOf reads the lines of a text, however each ends.
func linesOf(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	text, err := pytext.DecodeStrict(data)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text), "\n")
	if last := len(lines) - 1; lines[last] == "" { // what follows the last line's end is no line
		lines = lines[:last]
	}
	return lines, nil
}

// project is the compose project's name, as .env says it: read, and never run.
func (l layout) project() (string, error) {
	lines, err := linesOf(l.env())
	if err != nil && !isOSError(err) {
		return "", err
	}
	name := ""
	for _, line := range lines {
		if key, value, is := strings.Cut(line, "="); is && pytext.Strip(key) == "COMPOSE_PROJECT_NAME" {
			name = unquoted(pytext.Strip(value))
		}
	}
	if name == "" {
		return "deploy", nil
	}
	return name, nil
}

// unquoted is a value without the quote it begins with, nor the one it ends with.
func unquoted(value string) string {
	if value != "" && strings.Contains(`'"`, value[:1]) {
		value = value[1:]
	}
	if last := len(value) - 1; last >= 0 && strings.Contains(`'"`, value[last:]) {
		value = value[:last]
	}
	return value
}

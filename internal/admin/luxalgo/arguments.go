package luxalgo

import (
	"errors"
	"strings"

	"github.com/IOITI/wata/internal/pyjson"
	"github.com/IOITI/wata/internal/pytext"
	"github.com/IOITI/wata/internal/schema"
)

// outsideReference gives a reference of a schema to anything but itself (#…), if it has one.
func outsideReference(contents any) (string, bool) {
	waiting := []any{contents}
	for len(waiting) > 0 {
		found := waiting[len(waiting)-1]
		waiting = waiting[:len(waiting)-1]
		switch found := found.(type) {
		case *pyjson.Object:
			for key, value := range found.All() {
				if key == "$ref" || key == "$dynamicRef" || key == "$recursiveRef" {
					if text, is := value.(string); !is || !strings.HasPrefix(text, "#") {
						return pytext.Head(pytext.Str(value), 120), true
					}
				}
				waiting = append(waiting, value)
			}
		case []any:
			waiting = append(waiting, found...)
		}
	}
	return "", false
}

// argumentsRefusal says why the arguments do not fit the schema LuxAlgo lists for a tool, "" when they do. Nothing is
// ever fetched: a schema that refers outside itself is not followed.
func argumentsRefusal(tool string, arguments *pyjson.Object, contents any) string {
	object, is := contents.(*pyjson.Object)
	if !is {
		return tool + ": LuxAlgo lists a schema WATA does not check"
	}
	if written, err := pyjson.Marshal(object, pyjson.Style{}); err != nil || len(written) > longestParts {
		return tool + ": LuxAlgo lists a schema WATA does not check"
	}
	if outside, found := outsideReference(object); found {
		return tool + ": LuxAlgo's schema refers to " + pytext.Repr(outside) + ", outside itself: not followed"
	}
	read, err := schema.Read(object)
	if err == nil {
		err = read.Check(arguments)
	}
	var wrong *schema.Error
	var unusable *schema.Unusable
	switch {
	case err == nil:
		return ""
	case errors.As(err, &unusable):
		return tool + ": LuxAlgo's schema cannot be checked (" + unusable.Kind + ")"
	case errors.As(err, &wrong):
		return pytext.Head(tool+": "+wrong.Message, 500)
	}
	return tool + ": LuxAlgo's schema cannot be checked (Exception)"
}

package feed

import (
	"cmp"

	"github.com/IOITI/wata/internal/logging"
	"github.com/IOITI/wata/internal/postgres"
)

// The feed's lines, its state and what it says to Telegram have an error in Python's words: its kind, the name of its
// class, and its text. A time that ran out has no text.

func kindAndWords(err error) (kind, text string) {
	if postgres.Failed(err) {
		return postgres.Words(err)
	}
	return logging.Words(err)
}

func words(err error) string {
	_, text := kindAndWords(err)
	return text
}

// orKind are the words of an error, or its kind when it has none.
func orKind(err error) string {
	kind, text := kindAndWords(err)
	return cmp.Or(text, kind)
}

// said is an error with its kind, as it is kept to be read later.
func said(err error) string { return withKind(kindAndWords(err)) }

func withKind(kind, text string) string {
	if kind == "" || text == "" {
		return kind + text
	}
	return kind + ": " + text
}

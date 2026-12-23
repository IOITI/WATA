package schema

import (
	"net/netip"
	"slices"
	"strings"

	"github.com/IOITI/wata/internal/pytext"
)

// optional is a part of an address, told from one that is there and empty.
type optional struct {
	text  string
	given bool
}

// address is a URL in its parts, as Python's urllib splits one: whatever it is, it has some.
type address struct {
	scheme          string
	host            optional
	path            string
	query, fragment optional
}

var (
	// relative are the schemes whose addresses may be told from another, and hosted those that have a host.
	relative = []string{"", "ftp", "http", "gopher", "nntp", "imap", "wais", "file", "https", "shttp", "mms", "prospero", "rtsp", "rtsps", "rtspu", "sftp", "svn", "svn+ssh", "ws", "wss"}
	hosted   = []string{"", "ftp", "http", "gopher", "nntp", "telnet", "imap", "wais", "file", "mms", "https", "shttp", "snews", "prospero", "rtsp", "rtsps", "rtspu", "rsync", "svn", "svn+ssh", "sftp", "nfs", "git", "git+ssh", "ws", "wss", "itms-services"}
)

func split(text string) (address, error) {
	text = strings.TrimLeftFunc(text, func(r rune) bool { return r <= ' ' })
	text = strings.NewReplacer("\t", "", "\r", "", "\n", "").Replace(text)
	var a address
	a.path = text
	if scheme, rest, has := strings.Cut(text, ":"); has && isScheme(scheme) {
		a.scheme, a.path = strings.ToLower(scheme), rest
	}
	if rest, has := strings.CutPrefix(a.path, "//"); has {
		end := strings.IndexAny(rest, "/?#")
		if end < 0 {
			end = len(rest)
		}
		a.host, a.path = optional{rest[:end], true}, rest[end:]
		if err := checkHost(a.host.text); err != nil {
			return address{}, err
		}
	}
	a.path, a.fragment.text, a.fragment.given = strings.Cut(a.path, "#")
	a.path, a.query.text, a.query.given = strings.Cut(a.path, "?")
	return a, nil
}

func isScheme(text string) bool {
	isLetter := func(r rune) bool { return 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' }
	return text != "" && isLetter(rune(text[0])) && !strings.ContainsFunc(text, func(r rune) bool {
		return !isLetter(r) && !('0' <= r && r <= '9') && !strings.ContainsRune("+-.", r)
	})
}

// disguised are the letters that stand for others among which is one that ends a host, or splits it.
const disguised = "℀℁℅℆⁇⁈⁉⩴︓︖﹕﹖﹟﹫＃／：？＠"

func checkHost(host string) error {
	if strings.ContainsAny(host, disguised) {
		return unusable("ValueError", "netloc '%s' contains invalid characters under NFKC normalization", host)
	}
	if !strings.ContainsAny(host, "[]") {
		return nil
	}
	_, inside, opened := strings.Cut(host, "[")
	inside, after, closed := strings.Cut(inside, "]")
	before := host[strings.LastIndex(host, "@")+1:]
	if !opened || !closed || !strings.HasPrefix(before, "[") || after != "" && after[0] != ':' {
		return unusable("ValueError", "Invalid IPv6 URL")
	}
	if version, rest, has := strings.Cut(inside, "."); has && rest != "" && isFuture(version) {
		return nil
	}
	if at, err := netip.ParseAddr(inside); err != nil || at.Is4() || strings.Count(inside, "%") > 1 {
		return unusable("ValueError", "%s does not appear to be an IPv4 or IPv6 address", pytext.Repr(inside))
	}
	return nil
}

// isFuture is whether a host in brackets says a version of its own kind of address: v and a number of base 16.
func isFuture(version string) bool {
	return len(version) > 1 && strings.ContainsAny(version[:1], "vV") && strings.Trim(version[1:], "0123456789abcdefABCDEF") == ""
}

// String is the address without its parts that are empty: Python's geturl().
func (a address) String() string {
	a.host.given = a.host.text != "" || a.scheme != "" && slices.Contains(hosted, a.scheme) && (a.path == "" || a.path[0] == '/')
	a.query.given, a.fragment.given = a.query.text != "", a.fragment.text != ""
	return a.join()
}

// join is the address with every part it was given.
func (a address) join() string {
	text := a.path
	switch {
	case a.host.given:
		if text != "" && text[0] != '/' {
			text = "/" + text
		}
		text = "//" + a.host.text + text
	case strings.HasPrefix(text, "//"):
		text = "//" + text
	}
	if a.scheme != "" {
		text = a.scheme + ":" + text
	}
	if a.query.given {
		text += "?" + a.query.text
	}
	if a.fragment.given {
		text += "#" + a.fragment.text
	}
	return text
}

// joined is an address that may be told from another: Python's urljoin.
func joined(base, text string) (string, error) {
	if base == "" {
		return text, nil
	}
	if text == "" {
		return base, nil
	}
	from, err := split(base)
	if err != nil {
		return "", err
	}
	to, err := split(text)
	if err != nil {
		return "", err
	}
	if to.scheme == "" {
		to.scheme = from.scheme
	}
	if to.scheme != from.scheme || !slices.Contains(relative, to.scheme) {
		return text, nil
	}
	if to.host.text != "" { // each scheme that is relative has one
		return to.join(), nil
	}
	to.host = from.host
	if to.path != "" {
		to.path = walked(from.path, to.path)
		return to.join(), nil
	}
	to.path = from.path
	if !to.query.given {
		to.query = from.query
		if !to.fragment.given {
			to.fragment = from.fragment
		}
	}
	return to.join(), nil
}

// walked is a path followed from another, its . and .. gone.
func walked(from, path string) string {
	steps := strings.Split(path, "/")
	if path[0] != '/' {
		before := strings.Split(from, "/")
		if before[len(before)-1] != "" {
			before = before[:len(before)-1]
		}
		steps = append(before, steps...)
		last := len(steps) - 1
		for i := last - 1; i > 0; i-- {
			if steps[i] == "" {
				steps = slices.Delete(steps, i, i+1)
			}
		}
	}
	var kept []string
	for _, step := range steps {
		switch step {
		case "..":
			kept = kept[:max(len(kept)-1, 0)]
		case ".":
		default:
			kept = append(kept, step)
		}
	}
	if last := steps[len(steps)-1]; last == "." || last == ".." {
		kept = append(kept, "")
	}
	if path := strings.Join(kept, "/"); path != "" {
		return path
	}
	return "/"
}

// withoutFragment is an address and the fragment taken from it: Python's urldefrag.
func withoutFragment(text string) (string, string, error) {
	if !strings.Contains(text, "#") {
		return text, "", nil
	}
	a, err := split(text)
	if err != nil {
		return "", "", err
	}
	fragment := a.fragment.text
	a.fragment = optional{}
	return a.join(), fragment, nil
}

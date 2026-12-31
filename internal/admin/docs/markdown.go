package docs

import (
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// What this package needs to know of Markdown. The pages are the guide's own, written for it (docs/notes/guide.md): a heading
// is a line of its own, and nothing is written in HTML.

// head is what a page begins with: its title, a sentence that says what it is about, and the console's pages it explains.
type head struct {
	title, summary string
	explains       []string
	text           string
}

func headOf(written string) head {
	var h head
	title, rest, _ := strings.Cut(strings.ReplaceAll(written, "\r\n", "\n"), "\n")
	h.title = strings.TrimSpace(strings.TrimPrefix(title, "# "))
	summary, rest, _ := strings.Cut(strings.TrimLeft(rest, "\n"), "\n\n")
	h.summary = strings.Join(strings.Fields(summary), " ")
	rest = strings.TrimLeft(rest, "\n")
	if inside, is := strings.CutPrefix(rest, "<!-- pages:"); is {
		named, after, _ := strings.Cut(inside, "-->")
		for _, one := range strings.Split(named, ",") {
			h.explains = append(h.explains, strings.TrimSpace(one))
		}
		rest = strings.TrimLeft(after, "\n")
	}
	h.text = strings.TrimRight(rest, "\n") + "\n"
	return h
}

var (
	fence   = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")
	heading = regexp.MustCompile(`^(#{1,6}) +(.+)$`)
)

// kind is what a line is: words, a line of code, or the fence that a block of code begins or ends with.
type kind int

const (
	isText kind = iota
	isCode
	isFence
)

// lines gives each line of a text, and what it is.
func lines(text string, each func(line string, is kind)) {
	open := ""
	for _, line := range strings.Split(text, "\n") {
		marks := ""
		if found := fence.FindStringSubmatch(line); found != nil {
			marks = found[1]
		}
		switch {
		case open == "" && marks != "":
			open = marks
			each(line, isFence)
		case open == "":
			each(line, isText)
		case marks != "" && marks[0] == open[0] && len(marks) >= len(open) && strings.Trim(line, " "+open[:1]) == "":
			open = ""
			each(line, isFence)
		default:
			each(line, isCode)
		}
	}
}

// partsOf cuts a page's text at its headings.
func partsOf(title, text string) []*Part {
	parts, under := []*Part{{Level: 1, Title: title}}, []string{}
	end := func() {
		parts[len(parts)-1].Text = strings.Trim(strings.Join(under, "\n"), "\n")
		under = under[:0]
	}
	same := map[string]int{}
	lines(text, func(line string, is kind) {
		found := heading.FindStringSubmatch(line)
		if is != isText || found == nil {
			under = append(under, line)
			return
		}
		end()
		said := unmarked(found[2])
		anchor := Anchor(said)
		before := same[anchor]
		if same[anchor]++; before > 0 {
			anchor += "-" + strconv.Itoa(before)
		}
		parts = append(parts, &Part{Level: len(found[1]), Title: said, Anchor: anchor})
	})
	end()
	return parts
}

// Anchor is the end of the address of a heading, as GitHub makes it of its words.
func Anchor(words string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == ' ':
			return '-'
		case r == '-', unicode.In(r, unicode.L, unicode.M, unicode.Nd, unicode.Pc):
			return unicode.ToLower(r)
		}
		return -1
	}, strings.TrimSpace(words))
}

// masked is a line whose code is out of sight, each byte at its place: what stands between backquotes, and they.
func masked(line string) string {
	var made strings.Builder
	for line != "" {
		from := strings.IndexByte(line, '`')
		if from < 0 {
			break
		}
		marks := len(line[from:]) - len(strings.TrimLeft(line[from:], "`"))
		length := closing(line[from+marks:], marks)
		if length < 0 {
			break
		}
		made.WriteString(line[:from])
		made.WriteString(strings.Repeat("\x00", marks+length))
		line = line[from+marks+length:]
	}
	made.WriteString(line)
	return made.String()
}

// closing is where the code that some backquotes open ends, its own backquotes with it: as many of them, no more and no less.
func closing(text string, marks int) int {
	for at := 0; at < len(text); {
		if text[at] != '`' {
			at++
			continue
		}
		from := at
		for at < len(text) && text[at] == '`' {
			at++
		}
		if at-from == marks {
			return at
		}
	}
	return -1
}

// link is a link or a picture: its words, where it leads, and the caption of a picture.
var link = regexp.MustCompile(`(!?)\[([^\[\]]*)\]\(([^()\s]+)(?: "([^"]*)")?\)`)

type linkTo struct {
	picture            bool
	words, to, caption string
	whole              string
}

// linked is a text whose links and pictures are changed, but for what its code shows.
func linked(text string, change func(linkTo) string) string {
	var changed []string
	lines(text, func(line string, is kind) {
		if is == isText {
			var made strings.Builder
			after := 0
			for _, at := range link.FindAllStringSubmatchIndex(masked(line), -1) {
				one := linkTo{picture: at[2] < at[3], words: line[at[4]:at[5]], to: line[at[6]:at[7]], whole: line[at[0]:at[1]]}
				if at[8] >= 0 {
					one.caption = line[at[8]:at[9]]
				}
				made.WriteString(line[after:at[0]])
				made.WriteString(change(one))
				after = at[1]
			}
			line = made.String() + line[after:]
		}
		changed = append(changed, line)
	})
	return strings.Join(changed, "\n")
}

// led is a link or a picture of a page as the console's.
func (g *Guide) led(page *Page, one linkTo) string {
	if one.picture {
		shown := g.pictures[path.Join(page.Section, one.to)]
		if shown == nil {
			g.wrong("%s shows %s, which is not there", page.ID(), one.to)
			return one.whole
		}
		shown.shown = true
		caption := ""
		if one.caption != "" {
			caption = ` "` + one.caption + `"`
		}
		return "![" + one.words + "](" + shown.Address + caption + ")"
	}
	address, there := g.leads(page, one.to)
	if !there {
		g.wrong("%s links to %s, which is not there", page.ID(), one.to)
	}
	return "[" + one.words + "](" + address + ")"
}

// leads is the console's address of what a page links to: a page of the guide, a part of one, or a site.
func (g *Guide) leads(page *Page, to string) (address string, there bool) {
	if strings.HasPrefix(to, "https://") {
		return to, true
	}
	file, anchor, _ := strings.Cut(to, "#")
	other := page
	if file != "" {
		file = path.Join(page.Section, file)
		if file == contents {
			return "/docs", anchor == ""
		}
		name, is := strings.CutSuffix(file, ".md")
		section, name, _ := strings.Cut(name, "/")
		found, err := g.Page(section, name)
		if !is || err != nil {
			return to, false
		}
		other = found
	}
	if anchor == "" {
		return other.Address(""), file != ""
	}
	if other.Under(anchor) == nil {
		return other.Address(""), false
	}
	return other.Address(anchor), true
}

var (
	ruled   = regexp.MustCompile(`^\|[\s:|-]+\|$`)
	bullet  = regexp.MustCompile(`^(?:[-*+]|\d+\.)\s+`)
	callout = regexp.MustCompile(`^\[![A-Z]+\]$`)
)

// plain is a text without its marks, on one line: what a search looks in, and what it shows.
func plain(text string) string {
	var said []string
	lines(text, func(line string, is kind) {
		switch is {
		case isFence:
			return
		case isCode:
			said = append(said, line)
			return
		}
		line = strings.TrimSpace(line)
		for strings.HasPrefix(line, ">") {
			line = strings.TrimSpace(line[1:])
		}
		if ruled.MatchString(line) || callout.MatchString(line) {
			return
		}
		line = bullet.ReplaceAllString(line, "")
		if row, is := strings.CutPrefix(line, "|"); is {
			var cells []string
			for _, cell := range strings.Split(strings.TrimSuffix(row, "|"), "|") {
				if cell = strings.TrimSpace(cell); cell != "" {
					cells = append(cells, cell)
				}
			}
			line = strings.Join(cells, " · ")
		}
		said = append(said, unmarked(line))
	})
	return strings.Join(strings.Fields(strings.Join(said, " ")), " ")
}

// unmarked is a line of words without its marks: those of its links, its asterisks, its backquotes. What stands between
// backquotes is left as it is.
func unmarked(line string) string {
	line = linked(line, func(one linkTo) string { return one.words })
	hidden := masked(line)
	made := make([]byte, 0, len(line))
	for i := 0; i < len(line); i++ {
		switch {
		case hidden[i] == 0:
			if line[i] != '`' {
				made = append(made, line[i])
			}
		case line[i] == '\\' && i+1 < len(line) && strings.IndexByte("\\`*_{}[]()#+-.!|<>~", line[i+1]) >= 0:
			i++
			made = append(made, line[i])
		case line[i] != '*':
			made = append(made, line[i])
		}
	}
	return string(made)
}

package docs

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io/fs"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// Where the pictures are, in the guide's folder, and what their dark twin's name ends with.
const (
	pictures = "pictures"
	dark     = "-dark"
)

// Picture is one that the pages show.
type Picture struct {
	Name          string // "trailing-stop.svg"
	Type          string
	Content       []byte
	Address       string // in the console, with what tells this version of it from another: a browser may keep it
	Width, Height int    // as it is shown at most
	Dark          *Picture

	shown bool
}

// Picture is one of the guide's, nil for none of that name.
func (g *Guide) Picture(name string) *Picture { return g.pictures[path.Join(pictures, name)] }

// Pictures are those of a page, by their addresses.
func (g *Guide) Pictures(page *Page) []*Picture {
	var found []*Picture
	for _, one := range link.FindAllStringSubmatch(page.Text, -1) {
		if one[1] == "" {
			continue
		}
		address, _, _ := strings.Cut(one[3], "?")
		if shown := g.Picture(path.Base(address)); shown != nil {
			found = append(found, shown)
		}
	}
	return found
}

func (g *Guide) takePictures(files fs.FS) {
	there, err := fs.ReadDir(files, pictures)
	if err != nil {
		g.wrong("%v", err)
		return
	}
	for _, one := range there {
		content, err := fs.ReadFile(files, path.Join(pictures, one.Name()))
		if err != nil {
			g.wrong("%v", err)
			continue
		}
		made := &Picture{Name: one.Name(), Content: content}
		switch path.Ext(made.Name) {
		case ".webp":
			// Taken at twice the size it is shown at.
			made.Type = "image/webp"
			made.Width, made.Height = webpSize(content)
			made.Width, made.Height = made.Width/2, made.Height/2
		case ".svg":
			made.Type = "image/svg+xml"
			made.Width, made.Height = svgSize(content)
		}
		if made.Width == 0 || made.Height == 0 {
			g.wrong("%s/%s is no picture that the guide can show: a WebP, or an SVG that says its size", pictures, made.Name)
			continue
		}
		sum := sha256.Sum256(content)
		made.Address = "/api/docs/" + pictures + "/" + made.Name + "?v=" + hex.EncodeToString(sum[:])[:12]
		g.pictures[path.Join(pictures, made.Name)] = made
	}
	for _, one := range g.pictures {
		name := strings.TrimSuffix(one.Name, path.Ext(one.Name))
		one.Dark = g.pictures[path.Join(pictures, name+dark+path.Ext(one.Name))]
	}
}

// webpSize is the size of a WebP, read in its first bytes: 0, 0 for what is none.
func webpSize(data []byte) (width, height int) {
	if len(data) < 30 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return 0, 0
	}
	const side = 1<<14 - 1 // the bits of a side
	switch string(data[12:16]) {
	case "VP8 ":
		return int(binary.LittleEndian.Uint16(data[26:]) & side), int(binary.LittleEndian.Uint16(data[28:]) & side)
	case "VP8L":
		bits := binary.LittleEndian.Uint32(data[21:])
		return int(bits&side) + 1, int(bits>>14&side) + 1
	case "VP8X":
		return int(binary.LittleEndian.Uint32(data[23:])>>8) + 1, int(binary.LittleEndian.Uint32(data[26:])>>8) + 1
	}
	return 0, 0
}

var sized = regexp.MustCompile(`^<svg [^>]*\bwidth="(\d{1,5})" height="(\d{1,5})"`)

// svgSize is the size that an SVG says in its first tag.
func svgSize(data []byte) (width, height int) {
	found := sized.FindSubmatch(data)
	if found == nil {
		return 0, 0
	}
	width, _ = strconv.Atoi(string(found[1]))
	height, _ = strconv.Atoi(string(found[2]))
	return width, height
}

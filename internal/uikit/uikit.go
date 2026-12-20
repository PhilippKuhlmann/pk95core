// Package uikit writes the PK95 UI kit (ui-kit/README.md): the design of Core for the standalone interfaces of the
// apps. "npm run ui-kit" builds ui-kit/dist/pk95.css and pk95.js with Vite, then tools/uikit adds what Vite does
// not make:
//
//   - dist/fonts, the Space Grotesk files, and their @font-face rules at the end of pk95.css (Vite would inline
//     them as base64 in a library build)
//   - dist/theme.js, the light/dark switch for <head>
//   - dist/icons.svg (a sprite) and dist/icons.json
//   - dist/logos, Core's logo and the logos of the apps
//   - dist/plans, the drawings of the login pages in light and dark
//   - templates/*.html, drawn with Core's own components (internal/ui/kit.templ), so the markup of the apps is the
//     markup of Core
package uikit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/ui"
)

const fontMarker = "/* PK95 UI kit: fonts */"

// Write makes the kit in out from the repository in root.
func Write(root, out string) error {
	dist := filepath.Join(out, "dist")
	for _, dir := range []string{dist + "/fonts", dist + "/logos", dist + "/plans", out + "/templates"} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}

	copies := map[string]string{root + "/ui-kit/src/theme.js": dist + "/theme.js", root + "/public/img/logo.svg": dist + "/logos/core.svg"}
	for pattern, dir := range map[string]string{"/public/fonts/*.woff2": "/fonts/", "/public/img/apps/*.svg": "/logos/"} {
		files, err := filepath.Glob(root + pattern)
		if err != nil || len(files) == 0 {
			return errors.Join(err, fmt.Errorf("%s: nichts gefunden", pattern))
		}
		for _, f := range files {
			copies[f] = dist + dir + filepath.Base(f)
		}
	}
	files := map[string][]byte{}
	for from, to := range copies {
		b, err := os.ReadFile(from)
		if err != nil {
			return err
		}
		files[to] = b
	}

	css, err := os.ReadFile(dist + "/pk95.css")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err == nil && !bytes.Contains(css, []byte(fontMarker)) {
		fonts, err := os.ReadFile(root + "/ui-kit/src/fonts.css")
		if err != nil {
			return err
		}
		files[dist+"/pk95.css"] = slices.Concat(css, []byte("\n"+fontMarker+"\n"), fonts)
	}

	files[dist+"/icons.json"], files[dist+"/icons.svg"] = icons()
	plans, err := Plans(root)
	if err != nil {
		return err
	}
	for name, svg := range plans {
		files[dist+"/plans/"+name] = svg
	}
	templates, err := Templates()
	if err != nil {
		return err
	}
	for name, html := range templates {
		files[out+"/templates/"+name] = html
	}
	for to, b := range files {
		if err := os.WriteFile(to, b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// icons are the paths as JSON and as a sprite. Use: <svg class="h-5 w-5" fill="none" stroke="currentColor"
// stroke-width="1.5" aria-hidden="true"><use href="/ui/icons.svg#cog"/></svg>
func icons() (list, sprite []byte) {
	all := ui.Icons()
	list, _ = json.MarshalIndent(all, "", "    ") // sorted by name
	var b bytes.Buffer
	b.WriteString("<svg xmlns=\"http://www.w3.org/2000/svg\">\n")
	for _, name := range slices.Sorted(maps.Keys(all)) {
		fmt.Fprintf(&b, "  <symbol id=%q viewBox=\"0 0 24 24\"><path stroke-linecap=\"round\" stroke-linejoin=\"round\" d=%q/></symbol>\n", name, all[name])
	}
	b.WriteString("</svg>\n")
	return append(list, '\n'), b.Bytes()
}

// palettes are the colors of the drawings: ending of the file, then the variables of plan.css.
var palettes = map[string]string{
	"":      "--bg:#f1f6fc;--f:#e3eefa;--l:#9ec2e7;--m:#4d82cd;--t:#305392;--d:#3967b3;--p:#1f73d6;--hi:#1f73d6;--w:#b45f06",
	"-dark": "--bg:#111827;--f:#16294a;--l:#28558f;--m:#3d7fcf;--t:#8ab8ec;--d:#5f94d6;--p:#59b0ff;--hi:#3391f0;--w:#f0a13a",
}

var (
	cssComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	spaces     = regexp.MustCompile(`\s+`)
)

// Plans are the drawings of the login pages, light (time.svg) and dark (time-dark.svg). Each file carries its own
// styles and colors: it is shown as <img>, which needs no exception in the content security policy of the app.
func Plans(root string) (map[string][]byte, error) {
	css, err := os.ReadFile(root + "/ui-kit/src/plans/plan.css")
	if err != nil {
		return nil, err
	}
	css = bytes.TrimSpace(spaces.ReplaceAll(cssComment.ReplaceAll(css, nil), []byte(" ")))
	sources, err := filepath.Glob(root + "/ui-kit/src/plans/*.svg")
	if err != nil {
		return nil, err
	}
	plans := map[string][]byte{}
	for _, source := range sources {
		svg, err := os.ReadFile(source)
		if err != nil {
			return nil, err
		}
		for ending, colors := range palettes {
			plans[strings.TrimSuffix(filepath.Base(source), ".svg")+ending+".svg"] =
				bytes.ReplaceAll(svg, []byte("/* PK95:STYLES */"), []byte("svg{"+colors+"} "+string(css)))
		}
	}
	return plans, nil
}

// liveAttribute belongs to Core's live pages; a standalone interface has no use for it.
var liveAttribute = regexp.MustCompile(`\s+wire:[\w.:-]+(="[^"]*")?`)

// Templates are the pages as static HTML by file name.
func Templates() (map[string][]byte, error) {
	out := map[string][]byte{}
	for name, page := range ui.Kit() {
		html, err := render(page)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out[name] = html
	}
	return out, nil
}

func render(page templ.Component) ([]byte, error) {
	var b bytes.Buffer
	if err := page.Render(context.Background(), &b); err != nil {
		return nil, err
	}
	return indent(liveAttribute.ReplaceAllString(b.String(), "")), nil
}

// inline elements stay in the line of their text; a line break there would be a space on the page.
var inline = map[string]bool{"a": true, "button": true, "label": true, "span": true, "strong": true, "title": true,
	"textarea": true, "svg": true, "path": true, "img": true, "input": true}

// void elements have no end.
var void = map[string]bool{"img": true, "input": true, "link": true, "meta": true}

// onlyText is an element with nothing but a text in it: one line.
var onlyText = regexp.MustCompile(`(<[a-z0-9]+(?: (?:"[^"]*"|[^">])*)?>)\n\s+([^<\n]+)\n\s+(</)`)

var tag = regexp.MustCompile(`(?s)<!--.*?-->|<(/?)([a-zA-Z0-9!]+)(?:"[^"]*"|[^">])*>`)

// indent writes the markup as people read it: templ writes a page in one line. A line breaks only where the page
// has a space already or next to an element that stands for itself, so nothing looks different.
func indent(html string) []byte {
	var b strings.Builder
	depth, gap := 0, true // gap: a line may break here
	line := func() {
		if b.Len() > 0 {
			b.WriteString("\n" + strings.Repeat("    ", depth))
		}
	}
	text := func(s string) {
		words := strings.Join(strings.Fields(s), " ")
		if words == "" {
			gap = gap || s != ""
			return
		}
		if gap || strings.TrimLeft(s, " \t\r\n") != s {
			line()
		}
		b.WriteString(words)
		gap = strings.TrimRight(s, " \t\r\n") != s
	}
	at := 0
	for _, m := range tag.FindAllStringSubmatchIndex(html, -1) {
		text(html[at:m[0]])
		at = m[1]
		whole := html[m[0]:m[1]]
		if m[4] < 0 { // a comment
			line()
			b.WriteString(whole)
			gap = true
			continue
		}
		name, end := strings.ToLower(html[m[4]:m[5]]), m[3] > m[2]
		own := !inline[name]
		if end {
			depth--
		}
		if gap || own && !(end && strings.HasSuffix(b.String(), ">") && emptyElement(b.String(), name)) {
			if !(end && emptyElement(b.String(), name)) {
				line()
			}
		}
		b.WriteString(whole)
		if !end && !void[name] && name != "!doctype" && !strings.HasSuffix(whole, "/>") {
			depth++
		}
		gap = own
	}
	text(html[at:])
	return []byte(onlyText.ReplaceAllString(strings.TrimSpace(b.String()), "$1$2$3") + "\n")
}

// emptyElement: the last thing written is the start of this very element.
func emptyElement(written, name string) bool {
	i := strings.LastIndexByte(written, '<')
	return i >= 0 && strings.HasSuffix(written, ">") && regexp.MustCompile(`(?s)^<`+regexp.QuoteMeta(name)+`[\s>]`).MatchString(written[i:])
}

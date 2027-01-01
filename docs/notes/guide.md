---
paths:
  - "docs/guide/**"
  - "internal/admin/docs/**"
  - "internal/admin/endpoint/tools/docs.go"
  - "conformance/admin/test_docs.py"
  - "admin_ui/src/features/docs/**"
  - "admin_ui/dev/pictures.mjs"
---

# WATA's guide

The documentation for who installs and uses WATA. These notes are for who changes the code; the guide says none of what is
only theirs.

## One text, four readers

`docs/guide/<section>/<page>.md` is written once and read in four places:

- **GitHub** shows the files as they are: relative links, `> [!WARNING]`, pictures.
- **The console**, under Documentation (`/docs`, `/docs/<section>/<page>`, `admin_ui/src/features/docs/`): `docs/guide/embed.go`
  puts the files in `wata-admin`, `internal/admin/docs` reads them once and serves them (`/api/docs…`). A change of the guide
  reaches the server with a release, and recreates `admin1` alone.
- **The AI agent and Claude**, through `docs_search` and `docs_read` (`internal/admin/endpoint/tools/docs.go`): they read and
  cite it, nothing writes it.
- **The website** (`IOITI/wata-docs`) takes the files from `main` when it is built.

`docs/guide/README.md` is the contents, and the one place that gives the order: a `##` a section, then
`- [Title](section/page.md): summary`, title and summary as the page has them.

## How a page is written

- It begins with `# Title`, then its summary (one sentence, 130 characters at most), then
  `<!-- pages: /exits, /config/exits -->`: the console's pages it explains, which their "Documentation" button opens. No YAML
  before the title: GitHub draws it as a table. A `*` stands for one step of an address: `/backtests/*` is a run's own page.
- What to do first, then why. Short sentences, a term explained where it first comes, the words of the console in **bold** as the
  console writes them. Headings are `##` and `###`.
- **How WATA is now**: what a version changed is the CHANGELOG's. No figure of the real account (`security.md`).
- Plain Markdown: no HTML, no task list, no line break by two spaces, a link on one line. The console draws it with ioiti-ui's
  `Markdown`, which reads what GitHub reads of these.
- A link leads to a page of the guide, by its file, or to a site. A page of the console is named, and the guide's page about it linked.
- **A picture** is in `docs/guide/pictures/`: `x.webp`, at twice the size it is shown at, and `x-dark.webp`, its dark twin. Both are taken
  by `admin_ui/dev/pictures.mjs` from the made-up console, never by hand nor from a real one: a line of `PICTURES` says the page and what
  of it is taken. A diagram is an SVG in the colours of `inTheDark` (`internal/admin/docs/guide_test.go`), its twin written by the test.
  GitHub shows the light one.
- **The pages of the settings (`reference/settings-*.md`) are never written by hand**: `internal/admin/docs/settings_test.go` makes them
  from the catalog and from `etc/config_example.json`, and says which groups each holds (`settingsPages`). So the catalog's words are read
  outside the console too: none says "this page". `reference/claude-tools.md` is by hand, a line for each tool of `tools.json`, which says
  of those that write that they do.
- What explains a thing is found before a list that names it: a page of settings or of tools weighs less in the search (`ofAList`).

## What the tests hold

`internal/admin/docs/guide_test.go`: every page is in the contents, every link, heading and picture is there, the rules above, that the
commands, variables and settings a page names exist, and that the lists of the settings and of Claude's tools are whole; and questions as
an operator asks them, each of which finds its part among the first three (`TestTheGuideAnswersWhatOneAsks`: a page written brings its
own). `internal/admin/endpoint/tools/docs_test.go`: a page is read in one call (28,000 characters).
`internal/architecture/documents_test.go`: the files it names exist. `admin_ui/src/features/docs/docs.test.ts`: every page of the menu and
every group of settings has its page of the guide.

```bash
go test ./internal/admin/docs/               # the guide holds together
WATA_KEEP=1 go test ./internal/admin/docs/   # writes the settings' pages and the dark twins of the diagrams anew
# In admin_ui/, beside `npm run dev:api`, with this machine's Chrome
npm run pictures -- exits-settings           # takes a picture anew, or all of them when none is named
```

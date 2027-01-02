---
paths:
  - "docs/guide/**"
  - "internal/admin/docs/**"
  - "internal/admin/endpoint/tools/docs.go"
  - "conformance/admin/test_docs.py"
  - "admin_ui/src/features/docs/**"
  - "admin_ui/dev/pictures.mjs"
  - "admin_ui/dev/fake_clock.py"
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
- **The website** (`IOITI/wata-docs`) takes the files from `main` when it is built, every night. It reads two files at the root with
  them: its home page shows the table under **Find your way** of `README.md`, and its page "What's new" the title, the date and the first
  paragraph of the last ten releases of `CHANGELOG.md`. So a heading `## v1.2.3 - Title`, its `**Release date:** 2027-01-02` and a first
  paragraph that says what changes for who uses WATA are its form.

`docs/guide/README.md` is the contents, and the one place that gives the order: a `##` a section, then
`- [Title](section/page.md): summary`, title and summary as the page has them.

## How a page is written

- It begins with `# Title`, then its summary (one sentence, 130 characters at most), then
  `<!-- pages: /exits, /config/exits -->`: the console's pages it explains, which their "Documentation" button opens. No YAML
  before the title: GitHub draws it as a table. A `*` stands for one step of an address: `/backtests/*` is a run's own page.
- What to do first, then why. Short sentences, a term explained where it first comes, the words of the console in **bold** as the
  console writes them. Headings are `##` and `###`. A percentage takes no space and an amount has its sign first ("95%", "€5"; tested), as
  on the console's pages.
- **How WATA is now**: what a version changed is the CHANGELOG's. No figure of the real account (`security.md`).
- Plain Markdown: no HTML, no task list, no line break by two spaces, a link on one line. The console draws it with ioiti-ui's
  `Markdown`, which reads what GitHub reads of these.
- A link leads to a page of the guide, by its file, or to a site. A page of the console is named, and the guide's page about it linked.
- **A picture** is in `docs/guide/pictures/`: `x.webp`, at twice the size it is shown at, and `x-dark.webp`, its dark twin. Both are taken
  by `admin_ui/dev/pictures.mjs` from the made-up console, never by hand nor from a real one: a line of `PICTURES` says the page, what of it
  is taken, and what is done on it first. What the page shows and the made-up WATA does not start with (a backtest, a conversation with the
  agent) is asked of the console by the script. The made-up WATA is then on a day of its own, 17 December 2026 at 16:42 in Paris
  (`FAKE_PICTURES=1`, `dev/fake_clock.py`): the same figures each time, nothing to look into, and an index that goes as a market does, its
  walk's seed chosen for a day worth showing (`SEED` of `dev/fake_prices.py`). Its figures are in the texts beside the pictures: read them
  again once a picture is taken anew. The README and the website show the same pictures. GitHub shows the light one in a page of the guide.
- **A diagram** is an SVG in the colours of `inTheDark` (`internal/admin/docs/guide_test.go`), its dark twin written by the test.
- **The pages of the settings (`reference/settings-*.md`) are never written by hand**: `internal/admin/docs/settings_test.go` makes them
  from the catalog and from `etc/config_example.json`, and says which groups each holds (`settingsPages`). So the catalog's words are read
  outside the console too: none says "this page". `reference/claude-tools.md` is by hand, a line for each tool of `tools.json`, which says
  of those that write that they do.
- What explains a thing is found before a list that names it: a page of settings or of tools weighs less in the search (`ofAList`).
- **The frequent questions** (`start/faq.md`) are what no page's title answers: a few sentences each, and the page that says more. They
  weigh as a list too (`Page.Lists`), or their headings, which are questions, would come before the pages they lead to. What outgrows a
  few sentences goes to a page, and the question keeps its link.
- **The walkthrough** (`start/first-strategy.md`) follows one strategy, the run and the rule in shadow of the pictures (`RUN` of
  `pictures.mjs`, `seed_rule` of `dev/fake_ta.py`): an EMA cross 20/50 on 3 minutes. Its five slow lengths were swept on that run in the
  made-up console, and no picture shows them: ask the sweep again once the run's figures have moved.
- **The search is written twice**: `internal/admin/docs/search.go` for the console, the agent and Claude, `src/search.ts` of `wata-docs` for the
  website, which has no server. A word, a weight or a rule changed in one is changed in the other.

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
# In admin_ui/, with this machine's Chrome
npm run dev:pictures                         # the made-up WATA on the pictures' day, left running
npm run pictures -- exits-settings           # beside it: takes a picture anew, or all of them when none is named
```

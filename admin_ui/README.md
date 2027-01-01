# The console's pages

React 19, TypeScript, Vite, Tailwind CSS 4, TanStack Query, React Router, and [ioiti-ui](https://github.com/IOITI/ioiti-ui),
IOITI's design system. `npm run build` puts them in `../src/admin/static/`, from where `wata-admin` serves them (in Go,
`../internal/admin`). Nothing is built on the server.

What the console does is told in [WATA's guide](../docs/guide/README.md). This file is for who changes its pages.

## Work on it

It needs Node.js, in the version of `.nvmrc` (`nvm use`).

```bash
npm ci
npm run dev:api     # the console as the server runs it, over a made-up WATA, on 127.0.0.1:8082
npm run dev         # in another terminal: Vite's server, which passes /api on to the one above
```

`npm run dev:api` (`dev/console.py`) needs Go, the Python libraries of `requirements.txt` and a PostgreSQL:
`pip install pgserver` gives one that it makes and throws away, or `WATA_TEST_POSTGRES_DSN` names one. It prints the password
to sign in with. It builds the console from this checkout, so a change of the Go is seen once it is started again.

Everything around that console is made up on this machine: nothing reaches Saxo, Telegram, Capital.com or Anthropic.

- **What WATA's services would have left** is written by `dev/made_up.py`: trades, orders, signals, prices, a week of the TA
  engine's work. It goes on while the console runs: quotes, live values, a sale asked from the pages.
- **The backtests are real ones**, made by the real program and its Pine runner (`npm run build:runner` builds it) on those
  prices. Their runs stay in `../var/lib/backtests`.
- **Dukascopy is the real one.** What is downloaded from it stays in `../var/lib/price_history`.

What there is to see depends on how it is started: `FAKE_AI=1` for the AI agent, `FAKE_MCP=1` for Claude's endpoint,
`FAKE_EVENING=1` for a market that has closed. The head of `dev/console.py` lists them all.

```bash
FAKE_AI=1 FAKE_MCP=1 npm run dev:api
```

### The guide's pictures

They are taken from that made-up WATA, on a day of its own, with this machine's Chrome:

```bash
npm run dev:pictures                 # the made-up WATA on the pictures' day
npm run pictures                     # in another terminal: all of them
npm run pictures -- dashboard        # or those you name
```

Take them again when a page they show has changed. [docs/notes/guide.md](../docs/notes/guide.md) says how one is added.

## Check a change

```bash
npm run lint && npm run guide && npm run doctor && npm run typecheck
npm test
npm run build
```

`npm run guide` holds `docs/notes/ioiti-ui.md` to the ioiti-ui that is installed. `npm run doctor` refuses what a page writes by
hand when ioiti-ui has it.

## Where things are

| Path | What it holds |
| --- | --- |
| `src/features/<page>/` | One folder a page |
| `src/components/` | The shell and its menu, the logo, the confirmation of what acts on the account, the charts |
| `src/lib/` | The API's client and its types, the labels, how an error is said |
| `src/features/ta/engine/` | What runs Pine scripts, shared by the pages and by the server's runner |
| `src/brand/`, `public/` | The logo and the icons, copied from `../docs/brand/`, and the third parties' notices |
| `src/test/` | What the tests share, such as the stand-ins for the charts, the logo and the system's theme |
| `vite/` | What is changed of PineTS and Vela when they are built |
| `dev/` | The made-up WATA, and the guide's pictures |

## Before you change a page

| To change | Read |
| --- | --- |
| A page, the shell, the menu, the look | [docs/notes/admin-ui.md](../docs/notes/admin-ui.md) |
| What a page is made of | [docs/notes/ioiti-ui.md](../docs/notes/ioiti-ui.md): which component for what |
| The Indicators, the editor, the Charts | [docs/notes/pine-scripts.md](../docs/notes/pine-scripts.md) |
| A setting | [docs/notes/config.md](../docs/notes/config.md) |
| What a page explains, or a page added | [docs/notes/guide.md](../docs/notes/guide.md): its page of the guide changes with it |

- **A component is changed in ioiti-ui**, with its test, released there as a tag, then installed here
  (`npm install github:IOITI/ioiti-ui#v<version>`). It is never copied here.
- **A page loads nothing from another site**, LuxAlgo's own pictures apart, and runs no script written inside it: the headers
  of `../internal/admin/headers.go` refuse both. Fonts, icons and scripts are files of the build.

## The libraries it ships

| Library | Version | Licence |
| --- | --- | --- |
| `pinets` | 0.13.1 | AGPL-3.0-only |
| `@luxalgo/vela-pinets` | 0.3.4 | AGPL-3.0-only |
| `@luxalgo/vela` | 0.10.8 | Apache-2.0, with a NOTICE to keep |
| `@luxalgo/vela-ui` | 0.4.2 | Apache-2.0, with the same NOTICE |
| `lightweight-charts` | 5.2.1 | Apache-2.0, with a notice and a link where its charts are shown: ioiti-ui's `CandlestickChart` draws both |
| `@codemirror/*`, `pinescript-v6-validator`, EasyUI's components in ioiti-ui | | MIT |

`public/third-party-notices.txt` carries their notices and ships with the console. The System page links to it, and to this
repository, which is the source that the AGPL asks to offer. LuxAlgo's packages are pinned exactly: what WATA changes of them
as they are built stops the build when it no longer finds its place.

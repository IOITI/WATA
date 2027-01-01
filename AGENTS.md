# WATA — AGENTS.md

## Project

Automated trading assistant for Saxo Bank Knock-out warrants (Turbos). Go 1.27.5: one program per service, in Docker.

The backend is `cmd/` and `internal/`, what every container of the server runs since 24 December 2026, and all that its image holds
since v1.2.0. **New work is written there, and there alone**: calendars, tables, lists of settings and texts included. The Python it was
ported from stays in `src/`, where nothing tests it any more (`go.md`): never changed, but at the operator's word. Tables, files, messages
and settings keep a format that the release before reads: a rollback puts it back on them.

## Service map

| Role               | Program (`cmd/`), package (`internal/`) | Communicates via                          |
|--------------------|-----------------------------|-------------------------------------------|
| `web_server`       | `wata-web-server`, `webserver` | HTTP on `:80`, query-param token auth  |
| `trader`           | `wata-trader`, `trader`     | HTTP-polls web_server `/latest-signals`; hands what it could not sell to `trading-ops` |
| `position_monitor` | `wata-position-monitor`, `monitor` | Saxo WebSocket streaming + `trading-ops`; the index's quotes from `wata.prices` while `index_between_quotes` |
| `scheduler`        | `wata-scheduler`, `scheduler` | Publishes to `trading-ops` / web_server   |
| `telegram`         | `wata-telegram`, `notifier` | Consumes `telegram` queue; answers the bot's read-only commands (`reporting.telegram_commands`) |
| `watchlist_manager`| `wata-watchlist-manager`, `watchlist` | REST API on `:8081`                       |
| `admin`            | `wata-admin`, `admin`       | HTTP on `:8082`, cookie session; serves the React UI built from `admin_ui/`; its AI agent calls the Claude API; LuxAlgo's MCP tools while `admin.luxalgo_enabled`. Starts `wata-backtest`, `wata-study`, `wata-turbo-model` and `wata-dukascopy` |
| `price_recorder`   | `wata-price-recorder`, `recorder` | Own Saxo stream; writes PostgreSQL only. Nothing calls it |
| `capital_feed`     | `wata-capital-feed`, `feed` | Own Capital.com stream; writes PostgreSQL, publishes live prices to RabbitMQ `wata.prices`. Nothing calls it |
| `ta_engine`        | `wata-ta-engine`, `engine`  | Reads the Capital.com feed's tables; runs the signal rules' Pine scripts in a confined Node child; POSTs live rules' signals to web_server `/internal/signal` (Bearer). Nothing calls it |
| `service_control`  | `wata-service-control`, `control` | HTTP on `:8090` of `control-net`, which only the admin joins (Bearer, a compose secret); holds Docker's socket to restart WATA's own containers |

Each service runs as a Docker container, whose command in the compose file is its program. Between them: RabbitMQ (the queues
`trading-ops` and `telegram_channel`, the topic exchange `wata.prices`) and PostgreSQL 16. Traefik stands in front. The configuration is
one JSON file (`WATA_CONFIG_PATH`), validated strictly by `internal/config`.

## The notes: read yours before you plan

What WATA does, why, and what was measured is in `docs/notes/`, one note a topic. This file holds only what every session needs.

Each note says in its first lines which files it is about (`paths`). Claude Code loads it by itself once one of them is opened, alone, with
Read, `cat`, `head`, `tail`, `sed -n` or `grep` (`.claude/rules/notes` leads there). A search over many files, a pipe or an edit with
`sed -i` loads nothing, and a plan is often made before any file is opened: **read the notes of your topic first.**

| Note | What is in it |
|------|---------------|
| `docs/notes/go.md` | Writing and testing the Go: its layout, numbers and texts as Python writes them, goroutines, faults, tables, the tests from outside, what is left of the Python |
| `docs/notes/trading.md` | From a signal to an order: the web server, the trader's checks, guards and breakers, the order's size, refusals, the rehearsal between signals |
| `docs/notes/market-hours.md` | Trading hours and their clock, holidays, US releases, the Market calendar page |
| `docs/notes/positions.md` | The position monitor: Saxo's stream, when a position is sold, exits on the index between quotes, a sale followed to its end, Saxo's limits |
| `docs/notes/orders.md` | What is kept of each order, request and signal; the Positions, Orders and signal pages; the execution ledger |
| `docs/notes/signal-rules.md` | A signal rule's life: whether its script can be one, readiness, going live, protections, live beside paper and backtest, Edge Watch |
| `docs/notes/ta-engine.md` | The engine that runs the rules' scripts, its confined runner, bars of any length, the Engine monitor |
| `docs/notes/pine-scripts.md` | The scripts' files and pages, PineTS and Vela as WATA patches them |
| `docs/notes/backtests.md` | How a run is made: the simulator, its prices and fills, signals, settings, kinds of days, sweeps, measured orders |
| `docs/notes/runs.md` | The runs on the admin: the Backtests pages, remakes, configurations and their nightly run, a run applied to WATA, paper trading |
| `docs/notes/research.md` | Experiments and their journal, forward checks, the trade autopsy, the research queue and autopilot |
| `docs/notes/market-days.md` | Market days: the types of sessions, how each backtest did on them, the day map |
| `docs/notes/prices.md` | The price recorder, the Capital.com feed, Dukascopy, the Data section, the research export and the lab |
| `docs/notes/console.md` | What the admin may write, its health, its live events |
| `docs/notes/config.md` | `config.json`: what a new setting needs, its catalog, its editor |
| `docs/notes/admin-ui.md` | The admin's pages: the design, the shell, how a page behaves, the console over a made-up WATA |
| `docs/notes/ioiti-ui.md` | ioiti-ui's own guide: which component for what, the rules of the design |
| `docs/notes/ai-agent.md` | The admin's AI agent: what it reads, proposes, remembers, and starts by itself |
| `docs/notes/mcp.md` | Claude's MCP endpoint, its tools, research tasks worked from outside, the Claude Desktop skill |
| `docs/notes/guide.md` | The guide (`docs/guide/`), read on GitHub, in the console, by the AI agent and Claude, and on the website: how a page is written |
| `docs/notes/luxalgo.md` | LuxAlgo's public tools in the admin: the Library, the sign-in, the funded challenges |
| `docs/notes/security.md` | The doors, what comes from outside, what no log line nor answer may hold, root on the host |
| `docs/notes/credentials.md` | Sealed credentials, Saxo's login, the MCP tokens |
| `docs/notes/services.md` | How a service starts, stops and says it is alive; RabbitMQ; Telegram |
| `docs/notes/deploy.md` | What a release ships, `watadeploy`, restarts from the console, packaging, CI |
| `docs/notes/server.md` | PostgreSQL and its backups, the disk, the ports and the ways in |
| `docs/notes/cluster.md` | WATA on several servers: who leads, the agent, the copies, installing them |

What you learn goes there as well: in the note of its topic, in place of what it makes untrue.

## What holds whatever the work

- **The account is real, and what touches it is the operator's to decide**: a push to `main`, a release, an install, a deploy, a restart,
  anything done on the server, a rule taken live. None is done without their word in the session at hand.
- **Nothing is waited for between the decision to sell and the sell**, and once Saxo has accepted an order nothing after it may read as
  its failure: the position would be sold, or bought, a second time (`orders.md`, `go.md`).
- **What only reads cannot trade.** The Capital.com feed, `wataprices` and LuxAlgo's client ask nothing outside their `allowed`, never
  widened to an order or an account. The AI agent and Claude's endpoint import nothing that trades, and take no rule live.
- **No secret goes out**: not in a log line, an answer, or a text for Claude (`security.md`), nor in this repository, **which is public**.
  No price, trade or setting of the real account is written in it either, in a test or a document: they are made up.
- **What comes from outside is bounded**, logged on one line, and matched by no pattern that backtracks (`security.md`).
- **Root on the host follows no link** that a container could have left there: `internal/plain` (`security.md`).
- **A table that exists is never altered**: what a release adds goes in a table beside it (`internal/postgres/schema/*.sql`).
- **On a Mac**: never run a `watadeploy` built without the tag `conformance`; no test nor probe ends a process with a signal that dumps
  core, each being a crash dialog (`go.md`).

## What a change brings with it

- **What refuses an entry or decides an exit** (`internal/rules`, `internal/turbo`) is one function for the trader, the monitor and the
  backtests. The dashboard's "Next entry" tile repeats the entry's by hand: `admin_ui/src/features/dashboard/entryState.ts`, with its test.
- **A package named in `decides`** (`internal/tools/programs/backtests.go`): a change there marks every run stale. A figure that decides
  nothing a run finds goes elsewhere.
- **A key of `config.json`**: its entry and its block in the catalog, its check, `protected` when it says where a service connects
  (`config.md`), and the guide's pages of the settings written anew (`guide.md`).
- **What says whether a run can be believed** is written in several places kept in step (`runs.md`): the pages' `verdict.ts`,
  `internal/admin/verdict`, what Claude's endpoint and the AI agent are told, the skill.
- **A route of the console**: who may ask it (`newer`, `internal/admin/doors_test.go`), and a test from outside (`conformance/admin`).
- **A page**: its entry in `MENU` (`admin_ui/src/components/navigation.ts`) and its icon; ioiti-ui's components, never the same by hand.
- **What the operator sees or types** (a page, a button, a setting, a command of the server): its page of the guide, in the same
  change (`guide.md`).
- **A tool of Claude's endpoint**: `offer.json`, its function, its line in the guide, and its row in the skill's `SKILL.md` when it writes
  (`mcp.md`).
- **A service, a program that one starts, a folder it reads in the image**: the compose file, `Services` of `internal/release/shipped`, the
  map above and the System page's `serviceMap.ts` (`deploy.md`, `console.md`).
- **A package**: its layer in `internal/architecture`, and the `paths` of a note.
- **A fault corrected**: a test that fails without the correction.

## Commands

```bash
# The backend's tests (Go 1.27.5; the PATH's or ~/sdk/go1.27.5's)
go vet ./... && go test -race ./...                 # one package: go test ./internal/rules/ -run Entry
go vet -tags conformance ./... && GOOS=linux go vet ./...                    # as the outside tests build it; as the server runs it
WATA_TEST_POSTGRES_DSN=... WATA_TEST_RABBITMQ=user:password@host pytest conformance/   # the programs from outside (conformance/README.md)
pytest tests/                                       # what the files of a deploy and the workflows say of one another

# Admin interface (in admin_ui/)
npm run lint && npm run guide && npm run doctor && npm run typecheck && npm test && npm run build

# Build deployable zip (also builds the programs, and admin_ui/ into src/admin/static; needs Node, see admin_ui/.nvmrc)
./package.sh          # creates wata_app_v<VERSION>.zip
```

Those of a topic are at the end of its note: `admin-ui.md` (the console over a made-up WATA), `ta-engine.md`, `backtests.md`, `prices.md`,
`deploy.md`, `server.md`.

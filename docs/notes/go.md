---
paths:
  - "cmd/**"
  - "internal/**"
  - "conformance/**"
  - "tests/**"
  - "go.mod"
  - ".golangci.yml"
  - "requirements.txt"
---

# Writing and testing WATA's Go

It was ported from the Python (`src/`) service by service, to the last bit of a number and the last word of a text:
`docs/go-port/README.md` says what it does otherwise on purpose, `docs/go-port/contracts/` what each service promises outside
itself, `conformance/README.md` how it is held to what it promised.

## How it is laid out

- **Layout**: a small main per container (`cmd/wata-<role>`, dashes for underscores, the name the compose file gives it) that reads the configuration, builds and runs; everything else in `internal/`, by domain, never by layer. `internal/architecture` holds which package may import which, that each library is known by one package, and that a new package is named in its layer.
- **What was in two places is changed here alone**: the calendars (`internal/market/data/`), the tables (`internal/postgres/schema/*.sql`), the list of settings (`internal/admin/catalog/catalog.json`, their checks in `internal/config` and `internal/admin/editor`), the tools and the words of Claude's endpoint and of the AI agent (`internal/admin/toolbox/tools.json`, `internal/admin/agent/tools/definitions.json`), a backtest's settings (`internal/backtest/settings`), the containers that may be restarted (`internal/control/services.go`). Each list is held to the code that uses it by a test of the same package or of `internal/architecture`.
- **A part is not there until the program has it**: tested alone with stand-ins, it may still never be given to the service that needs it (the console's health had no line for the price recorder, though what looks at it was written and tested). `conformance/admin` asks each page in every world its tests make, and the AI agent's own tools on the whole console.
- **Each file the console writes has one store**, made in `internal/admin/files.go` and handed to whoever needs it: two of them over one file would each write over what the other wrote (`TestEachFileHasOneStore`).
- **A new route of the console** says who may ask it in `newer` (`internal/admin/doors_test.go`), and an outside test asks it (`conformance/admin`).

## As Python writes them: numbers, texts, dates

- **Numbers, texts and dates are written as Python writes them, to the last bit** (what is kept and what is compared depends on it): `internal/pynum` (never `math.Log`, `Exp`, `Pow` nor a bare `+=` where Python has `sum()`), `pyrand`, `pyjson` (`int64` and `float64` kept apart, keys in order), `pytext` (lengths in characters), `pytime`. A product that feeds a sum is written `float64(x*y) + z`: the compiler may do both as one operation on arm64.
- **An error's text is a whole sentence**, capital and full stop included: pages, logs and Claude read it.
- **No name takes a line break after it**: a pattern written `\n?$` is refused by `internal/architecture`, but where a text of others is looked through.

## Goroutines, faults, waits

- **One goroutine owns a service's state**; what waits (Saxo, SQL, Telegram) is done by a helper that hands its answer back.
- **A fault costs its turn, never the service** (`internal/fault`): a panic that nobody catches ends the program, and again at each start. What goes on for weeks does each of its turns through `fault.Guard` or `fault.Try`, a task of the console through `fault.Keep`; one raised in a goroutine beside is raised again in whoever waits for it (`fault.Together`). A guarded turn gives its locks back with `defer`, and once Saxo has accepted an order nothing after it may read as a failure of the order.
- **A wait cut by its context returns** (`pause.For`): no fallback taken, nothing said nor recorded as said after it. What must outlive a stop (a sale under way, its row, a notice already marked as said) goes on under `context.WithoutCancel`, with a limit of its own.

## The tables

The tables are made by each service at its start (`internal/postgres/schema/*.sql`, `CREATE TABLE IF NOT EXISTS`): an existing table is never altered, so a new column is a new table beside it. The one-time tool from DuckDB (v0.7.0) stays in the Python alone (`src/database/migration.py`).

## Tests

- **`go test ./...` needs nothing but Go**: no database, no queue, no Node, no network. The real Pine runner is run by the outside tests (`conformance/`), which need Node 22+ on the PATH (Node 24 through nvm) and `runner.mjs` built. One test reads that file where there is one, and fails when it is not of today's sources (`pine-scripts.md`): build it again
- **What asks PostgreSQL or RabbitMQ for real is skipped without them**: `WATA_TEST_POSTGRES_DSN` and `WATA_TEST_RABBITMQ` (`user:password@host`), only for ones that can be thrown away: the messages go to the queues the services read. A test that needs servers of its own (one that waits for another, a copy, a stop) makes them with PostgreSQL's programs, whose folder `WATA_TEST_POSTGRES_BIN` names (`postgrestest.Start`; `pgserver` has them in its `pginstall/bin`). Two outside suites run side by side need a queue and a database each: a claim on a position is one of the whole database. Without Docker, `pip install pgserver` gives a PostgreSQL 16 in a folder (`pgserver.get_server(path).get_uri()`), and `python -m conformance.fakes.broker` stands in for RabbitMQ. New SQL is run on one before it is released: to every other test a statement is only a text
- **A fault corrected has a test that fails without the correction.**
- **Reference answers** (`internal/<package>/testdata/python/*.jsonl`), asked by `reference.Each`: what the Python answered when it was left. It is asked nothing any more. For a change on purpose, `WATA_FORGET=1 go test ./internal/<package>/` takes out of these files the answers that no longer hold: read what went. Where only the words change, the Go's text is given back in Python's before the two are compared (`reference.Uncounted`, `reference.Spaced`, `reference.Renamed`): many answers are kept as digests, and none is lost. New behaviour is held by a Go test of its own, not by new questions. They were given on the Python's calendars, which a test of them takes with `markettest.Pythons` (`internal/market/markettest`): dates added to the Go's never touch them. **Never made from what WATA recorded: the repository is public**, and no test holds a real price, trade or setting of the server.
- **The services from outside** (`conformance/`, pytest): a program built with the tag `conformance` talks to stand-ins for Saxo, Capital.com, Telegram, Anthropic, LuxAlgo and Docker (`conformance/fakes/`), or to nowhere; one built without it reads none of their variables, so that what is shipped cannot be led elsewhere. Never run a `watadeploy` built without the tag on a Mac. What a command answers, a service in a whole day, or the console's pages at one moment, is kept beside the test (`kept/`): after a change on purpose, `WATA_KEEP=1 pytest <the test>` writes it anew, to be read in the diff
- `tests/test_config.json` is the smallest configuration the services start on; the console's tests start from `etc/config_example.json`
- **The stream client's connection is tested against a WebSocket server on the machine** (`internal/saxo/stream`, `conformance/services/test_saxo.py`): opening, reading, Saxo dropping the connection, coming back with the last message read, leaving. Those tests are what says whether an upgrade of `github.com/coder/websocket` keeps the position monitor's link to Saxo working: run them before and after one
- **No test ends a process with a signal that dumps core** (SIGABRT, SIGSEGV, SIGBUS…): on a Mac each one is a crash report, and a dialog asking the user about it (one fake runner made 39 of them before v0.80.0). A child that must die is killed (SIGKILL); what a signal means is `Exit.Said`'s own test (`internal/process`). The same goes for a probe that runs Node out of heap on purpose: say so first.

## What is left of the Python

- **Nothing tests `src/` any more, nor compares the Go with it** (since v1.5.0: its tests, the questions it was asked and the ledger of its files are in git's history, up to v1.4.0). It says what a service did before, and what the port changed on purpose (`docs/go-port/README.md`). What is made for a test may still be made with it: the scripts, rules, credentials and rows of the made-up servers of `conformance/` and of the console's `admin_ui/dev`. No test takes an answer from it. The lab (`lab/`) runs it.
- The console's built pages, the Pine runner and the checker are put under `src/` too, where the image takes them from.
- **`requirements.txt` is the environment of `conformance/` and of the lab**, and nothing of it is shipped: every package installed is a line of it at one exact version, and every line is installed. CI fails when the two lists differ (`tests/requirements_lock.py`). A library added means its line and a line for each thing it needs that is not there yet: install the file in an empty environment and read `pip freeze`.
- `tests/` holds what the files of a deploy, the workflows and `requirements.txt` say of one another, and what the issue forms of `.github` ask and lead to: `pytest tests/`.

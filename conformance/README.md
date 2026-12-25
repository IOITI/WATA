# Holding the Go to what it promised

The Go (`cmd/`, `internal/`) was ported from the Python (`src/`) to the last bit of a number and the last word of a text
(`docs/go-port/README.md`), and goes on alone. What it did when it left the Python is what WATA promises, until a change means
otherwise. Three things hold it to that.

## A change made on purpose

1. A Go test says the new way, beside the code.
2. `WATA_FORGET=1 go test ./internal/<package>/` takes the answers that no longer hold out of the package's files, and says how
   many. **Read what went** (`git diff`): each line is something that is now otherwise for whoever uses WATA. More than the
   change was to change is a fault.
3. What the console then says otherwise than the Python's is named in `admin/meant.py`, by its place, with the version. The rest
   of the page is still compared.
4. A new route says who may ask it in `newer` (`internal/admin/doors_test.go`), and a test of `admin/` asks it.

A change that is to change no answer can be asked many times more questions than the repository keeps: GitHub's workflow
`Python`, started by hand (`more`), or the two last lines below.

## 1. Reference answers: function by function

Python was asked many questions and its answers are kept (`internal/<package>/testdata/python/*.jsonl`); the Go tests ask the
same ones. No question is added for what is new: a Go test holds it.

```bash
python -m conformance.reference check                                # Python still gives the answers kept
python -m conformance.recording check                                # those of the questions that WATA's own tests asked
python -m conformance.reference write [round internal/config ...]    # after a change of the questions
python -m conformance.recording write
python -m conformance.reference write --scale 50 --seed 7 --to /tmp/answers
WATA_REFERENCE=/tmp/answers go test ./internal/...                   # many more, for one run
```

- `reference/` holds the questions: a function marked `@answers("internal/pynum", "round")` yields them answered, from a
  seeded draw, into `internal/pynum/testdata/python/round.jsonl`. The Go test reads them with `reference.Each`.
- A function marked `@heard(...)` turns a call made by WATA's own tests into one of the same questions
  (`recording.py`), in a file beside.
- Make the questions reach every line of the Python they ask about, refusals included: `coverage` says which are not.
- The trader and the position monitor are asked whole hours of trading, each with its clock, its Saxo and its database made up
  (`plays`). The few that are kept are chosen by the seed of their draw (`CHOSEN`) for the ways they go; a run draws as
  many others as it wants (`--scale`).
- The reference is the image's Python (3.14, Linux, x86-64). What differs elsewhere (the C library's last digit, words
  changed since 3.12) is marked `image=True`: GitHub makes it, says which answers differ from those kept, and gives them
  all as the artifact `reference-answers` of the workflow `Python` (job `answers`).
- **A question is the same on every machine**, or CI finds another in the place of the one kept: a draw of a Gaussian goes through
  `a_gauss` (the C library's last digit), a file compressed in Python through `gzipped` (its header names the system), a folder is
  walked in order, and a letter is one that every Unicode since 15.0 knows. `words.py` says a usage of argparse's as the image's
  Python does, where versions write it otherwise.
- **What the Python does wrong and the Go does not** (`docs/go-port/README.md`) is asked by no question: a comment says so where it
  was, and the Go's own test holds it.
- **Nothing WATA recorded is ever asked**: the repository is public. The questions are made up.
- **No question leaves this machine**: WATA's code knows where the real services are, and what a question leaves running may
  ask them. The command refuses any connection beyond the machine and fails (`here.py`, which also holds the services run in
  Python). A question that puts another address in the place of a real one waits for all it started before it puts the real
  one back.

The rows of the database are held the same way, on a real one: the tests of `internal/postgres` make the same calls, drawn
from a seed, to the Python's managers on one schema and to the Go on another, then compare what each gave and every row of
every table. `tables.py` is the Python at work there, asked a call a line. CI's job `infrastructure` runs them.

```bash
export WATA_TEST_POSTGRES_DSN=postgresql://...  WATA_TEST_PYTHON=...    # one that can be thrown away; a Python with WATA's libraries
go test ./internal/postgres/ -run Beside -args -draws 20 -calls 600     # many more calls, for one run
```

## 2. The ledger: nothing forgotten

`docs/go-port/ledger.csv` has a line for each Python file: to do, ported (into which Go packages, from which version),
ported in part (what is left), or skipped (why).

```bash
python -m conformance.ledger check | update | progress
python -m conformance.ledger ported src/trade/day_breakers.py --go internal/rules
```

## 3. Outside behaviour: service by service

Each service is run as a process, in Python then in Go, on the same made-up server, and must do the same things: its
answers to the byte, the requests it sends, its rows, messages, files and log lines (`services/`).

```bash
export WATA_TEST_POSTGRES_DSN=postgresql://...  WATA_TEST_RABBITMQ=user:password@host    # ones that can be thrown away
pytest conformance/ --runtime python       # the reference
pytest conformance/ --runtime go           # builds cmd/ first; a service not in Go yet is skipped
```

- `harness.py` makes the server: the example's configuration, keys, folders and tables of its own, a service started as
  its container starts it, its HTTP server on a port of the test's (`run_python.py`; `-listen` in Go), its log read back
  (`service.says`, `service.lines`).
- A test looks from outside only: never at a class or a function of either language.
- What the tests run of the Go is measured with `GOFLAGS="-cover -coverpkg=github.com/IOITI/wata/cmd/...,<the packages>"` (the
  programs' own among them, or nothing is written) and an empty folder as `GOCOVERDIR`, read by `go tool covdata textfmt -i=<it>`.
  A service that its test kills writes nothing.
- What two goroutines touch at once is found by the same tests on programs built with `GOFLAGS=-race`: each race is written in
  the files that `GORACE="log_path=<a folder>/race"` names, whatever becomes of the test.
- `fakes/` stands in for the outside. `python -m conformance.fakes.broker` is a RabbitMQ good enough for WATA's clients;
  CI uses a real one, and a real PostgreSQL. `queues.py` puts messages in its queues and takes them, `fakes/relay.py` cuts
  the way to the database and opens it again.
- `fakes/scripted.py` is a web server that answers what a test wrote for it, late or cut if it is to be, and keeps what it
  was asked. Telegram's Bot API is one (`fakes/telegram.py`): `WATA_TELEGRAM_API` leads both languages to it (the Go takes
  an address of its own machine alone).
- `fakes/clock.py` makes any hour of any day come when a test wants it: `clock.shows(moment)`, for a service started with
  `clock.environment` by the runtime of the fixture `led`. What lasts a second still lasts one, and `clock.now()` is the
  hour the service reads then.
- `fakes/docker.py` is Docker's Engine at a socket, and never the real one.
- `fakes/saxo.py` is a Saxo with one account and the turbos a test gives it: its login, its REST API and its streams. The
  Python is led to it by `run_python.py`. The Go is only when it is built with the tag `conformance`, as `conftest.py` does,
  and then never reaches Saxo; a program that is shipped has no variable that could send an order elsewhere.
- `services/test_ta_engine.py` lives two minutes with two engines, on the real Pine runner: the test writes the feed's rows
  as the hours go, and is the web server. What an engine sent, wrote and logged is kept as `services/ta_engine.txt` (`ta_engine_go.txt` for the Go, which lacks a fault
  of the Python's and parts from it by that alone), which
  both languages are held to; `WATA_KEEP=1 pytest conformance/services/test_ta_engine.py --runtime python` writes it again
  after a change of the test or of the Python. `WATA_TA_DIR` names the folder of the scripts and of the rules.
- `admin/` is the console's bench: the two consoles side by side, each on a WATA made up alike, are asked the same
  (`bench.get("/api/positions?status=open")`), and what each answers, writes, sends and says must be the same. A route is
  held there, a rule of what it computes among the reference answers. Every page that names nothing is asked besides in each
  world that the tests make (`everywhere.py`), which fails the module as it ends: what was written, and tested alone, but
  never put in the console shows there. A module whose world takes time to be made says when with `ready(bench)`, and names
  in `NOT_ASKED` the pages whose answer there is each console's own. `test_at_once.py` asks the same thing of a
  console twelve times at one instant: nothing is written over, nothing drawn twice. `test_whole.py`, the last, fails when one
  of the console's routes was asked by none of them, or only refused.
- `shadow/` holds the services that run beside the live ones (`cmd/wata-shadow`): the Python lives, the shadow follows it, and
  neither an order nor a row of the live tables is ever its own (`pytest conformance/shadow --runtime python`).
- `programs/` holds the commands that are run by hand or by the console: each test runs both languages on the same made-up
  folder, whatever `--runtime` says, and compares their files, their answers and their exit codes.
- `drivers/` holds two small programs that do on demand what several services do, one in each language: what WATA asks of
  Saxo (`services/test_saxo.py`), in the place of a service (`Place.start("trader", program="saxo")`). A driver in Go
  exists for the tag `conformance` alone.
- `deployed.py` is a server where WATA is deployed, made up and laid down twice, for `watadeploy` in both languages
  (`programs/test_watadeploy.py`, `drivers/watadeploy.py`): the same command on each, then what it printed, what it asked
  of Docker and every file it left are compared. Docker is made up too (`fakes/docker_command.py`: containers that start,
  crash or say nothing, a database, queues, commands cut by a signal), and the command `docker` a program that hands it
  what it was asked (`drivers/docker`). A `watadeploy` built with the tag `conformance` knows no other: **run none on this
  machine that was built without it**, it would find the real Docker.
- `whole_deploy.py` is what is not made up: the operator's package and playbook, the commands as they are shipped, WATA's
  own containers on a real Docker and a real systemd. A server is made from nothing, updated, undone, restarted and cleaned
  up; the Go does it, and what only reads is asked of both languages. It takes the machine it runs on, and refuses any but
  GitHub's (CI's job `whole-deploy`). Its releases have no way out to the network: nothing is asked of Saxo.

## 4. How long it takes today

`backtest_parts.py` makes a finished backtest again on the server's own prices, in a copy of its folder that is removed at
the end, with a clock around each part: what the Go has to beat, and whether the same run gives the same files twice. The
operator runs it, while no backtest is under way; it prints durations and counts alone.

```bash
ssh <server> docker exec -i admin1 nice -n 19 python3 - < conformance/backtest_parts.py
```

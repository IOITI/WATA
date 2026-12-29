# Holding the Go to what it promised

The Go (`cmd/`, `internal/`) was ported from the Python (`src/`) to the last bit of a number and the last word of a text
(`docs/go-port/README.md`), and goes on alone. What it did when it left the Python is what WATA promises, until a change means
otherwise. Two things hold it to that, and neither runs the Python: the answers kept beside each package, and the tests of this
folder, which look at the programs from outside.

They are written in Python, and make up a server with a few modules of `src/` (its keys, its credentials, its scripts and rules).
Nothing asks those what the Go is to answer.

## A change made on purpose

1. A Go test says the new way, beside the code.
2. `WATA_FORGET=1 go test ./internal/<package>/` takes the answers that no longer hold out of the package's files, and says how
   many. **Read what went** (`git diff`): each line is something that is now otherwise for whoever uses WATA. More than the
   change was to change is a fault.
3. What a test from outside says is changed with it: what it asserts, or the answers it keeps, which `WATA_KEEP=1` writes anew.
   Read them in the diff too.
4. A new route says who may ask it in `newer` (`internal/admin/doors_test.go`), and a test of `admin/` asks it.

## 1. Reference answers: function by function

`internal/<package>/testdata/python/*.jsonl`: what the Python answered to many questions, when the Go took its place. The Go
tests ask the same ones (`reference.Each`), with nothing but Go. No question is added for what is new, nor asked of the Python
again: a Go test holds it.

## 2. Outside behaviour: program by program

Each service and each command is run as a process, on a made-up server, and must do what it did: its answers, the requests it
sends, its rows, messages, files and log lines.

```bash
export WATA_TEST_POSTGRES_DSN=postgresql://...  WATA_TEST_RABBITMQ=user:password@host    # ones that can be thrown away
pytest conformance/                                    # builds cmd/ first
pytest conformance/admin/test_ta.py --programs <folder>    # the programs built before, all with the tag conformance
```

- `harness.py` makes the server: the example's configuration, keys, folders and tables of its own, a service started as
  its container starts it, its HTTP server on a port of the test's (`-listen`), its log read back (`service.says`,
  `service.lines`).
- A test looks from outside only: never at a function.
- **What is long to say is kept in a file** (`kept.py`): the answers of a command, of a service's whole day, of the console's pages at
  one moment, in the folder `kept` beside the test. `WATA_KEEP=1 pytest <the test>` writes them anew. They hold nothing that the
  day, the machine or the release decides, and nothing that WATA recorded: **the repository is public**, and what is asked is made
  up. What a Mac and GitHub's Linux do not say alike: the order of a folder's files, Node's version, what the runner took of memory
  (Linux alone), Docker's own folder, the last bit of a percentile (`trades.in_fours`).
- What the tests run of the Go is measured with `GOFLAGS="-cover -coverpkg=github.com/IOITI/wata/cmd/...,<the packages>"` (the
  programs' own among them, or nothing is written) and an empty folder as `GOCOVERDIR`, read by `go tool covdata textfmt -i=<it>`.
  A service that its test kills writes nothing.
- What two goroutines touch at once is found by the same tests on programs built with `GOFLAGS=-race`: each race is written in
  the files that `GORACE="log_path=<a folder>/race"` names, whatever becomes of the test.
- **What the tests start stays on this machine** (`here.py`): on a Mac the system refuses it any other. A program is built with
  the tag `conformance`, which leads what talks to Saxo or to Capital.com to a stand-in, or to nowhere; one that is shipped has no
  variable that could send an order elsewhere.
- `fakes/` stands in for the outside. `python -m conformance.fakes.broker` is a RabbitMQ good enough for WATA's clients;
  CI uses a real one, and a real PostgreSQL. `queues.py` puts messages in its queues and takes them, `fakes/relay.py` cuts
  the way to the database and opens it again.
- `fakes/scripted.py` is a web server that answers what a test wrote for it, late or cut if it is to be, and keeps what it
  was asked. Telegram's Bot API is one (`fakes/telegram.py`): `WATA_TELEGRAM_API` leads a service to it, at an address of its own
  machine alone.
- `fakes/clock.py` makes any hour of any day come when a test wants it: `clock.shows(moment)`, for a service started with
  `clock.environment` by the program of the fixture `led`. What lasts a second still lasts one, and `clock.now()` is the
  hour the service reads then. `clock.stands(moment)` stops it there.
- `fakes/docker.py` is Docker's Engine at a socket, and never the real one.
- `fakes/saxo.py` is a Saxo with one account and the turbos a test gives it: its login, its REST API and its streams.
- `services/test_ta_engine.py` lives two minutes with two engines, on the real Pine runner: the test writes the feed's rows
  as the hours go, and is the web server. What an engine sent, wrote and logged is kept in `services/kept/ta_engine.txt`.
  `WATA_TA_DIR` names the folder of the scripts and of the rules.
- `drivers/` holds two small programs, for the tag `conformance` alone: `wata-saxo` does on demand what several services ask of
  Saxo (`services/test_saxo.py`), in the place of a service (`Place.start("trader", program="saxo")`), and `docker` stands for
  Docker's command.

## 3. The console

`admin/` is its bench: a console on a made-up WATA, one for each file of tests, asked as its pages ask it
(`bench.get("/api/positions?status=open")`). A test says how each request is answered, and what is then true of the pages, the rows,
the files, the messages and the log. What a route computes is held among the reference answers, or by a Go test.

- Each answer is looked at besides (`held`, in `bench.py`): its guarded headers, a refusal in words, and none of the ways in which
  a mistake of the program shows on a page.
- Every page that names nothing is asked in each world that the tests make (`everywhere.py`), which fails the module as it ends:
  what was written, and tested alone, but never put in the console shows there. A module whose world takes time to be made says
  when with `ready(bench)`.
- `test_what_the_pages_say.py` keeps what the pages read from the database, whole, at one moment of a WATA of its own (`WORLD`), whose
  clock stands still. Its weeks are drawn at random (`trades.py`, `ta.py`), and `rare.py` adds what the conditions of the
  statements are there for and such weeks never hold: two rows for one thing, two things at one moment, a moment on the very bound
  of a period. A statement written otherwise shows there, or in a Go test on a real PostgreSQL when no page asks it.
- `test_at_once.py` asks the same thing of the console twelve times at one instant: nothing is written over, nothing drawn twice.
- `test_whole.py`, the last, fails when one of the console's routes was asked by no test, or only refused.
- `told.jsonl` are the runs that some of its worlds start with, made up.
- **A test holds at any hour of any day**: GitHub runs them at all. What the console says depends on whether the market is open, a
  session has begun, the engine has just restarted, a week-end lies between two days. A test reckons with it from `world.NOW`,
  closes the market whatever the hour (`runs.CLOSED`), or lives at a moment of its own (`WORLD`).

## 4. A deploy

- `deployed.py` is a server where WATA is deployed, made up, for `watadeploy` (`programs/test_watadeploy.py`): what a command
  printed, what it asked of Docker and every file it left are held. Docker is made up too (`fakes/docker_command.py`: containers
  that start, crash or say nothing, a database, queues, commands cut by a signal), and the command `docker` a program that hands
  it what it was asked (`drivers/docker`). A `watadeploy` built with the tag `conformance` knows no other: **run none on this
  machine that was built without it**, it would find the real Docker.
- `whole_deploy.py` is what is not made up: the operator's package and playbook, the commands as they are shipped, WATA's
  own containers on a real Docker and a real systemd. A server is made from nothing on the last release whose image held Python,
  moved to the one of today, back and forward again, then updated, undone, restarted and cleaned up. It takes the machine it runs
  on, and refuses any but GitHub's (the workflow `Deploy`). Its releases have no way out to the network: nothing is asked of Saxo.
- `whole_cluster.py` is the same for WATA on several servers (the workflow `Cluster`).

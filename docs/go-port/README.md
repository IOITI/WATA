# WATA in Go

WATA's backend moves from Python (`src/`) to Go (`cmd/`, `internal/`), one service at a time, with no new feature and no
regression. The Python stays: until a service's switch it is what runs, and after it, the reference and the way back.

| File | What it holds |
|---|---|
| `ledger.csv` | every Python file, what became of it in Go, and the version it was ported from (`python -m conformance.ledger`) |
| `contracts/` | what each service promises outside itself, read in the Python before the port |
| `../../conformance/` | what holds Go to Python: reference answers, and tests run on both languages |

## Order

| Phase | What moves |
|---|---|
| 0 | the foundations: numbers, dates, configuration, logs, credentials, database, queue; both languages in one image |
| 1 | backtests and studies |
| 2 | web server, watchlist manager, scheduler, Telegram, control service; price recorder, Capital.com feed |
| 3 | TA engine |
| 4 | trader, then position monitor |
| 5 | admin, MCP endpoint, AI agent |
| 6 | the server's commands; the image without Python |

A service is switched once it gives the same answers from outside (`conformance/`) and has run five trading days beside
its Python version, ordering nothing. `watadeploy runtime <container> go` switches it, `python` brings it back;
`rollback` undoes a release, never a switch.

## One image, two languages

- `./go_build.sh` builds `cmd/` into `bin/` for the server, and `package.sh` ships it beside `src/`. The same code gives
  the same bytes on the Mac and in CI: both print each program's sha256, to compare before a release that switches one.
- `bin/manifest.json` says what each program is made of. A deploy compares a container in the language it runs: a change
  of the Go leaves those that run Python alone, and the other way round. The programs a service starts itself (the
  admin's backtests and studies) are the service's in either language.
- A switch goes to the newest release, once what that release changes of the language it runs is applied. The language is
  on trial until the service is seen at work: only then does its pin say it.
- A fix made in both languages moves the containers of both together.
- A release is refused at its install when a container that runs Go has no program in it, or when the Go does not take
  the server's `config.json` as the Python does.

The admin makes its backtests and studies in a language of their own, said by `watadeploy runtime backtests`: `python`,
`go`, or `both`. With `both` nothing changes for whoever reads the pages: each answer is the Python's. The Go then makes
the same run or study again, once nothing else runs, and every place where its files part from the Python's is written
down; while the market is closed, older runs of each kind are made again by both. What was compared, how long each
language took and what differs, on the server:

```bash
watatool admin1 python -m src.admin.go_beside --since 2027-01-04
```

The admin itself may run in both too: `watadeploy runtime admin1 both`, and `python` to leave it. A Go program then stands in
front of the Python one in `admin1` and hands it every request as it came: the Python answers everything, and it alone writes,
trades and speaks. Each answer it gives to a read is then asked of a Go console that can act on nothing (its connections to
the database refuse to write, it has no way to any other service, none of its work goes on), and compared, one at a time. What
differs is asked of both again, then once more a minute later, when neither holds what it had read; what still differs is
written down by its place, never its value, in `var/lib/admin/compared/`. What was found, on the server:

```bash
docker exec admin1 /app/bin/wata-admin --compared
```

- The operator's answer has left before anything is compared; when eight wait, the next is let go. A fault in the comparing
  ends nothing. The Python's end is the program's, with its exit code.
- Not compared, each with why in `internal/admin/front/reads.go`: streams, files as they are kept, logs, what asks another
  service, LuxAlgo or Anthropic, and what the running console alone holds in memory. The outside tests hold those.
- The Go holds itself to 512 MB (`GOMEMLIMIT` says otherwise): the container's memory is shared with the Python.

## While both live

- **Only fixes** land in the Python. A fix goes in both languages, in one change: CI refuses a Python file changed since
  it was ported (`python -m conformance.ledger check`), until its line says it again.
- **No format changes**: tables, files, messages, log lines and texts stay what they are, so that either language can
  take over from the other.
- `src/backtest`, the files its digest covers and the built Pine runner are not touched: every kept run would turn stale.

## Five days beside the live services

`wata-shadow` runs a Go service on the server beside the Python one, for the five trading days that come before its switch. It
reads what the live service reads and decides as it would; it orders nothing, sends nothing, renews no login. Its program does
not hold the code that sends an order (a test lists what it links), its user of the database may write in schemas of its own
alone, and its containers (`deploy/docker-compose.shadow.yml`, a project of their own) are the last served and the first
stopped when the server is short of anything.

```bash
watashadow setup                                # once: the user of the database it reads with
watashadow up trader position_monitor           # beside the live ones, from now on
watashadow report --day 2027-01-14              # what the two languages did differently that day
watashadow down                                 # before the next install, whose image they would hold
```

The position monitor, the watchlist manager and the price recorder open a stream of their own at Saxo, on the session of the
live services. Nobody has seen yet whether that disturbs the live ones: start the first of them with the market closed, one at a
time, and look at the live one's log and page before the next.

| Service | Beside the live one |
|---|---|
| Trader, position monitor, scheduler | what each would have done, for the same signals, positions and hours |
| Web server, watchlist manager | the same signals and questions given to both, their answers compared |
| TA engine, price recorder | their signals and bars, in tables of their own; `watashadow after-close` works the engine's day through again when the server has no memory for two more Pine runners |
| Capital.com feed | `watashadow replay`: the quotes the live feed kept, made into bars again; a second session of the same login is never opened |
| Telegram, control service | nothing: two readers would share the bot's messages, and restarts are not to be made twice. Both are proven by the outside tests |
| Backtests | `watadeploy runtime backtests both` |

## Python's habits, which Go has to copy

| Python | Go |
|---|---|
| `sum()` corrects its rounding errors, `round()` works on the exact value, `statistics` is exact | `internal/pynum` |
| `log`, `exp`, `pow` and `erfc` are the C library's | `internal/pynum`; `math`'s differ in the last digit |
| `random.Random` seeded with a text | `internal/pyrand` |
| `-7` and `-7.0` of config.json stay two things, and are printed so | `pyjson.Object` keeps `int64` and `float64` apart |
| JSON text (separators, escapes, `1e-05`, key order), which several identifiers are hashes of | `internal/pyjson` |
| lengths in characters, `repr`, `strip` and `splitlines` as Unicode says | `internal/pytext` |
| a date and hour with a zone moves on the wall clock | convert first, then add (`internal/pytime`) |
| sorts keep the order of equals; dictionaries keep the order of their keys | `slices.SortStableFunc`; never a map's order |
| `x*y + z` is two operations | `float64(x*y) + z`: Go may do them as one on arm64 |
| nothing happens between two `await`s | one goroutine owns the state |
| containers have no time zone of their own: "today" is UTC's | `time.UTC`, said |

## Differences made on purpose

- The scheduler does its daily jobs once on the Saturday before the autumn clock change; Python's library does them
  twice, an hour apart.
- A secret stuck to an accented letter is masked in the logs; Python takes the letter for a part of the word.
- `logging.format` holds the four fields WATA's lines are read by, written whole (`%(levelname)s`), and no other: a
  configuration with another is refused before a switch, by `watactl check-config`.
- A log whose files cannot turn goes on in the one there is, past its size, and says why on stderr; Python loses the line.
- After a loss, RabbitMQ is tried again after 1, 2, then 5 s, instead of 5 s each time.
- The web server writes each line of its log once; its Python entry loads itself a second time and writes it twice.
- JSON is read as UTF-8 alone, where Python also guesses UTF-16; a date read by a format, with the figures 0 to 9 alone,
  where Python takes those of every script; and an offset from UTC, to the second, where Python keeps its millionths.
- Two notices that Python logs when a table's old rows could not be removed, and its DEBUG lines about each look at the
  positions and each message of the queue, are not written.

What Python crashes on, Go says in words of its own, or goes on from: a file kept that is no object, a row without a price, a
request that lacks a part. A fault nobody foresaw costs its turn, as an exception does in Python's loops: the loop goes on, and
the log says it with where it happened (`internal/fault`). No other line of a Go log is followed by a stack. Service by service:

- **Web server.** 400 for a request without `Host` or with a bad `%`; no `server` header; none of FastAPI's own pages
  (`/docs`, `/redoc`, `/openapi.json`).
- **Telegram.** Told to stop, it finishes the message in hand (7 s at most) and ends well; it comes back to RabbitMQ by
  itself; a message that could not be sent is tried first; a redirect is not followed; a message nested too deep is dropped
  and said.
- **Orders.** A sale that failed is handed over to the position monitor even when Telegram's queue refuses to say so: Python
  loses it, and what else that closing had left to sell. An order that an error left alone, and whose cancellation Saxo does
  not answer, is written down as unanswered; Python writes the first error there, as Saxo's answer.
- **Trader.** Told to stop while it starts, it ends well. A connection to the database is checked before each use.
- **Asking over HTTP.** An answer that did not come in time is said by its kind (`ReadTimeout`), where Python's lines say
  nothing.
- **Saxo.** The tokens' file of before v0.44 is not read: a service that finds one does not start, and says to move it into the
  database first. A connection that Saxo closed while it was kept is replaced, where Python fails the request; a stream told to stop
  ends at once (Python may wait 30 s); a failure of TLS, of the compression or of a login's code is said in Go's words; the
  tokens read from the database are masked in the logs too.
- **Capital.com's feed.** A failure of TLS or of the WebSocket's opening is said in Go's words; told to stop while it has
  nothing to do, it ends well; a failed start is not said a second time on Telegram. An answer lost on a kept connection may
  be asked for twice (reads alone).
- **Watchlist manager and price recorder.** Told to stop, both end well; a watchlist manager that could not start ends with 1
  (uvicorn: 3). Of what Saxo has never been seen to send (a quote or a type that is null, a UIC written as a text), some is
  read otherwise. The recorder's commands (`watactl prices …`) end with 130 at Ctrl-C, clean what a refusal says of its
  secrets, and take none of argparse's shorthands.
- **TA engine.** With nothing to run, it stops well when it is told to. A signal that the web server took with an answer of
  another shape is said to be sent, without its identifier, where Python's tick fails. The commands (`watactl ta-…`) say
  their usage in their own words, and `{"error": …}` where Python shows a traceback.
- **Dukascopy.** A day's file in another compression than Dukascopy's own is refused; the files written hold the same bytes
  once read, compressed otherwise.
- **Disk page and research export.** The export's files hold the same rows, compressed otherwise. A number of days to keep
  written `true` by hand is read as the usual one.
- **Pine.** A request given up stops the runner; what the system or a broken day file refuses is said in Go's words; a range
  in digits of another script is refused.
- **Studies.** The words on a picture are in another typeface, so its boxes may be a few pixels off.
- **Console.** Someone who is not signed in is told so before their request is found malformed; whole numbers past 64 bits
  are held to them; a credential opened while it runs is kept out of the logs too.
- **LuxAlgo.** The console speaks to LuxAlgo's server by a client of its own (`internal/admin/luxalgo/session.go`), not by the
  protocol's library, which loses the order and the form of what it reads; a call that failed on its way is said in Python's
  usual words, whatever broke it.
- **Position monitor.** Told to stop, it waits for a sale under way, one it still looks into too, and leaves what the queue asks
  (a close, the daily report) there for the next start, where Python takes it and drops it; a close waits so for 60 s at most. When
  the stream ends by itself, the sales under way are waited for. A message that cannot be sent does not end the periodic
  reconciliation; a best result read or written late lowers no newer one; the index's quotes are asked for again every 5 s when
  they could not be followed; a message of the queue that is no object is said and taken.
- **Backtests in the console.** A run that is just starting is never read as interrupted, and can be stopped; a request that
  made Python fail is refused in words; the error of a failed run holds no traceback; an answer that comes right after a run is
  asked may already say that it runs; a remake that could not be settled keeps its state; the paper days made with older code
  are made again one look later.
- **AI agent.** The text of an answer of Anthropic that is no JSON is Go's own in the log.
- **Deploy tool** (`watadeploy`). A terminal that is closed no longer cuts an apply short, from its first lock to its end; every
  error is one line, `watadeploy: …`, where Python sometimes shows a traceback; the console asks the control service for its list
  once more when a kept connection was cut, never for a restart. What reads an image from within
  (`src/release/manifest.py`, `check.py`) stays Python while the images hold it.
- **Commands** (`watactl web-token`, `saxo-login`, `admin`, `vault`): their usage is said in Go's words; one line of the web
  server's log that Python's command wrote by mistake is not written.
- **Schemas.** What a schema asks that WATA's do not use, some regular expressions among them, is refused aloud.

## Known limits, copied as they are

They were there before the port and are the operator's to decide on, not the port's to change:
- the trader and the position monitor can both sell one position at the same moment: Saxo's refusal alone stops the
  second sale;
- a close asked from the admin and still being tried is forgotten if the position monitor restarts;
- a balance read just before a sale can be kept after it, until the next reading (30 s);
- a sale waiting for its turn when the position monitor is told to stop may still leave.

What can cost money, found by the review of what trades, the most likely first. None of them is the Go's own:
- **a close that finds Saxo's positions unreadable is lost**: a close signal, the sale before an entry or the one after a
  refused entry is said to have failed, and nobody tries it again (`src/trade/async_services.py:2581`). The position stays until
  its stop, the next signal or the day's close. To hand it over to the position monitor would be enough;
- **a purchase that Saxo made without its answer arriving is never managed**: kept as `no_answer`, without an order's number, it
  is not found again when the position is seen, which is then "not bought by WATA" and left alone
  (`src/database/postgres.py:1175`, `src/trade/async_services.py:2525`): no stop, no sale at the day's close until the operator
  acts, who is told of both. The same when the database is lost between the order and its row;
- **a token that Saxo refuses before its hour is kept** until two minutes before its end (`src/saxo_authen/__init__.py:454`):
  up to 18 minutes without an order, even once someone has logged in again;
- **RabbitMQ that is short of memory or of disk holds the trader**: it takes no message and answers nothing, and a message
  has no time limit (`src/mq_telegram/async_tools.py:57`). The trader, saying its trade, then handles no other signal, a close
  included, until RabbitMQ is itself again; the position monitor's looks by REST wait the same way;
- **a position sold by a look by REST is sold again 20 s later while the stream stays silent**, since the stream's last list
  still holds it. Saxo refuses that order, unless the trader bought the same turbo again meanwhile;
- a trader that ends between Saxo's acceptance and the position's row, and is back within 10 s of the signal, buys a second time
  (`src/trader/__init__.py:713`); the Go starts sooner, which makes it likelier.

Faults of the Python found while it was read, copied too. A fix goes in both languages, once the operator wants it:
- the body of the console's sign-in, which anyone may send, is read whatever its size (`src/admin/routers/session.py:50`);
- a request to the AI agent that failed and is tried again counts what it had cost twice in its conversation
  (`src/admin/agent/loop.py:137`, `service.py:334`): a research task may end for its budget with money left. The month's budget is
  right;
- a signal whose confidence is not a number is stored by the web server, and each poll then fails until a newer signal; a
  signal dated 30 February is a failure, not a refusal;
- the control service answers a failure when Docker cannot be reached, two restarts asked at one moment both go, and one
  that Docker leaves unanswered for 150 s is reported without a word;
- the scheduler's hours written `9:55`, a missing `day_trading` rule or a limit set to null pass the configuration's check
  and end the services; a scheduler started on the day the clocks change is an hour off for its first jobs; its own alerts
  are lost while RabbitMQ is down;
- `macro_calendar.csv` knows JOLTS to 2026-12-01 only;
- a replay reads some bars and hours wrongly when they are written unusually (`src/ta_engine/replay.py`), and a run test of a
  script counts one warning several times; a study's days begin at the engine's default hour, not at the configured one;
- a script kept with Windows line ends never matches its fingerprint (`src/admin/ta_scripts.py`);
- some names are taken with a line end after them (patterns that end with `$`);
- a backtest of the journal whose trades pair only with positions without a result fails at its end;
- **the account's key can leave the server**: when Saxo's search gives no turbo, the refusal holds what was asked, the key with
  it, and the trader writes it in the journal and says it on Telegram (`src/trade/async_services.py:741-750, 837-850`,
  `src/trader/__init__.py:476-480`);
- an order that Saxo took is said to have failed when its answer has another status than 200, or a limit's header that cannot
  be read (`src/saxo_openapi/async_client.py:132-139`); an order's row then never exists;
- a login's renewal that got no answer is asked again with the same refresh token, which Saxo takes once
  (`src/saxo_authen/__init__.py:389-397`); new tokens are lost when Saxo's answer is no JSON or cannot be written anywhere;
- a position that Saxo's stream never told of is judged by nobody while the stream stays silent: the looks by REST are made for
  those it listed (`src/position_monitor/__init__.py:364`);
- a signal stored by a web server that has just started again is not given to a trader whose cursor is the same number as the new
  count: only a cursor ahead of it is set back (`src/web_server/signal_store.py:151`);
- two requests with attachments sent to the AI agent at the same moment are both taken (`src/admin/agent/service.py:1135`), and a
  negative number of random entries passes the budget of Claude's endpoint, to be refused by the backtests
  (`src/admin/mcp_server/guards.py:49`);
- in the position monitor (`src/trade/async_services.py`): when the row of a closed position cannot be written, its loss and its
  message are made once more at the next pass (`:2462`); of two positions bought by one order that were lost, one is taken back at
  each pass (`:2517`), and one whose row is refused stops the others (`:2529`); a day's result slow to be read makes the look at the
  positions count as late (`:1895`);
- in Saxo's stream (`src/saxo_streaming/client.py`), a connection that ends cuts the sale that its last message began, one that comes back before it heard anything loses what was told
  meanwhile until the next look by REST, a
  position subscription refused after a reset is not asked for again until the next connection, and an empty new list of
  positions is told to nobody;
- the Capital.com feed takes any address Capital.com gives for its stream, breaks its stream on a moment that is no number, and
  cuts one that was silent for 90 s at the market's opening (`src/capital_feed/client.py`);
- **a failed search for turbos puts the account's key, in clear, in the watchlist manager's `/healthz`**, which the console
  reads (`src/watchlist_manager/manager.py:138, 198`); a turbo whose subscription ended stays a candidate until the next
  search (`:301`);
- a price recorder whose request for the volume Saxo refuses at its first search puts off the month's tables, and the bars
  of its last moments could not be written on the first day of a month (`src/price_recorder/recorder.py:170`); it says that
  the volume is not asked for before a restart, though a midnight at the wrong moment asks for it (`:348`);
- a signal rule whose script ends its runner should be left alone for five minutes, and is run again at the next tick, the
  other rules of that runner loading again each time (`src/ta_engine/engine.py:476, 566-577`); a shadow rules' runner that
  starts again holds that tick's live rules up, about 0.1 s (`:376`);
- a LuxAlgo indicator's page always says that no day on paper left its range (`src/admin/luxalgo_knowledge.py:96` reads what the
  paper days no longer hold), and past 200 runs and rules their verdicts are not read (`src/admin/agent/verdicts.py:64`);
- a library asked for its check as a signal rule is not refused, and a script whose name holds letters beyond Latin-1 cannot
  be downloaded (`src/admin/routers/ta.py`);
- the size of a price list asked as `inf` is a failure, not a refusal (`src/admin/routers/data.py:1013`); samples of the disk
  that are not UTF-8 stop its page (`src/disk/files.py`);
- a replay of the signals WATA received fails whole when not one trade it pairs with a real position has both results
  (`src/backtest/reconciliation.py:161` writes a percentage that is not there);
- **a routine of the AI agent asked by hand at the moment its hour comes may start twice**, two paid tasks
  (`src/admin/agent_routines.py:351, 467`); one note of the agent for Telegram with a date that cannot be read keeps the others
  from being told (`src/admin/agent_telegram.py:118`);
- a rule's change proposed after a script's change that was put in the editor, not saved, fails when it is applied
  (`src/admin/agent/proposals.py:592`), and range bars written `R²` are a failure, not a refusal (`:126`);
- two runs on fills measured from WATA's orders may differ, the orders being read without an order
  (`src/backtest/execution_calibration.py:57`);
- in the console's backtests (`src/admin/backtests.py`): a turbo measure whose settings cannot be read stays "being measured"
  (`:604`), a run just started may read as interrupted (`:1443`), a run to make again stopped from its page stays asked
  (`:1502`), a request kept as a list stops the ones to make again (`:2123`);
- the chart of a rule's day fails when the version that raised most of the day's signals is on none of those that name their
  script (`src/admin/backtest_indicator.py:328`);
- a computation of the market days asked for while another ends is no longer said to wait (`src/admin/market_days_service.py:560`);
- `watawebtoken` needs `WATA_CONFIG_PATH` even for its help, and writes that the web server is running in its log
  (`src/web_server/cli.py:14, 48`); the removal of the credentials' former places never asks whether Capital.com's is there
  (`src/vault/migrate.py:283`), and a salt made again is readable by all (`:202`); a name of a Claude token may end with a line
  break (`src/admin/mcp_server/tokens.py:31`);
- **signal rules whose file cannot be read count as none live**, for a deploy (`src/release/host.py:786`) as for a restart from the
  console (`src/admin/service_restart.py:348`): the TA engine is no longer held back by its live rules;
- an odd configuration (`general` null, a close at `25:00`) ends a deploy with a traceback and the console's restart with a 500
  (`src/release/guards.py:125`); a moment written with a fraction and another offset than UTC loses its offset (`:107`);
- with an empty pin of the backtests' language, a console put back keeps the new one (`src/release/host.py:961`); a request of the
  console swapped for a pipe while it is looked at would hold the server's command (`:1375`);
- two restarts asked at one moment: the second is a failure, not a refusal (`src/admin/service_restart.py:158`); a word about a
  release counts as said before Telegram took it (`src/admin/release.py:238`).

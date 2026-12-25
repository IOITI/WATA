# WATA in Go

WATA's backend was ported from Python (`src/`) to Go (`cmd/`, `internal/`), one service at a time, with no new feature and no
regression. The server's containers were all switched in the night of 24 December 2026. **New work is written in the Go, and in
the Go alone.** The Python stays in the repository, frozen: the reference of what was ported, and the way back as long as an
image holds it. What is left is the image without Python, the end of phase 6.

| File | What it holds |
|---|---|
| `ledger.csv` | every Python file, what became of it in Go, and the version it was ported from (`python -m conformance.ledger`): the way from a name of the Python to a package of the Go |
| `contracts/` | what each service promises outside itself, read in the Python before the port |
| `../../conformance/` | what holds the Go to what it promised: reference answers, and the services run from outside |

## In which order it went

| Phase | What moved |
|---|---|
| 0 | the foundations: numbers, dates, configuration, logs, credentials, database, queue; both languages in one image |
| 1 | backtests and studies |
| 2 | web server, watchlist manager, scheduler, Telegram, control service; price recorder, Capital.com feed |
| 3 | TA engine |
| 4 | trader, then position monitor |
| 5 | admin, MCP endpoint, AI agent |
| 6 | the server's commands; the image without Python |

A service was switched once it gave the same answers from outside (`conformance/`). It was to run five trading days beside its
Python version first, ordering nothing. The operator went without those days: on a copy of the server's data, both languages
were given whole recorded days instead, and the first five trading days of the Go were read one by one.
`watadeploy runtime <container> python` brings a service back, `go` returns; `rollback` undoes a release, never a switch.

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
- The server's own commands have a language too (`watadeploy runtime tools go`, `python` for the way back), and an install
  goes by it, with the programs of the release being installed (`deploy/commands.sh`). `conformance/whole_deploy.py` leads
  them through the life of a server, on GitHub's machine.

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

## While an image holds both

- **The Go alone changes.** What used to be written twice is kept there: the calendars (`internal/market/data`), the tables
  (`internal/postgres/schema`), the list of settings (`internal/admin/catalog`), the words of the AI agent and of Claude's
  endpoint. CI refuses a Python file changed since it was ported (`python -m conformance.ledger check`); a fix that the operator
  asks for in both languages goes in one change, and the file's line says it again.
- **No format changes**: tables, files, messages, log lines and texts stay what they are, so that the Python can take over from
  the Go. What the Go keeps more goes beside, in a table or a file that the Python knows nothing of.
- **A backtest's fingerprint is of the Go** (`internal/tools/programs/backtests.go`): a change of a package that decides a
  result, or of the built Pine runner, makes every kept run one of older code, which its page then says. When it changes no
  result, and only then, `sameAs` says so there, with how that is known.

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
- **Commands** (`watactl web-token`, `saxo-login`, `admin`, `vault`): their usage is said in Go's words.
- **Schemas.** What a schema asks that WATA's do not use, some regular expressions among them, is refused aloud.

## What the Python does wrong and the Go does not

The port found faults in the Python. They are corrected in the Go alone, at the operator's word (24 December 2026): the
Python runs as it did. So:

- a service's switch brings its corrections, and going back to Python brings its faults back;
- when one of them happens during the days beside the live services, `watashadow report` and the comparison of the two
  consoles show a difference that is no fault of the Go's;
- each has a Go test that fails on the Python's way (the files `corrected_test.go`, and those beside them), and the tests run
  on both languages say which of the two does what.

**Trading: the trader and the position monitor**

- **A close that finds Saxo's positions unreadable** is handed over to the position monitor, which goes on until it is done.
  Python says that it failed, and nobody tries again: the position stays until its stop, the next signal or the day's close.
- **A purchase whose answer never came** is found again by its position, which is then managed as any other: the purchase is
  written down as it leaves, then with its answer, tried again for some twenty minutes while the database is away. Python takes
  the position for one "not bought by WATA": no stop, no sale at the day's close.
- **An access token that Saxo refuses before its hour** is given up at once: another is asked for, and the request leaves once
  more with it. Python keeps it until two minutes before its end, up to 18 minutes without an order.
- **RabbitMQ short of memory or of disk** has five seconds to take a message, then is left alone for a minute, Telegram being
  told directly. Python waits without end, and no other signal is handled meanwhile, a close included.
- **While Saxo's stream is silent**, what its REST API lists stands for the stream's last list: a position sold then is not sold
  again 20 s later, and one the stream never told of is looked at too, after 15 s, where in Python nobody judges it.
- **A trader that starts again** does not trade an entry that the one before it had traded, when Saxo shows that it did: the
  signal is written down as ignored. Python buys a second time.
- **One of the two services sells a position, never both**: it is claimed in the database first. A database that does not answer
  within a quarter of a second holds up no sale, nor does a service that keeps a position for more than 20 s.
- **A close still being tried** when the position monitor is told to stop goes back to the queue, for the next one to go on with.
- A balance read while an order left is not kept, where Python sizes orders on it for up to 30 s.
- The end of a position whose row is refused makes its loss and its message once; each lost position is taken back, whatever
  becomes of the others; a day's result that is slow to come makes no look at the positions late.
- **The account's key** is no longer in the refusal of an entry that found no turbo, which the journal and Telegram had, nor in
  the watchlist manager's `/healthz`.

**Saxo: the client, the login, the stream**

- An order that Saxo answers with any 2xx was taken, and a limit it writes in a way that cannot be read is a warning. Python
  says that the order failed, and writes no row of it.
- New tokens that neither the database nor the disk takes are used from memory, renewed, and written once something takes them.
  A code that someone hands over is taken as soon as a renewal is refused for good.
- A stream that comes back before it had heard anything asks for its positions and prices anew; one whose positions are refused
  after a reset opens again; a list of positions that becomes empty is told; one that cannot be read leaves the one before.

**Web server, control service, scheduler, Telegram**

- A trader that waits across a restart of the web server misses no signal: they are counted from the moment of the start, where
  Python counts them from 0 again. A confidence that is no number, half a letter and a moment on no calendar are refused (400),
  where one such signal could make every later poll fail.
- When Docker cannot be reached, each service is said to be unknown, with why, and a restart is refused in words (503); of two
  restarts asked at one moment, the second is refused (409).
- The scheduler takes an hour written `9:55`, and without day trading does all but the day's close. **Each job is done once a day,
  at its hour by its zone's clocks**: Python was an hour off for its first turn when it started on the eve of a change of the
  clocks, and did a job every other day when its hour falls on another day of UTC (22:00 in New York). What RabbitMQ does not
  take is tried again each minute, for two hours. The configuration's check refuses a `cooldown_after_loss_minutes` or a
  `max_trades_per_day` that is no number, which ended the trader as it started.

**Prices: the watchlist manager, the price recorder, the Capital.com feed**

- A turbo whose subscription has ended, without another being asked for in its place, is no candidate until it is followed again.
- The tables of a new month are made whatever Saxo refuses, and what is said of the volume is what is done.
- The feed opens one session as it starts, which its stream and its recorder share. Python opens two, a second apart, and
  Capital.com may refuse the second (429).
- The feed's probe asks for the minutes until now, and tells what it heard whatever is answered. Python's asks until a minute
  from now, which Capital.com refuses: while the market is open, it ends without its answer.
- The feed sends its session's tokens to Capital.com's own addresses alone; a quote dated by something that is no moment is kept
  without its date; the 90 s after which a silent stream is opened again are counted from the opening of the markets.

**TA engine, backtests and studies**

- A signal rule whose script ends its runner is left alone for five minutes, the others going on; the runner of the shadow rules
  starts again once the live rules have had their turn.
- A script kept with Windows line ends is kept with WATA's, and one that Python kept with them runs again: Python never found its
  fingerprint back, and refused it ("changed on disk since the rule was saved").
- A restart time that is no hour of a day is refused, where Python read `2115` as 21:05 and `21:60` as 22:00.
- A backtest of the journal whose trades pair only with positions without a result says so, where Python's failed at its end;
  two runs on measured fills are the same, the orders being read in an order; a run test of a script keeps a warning once.

**Console**

- The body of a sign-in, which anyone may send, is read up to 16 kB (413 past it).
- The best that a past day stood at (the reports' last seven days, the dashboard's) is that of its trades in the order in which
  they closed. Python asks its table for no order, and takes the one in which the rows happen to lie: a day that never rose above
  its start could be shown at +7 %.
- **Signal rules that cannot be read hold the TA engine back** while the market is open, from a deploy as from a restart of the
  console: Python counts them as none live. So does a configuration written so oddly that its hours or its jobs cannot be read,
  which ended Python's deploy with a traceback and its page of restarts with a 500: the reason is said.
- Of two restarts asked at one moment, the second is refused (409, a failure in Python). A word on a deploy counts as said once
  Telegram took it, and is said again a minute later until then.
- Of several saves of `config.json` that leave at one moment from the same reading, one is taken, and the others are told that
  the file has changed (409). Python takes them all, each over the one before.
- A library asked for its check as a signal rule is refused (422), a script downloads whatever alphabet its name is written in,
  and a size of price list written `inf` is refused.
- A run to make again that is stopped from its page is no longer asked; the chart of a rule's day is drawn when none of the day's
  signals names its script; a computation of the market days asked for while another ends is said to wait.
- A session of the market days kept while a page is read is there at the next page. Python may compare the days without it until
  another is kept.
- The page of the services' health is shown when the console cannot open the web server's token, which it then says of the web
  server. Python refuses the whole page (409).
- An indicator of LuxAlgo's says nothing of paper days outside their range when nobody knows it, and every verdict on it is read.
- A sample of the disk that is not UTF-8 is left out, where Python's page stops.
- What WATA's orders cost, and a turbo's chart over weeks, take as long however often they are asked for: PostgreSQL plans each
  of the pages' questions for its values. It otherwise plans one asked six times on a connection for any value at all, and what
  the orders cost was then not answered within 30 seconds. Python's pages meet it when they ask that often within five minutes,
  after which its driver forgets the question.

**AI agent and Claude's endpoint**

- A request that is tried again costs its conversation what it cost, once. Of two requests asked at one moment, one is taken; of a
  routine asked by hand as its hour comes, one start. A negative number of random entries costs its days in Claude's budget.
- One note for Telegram that cannot be read keeps no other from being told.
- A rule's change proposed after a script's change that was put in the editor and never saved is refused in words, and so are range
  bars written `R²`.

**The server's commands**

- `watawebtoken` says its help without a configuration, and no longer writes in the web server's log that it runs.
- The removal of the credentials' former places asks for Capital.com's login when its lines are in `.env`, which it then says to
  delete. A salt made again is for its owner alone.
- `watadeploy`: a moment written with a fraction keeps its offset from UTC, and a console put back has the language of its
  backtests back even when its pin was there and empty.
- No name, id, day or password takes a line break after it any more, wherever one is asked for.

## Known limits, in both languages

- `internal/market/data/macro_calendar.csv` knows the JOLTS releases to 1 December 2026: those of 2027 are to be added from the
  official page.
- A position monitor that crashes, or is killed, forgets the closes it was trying: only one that is told to stop hands them over.
  One that is told to stop finishes the sale whose turn comes meanwhile, as it does the one under way.
- A renewal of Saxo's login that got no answer is asked again with the same refresh token, which Saxo takes once: when the first was
  taken, its tokens are lost, and someone has to log in again.
- A signal whose body is no JSON is answered with a 500.

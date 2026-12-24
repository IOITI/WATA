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

## While both live

- **Only fixes** land in the Python. A fix goes in both languages, in one change: CI refuses a Python file changed since
  it was ported (`python -m conformance.ledger check`), until its line says it again.
- **No format changes**: tables, files, messages, log lines and texts stay what they are, so that either language can
  take over from the other.
- `src/backtest`, the files its digest covers and the built Pine runner are not touched: every kept run would turn stale.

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

What Python crashes on, Go says in words of its own, or goes on from: a file kept that is no object, a row without a price, a
request that lacks a part. No line of a Go log is followed by a traceback. Service by service:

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
- **Saxo.** A connection that Saxo closed while it was kept is replaced, where Python fails the request; a stream told to stop
  ends at once (Python may wait 30 s); a failure of TLS, of the compression or of a login's code is said in Go's words; the
  tokens read from the database are masked in the logs too.
- **Capital.com's feed.** A failure of TLS or of the WebSocket's opening is said in Go's words; told to stop while it has
  nothing to do, it ends well; a failed start is not said a second time on Telegram. An answer lost on a kept connection may
  be asked for twice (reads alone).
- **Dukascopy.** A day's file in another compression than Dukascopy's own is refused; the files written hold the same bytes
  once read, compressed otherwise.
- **Disk page and research export.** The export's files hold the same rows, compressed otherwise. A number of days to keep
  written `true` by hand is read as the usual one.
- **Pine.** A request given up stops the runner; what the system or a broken day file refuses is said in Go's words; a range
  in digits of another script is refused.
- **Studies.** The words on a picture are in another typeface, so its boxes may be a few pixels off.
- **Console.** Someone who is not signed in is told so before their request is found malformed; whole numbers past 64 bits
  are held to them; a credential opened while it runs is kept out of the logs too.
- **Schemas.** What a schema asks that WATA's do not use, some regular expressions among them, is refused aloud.

## Known limits, copied as they are

They were there before the port and are the operator's to decide on, not the port's to change:
- the trader and the position monitor can both sell one position at the same moment: Saxo's refusal alone stops the
  second sale;
- a close asked from the admin and still being tried is forgotten if the position monitor restarts;
- a balance read just before a sale can be kept after it, until the next reading (30 s);
- a sale waiting for its turn when the position monitor is told to stop may still leave.

Faults of the Python found while it was read, copied too. A fix goes in both languages, once the operator wants it:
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
- in Saxo's stream (`src/saxo_streaming/client.py`), a connection that ends cuts the sale that its last message began, a
  position subscription refused after a reset is not asked for again until the next connection, and an empty new list of
  positions is told to nobody;
- the Capital.com feed takes any address Capital.com gives for its stream, breaks its stream on a moment that is no number, and
  cuts one that was silent for 90 s at the market's opening (`src/capital_feed/client.py`);
- the size of a price list asked as `inf` is a failure, not a refusal (`src/admin/routers/data.py:1013`); samples of the disk
  that are not UTF-8 stop its page (`src/disk/files.py`).

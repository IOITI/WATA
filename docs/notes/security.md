---
paths:
  - "internal/webserver/**"
  - "internal/web/**"
  - "internal/logging/**"
  - "internal/plain/**"
  - "internal/admin/operator/**"
  - "internal/admin/luxalgo/**"
  - "internal/admin/indicators/**"
  - "internal/admin/agentreads/**"
  - "internal/admin/headers.go"
  - "internal/admin/server.go"
  - "internal/admin/session.go"
  - "internal/history/fetch/**"
  - "deploy/install_package.sh"
  - "admin_ui/src/features/auth/**"
---

# What may come in, and what must not go out

The doors of WATA, what is taken from a third party, what no log line nor answer may hold, and what root does on the host. The credentials themselves
are in `credentials.md`.

## The doors

- **Two auth schemes**: webhook uses `?token=...` query param; internal endpoints use HTTP Bearer token.
- **An access check goes by the path the routes go by** (`r.URL.Path`), never one made from the `Host` header, which the caller writes. The web server's IP allowlist was skipped that way (`fromKnown`, tested in `internal/webserver`).
- **A token row the web server cannot open is no token** (`doors.opens` in `internal/webserver`, `Unreadable` of `internal/vault`): never the token file of before, which holds the token of before any rotation. Checked there, by the web server alone.
- **No signal is dated ahead of the web server's clock** (`mostAhead`, 300 s, in `internal/webserver`, both `/webhook` and `/internal/signal`, 400): the store keeps the newest of each index by `signal_timestamp`, and one of the year 9999 would pass every later one over, the scheduler's close included. A signal passed over for a newer one is answered `superseded`, never `success`.
- **The admin's login counts the attempts under way** (`Throttle.Admit` / `Release` in `internal/admin/operator`): the check runs scrypt beside the other requests, so attempts sent at once were all read against the failures counted so far and every one verified. Failures and attempts under way together never pass `mostFailures` (5); one more is refused (429) until one ends. The lockout is audited once (`Throttle.Failed` says when it locks).
- **Admin client address** (`Proxies.Address` in `internal/admin/operator`): `X-Forwarded-For` is believed only from `admin.trusted_proxy_hosts` (default `["traefik"]`); other containers can reach `admin1:8082` directly and are known by their own address.

## What comes from outside

- **What a third party answers is bounded**: LuxAlgo's tool schemas are checked with nothing fetched, a reference outside the schema refused (`argumentsRefusal` in `internal/admin/luxalgo`: jsonschema's default registry fetched what a `$ref` named); a Dukascopy hour is read as it comes and given up past `mostHourBytes` (16 MB), over HTTPS only, its ticks decompressed to `mostHourTickBytes` at most and only its stream kept (`keptBytes` in `internal/history/fetch`).
- **No regular expression of a text someone else chose backtracks**: a lazy group followed by `\s*$`, or `\s*` beside a group that also matches a space, takes a time quadratic or cubic in a run of spaces. The TA engine's placeholders (`placeholder` in `internal/pine`, a script's alert message) and LuxAlgo's licence lines (`licenceSentences`, `LicenceOf`, `withoutAddress` in `internal/admin/indicators`, a script's header or LuxAlgo's answer) are matched in one run and trimmed in code, held to the old patterns' answers on random texts and the placeholders timed on crafted ones (`internal/pine/signals_test.go`, `internal/admin/indicators/reference_test.go`).
- **What anyone may send is logged on one line**: the admin's public callbacks (`/api/saxo/callback`, `/api/luxalgo/callback`) flatten their `error` before logging it: a line break would write an entry of its own, which the Logs page and the agent's `ops_logs` read as the admin's.

## What must not go out

- **No secret in a log line** (`internal/logging`): each log `logging.Open` makes cleans every line (`Secrets.Redact`) of the shapes of secrets (a token in a query, a Bearer header, the stream's `authorization=BEARER%20…`, Telegram's `/bot<id>:<token>`, `AccountKey=`/`ClientKey=` and `AccountKey: …` in a body or a message, a password in an address) and of the values registered with `Secrets.Register` (the configuration's secrets, the webhook token, Saxo's tokens, Saxo's account and client keys, Capital.com's login, the heartbeat URL), registered where a service reads them (Saxo's keys in `access.Open`, `internal/saxo/access`); a value is taken for a secret only when it looks like one (8 characters and not a plain word under 16). Until v0.59.1 the trader's start line wrote Saxo's keys (`Account: <key>, Client: <key>`): that shape stays among the patterns, for the files the Logs page still reads. The web servers' line for each request (`web.Serving`'s `Seen`, `internal/web`) has its address cleaned (`Clean`). The admin's Logs page shows, and searches, lines cleaned the same way.
- **What reaches Anthropic names no operator**: `ops_logs` masks client addresses and a credential's last characters in every line (`MaskedLine`, `MaskedLog` in `internal/admin/agentreads`); `memory_list` says since when the memory is paused, never by whom. An audit's Telegram announcement is held to `mostOnTelegram` (3,500; `internal/admin/operator`) and each key named in a save's to 120 characters: Telegram refuses a longer message, and the telegram service drops what it refuses.

## On the host

- **Root on the host never goes through a link a container could leave**: five services mount `var/lib` whole and the admin writes `var/lib/admin`, all as root. `watadeploy serve-requests` opens the admin's requests folder part by part from `/app/wata` without following a link (`plain.Folder`, `requestsIn` in `internal/release`) and lists, moves and removes through that descriptor; a folder on the way made a link is refused, nothing of it touched. The disk collector keeps its own samples outside `var/lib` (`server.md`). What watadeploy and the cluster's agent read where containers write (`config.json`, the rules, an agent's `meta.json`, the scheduler's log) is read as a plain file only (`internal/plain`: a named pipe there would hold them for good, and the deploy's lock or the lead with them). A new host command that reads or writes under `var/lib` does the same (`internal/plain/plain_test.go`, `internal/release/requests_test.go`, `internal/disk/sampling/keep_test.go`).
- **The database's and RabbitMQ's passwords have no fallback** (`POSTGRES_PASSWORD` and `RABBITMQ_PASSWORD` of `.env`, `${…:?…}` in the compose files, the override's setup service and `update_rabbit_password.sh`, held by `tests/test_deploy_compose.py`): until v0.104.1 the compose files fell back to passwords published with the code. `install_package.sh` refuses to install without them (`required_password`), before anything changes, and warns when one is its old fallback (known by its sha256 alone). The example DSN of `etc/config_example.json` carries a placeholder, not a password.

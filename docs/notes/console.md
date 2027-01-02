---
paths:
  - "cmd/wata-admin/**"
  - "internal/admin/*.go"
  - "internal/admin/health/**"
  - "internal/admin/events/**"
  - "internal/admin/system/**"
  - "internal/admin/services/**"
  - "internal/admin/logs/**"
  - "internal/admin/refuse/**"
  - "internal/admin/counted/**"
  - "internal/web/**"
  - "conformance/admin/**"
  - "admin_ui/src/features/system/**"
  - "admin_ui/src/features/logs/**"
  - "admin_ui/src/features/audit/**"
---

# The admin's own side: what it may write, health, events

What the console is allowed to do, and how it tells the open pages what happens. Its pages are in `admin-ui.md`; each of its parts has a note of its own.

## What it may write

- **Admin is opt-in** (compose profile `admin`). It reads PostgreSQL through a read-only pool, reaches the other services through what they expose (`/latest-signals`, `/internal/signal`, watchlist endpoints, RabbitMQ) and holds no Docker socket nor Saxo's token folder: it asks the control service for restarts (`deploy.md`). What it writes, through its one writable connection (the pause's): the pause of new entries (`trade_risk_state`), the credentials the operator sets (`credential`, and `credential_check` for the bot it tries), the MCP tokens (`mcp_token`) and a Saxo login's code and state (`saxo_auth_code`); `TestTheConsoleWritesFiveTablesAndNoOther` (`internal/architecture`) holds that list. All its outside access is handed to its parts by `internal/admin`, as interfaces that tests replace with fakes.
- **The admin may write to seven places, listed in a test** (`test_admin_writes_nowhere_else`, `tests/test_deploy_compose.py`): a new writable mount is a decision, not a side effect. Its container is the only one with a processor cap, because of the backtests, and has 3072M of memory: a run's child and its Pine runner share it, and one of Claude's Pine studies when the MCP endpoint or the AI agent is on (`admin.mcp.study_memory_mb`, 768 MB of heap). A study starts only with its heap and 128 MB more free, on whichever server it is made (`Kernel.ContainerMemory` of `internal/process`, which leaves out the file cache the kernel takes back, `inactive_file`).

## What it says

- **A count is written with its noun, "1 trade", "3 trades"**, never "3 trade(s)": `counted.Of` (`internal/admin/counted`, whose test reads every
  text of the admin), and `plural` on the pages (`admin_ui/src/lib/plural.ts`).

## Health and events

- **Admin health summary** (`internal/admin/health`) has a `saxo` entry that is not a service: it is "down" when the refresh token of `saxo_token` is missing or expired, which turns the top bar's state ("Saxo: authorise", `components/stateItems.ts`) and the System entry's badge on every page, and "unknown" while the login has no row (the services may still read the token file of before, which the admin no longer mounts).
- **A service's trouble is announced once two looks in a row see it** (`Watcher.lookAtServices` in `internal/admin/events`, since v0.114.2): the second look comes on the next round, 3 s later; a return to OK is announced at once, and only if the trouble was. It holds for all that hears `service_status`: the toasts, the bell, the triage. One look may be wrong about any service: on 21 and 22 Dec 2026 the admin was held for 5 to 10 s ten times, a check that was connecting then ran out of its 3 s, and six alerts, each triaged and sent on Telegram, said down services that were up.
  - **What held it**: the server's host takes back the memory left alone, and a collection by Python of the admin's whole memory asks for all of it back at once (6.6 s seen live, the process waiting in `kvm_async_pf_task_wait_schedule`, the guest's wait for a page its host swapped out). The health's reading of two logs made a dictionary of each of their 5,000 lines, every 15 s: enough for such a collection every 43 minutes (reproduced on a Mac with the server's log sizes; the server's own came 43 to 44 minutes apart).
  - **What keeps it away**: `Folder.Last` (`internal/admin/logs`) reads a log from its last line back, without an object a line (`internal/admin/logs/logs_test.go`). Work that makes thousands of objects on a timer brings it back. The Python admin also ran `gc.freeze()` a minute after its start, which left what the start loaded out of every later collection.
  - A call to a service that fails by a timeout is named (`internal/admin/services`: `rabbitmq: ConnectTimeout`).
- **What needs a look comes first, with what can be done of it** (`features/system/serviceTrouble.ts`, pure, and `ServiceActions.tsx`: the System page and the dashboard): the log that tells of it, opened on its warnings (`logHref`, which a test holds to the agent's `logOf`, to the logs the console shows and to the menu's address), its restart where the control service has a container of that id, and Saxo's panel in place of a restart that would sign nobody in. An entry added to the health takes its log in `logOf` and there.
- **Admin live events** (`/api/events`, SSE): a browser that left is known by the request's context, which ends then, and a comment keeps a quiet stream alive (`internal/web/events.go`). Keep `Unwrap` on what wraps an answer, so that a stream can be flushed, and keep the server's `Grace` (`internal/admin`), or an open page keeps the container from stopping. `internal/web/serve_test.go` checks the stop. The admin's answers of 4 kB or more go out gzipped (`web.Compressed`), never a stream: a request that accepts `text/event-stream`, and `/mcp`, go around it (tested).
- **The services map on System** (`features/system/serviceMap.ts`, EasyUI's `dependency-trace`) draws the service map of `AGENTS.md`, each node with the id of its entry in `internal/admin/health`: a service added there, or a link changed between services, is changed in that file too (its test holds the health ids).

---
paths:
  - "internal/admin/endpoint/**"
  - "internal/admin/toolbox/**"
  - "internal/admin/studies/**"
  - "internal/admin/skill/**"
  - "internal/research/study/**"
  - "internal/research/dayview/**"
  - "internal/research/picture/**"
  - "internal/admin/claude.go"
  - "internal/admin/claudetasks.go"
  - "cmd/wata-study/**"
  - "conformance/programs/test_study.py"
  - "conformance/admin/test_endpoint.py"
  - "conformance/admin/test_endpoint_agent.py"
  - "conformance/admin/test_endpoint_flows.py"
  - "skills/**"
---

# Claude's MCP endpoint

What Claude reaches of WATA from outside, on `/mcp` (`internal/admin/endpoint`). What the experiments, forward checks and the autopsy are is in `research.md`.

## The endpoint

- `/mcp` of the admin, off unless `admin.mcp_enabled`; the protocol is WATA's own (`internal/admin/endpoint/protocol`), with no SDK; the AI agent's `internal/admin/agent/tools` runs the same tools (`ai-agent.md`).
- Bearer tokens made on the server (`watamcptoken` → `watactl admin --mcp-token`); only their sha256 is kept. `endpoint.Gate` refuses any `Origin`, throttles, answers 503 while paused (System › Claude).
- The tools reach the admin only through `tools.Research` (named queries, no pool, no trading service). `offer.json` holds the exact tool list and `internal/admin/endpoint/tools/offer_test.go` that each has its function, `boundary_test.go` the import allowlist and the tripwires. A new tool needs both, and its line in the guide (`docs/guide/reference/claude-tools.md`).
- Pine studies: `wata-study` as a child of the admin (`internal/admin/studies`), one at a time. `npm run build:runner` and `npm run build:checker` in `admin_ui/` make what they run.
- **No call lasts 60 s**, after which Claude Code ends an HTTP request (unless the Mac's server entry sets `timeout`): tools answer within `toolTime` (50 s), `backtest_wait` waits 45 s at most. The eight tools that run a study have `Jobs: true`: done within 45 s they answer as before, otherwise they hand back a job (`internal/admin/endpoint`), which `job_wait` answers; the work goes on whatever becomes of the request, a job is the token's own and kept 15 minutes after it ends.
- Answers are held to what fits: `pine_run` lists the alerts asked for (`alert_titles`, `max_alerts`, every one counted by title) and, still over 32,000 characters, thins its plots' points, then cuts the alerts listed, saying so (`fitted` in `internal/admin/endpoint/tools/pine.go`), `pine_compare` its rows when asked (`rows`), `backtest_trades` its candidate turbos when asked; `data_bars` as CSV gives up to a week of bars (70,000, 8 MB, under the 16 MiB Claude Code reads).
- Numbers come back to six significant digits but three decimals at least (`compacted` in `shape.go`): six digits of Dukascopy's 29143.543 were 29143.5, which hid the decimal its range bars count in.

## What its tools do

- **A day as a backtest ran it, and its picture** (`chart_view`, since v0.79.0, the agent's too):
  - The study mode `view` (`internal/research/study`) runs a script on the TA engine's day holding the day, as the backtests run it (`window` with `detail`), or none for the prices alone.
  - Its pure parts are `internal/research/dayview`: rows that fit (`StepFor`), the moves after each alert (`edge.After` of `internal/backtest/edge`), the day's figures (`regimes.Of` of `internal/backtest/regimes`), swings, and the answer cut to its size (`dayview.Fit`).
  - Its picture is drawn in the child (`internal/research/picture`, with `golang.org/x/image`, from numbers alone).
  - A run's day is what it ran (`Source.Run` of `internal/admin/dayindicator`, which `Source.RunDay` starts from), with its trades and its signals that made no trade.
  - A tool answers a picture as `Pictured` (`internal/admin/endpoint/run.go`): the text held to its size, the PNG an image block apart, through a job and `job_wait` too.
  - Never on the lock box's days. Outside the backtests' fingerprint: no run turns stale.
- **The day budget counts trading days** (`Research.tradingDays`: weekdays outside the live closed dates, DD/MM/YYYY as the trader reads them), in `backtest_start` and every kind of `backtest_derive`.
- Claude's shadow rules (`internal/admin/endpoint/tools/shadow.go`): its own, never live; the only `SetMode` call in the endpoint is that of `Research.ruleShadowSave` (tested). Each is run first on its own history, and refused over `admin.mcp.shadow_day_ms` an engine day (2 s by default, 500 to 10,000: the operator's to raise).
- The TA engine runs live and shadow rules on two runners (`internal/engine`); given one runner, it runs every rule on it as before.

## The agent's memory, from outside

- **WATA's documentation is read here** (`internal/admin/endpoint/tools/docs.go`, over `internal/admin/docs`, `guide.md`): `docs_search` gives the parts that match, each with its excerpt and its address in the console, `docs_read` a page or one part of it, whole in one call. Nothing writes it.
- **The AI agent's memory is read here, and written as Claude's** (`internal/admin/endpoint/tools/memory.go`, through `Research.Memory`, the store of `internal/admin/memory`; `admin/memory` is in the boundary's allowlist): `memory_list` and `memory_read` change nothing (`tools/tasks_test.go` holds a memory whose `Save` panics), and a read notes its caller on the entry (`read_by`): the token's name, or `agent:<conversation>`. `memory_write` (since v0.114.0) creates an entry or changes one from the revision read, as `Claude(<token>)`: what holds the agent back holds Claude back (the operator's lock and pause, a stale revision, a text `Secrets.Redact()` would change), and Claude forgets, locks and renames nothing. The agent keeps its own two tools and is never given this one.

## Research tasks worked from outside

**Research tasks worked from outside WATA** (since v0.114.0; `tools/tasks.go`: `task_get`, `task_new`, `task_note`, `task_take`, `task_done`; `internal/admin/agent/conversations`, a part of `Agent`; `TaskWork` of the tools, an interface, nil while the agent is off, so that the endpoint still imports nothing of `internal/admin/agent`): the agent's tasks (`ai-agent.md`), worked by Claude Desktop, which never calls the Claude API and so spends none of their dollars.

- **One worker at a time** (`task.worker`, `agent` when absent, or `claude`): a task made here is Claude's (`request` -1, nothing queued); one of the agent's is taken between two of its requests (`Agent.ClaudeTake`: at once, or once the request under way ends, `task.handover`, settled in `Agent.taskWentOn`; refused while a question waits for the operator). One that the agent's pause holds before its request began is taken at once, that request taken out of the queue (`withdrawn`): it would end at no moment that Claude could wait for. While Claude holds it, no request of the agent's is taken (`claudeHolds`). **Only the operator hands one to the agent**, on its page, with the dollars it may spend (`POST /api/agent/conversations/{id}/task/agent`, `Agent.HandToAgent`): the endpoint never spends a dollar.
- **What Claude did is a journal of its own**, `claude.jsonl` beside the conversation's (never `activity.jsonl`, of which `transcript.Project` makes a request per event): notes, runs, when it took it, handed it, ended it. The page keeps the lines of a note (`linesKept` of `claudeWork.ts`), which `AIResponse` would join into one paragraph. The agent is told it once, in the request that hands it the task, or beside the operator's question once the task is over (`Agent.claudeSaid`, `claude_told`).
- **Its backtests are the task's**: `task_id` on `backtest_start`, `backtest_derive` and `exp_new`; `Research.runFor` checks what is left before the run is asked and counts it after, one asked at a time (`Research.asking`), refused past the deadline or with none left; the answer says what is left. The agent is never offered the argument (`droppedArguments`): its runs count from its activity. Past its deadline a task of Claude's ends by itself after `claudeGrace` (30 min), to leave time to conclude (`Agent.ExpireClaudeTasks`). Five at once, 200 notes of 4,000 characters each, 20 runs kept.
- **Its end is the agent's** (`Agent.tellEnded`): the queue takes its next hypotheses as `claude:<token>` (`task_done` says which it did not, `not_queued`), the hypothesis a routine's task took is settled with the experiment opened for it (`task` of the journal's `new` event), the teller tells it when asked. An ended task is never taken up again: another follows it (`follows`, `followed_by`), told what the first found.

## The skill for Claude Desktop

- **A skill for Claude Desktop** (`skills/wata-backtest-optimizer/`, never packaged; `skills/README.md` says how to zip and upload it): one of the operator's backtests worked toward their goal with these tools alone, no file nor script. The tests that read it (`internal/admin/skill`, and `skill_test.go` in the packages it rests on) hold it to the code: the tools, arguments, settings, causes and checks it names, a rule for every tool that writes, the operator's guardrails word for word, its example requests through the server's own checks. **A tool that writes added to the endpoint needs its row in `SKILL.md`**, and a change of the bar (`internal/admin/verdict`) its line in `references/robustness.md`; then the zip is built and uploaded again, by the operator.

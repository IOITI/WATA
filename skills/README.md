# Skills for Claude

Skills that Claude loads outside this repository, in Claude Desktop above all. They hold instructions alone: no script,
nothing that runs. Nothing here ships with a release (`package.sh` never takes it).

| Skill | What it does |
|---|---|
| [`wata-backtest-optimizer`](wata-backtest-optimizer/SKILL.md) | works on one of your backtests until it reaches the goal you set, or shows honestly that it cannot: the Claude Desktop side of AI agent › New research task |

## What `wata-backtest-optimizer` needs

- The `wata` connector (WATA's MCP endpoint, `admin.mcp_enabled`) in Claude Desktop, on **v0.114.0 or later**: the
  research tasks, the memory's writing and the day map came with that version, which failures recur with v1.6.0, the bar sizes with v1.7.0, exits
  in two parts and entries with a limit with v1.8.0, portfolios with v1.9.0. On an older one, the skill says what would not be kept and asks whether to go on. After an update of WATA, quit and reopen Claude Desktop: it reads the
  connector's tools when it starts.
- The AI agent on (`admin.ai_agent.enabled`) for the research tasks: they are its conversations. A task Claude Desktop
  works on spends no dollar of the API.
- A token of its own, if you want its work told from Claude Code's: what it writes (tasks, notes, memory, day map) is
  signed with its token's name, "Claude (claude-desktop)" for one named so on System › Claude.
- Your leave to use the connector's tools: Claude Desktop asks before a tool's first use. Allow for good those that
  read, and those you want it to write with, or the work waits for you at each one.
- Nothing else: no file, no script, no other connector.

## Build the zip and upload it

The folder is at the zip's root, as Claude wants it:

```bash
cd skills && mkdir -p dist && rm -f dist/wata-backtest-optimizer.zip && zip -r -X dist/wata-backtest-optimizer.zip wata-backtest-optimizer -x '*.DS_Store'
```

Then, in Claude (December 2026, [its help page](https://support.claude.com/en/articles/12512180-using-skills-in-claude)):

1. **Settings › Capabilities**: "Code execution and file creation" on. It is what lets Claude open a skill's files; this
   one runs nothing.
2. **Plugins** in the sidebar, **Add**, **Upload plugin**, with `skills/dist/wata-backtest-optimizer.zip`. Where the
   sidebar still says Customize: **Customize › Skills**, **+**, **Create skill**, **Upload a skill**.
3. Switch it on in your skills list.

The zip is not kept in git. A skill changed here is not changed there: build it and upload it again.

## Changing it

`go test ./internal/admin/...` holds the skill to WATA's code: every tool, argument, setting, cause and check it names
exists, every tool that writes has its rule, your guardrails stand word for word, its examples pass the server's own
checks. A tool added to the endpoint that writes needs its row in `SKILL.md`.

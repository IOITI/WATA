# The AI agent, the MCP endpoint, releases

What the Python does that the Go must do too, read in the code of 0.114.2 (6260c32) on 2026-12-23, before the port began.
It is a reading, not a proof: the reference answers and the outside-behaviour tests decide (`../README.md`). Line numbers
are that version's.

Paths are relative to the repository.

## A. anthropic SDK

Only `src/admin/agent/provider.py` imports it, inside functions (132, 140, 169).

| Use | provider.py |
|---|---|
| `AsyncAnthropic(api_key, max_retries=3)`, no timeout, URL or header set; remade when the key changes | 32, 131-135, 189-196 |
| `beta.messages.stream()`, iterated, then `get_final_message().model_dump(mode="json", by_alias=True, exclude_none=True)` | 198-211 |
| `beta.messages.count_tokens()`: 1 retry, 30 s | 231-235 |
| `models.retrieve()`, not beta: 1 retry, 15 s; key test, window, longest output, efforts, image and PDF input | 167-178, 213-229 |
| Betas `server-side-fallback-2026-07-01`, `thinking-display-updates-2026-08-18`, `context-management-2025-06-27`, `thinking-binding-controls-2026-08-01` | 35-38 |
| Events read: `message_start`, `content_block_start`, `text_delta`, `thinking_delta`, `input_json_delta` (length only). Signatures come only with the final message | 246-261 |

**Request** (src/admin/agent/loop.py:459-490):
- `max_tokens` 64000; one `system` block and a top-level `cache_control`, both ephemeral 1h.
- `eager_input_streaming: true` on every tool.
- Adaptive `thinking`, `display` `updates` (`summarized` for Haiku); `output_config.effort`.
- `clear_tool_uses_20250919`: from 150,000 input tokens, keep 8, clear at least 30,000.
- `fallbacks: "default"` except for Haiku.
- No metadata, tool_choice, temperature, stop sequences, server tools or Files API.
- `messages` holds `role: "system"` entries mid-conversation (250, 293); one left unanswered is dropped on replay (transcript.py:143-146).

**Counts** send the same request without `max_tokens`, `fallbacks` and its beta (loop.py:493-502).

**Errors** (provider.py:138-164): authentication, permission, not-found and bad-request are final. Rate limits, other statuses and lost connections are marked retryable, but after the SDK's own retries only the operator's click asks again (service.py:1181-1192). WATA itself retries one case, a `ValueError` of the SDK's parser: three tries in all (loop.py:300-309). Nothing recognises the 400 "bound to a different conversation": it ends as a final bad request.

**Stop reasons** (loop.py:189-205): `refusal` (`stop_details.category`), `model_context_window_exceeded`, `pause_turn`, `max_tokens`. Cost reads `usage.iterations[].model` and the `cache_creation` 5m/1h split (provider.py:103-128).

**Transcript**
- `messages.jsonl` is one `json.dumps(ensure_ascii=False, separators=(",",":"))` line per message, appended without fsync (store.py:51-52, 152-157). It is re-read and re-sent whole at each answer (loop.py:297-299).
- It is the SDK's re-serialisation, not the wire's bytes: nulls dropped, aliases kept (a `fallback` block's `from`, tests/test_agent_loop.py:297).
- Only `role` and `content` are sent. A line also keeps model, stop reason, usage, cost, `context_management` and `input_transformations` (loop.py:317-320).
- Changed on replay: answers holding a `fallback` block (transcript.py:43-65), and `wata_file` blocks, made base64 from disk, or a sentence once the file is gone (96-108).
- `_read_lines` uses `splitlines()` (store.py:73), while U+2028, U+2029 and U+0085 are written raw. A line holding one is cut in two and both halves are skipped with a warning (checked on `json` and `str` alone). Splitting on `\n` would send another history.

**`digest_of`** (loop.py:59-61): 16 hex of sha256 over `json.dumps([prompt, tools], sort_keys=True)`, default separators, ASCII-escaped, before the streaming flag. It is set when a conversation begins (service.py:1059, 1157; shared_tasks.py:575) and compared at each request (loop.py:149). Any difference in prompt, description, schema JSON or offered tools adds `block_binding: drop_block` and its beta to every later request of that conversation.

**Tool definitions** (tools.py:844-852): the MCP SDK's `input_schema` without `DROPPED_ARGUMENTS` (149-154) and the top-level `title`. At most 68: 44 MCP, 7 own, 1 action, 3 shown, 2 memory, 6 ops, 5 LuxAlgo. `jsonschema` checks arguments against them, and its message goes to the model as it is (984-987).

Pinned by tests/test_agent_loop.py:182-209, test_agent_context.py:186-206, test_agent_tools.py:55-74 (names in order).

## B. mcp SDK

**Server** (src/admin/mcp_server/server.py:43-77): `MCPServer`, one prompt, `subscriptions=False`; streamable HTTP, `json_response=True`, `stateless_http=True`, the SDK's host check off. Protocols 2025-11-25 and 2026-07-28 must both answer (tests/test_mcp_server.py:100-114).

**Auth** is WATA's own. `McpGate` (gate.py:62-99), in order: POST only (405), no `Origin` (403), 10 failures then 900 s (429), bearer (401), pause (503), `/mcp/` rewritten, 4 calls at once per token, the rest waiting.

**Registration** (budget.py:172-188): the function's signature with `str` as return, its docstring unless a description is given, `ToolAnnotations`, `structured_output=False`. A picture is a text block and a PNG `ImageContent` (71-76).

**Schemas** come from the SDK (pydantic 2.12.5) on bare annotations and defaults. The package has no `Annotated`, `Field` or `Literal`, so allowed values are refused in the tool's body and absent from the schema. No test pins their exact JSON; `digest_of` depends on it. Looser checks: test_mcp_server.py:60-75, test_mcp_tools_tasks.py:207-219, test_skill_optimizer.py:178-209 (argument names, read-only hints).

**56 tools** (test_mcp_server.py:18-34).

**Answers** (budget.py:43-60): 32,000 characters, 2,000,000 for exports, 50 s; compact JSON, `ensure_ascii=False`, `default=str`. An unexpected error tells Claude the Python exception's class name (97-99).

**In memory, lost at a restart**
- jobs, 5 ended ones kept at most (jobs.py:18-20, 80-88)
- idempotency keys (facade.py:276-277)
- failures and semaphores (gate.py:57-60)
- the hour's study minutes (src/admin/studies.py:57, 78-87)
- the last 200 calls shown (calls.py:24)

Runs per day are counted from run ids on disk (guards.py:53-56).

**Client**: the agent opens `Client(server)` in memory, one per request (agent/tools.py:885-892, 934-950). LuxAlgo gets a new `httpx2.AsyncClient` and `Client(streamable_http_client(…))` per call, with a Bearer header (luxalgo.py:225-239); WATA reads `content`, `is_error` and `structured_content` (298-312). Its OAuth is WATA's own over `httpx`, pending states and registered clients in memory (luxalgo_auth.py:69-88).

## C. Release and operations

**`wata-base` is written in**
- docker_build.sh:30, 42
- deploy/docker-compose.yml, 12 defaults from 182 to 677; deploy/docker-compose_dev.yml:36-112
- deploy/install_package.sh:149-160, 229
- src/release/host.py:40 (used at 476, 592, 968, 1029, 1270, 1311-1318, 1391)
- src/service_control/docker.py:33
- .github/workflows/ci.yml:73-245

**A container pinned to an image without Python** (host.py unless said)

| Step | What happens |
|---|---|
| Pin | Any name works (123-133) |
| Plan | `facts()` runs every existing container's image with `--entrypoint python` (400-406, 627-628). One failure raises (356-358), so the plan of **all** containers fails. With it go `status`, `apply`, `full` (cli.py:140-142), the admin's requests (1144, 1171) and the playbook's plan step (deploy_app.yml:75-78). The status keeps the last plan and an `error` no page shows (1212-1238) |
| Plan, manifest there | A file already at `release/manifests/<image id>.json` is used, whoever wrote it (529-542). Its `code` and `libraries`, and the image's Env, Cmd, Entrypoint, WorkingDir and User, are compared with `wata-base:<newest>`'s (545-556, 602-603, 631-634). Any difference is a change, grouped with each changing container that shares a changed file (plan.py:78-116, 135-155) |
| Apply, full | The target is always `wata-base:<newest>` (967-976, 1025): the container goes back to Python |
| Bootstrap | Fills missing pins only, with `wata-base` (1297-1318) |
| Rollback | Replays the last apply's image names, reads no manifest (988-1004): works |
| Readiness | web_server, watchlist_manager, admin and service_control are probed by `docker exec … python -c` (434-441, 773-799): not ready after 180 s, left running, the rest skipped (898-904), exit code 3. Others: heartbeats, queues, state rows, the scheduler's exact log lines (59-60, 764-795) |
| check-config | `python -c` in each pinned image (458-471, 1261-1277): fails, and the admin says on Telegram it "would not start on config.json" (src/admin/release.py:237-243) |
| check-image | `wata-base:<version>` only (473-477). check.py wants Node, `pip freeze` equal to requirements.txt, 26 imports, the validators, the Pine runner and the backtests' digest (22-31, 91-164) |
| Prune | The pin keeps the release folder whatever the image's name (1344-1347); only `wata-base` and `wata-backup` tags are removed (1391-1393) |

A container name absent from manifest.py's `CONTAINERS` is never planned, pinned or checked (605, 1268, 1297).

**service_control** lists any image. A restart answers 409 unless the compose label matches and the image starts with `wata-base:` (docker.py:90-94, app.py:109-110). The admin's own readiness checks enter no container (src/admin/service_restart.py:385-431).

**A guard that fails open**: `docker top admin1` is searched for `-m src.backtest.run`, `-m src.backtest.turbo_model` and `-m src.research.study` (host.py:52-53, 697-703). Children with other command lines count as none. The admin starts them as `sys.executable -u -m` (src/admin/processes.py:46-56).

**Label**: `wata.content`, 16 hex over `Dockerfile requirements.txt VERSION src` (docker_build.sh:13-16, 41), compared only there (22). Anything added under `src/` changes it and is copied into the Python image (Dockerfile:32). The zip takes `src`, `etc` and named files only (package.sh:47-62).

**Commands**: `watatool` sets `WATA_IMAGE_<SERVICE>=wata-base:<newest>` over the pin (install_package.sh:219-231), so they stay on Python whatever the service runs.
- trader1: `src.saxo_authen.cli` (239), `src.vault export-saxo` (304)
- web_server1: `src.web_server.cli` (252)
- admin1: `src.admin.cli`, for the password, TOTP and MCP tokens (261, 274, 289)
- price_recorder1: `probe`, `tradable_probe`, `export` (321-326)
- `vault_tools`: the other `watavault` commands (307)

README.md:783-784, 878, 900-902 still document `docker exec capital_feed1|ta_engine1 python -m …`, which run the service's own image.

**Admin pages**: one `newest`, one version per container (admin_ui/src/features/system/release.ts:93-132); a request names no image (src/admin/release.py:148-166). Disk offers folders by version (src/admin/disk_cleanups.py:38-61) and counts Docker's images as one total (src/disk/collect.py:278-301).

**Tests that would refuse**
- test_deploy_compose.py:240-265 (11 services on `wata-base`, each exact default), 276-282 (11 `exec python -u` lines), 387-401, 455-463, 1015-1025 (docker_build.sh builds exactly two images).
- test_release_manifest.py:176-188 (compose roles, manifest and start script agree), 191-203 (any undeclared non-`.py` file under `src/`), 249-267.
- test_service_control.py:167-171, 343-356; test_release_host.py:271-288, 402-409, 648-655, 682-710; ci.yml:96 (11 containers in the manifest).
- test_release_plan.py and test_disk.py do not name `wata-base`; I read only their test names.

**Host-side Python** (the server's python3, 3.10 or newer, install_package.sh:20-23; stdlib only, test_release_guards.py:213-225): `watadeploy` runs `src.release.cli` and `watadisk` runs `src.disk.collect`, from the newest release's folder (193-214), also started by systemd units (474-541). They load:
- src/release/{cli,host,plan,manifest,guards}.py and src/heartbeat.py
- src/disk/{collect,files,kinds,trend}.py
- src/trade/data/us_market_calendar.csv

## Not verified
- SDK internals (no copy in this folder): the exact schemas emitted, argument coercion, anthropic's default timeout, retry rules and serialisation, how the API binds thinking.
- Docker's answer to a missing `python` (read from how the code treats exit codes), and that compose prefers the shell's variable to `--env-file`, on which `watatool` rests.
- The server: its pins, images and cron. No test was run.

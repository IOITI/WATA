---
paths:
  - "internal/release/**"
  - "internal/deploy/**"
  - "internal/control/**"
  - "internal/tools/**"
  - "internal/admin/releases/**"
  - "internal/admin/restarts/**"
  - "internal/admin/releasing.go"
  - "internal/admin/restarting.go"
  - "cmd/watadeploy/**"
  - "cmd/watactl/**"
  - "cmd/wata-service-control/**"
  - "deploy/**"
  - ".github/**"
  - "Dockerfile"
  - "docker_build.sh"
  - "go_build.sh"
  - "package.sh"
  - "conformance/whole_deploy.py"
  - "conformance/programs/test_watadeploy.py"
  - "conformance/services/test_service_control.py"
  - "admin_ui/src/features/system/**"
---

# Releases, deploys, restarts

What a release ships, how a deploy recreates only the containers it changes, and how the console restarts them. The server itself is in `server.md`.

## What a deploy does

**A deploy recreates only what a release changes** (`internal/release`, `internal/deploy`, since v0.61.0; `watadeploy` on the server):

- **Installing stops nothing**: `install_package.sh` builds `wata-base:<version>` and `wata-backup:<version>` beside the running images (`docker_build.sh`, only when that version with that content is not built yet, its label `wata.content`), checks the image (`watactl check-image`, in it, on the server's `config.json`, without network: CI's check), and only then writes `/app/wata/VERSION`, the newest release, whose compose files every command uses. `latest` is never moved again. Without `etc/config.json` it ends before anything is changed: Docker makes a folder of a file it is to mount and does not find, and one of that name is refused too.
- **Each container runs the image its pin names**: `/app/wata/release/images.env` (`WATA_IMAGE_<CONTAINER>=wata-base:<version>`, `imageVariable`), read after `.env` by every compose command (`--env-file` twice), outside every container. Only `watadeploy` changes a pin, recreating that container alone (`up -d --no-deps --force-recreate --pull never`); `watastart` is `up -d --no-recreate`. The first install pins each running container to the image it runs, tagged with its own `/app/VERSION` (`bootstrap`), so that the switch recreated nothing. No container mounts a file of a release's folder (`tests/test_deploy_compose.py`): the backups' script is in their image.
- **A release before 1.2.0 holds Python too**, and may still be put back. What a deploy asks of its image is asked of its Python (`inPython` in `internal/release/docker.go`: its manifest, whether a server answers), and the `WATA_RUNTIME_<CONTAINER>=go` lines of `images.env` stay for it, which nothing else reads: without them its own compose files would start every service in Python. A release without Python is refused before anything changes while a container runs Python (`host.checkImage`). All of it goes with the last of those releases.
- **A command cut short is closed by the next one** (`host.settled`, in `begin` and `rewrite`): a status that says an apply runs while nobody holds the lock. The admin itself takes it for over after an hour of silence (`silent`), says so once and takes requests again. While a command moves containers, a connection that drops ends nothing (`begin`).
- **What changes** is read inside each image, which says itself what each container runs of it (`watactl manifest`, `internal/release/shipped`; cached by image id in `release/manifests/`): the files its program is made of, compared as syntax trees (`bin/manifest.json`, below: comments and layout change nothing), those of the programs it starts (`Children`, the admin's backtests and studies), the folders it reads there (`Reads`: the console's pages, the Pine runner, the checker), and the versions of its libraries; the platform (Go, Node, the system's packages) alone is optional. **A program that a service starts, or a folder that it reads in the image, is said in `Services`**; one that the console starts is named among its own processes too (`backtests`, `studies` in `internal/release/facts.go`: a child not named there counts as none, and a deploy would cut it). The server's commands (watasaxoauth, watawebtoken, watamcptoken, wataprices, `watavault export-saxo`) are `watactl`'s, run in a container of their own on the newest image (`watatool`, `compose run --rm --no-deps --label traefik.enable=false`): with `docker exec` they ran the service's image.
- **The plan** (`internal/deploy`, pure): unchanged, change (code, libraries, compose definition compared with the files that created the container, its label, without the image and `depends_on`, or the image's own settings), optional (platform), infrastructure (Traefik, PostgreSQL, RabbitMQ: only `watadeploy full`), absent. Containers that change because of the same file form a group that moves together; a group goes now when none of its members is held back.
- **Guards** are the admin's restart guards, moved to `internal/deploy` (`internal/admin/restarts` and `internal/admin/hours` read them there, the reference tests of `internal/deploy` hold their answers), plus `HoldsDeploy`: the price recorder and the Capital.com feed wait for WATA's market to close (the operator's choice, 2026-10-29). The market is open, for a restart and a deploy, by `MayTrade` (since v0.104.1): WATA's hours on a weekday (`Hours.Hold`), less the days the trader takes no entry on (the configuration's `market_closed_dates` and the US market's holidays, read on the day of the market's hours as `Entry.Market` of `internal/rules` reads them) and what follows the close of a day the US market closes early. The calendar is the trader's own (`market.Days()` of `internal/market`), built into the program. `MarketOpen` stays the hours alone: what waits for the day's close (paper days, nightly runs, the debrief, the downloads, the export) has nothing to do on a holiday that it would not do in the evening. Until then a US holiday counted as an open market: on Thanksgiving 2026 a deploy of eight containers was held back whole, with no position open and every entry refused, and had to be forced. The host reads the facts itself (psql through `docker exec postgres`, the monitor's heartbeat, `config.json`, `rules.json`, `docker top admin1` for backtests and studies, the agent's `meta.json` statuses) and fails closed.
- **Cleaning up** (`host.cleanup`, `watadeploy prune`, run at each install and from the Disk page): under the apply lock (refused while one runs), the release folders and images `prune` removes, the images no tag names (`docker image prune --force`, dangling only), and Docker's build cache unused for a day (`docker builder prune --force --filter until=24h`). Never `--all`, never a volume.
  - **What prune keeps** is what `keptBy` gives, each with why: the newest three; one a container is pinned to; one whose compose files made a running container (Traefik, PostgreSQL and RabbitMQ keep 0.59.1's); one the last five applies moved a container from or to, only while that image is there (a rollback recreates on the image with the newest release's files); the last whose image holds Python, until the operator says that it goes. The status says it (`host.releases`: `installed`, `kept`, `prunable`) at each plan and after each cleanup, and the Disk page offers exactly `prunable` (`releasesToGo`) and says what is kept (`keptSentence`). Until 2026-11-19 the page worked the list out itself, offering 0.59.1 to 0.90.0 while prune removed 0.82.0 alone.
  - **The build cache**: without `--all`, buildkit never prunes a record an image shares, so only the layers no image holds go (those of images removed, the build contexts, node's image, fetched again at the next build). Two weeks kept 1.5 GB of removed images' layers.
  - **What Docker gave back**: `docker builder prune` is buildx's on the server (Docker 29: the CLI hands `builder` to buildx), whose table ends `Total:\t1.527GB`, not `Total reclaimed space:`; `reclaimed` reads both. Until 2026-11-19 it read neither of buildx's, and the page said "0 B given back"; a figure not said is now said so (`lastCleanupSentence`). Each part said apart, recorded in the status (`cleanup`), which the admin announces once (`news.cleanups`).
  - **The server's own nightly prune**: `/etc/cron.d/docker-image-prune` (no package's, made 2026-04-16) runs `docker image prune -af --filter "until=24h"` at 00:43 UTC; until 2026-11-19 it deleted every WATA image no container ran (the rollback images of 0.84.0–0.88.0, an installed image waiting more than a day for its apply). It now has `--filter "label!=wata.content"` (every image `docker_build.sh` makes carries that label; the old line kept in `/root/docker-image-prune.cron.bak-20261119`). `/etc/cron.d/docker-builder-prune` (Sundays 03:27 UTC, `docker builder prune -f`) is left: it takes what ours takes.
- **Applying** (`internal/release`): a lock, a dump (`pg_backup.sh now`, which ends with an error when it made none: nothing is touched then, unless it was asked with `--no-dump`, as `full` may be too; a rollback makes none), then in `Order` (backups first, the control service before the admin, the admin last) the guards again, the pin, the recreate, and the admin's criteria read from the host (`untilReady`) (180 s running and steady, 180 s at work). One that does not stay up goes back to its image of before and the rest waits; one not seen at work stops the rest and stays. `history.jsonl`, `status/status.json`.
- **From the admin** (System › Release, `internal/admin/releases`; actions enabled, audited): it writes a request into its own `var/lib/admin/deploy/requests/`; `watadeploy-requests.path` (systemd, made by the install) runs `watadeploy serve-requests`, which moves the file out of the admin's reach, reads it without following a link, accepts only the newest release and containers that wait for it (10 min at most), and applies with the same guards. A request may instead be a cleanup (`action: "cleanup"`, nothing else in it but its id, who and when: the Disk page's), carried out as `watadeploy prune` is. The admin never holds Docker, compose or the pins; it reads the status read-only (`/app/var/lib/release`), refuses its own restart plans while an apply runs, announces outcomes once (Telegram, `release` events), and says once after the close what still waits. `watadeploy-config.path` checks, each time `config.json` changes, that every image in use still starts on it (`host.checkConfig`, its refusal cleaned as a log line is).

## What a release ships

- **`bin/` is what a release ships** (`go_build.sh`, `internal/tools/programs`: static, x86-64, no path nor time inside, the same bytes on the Mac and in CI, which prints their sha256). `bin/manifest.json` names each program's files, compared without comments and layout: a change recreates only the containers that run a program it is part of. The server never compiles. A build is made aside and put in place whole: one that fails leaves `bin/` as it was.
- **The image is Node's small one with the Go programs in it** (`Dockerfile`: the programs, the console's pages, the Pine runner and the checker of TradingView's rules; no Python, no compiler). Nothing is compiled as it is built, on the server beside the running containers: `package.sh` made everything before. Its Node is `admin_ui/.nvmrc`'s, held by `tests/test_deploy_compose.py` with the workflows'. It comes without the authorities that TLS is checked by, so the `Dockerfile` adds them and `watactl check-image` looks for them: without them a service starts and hears nobody.
- **The image's check** (`watactl check-image`: `internal/release/shipped`, `cmd/watactl/image.go`; at each install and in CI): the programs are there, the pages, the Pine runner and the authorities too, every service takes the server's `config.json`, and the Pine runner runs, confined. What is wrong refuses the release, before anything changes.

## Restarts from the console

**The control service holds Docker's socket for the admin** (`internal/control`, `service_control1`, profile `admin`): a mounted socket answers anything, read-only or not, so its code is the limit.

- `docker.go` makes two calls, and the ping (a container's state, its restart without `t`, so with its own `stop_grace_period`) at the API version the daemon's `/_ping` gives, never a version written in the code (Docker 29 refuses those below 1.44); a container is restarted only when its compose label and its image are WATA's.
- `services.go` lists the ten containers it may restart, held by `internal/architecture` to the compose file and to the catalog's services: never PostgreSQL, RabbitMQ, Traefik, the backups or itself. One restart at a time; the trading path at most once in 5 min and 3 times an hour.
- Reached on `control-net` (internal, the admin and it alone) with the token of `var/lib/service_control/token`, a compose file-based secret of both made once by `install_package.sh`; nothing of it in PostgreSQL, so that a restart works with the database down. `tests/test_deploy_compose.py` holds who has the socket, the network and the secret.
- The admin's side (`internal/admin/restarts`: `Control`, `Plans` and the routes): what holds a restart back (`Situation.HoldsRestart`: positions in the database or listed by the monitor's heartbeat, the market open by `MayTrade` of `internal/deploy`, the deploy's own rule, which knows the US holidays and early closes (`MarketOpen` of `internal/admin/hours`, the hours alone, stays the rule of the downloads, the export and the paper days); sales being tried; a scheduler job within 2 min; live rules; backtests and studies; the AI agent's requests under way), a plan in `Order`, the admin last and alone, the next service only once the one before is at work again (`Work`), the guards read again before each step. "Restart anyway" (`force`) is recorded in the audit. What a service does not run with (`Pending`) comes from the editor's journal of saves against the container's start, a hand edit said from the file's time. Restarts are never the MCP endpoint's (`internal/admin/endpoint/tools/boundary_test.go`).
- CI restarts a container named like WATA's on the runner's Docker through it, which then reads a file bind-mounted alone and replaced since (as the editor replaces `config.json`), and sees it refuse what is not WATA's.

## Packaging and deploying

- **Build package**: `./package.sh` → creates `wata_app_v<VERSION>.zip`
- **Deploy**: `./deploy_app_to_your_server.sh` from `deploy/tools` (Ansible playbook `deploy_app.yml`): installs the release beside what runs (nothing stops), says the plan, then applies what may go now (`watadeploy apply`); what is held back waits for `watadeploy apply` or the System page. `-e apply=none` installs only, `-e services=...` applies those, `-e force=true` whatever holds them back, `-e full=true` stops and starts everything (infrastructure changes). The script ends with the playbook's own code, and says that the release is installed only once the playbook went to its end
- **Each release is published on GitHub too** (the operator's wish, 1 January 2027), once its checks are green there and, when it is deployed in the same go, once the server runs it: `gh release create v<VERSION> --target <commit>`,
  its title and its text the changelog's, with those of the versions it carries that had none of their own. The changelog's relative links are made whole first, which a release's page needs, and a bare `@name` taken out, which GitHub would notify. The tag starts no workflow
- **The website** (`IOITI/wata-docs`, made with ioiti-ui) is the guide drawn as pages: its workflow takes `docs/guide`, the logo, the README's "Find your way" and the last ten entries of the changelog from WATA's `main`, as they are when it runs: every night, and by hand once a release is on `main` (below) to not wait for it. GitHub switches the nights off in a repository where nothing happened for 60 days, and says so by email. What the site cannot read (the README's table gone, a page it names that is not there) stops its build, and leaves the site as it was; nothing of WATA's asks it, and it needs no secret

## CI

**CI** (GitHub Actions), on each push to main and each pull request:

- `ci.yml`, always: the files that say the same thing twice (`tests/test_deploy_compose.py`, the versions pinned); the Go (`go vet`, every test with the race detector, its linters: `.golangci.yml`); the images built by the server's own `docker_build.sh`, with the check that the install makes and the manifest that a deploy reads asked of it, and a toy compose project on real Docker where one pinned container is recreated alone and the other untouched; the live tests against PostgreSQL and RabbitMQ; the services, the console and the commands looked at from outside (`conformance/`, in parts side by side); the admin interface (its lint, ioiti-ui's guide in `docs/notes/ioiti-ui.md` and its doctor, its types, its tests, its build).
- `deploy.yml`, when a file of the deploys changed: a whole server made from nothing by the operator's package and playbook, on the last release whose image held Python, moved to the one of today, back and forward again, then updated, undone and cleaned up, on real Docker and systemd (`conformance/whole_deploy.py`).
- `cluster.yml`, when something that a cluster rests on changed: two whole servers (and a third that only votes, in the other of
  its two jobs), each a container with its own systemd, Docker, firewall and address, installed by the operator's playbook over
  ssh, which trade at one made-up Saxo while their leader is killed, frozen and cut off, and a next release is deployed
  (`conformance/whole_cluster.py`, a story after the other; the programs built with the tag `conformance` on a clock that is led).
- Each of the last two can be started by hand. `tests/test_deploy_compose.py` keeps the workflows, the `Dockerfile` and the compose file saying the same thing.

## Commands

```bash
# Deploy (via Ansible, from deploy/tools): installed beside what runs, then only what the release changes recreated
./deploy_app_to_your_server.sh [-e apply=none] [-e services=admin1,service_control1] [-e force=true] [-e full=true]
# On the server: what runs where, what waits, applying it (cmd/watadeploy, internal/release)
watadeploy status | plan | apply [--services a,b] [--force] | rollback [container] | full | check-config | prune   # prune: old releases, untagged images, build cache no image holds unused a day
# The website, without waiting for its night (from anywhere, signed in to GitHub)
gh workflow run deploy.yml --repo IOITI/wata-docs
# The programs alone
./go_build.sh                                       # cmd/ -> bin/ for the server, with bin/manifest.json (package.sh runs it)
```

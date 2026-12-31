---
paths:
  - "internal/postgres/**"
  - "internal/disk/**"
  - "internal/admin/storage/**"
  - "internal/admin/storage.go"
  - "cmd/watadisk/**"
  - "deploy/docker-compose.yml"
  - "deploy/docker-compose.override.yml"
  - "deploy/install_package.sh"
  - "deploy/pg_backup.sh"
  - "deploy/pg_backup.Dockerfile"
  - "admin_ui/src/features/disk/**"
  - "conformance/programs/test_watadisk.py"
  - "conformance/admin/test_disk.py"
---

# The server: its database, its disk, its ports

What the server holds and how much of it is left. What root may do there with a file a container could have made is in `security.md`.

## PostgreSQL

- **PostgreSQL 16** — replaces DuckDB (migrated in v0.7.0). DuckDB config is dead. Dumped by `pg_backup1` (`deploy/pg_backup.sh`): each night at 02:17 UTC without the bars' rows, whole on Sundays, 14 and 4 kept in `var/lib/backups` (`last.json` for the admin's health, read-only), pulled to the Mac by `lab/sync.sh`; `docker exec pg_backup1 sh /pg_backup.sh check` restores the newest into a scratch database and counts the trading tables. With `BACKUP_AGE_RECIPIENT` and `BACKUP_S3_BUCKET` in `.env`, each dump is also encrypted with age to the operator's public key (its private half stays on the Mac) and sent with rclone to an S3-compatible bucket, 14 nightly and 8 Sunday copies kept there (`last.json`'s `offsite`; health warns after two nights without a copy sent); the image is `wata-backup:<version>` (`deploy/pg_backup.Dockerfile`, age and rclone pinned by version and sha256, and the script copied in, built by `docker_build.sh` from those two files alone; its build arguments are `PINNED_*`, since rclone takes any `RCLONE_<flag>` of its environment for that flag, and `RCLONE_VERSION` was read as `--version`), and nothing on the server can decrypt. `python -m lab backup check [--offsite]` restores the newest dump, or the bucket's newest copy, on the Mac and counts the same tables. Out of memory, the kernel kills the admin and the backups before the trading path (`oom_score_adj`, `tests/test_deploy_compose.py`). Its container has 1536M, `shared_buffers` 512MB, `effective_cache_size` 1GB, `work_mem` 16MB and a `/dev/shm` of 256m (`command` and `shm_size` in the compose file, held by `tests/test_deploy_compose.py`), for a server of 8 GB: a change of them restarts the database, so it waits for a closed market.

## The disk

- **The disk** — one ext4 root of 96 GB holds everything (2026-11-17: 13 GB used; PostgreSQL 0.9 GB, the recorder's bars about 35 MB a trading day; 2026-11-19: Docker 8.6 GB in `/var/lib/containerd`, the containerd image store, Docker 29.9). `watadisk.timer` (made by `install_package.sh`) samples it every hour on the host, at the lowest priority (`watadisk now`: `internal/disk/sampling`), into `var/disk` (`samples.jsonl`, 14 days; `latest.json`), its own folder, which no container mounts, then copied to `var/lib/disk`, which the admin mounts read-only and the scheduler reads through `var/lib`. Five containers write in `var/lib` as root, so the collector, root on the host, never reads `var/lib/disk` (but once, to take the samples kept there before) and writes there only to a name of its own made by `O_EXCL`, renamed over the old file: a link left there is replaced, never written through (`internal/disk/sampling/keep.go`: a plain file only, never through a link, nor a pipe or a device)

## The disk, kind by kind

**The server's disk, kind by kind, and where it goes** (`internal/disk`, the Disk page under Operations):

- **The collector** (`internal/disk/sampling`, host only: only `cmd/watadisk` imports it) measures the filesystems (`statvfs`), WATA's folders in one walk by the blocks their files take (links not followed, other disks not entered), each release's folder, `/var/log` and Docker's container folders, the dumps, the day files' first and last day, `docker system df` and PostgreSQL's tables with their monthly partitions (`docker exec postgres psql`, SELECTs alone). A source that fails is said in the sample's `errors`; the rest is measured. Samples older than 14 days are dropped at each write. Docker's build cache is what no image holds (`docker buildx du`'s total less its `Shared:`, `buildCacheShared`; `build_cache_total` beside it): `docker system df` counts the layers the cache shares with the images in both, 4.0 of its 5.5 GB on 2026-11-19, so the kinds summed more than Docker held and System less. Samples before 2026-11-19 hold the total; buildx not answering, the total stands. The kind's description in `internal/disk/kinds.go` ("never pruned by WATA", wrong since v0.89.0) waits for a release that recreates every container anyway: every program that checks the configuration holds that file.
- **The kinds** (`internal/disk/kinds.go`, pure) are read from what a sample measured, each time, so that a kind changed applies to the samples kept: Saxo's and Capital.com's prices (their tables), the day files, Dukascopy, the backtests' runs, the Pine cache, the database's own files (its folder less its tables), dumps, logs, releases, Docker's images, build cache and containers, the admin's files, other WATA files and System (the disk's used space less all of them, on one disk only). A kind added there needs its measure in the collector.
- **The levels** (`internal/disk/levels.go` and `judge.go`, pure; `reporting.disk_warning_free_percent` 15, `disk_critical_free_percent` 5, `disk_warning_days_left` 14, checked by `internal/config`): low, critical, a warning when the free space's pace of the samples reaches the critical level within that many days, and `stale` when no sample came for 3 h. Read by the admin (`storage.Watch`, `internal/admin/storage`: the `disk` entry of health, critical being down; Telegram once when a level comes and when it goes, kept in `var/lib/admin/disk/said.json`; `disk_changed`) and by the scheduler (`sayDisk`, 09:00, its `MorningLine` while not fine).
- **The projection** (`internal/disk/projection.go`, pure; `POST /api/system/disk/projection`, read-only): each kind at its pace (the samples' slope from 3 days; before, a partitioned table's newest month, or the day files over the days they span) under its model: monthly partitions keep the days since the month `M` months before the current one (`DB.dropMonths`' rule), days kept `D` days, a cache or the logs up to their cap, the Sunday dumps growing with the bars they hold, the rest at its trend (growth only). A retention tried there is never saved: each says where it is set.
- **Cleanups from the page** (`internal/admin/storage`, `GET|POST /api/system/disk/cleanups[/{action}]`, actions enabled, `DiskCleanupsPanel.tsx`): the server's (`Releases.AskCleanup`, a request watadeploy carries out, audited; one at a time, not while an apply runs; its estimate the build cache Docker says reclaimable and the release folders watadeploy's status lists as `prunable`, with those it keeps and why), the Pine answers kept (`Runs.ClearAnswers`, every file, not while a backtest or a study runs), and the former backtester's leftovers (`Runs.DeleteFormer`). Each confirmed by a slide; the admin's own two are not audited, as the Backtests page's removals are not.
- **Two retentions added for it**: Dukascopy's `retain_days` (`_fetch/keep.json`, 0 for every day, never under the days kept up to date, which would be fetched again; `Downloads.RetainOnce`, every instrument's bars and raw hours, only with the market closed and no download running, once an hour), and Capital.com's `trade.config.capital_feed.day_files_retention_days` (0 for every day; the feed's daily upkeep removes the older day files and writes no day before it again).

## Its ports, and the ways in

- **Traefik** — reverse proxy, Let's Encrypt, and who may reach the webhook: the four addresses TradingView sends from, and this machine. The web server takes the same (`known` in `internal/webserver/doors.go`), and its test holds the two lists together. Nobody's own address goes there: the repository is public
- **The server's ports are `.env` values, the containers' are fixed**: Traefik is published on `HTTP_PORT` and `HTTPS_PORT` (80 and 443 by default) and `ADMIN_PORT`, and listens on 80, 443 and 8443 inside; HTTP redirects to `:${HTTPS_PORT}`, not to the entrypoint's name, which would mean 443. The install script opens the two in UFW, reading `.env` without running it (`env_port`). Services reach each other on Docker's network at fixed ports (`web_server1:80` is in `config.json`). `tests/test_deploy_compose.py` checks the defaults and that `.env.example` names each variable.
- **The admin has two ways in through Traefik** (`deploy/docker-compose.yml`): its own domain on `websecure`, or the API domain on the entrypoint `adminsecure` (8443), chosen by `ADMIN_ENTRYPOINT`. That port is published on `127.0.0.1` unless `ADMIN_PORT` says otherwise, and over IPv4 only when it is opened (`0.0.0.0:8443`): over IPv6, Docker's proxy would show Traefik its own address and not the caller's, which the allowlist needs. The admin route has `priority=1`, so that the webhook keeps its route if both are given one domain on one port; every route must name its entrypoint, or it is served on 8443 too (`tests/test_deploy_compose.py`). Seen working on a server from an iPhone over WireGuard; the device configuration of the README is the one that connected (the first one written, with the server's IPv4 address as endpoint and no keepalive, never sent a packet).

## Commands

```bash
# On the server
watadisk now | show      # the disk sampled now (the timer does it each hour), its newest sample in short
```

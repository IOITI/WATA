# Releases

Give WATA a new release without stopping it, say when each service takes it, and go back if it goes wrong.

A release is a new version of WATA. To update, you build it on your computer, install it on the server beside the one that
runs, then **apply** it service by service. Installing stops nothing. Applying replaces a service, alone, and only if the
release changes something for it.

## Install a release

On your computer, bring your copy of WATA's repository up to date, then build the release from its root:

```bash
git pull
./package.sh
```

Then, from `deploy/tools`:

```bash
./deploy_app_to_your_server.sh
```

1. The release is unpacked on the server, and its image is built there. Nothing is compiled.
2. The image is tried on your own `config.json`. If one service would refuse it, the command ends with an error and the
   server stays as it was.
3. What the release changes is listed, service by service.
4. The database is copied, in place of last night's copy, then what may be replaced now is replaced. The rest waits.

Each line of the list ends by what becomes of the service:

| The line ends with | What it means |
| --- | --- |
| `unchanged` | The release changes nothing for it: it goes on with the one it runs |
| `→ now` | It is replaced during this command |
| `→ pending`, and why | It waits for you, on the **System** page |
| `optional` | Only what lies under the programs changed, such as Go's version. Replace it when it suits you, from **System** |
| `→ only by a full restart (watadeploy full)` | Traefik, PostgreSQL or RabbitMQ: see [below](#change-the-database-rabbitmq-or-traefik) |

To say more yourself, add one of these to the command:

| Added | What it does |
| --- | --- |
| `-e apply=none` | Installs, and replaces nothing |
| `-e services=admin1` | Replaces only the containers named, separated by commas |
| `-e force=true` | Replaces even what is held back |

## Apply what waits

Some services wait, because replacing them now would cost something:

- **Those that trade** (web server, trader, position monitor, scheduler, watchlist manager) wait until no position is open
  and the market is closed.
- **Those that record prices** wait until it is closed. A price missed is not fetched again.
- **The console** waits for the backtests, the studies and the AI agent's requests under way. **The TA engine** waits for
  the close when a signal rule is live.
- **Services that the same change touches** wait for one another, so that they never disagree.

Nothing replaces them by itself: once the market is closed, Telegram says what still waits. Then:

1. In **System**, under **Release**, read the column **Now**: it says **May go now**, or what holds the service back.
2. Choose **Apply** on a line, or **Apply 1.10.0 to the 4 waiting** above the list.
3. Confirm, with **Slide to apply** for a service that trades or records.

The server replaces them one after the other, and the page follows it. **Apply anyway** goes past what holds a service back,
and is written in the audit trail. Until you apply it, a service keeps the release it runs, even if it starts again.

> [!NOTE]
> A day when the US market is closed counts as closed: you can apply a release on Thanksgiving at noon.

## What protects you when a release is bad

- **A service that does not stay up** is put back on the release it ran before, and the others are left alone. A
  [full restart](#change-the-database-rabbitmq-or-traefik) puts nothing back by itself.
- **A service that runs but is not seen at work** within three minutes stays on the new release, and the others are left
  alone. Look at it at once: its log says why.
- **A copy of the database** is made before anything is replaced. If it cannot be, nothing is replaced, and the message says
  why. Put that right, or go on without the copy, on the server, with `watadeploy apply --no-dump`.

Telegram says the outcome: what was applied, and what was not.

### Go back to the previous release

On the server:

```bash
watadeploy rollback
```

It undoes the last update: each container goes back to the release it ran before the last apply, or the last full restart.
Name some of them to take only those back, as in `watadeploy rollback trader1`. The same waits hold: with a position open,
add `--force` if the new release is the danger.

It undoes one apply, the last. To go further back, take the older version of the repository, build it and install it, as any
release.

> [!WARNING]
> With [several servers](several-servers.md#go-back-to-one-server), go back to one before you install a version older than
> 1.3.0. It does not ask which server leads, and would trade beside the one that does.

> [!IMPORTANT]
> The database is not put back. What a release adds to it stays, and the release before does without.

## Change the database, RabbitMQ or Traefik

These three are not WATA's own. When a release changes them, the list says `only by a full restart (watadeploy full)`. With
the market closed and nothing held, on the server:

```bash
watadeploy full
```

Every container stops, then starts again on the newest release. The console is away meanwhile, then you sign in again. A
service that does not stay up is left down, and the command says so: `watadeploy rollback` puts it back on the release
before. From your computer, `./deploy_app_to_your_server.sh -e full=true` installs a release and does it at once.

The database is copied first here too. When it is the database that no longer answers, no copy can be made:
`watadeploy full --no-dump` does without.

## What the server keeps

Each release stays on the server for a while, so that you can go back: the newest three, those a container still needs, and
those the last five applies moved a container from or to. The others go at the next install, or when you ask for it under
**Give space back**, on the [Disk](backups-and-disk.md#the-disk) page.

`watastatus` says, at any moment, which release each container runs, and `watadeploy status` what waits.

## When it doesn't work

| What you see | What to do |
| --- | --- |
| `did not pass its checks` | The release, or a line of `config.json`, is refused: the lines that begin with `FAILED` say which. Nothing changed |
| **Held back now** | Wait for what it names to end, or apply it anyway if waiting is worse |
| `Nothing was replaced: the database could not be copied first` | The end of the line says why. Often, the [disk](backups-and-disk.md#the-disk) is full: make room, then apply it again |
| **The server has not taken the request** | On the server, `systemctl enable --now watadeploy-requests.path`, then ask again |
| **trader1 would not start on config.json as it is** | The file was changed since. Put it right, or apply the release named before the service starts again |
| **Put back** | The release fails on your server. The service runs on the one before: read its log, and report it |
| **Did not stay up** | The service is down. `watadeploy rollback` puts it back on the release before |
| `Another apply is under way: one at a time` | Wait for its end |

# Server commands

Every command that WATA adds to your server, what it does, and what to know before you run it.

The console does most of this. The commands serve for what it cannot do, and on the day it doesn't answer. Sign in to the
server with SSH, as `root`: each of them works from any folder.

## Start, stop, look

| Command | What it does |
| --- | --- |
| `watastatus` | Lists each container, the release it runs and its state |
| `watalogs` | Shows the last 50 lines of every log, then what comes next. Leave it with Ctrl+C |
| `watastart` | Makes and starts what is missing or stopped. It touches nothing that runs |
| `watastop` | Stops WATA and removes its containers, the database's and the backups' included. Your data stay on the disk |

> [!CAUTION]
> While WATA is stopped, nothing watches an open position. Run `watastop` with nothing held.

A container reads `.env` when it is made. After a change of that file, `watastart` leaves what runs as it is: run `watastop`
first, or remove the one container that should read it, as for [the console](../operating/access.md#let-an-address-in). A
service added to `COMPOSE_PROFILES` needs `watastart` alone.

To start one service again, use [the System page](../operating/day-to-day.md#start-a-service-again), or `docker restart` and
the container's name:

| Service | Container |
| --- | --- |
| Web server, trader | `web_server1`, `trader1` |
| Position monitor, scheduler | `position_monitor1`, `scheduler1` |
| Watchlist manager, Telegram | `watchlist_manager1`, `telegram1` |
| Price recorder, Capital.com feed, TA engine | `price_recorder1`, `capital_feed1`, `ta_engine1` |
| Console, and the small service that restarts the others for it | `admin1`, `service_control1` |
| Database, its backups, RabbitMQ, Traefik | `postgres`, `pg_backup1`, `rabbitmq`, `traefik` |

`docker restart` asks nothing first: with a position open, leave the trader and the position monitor alone, unless they are
what is broken.

## Releases

[Releases](../operating/releases.md) says when to use them.

| Command | What it does |
| --- | --- |
| `watadeploy status` | Says what the newest release would change in each container, and what waits. `watastatus` says which release each one runs |
| `watadeploy apply` | Replaces what the newest release changes, as far as nothing holds it back |
| `watadeploy plan` | Says what `apply` would do with the same options, and does nothing |
| `watadeploy rollback` | Undoes the last apply, or the last full restart. Followed by container names, for those alone |
| `watadeploy full` | Stops everything, then starts it on the newest release |
| `watadeploy check-config` | Says whether the releases in use, and the newest, would start on `config.json` as it is |
| `watadeploy check-image 1.10.0` | Tries a release that is installed, without starting it |
| `watadeploy prune` | Removes the releases and the images that nothing needs. `--keep 5` keeps the newest five, not three |

`apply` takes these options, and `plan` all but the last:

| Option | What it does |
| --- | --- |
| `--services trader1,admin1` | Only these containers |
| `--force` | Even what is held back: a position open, the market open, a backtest under way. `rollback` and `full` take it too |
| `--platform` | Also what only gets another version of Go, of Node.js or of the system |
| `--no-dump` | Without the copy of the database made before, which stops everything when it fails. `full` takes it too |

In a script of yours, `watadeploy --json status` answers in JSON as well. The command ends with 0 when nothing went wrong,
even if all of it was held back, 1 when it refused, 2 when it was mistyped, and 3 when a container did not come back or was
not seen at work.

## Sign-ins and secrets

| Command | What it does |
| --- | --- |
| `wataadminpasswd` | Asks for the console's new password, twice, and signs everyone out |
| `wataadmintotp` | Has the console ask for a code at each sign-in, and shows the key to type in your app. Run again, it makes another key, and the one before no longer serves. `--disable` stops it |
| `watawebtoken` | Shows the token of [the webhook](webhook.md). `--new` makes another: restart the web server at once, then change your alerts. The old one serves for an hour |
| `watamcptoken create claude-mac` | Makes a token for [Claude](../ai/claude-mcp.md), and shows it once. `--days 30` has it last 30 days, not 90 |
| `watamcptoken list` | Lists these tokens, without their value |
| `watamcptoken revoke claude-mac` | Ends one |
| `watasaxoauth` | Signs WATA in to Saxo without the console. It gives you a page to open, then asks for the address where Saxo sent you back |

What is typed or pasted for a password or a code is not shown.

## Prices and disk

| Command | What it does |
| --- | --- |
| `wataprices --from 2027-01-04 --to 2027-01-08` | Writes Saxo's recorded prices of these days to a file, in `/app/wata/var/lib/price_export/`. `--indice us100` keeps one index |
| `wataprices probe --keywords "US Tech 100"` | Says whether Saxo gives your account a price for an instrument. `--uic` takes its number at Saxo |
| `wataprices tradable --minutes 10` | Says which orders Saxo takes on the turbos, and compares two of its prices for that long. It orders nothing |
| `wataprices history --days 2026-12-09,2026-12-17` | Says how far back Saxo still gives the past prices of turbos, those knocked out included, and compares them with what WATA recorded on these days. `--others "DAX,NVIDIA"` also looks for the turbos of other underlyings. It only runs while the market is closed |
| `watatool capital_feed1 /app/bin/wata-capital-feed probe --history US100,DE40` | Says how far back Capital.com gives the 1-minute candles of an instrument |
| `watadisk now` | Measures the disk at once, and says what it found |
| `watadisk show` | Says the newest measure, made each hour |

## Several servers

[Several servers](../operating/several-servers.md) has the steps. Most are on the console's page **Cluster** too.

| Command | What it does |
| --- | --- |
| `watacluster status` | The servers as this one sees them: who leads, who is ready |
| `watacluster create --name srv1 --address srv1.example.com --vote bucket` | Sets a cluster up on this server, or with `--vote servers`. WATA stops for a minute or two: do it with nothing held |
| `watacluster invite` | Gives a code for one server to ask to come in, good for 15 minutes |
| `watacluster join CODE --name srv2` | Asks to come in, from the new server. `--vote-only` for one that only votes, `--replace` to put the leader's data in place of its own |
| `watacluster let-in KEY` | Takes the new server in, when this is the key it shows. `turn-away` refuses it |
| `watacluster lead` | Has this server lead. Unlike the page, it does not wait until nothing is held, and no stop-loss is watched for up to a minute |
| `watacluster hold` | Nobody takes over by itself any more. `release` puts that back |
| `watacluster vote-check` | Proves that the bucket can hold the vote |
| `watacluster remove srv2` | Takes a server out |
| `watacluster leave` | This server forgets the cluster, and trades no more. Stop its agent first: `systemctl disable --now watacluster`. With `--alone`, for the last server left, run `watadeploy full` next: nothing trades before |
| `watacluster start` | Ends a set-up that was cut short |

`invite`, `let-in`, `turn-away`, `hold`, `release` and `remove` are given on the server that leads.

> [!CAUTION]
> `lead --force` and `leave --alone --force` can leave two servers trading the same account. Read
> [When nobody leads](../operating/several-servers.md#when-nobody-leads) first.

## Rarely needed

| Command | What it does |
| --- | --- |
| `watavault migrate` | For a server installed long ago, whose credentials are still in files: moves them to the database, with WATA stopped. `--dry-run` only says what would move, `--purge-old` clears the files afterwards, and names the lines of `.env` to delete by hand |
| `watavault export-saxo` | Writes Saxo's sign-in back to its file, to go back to a release that read it there |
| `watatool` | What the commands above are made of: runs one program of WATA in a container of its own |

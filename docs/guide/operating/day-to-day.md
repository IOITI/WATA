# Day to day

See that WATA is well, start a service again, change a setting, and read the logs and the audit trail.

<!-- pages: /system, /logs, /audit, /config, /config/logs -->

WATA runs by itself. What is left to you is a look now and then, the changes you want, and knowing where to read when
something is odd. Everything here is in the console's menu, under **Operations**.

## See at a glance whether all is well

The top bar of every page sums WATA up; on a phone, the bar at the foot does. Open it to read each line:

| It says | What it means | Where to go |
| --- | --- | --- |
| **Saxo: authorise** | Nothing can be bought or sold until you sign in to Saxo again | [Connect Saxo](../start/connect-saxo.md#when-saxo-asks-you-to-sign-in-again) |
| **Trader: down**, or **2 services down** | Something no longer does its work | [When something goes wrong](when-something-goes-wrong.md) |
| **Price recorder: warning**, or **2 services to watch** | It works, and there is something to know | The **System** page says what |
| **Restart needed** | A setting was saved, and a service still runs with the one before | [Start a service again](#start-a-service-again) |
| **Release waiting**, **Deploying** | A new release waits for some services, or is being applied | [Releases](releases.md) |
| **Polling** | The page asks for its figures now and then, as it is no longer told at once. WATA itself is well | |
| **No answer** | The console no longer answers: what the page shows is from before | [When something goes wrong](when-something-goes-wrong.md) |

In the menu, a badge beside **System** says the same.

## Read the System page

**Services** lists each part of WATA, its state and **What was observed**, those that need a look first. The states are **Up**,
**Degraded**, **Down**, **Disabled**, and **Unknown** when the console cannot tell. An optional service that you don't use has
no line.

- The trader and the position monitor say every fifteen seconds that they are at work. They are down after a minute and a
  half of silence.
- The scheduler is judged by its log alone: once stopped, it may still read **Up**. **Containers**, further down, knows.
- Some lines are no service: **Saxo connection**, **Database backups**, and the calendars, which warn 30 days before the
  dates they know run out.
- On the line of a service that is down or degraded, **Log** opens its last warnings and errors, and **Restart** starts it
  again. The dashboard has the same two while something needs a look.
- Beside anything that is not up, a button asks [the AI agent](../ai/the-ai-agent.md) what went wrong, if you use it.

Under it, **Release** lists what waits for the newest release. **Containers** says which release each container runs and
since when, how many times Docker had to start it again, and which saved changes it does not run with yet. Further down are
the messages that wait between the services, the watchlist, Saxo's login, Claude's tokens, and
**Send the daily report now**, which arrives on Telegram. Ask for it after the last trade: the day's figures are kept as
they are then.

## Start a service again

A service reads the configuration as it starts. To apply what you saved, or to wake up a service that misbehaves:

1. In **System**, under **Containers**, choose **Restart** on its line, or **Restart the 2 with changes** above the list.
2. Read what it costs: each service says what it does not do meanwhile.
3. Confirm. For a service that trades, slide **Slide to restart**.

Several are started again one after the other, each once the one before is at work, the console last. The list stops at the
first that does not come back. After the console's own restart, you sign in again.

**Held back now** means that a restart would cost something at this moment:

| Service | Held back while |
| --- | --- |
| Web server, trader, position monitor, scheduler, watchlist manager | A position is open, or the market is |
| Position monitor | It is still trying to sell |
| Scheduler | One of its jobs comes within two minutes, or just ran |
| TA engine | The market is open and a signal rule is live |
| The console | A backtest or a study runs, or the AI agent works on a request |

Wait for the close, leave those services out with the button offered, or tick **Restart anyway**, which the audit trail
records. A service that trades starts again at most once in five minutes and three times an hour, whatever you tick.

> [!WARNING]
> While the position monitor starts again, no stop-loss is watched. Do not restart it with a position open unless it no
> longer does its work.

The database, RabbitMQ and Traefik are never restarted from the console. A change of `.env` needs more than a restart:
[on the server](#on-the-server), `watastop`, then `watastart`. The two passwords it holds have
[their own steps](security.md#the-passwords-of-the-database-and-of-rabbitmq).

## Change a setting

1. Open **Configuration** and search for a word of what you want to change, or open its group. Each setting found says what
   it is now, and its default when it differs.
2. Change it. Under each setting are what it does and which services read it. One that needs care says so on its line,
   before you open it. **Check** says whether WATA would accept it, without saving anything.
3. Choose **Review and save**. The list shows each value before and after, and warns when two settings no longer go
   together.
4. Slide **Slide to save**.
5. A card names the services that must start again to apply it, with the button that does it.

> [!IMPORTANT]
> Saved is not applied. Until a service starts again, it works with the value it read, and it will take the new one even if
> it starts again by accident. Save when you are ready to restart.

**Not the default** lists the settings that differ from what WATA uses when they are left out, each with its value and its
default: what makes your WATA yours.

Some settings read **Set on the server**: where the services connect, the switches of the console itself. They are changed
in `/app/wata/etc/config.json`, on the server. **Keys WATA does not know** lists what that file holds and nothing reads,
often a name misspelt.

### Go back to an earlier configuration

Each save keeps the file it replaces, twenty at most. To undo one, open it in **Previous versions**: it shows what would
change. Then choose **Restore**. All that this page can change comes back: the AI agent or Claude's endpoint may be switched
on again. The credentials, and what reads **Set on the server**, stay as they are now. The services must then start again,
as after any change.

**What each save changed**, on the same page, lists every setting changed from the console, its value before and after, and
when.

## Read the logs

**Logs** shows the end of a service's log, newest first, and follows it. Choose the **Service** and the **Level**, search
for a word, and choose **Pause updates** to read in peace. What you chose is kept in the page's address: a reload, or a
bookmark, shows the same lines. The hours written in them are the server's own clock, in UTC.

`WARNING` is something WATA dealt with. `ERROR` is something it could not do. Secrets are taken out of every line, so a line
can be copied to someone who helps you; read it first all the same, since it can name your trades.

To see more, set **Log level** to `DEBUG` in **Configuration**, **Logs**, then restart the service. Put it back afterwards:
each service keeps 64 MB of logs, and `DEBUG` fills them fast.

## See who signed in, and who did what

**Audit trail** lists the sign-ins, and the actions that touch trading, the configuration, the credentials or the server:
when, what, and from which address. What you applied of the AI agent's proposals is there too.

Telegram says each of them as it happens. A sign-in that is not yours therefore does not go unseen:
[Security and credentials](security.md#if-something-was-seen-or-stolen) says what to do then.

## On the server

Most of it can be done from the console. These few commands are for the day it does not answer:

| Command | What it does |
| --- | --- |
| `watastatus` | Lists each container, the release it runs and its state |
| `watalogs` | Shows the end of every log, and follows them. Leave it with Ctrl+C |
| `watastart` | Starts what is not running. It touches nothing that runs |
| `watastop` | Stops everything |
| `watadeploy status` | Says what the newest release would change in each container, and what waits |

> [!CAUTION]
> `watastop` stops the position monitor with the rest: an open position then has no stop-loss. Use it with nothing held.

[Server commands](../reference/server-commands.md) lists them all.

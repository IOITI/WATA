# When something goes wrong

Look after an open position first, then find what is wrong, and put WATA right.

A stop-loss only works while WATA does. So begin with this question, before you look for a cause: **is a position open?**

## If a position is open

Look in **Positions**, or ask the bot `/positions` if you [switched its commands on](telegram.md#ask-the-bot). If neither
answers, look at Saxo: where they disagree, Saxo is right.

| How things stand | What to do about the position |
| --- | --- |
| The position monitor is up | Nothing in a hurry: it watches the position. If its line has a warning, [the table below](#a-service-is-down) says what it means |
| It is up, and Saxo asks you to sign in | Sign in now, or sell at Saxo: until you do, WATA sells nothing |
| It is down | The position has no stop-loss: [sell it, or start the monitor again](#the-position-monitor-is-down) |
| You cannot reach the console | Count on no stop-loss either. To sell, go to Saxo's own site or app: WATA sees later that the position is gone |

### The position monitor is down

**To sell the position**, open **Signals received**, and under **Send a signal** choose **Close all positions**. The trader
does it, if the trader and **PostgreSQL** are up. Then check in **Positions** that it is gone: while the monitor is down, a
sale that Saxo refuses is not tried again. If it is still there, sell it at Saxo.

**To keep it**, start the monitor again before anything else:

1. In **System**, look at **PostgreSQL** and **RabbitMQ**. The monitor cannot start without them: if one is down, put that
   right first.
2. Under **Containers**, choose **Restart** on the monitor's line, and tick **Restart anyway**: an open position holds the
   restart back. Without the console, run `docker restart position_monitor1` on the server.

> [!WARNING]
> While the database or RabbitMQ is down, leave alone a position monitor that still runs. It goes on selling, and could not
> start again.

## Find what is wrong

| What you see | Where to go on |
| --- | --- |
| The top bar names a service, or counts several | [A service is down](#a-service-is-down) |
| **Saxo: authorise** | [Sign in to Saxo again](../start/connect-saxo.md#when-saxo-asks-you-to-sign-in-again) |
| The console does not open | [The console does not open](#the-console-does-not-open) |
| Signals come, and nothing is bought | [Nothing is bought](#nothing-is-bought) |
| No signal comes | [From TradingView](../reference/webhook.md#when-it-doesnt-work), or [from your rules](../signals/signal-rules.md#when-no-signal-comes) |
| A position is not sold | [When a sale does not go through](../trading/exits.md#when-a-sale-does-not-go-through) |
| It began with a release | [Go back to the previous release](releases.md#go-back-to-the-previous-release) |
| It began with a change of a setting | [Go back to an earlier configuration](day-to-day.md#go-back-to-an-earlier-configuration) |
| The disk is low, or full | [Give space back](backups-and-disk.md#give-space-back-at-once) |

## A service is down

1. Open **System**: what needs a look comes first, as it does on the dashboard. Read what was observed. The table below says
   what the usual ones mean.
2. Choose **Log**, on the same line: it opens on the service's last warnings and errors.
3. Choose **Restart**, beside it. The window says what that costs at this moment.
4. If it goes down again, the cause is still there: the log says it once more as it starts.

| What **System** says | What it means | What to do |
| --- | --- | --- |
| No heartbeat for 3 min | The trader or the position monitor hangs, or cannot start | Restart it. For the position monitor, [look at this first](#the-position-monitor-is-down). If that changes nothing, read its log |
| Cannot reach the web server | No signal reaches the trader | Restart the web server |
| The position stream is silent, or is not connected | Saxo sends nothing. The monitor asks for each price itself, every five seconds: the exits work | Wait. Restart it if that lasts |
| Selling position … since … | Saxo refuses a sale, which WATA tries again | Look at it in **Orders**, or sell at Saxo |
| No sign of it for 12 min | The price recorder, Capital.com's feed or the TA engine hangs | Restart it |
| No consumer on `trading-ops` or `telegram_channel` | Messages wait and nobody reads them: the position monitor's for the first, Telegram's for the second | Restart that service |
| Running, but no price is being recorded | Saxo's login, or Saxo itself | Look at **Saxo connection** first |
| Never started: add … to COMPOSE_PROFILES | An optional service is switched on, and was never added | [Add it](../start/install.md#add-the-optional-services) |
| Invalid configuration | `config.json` has [a mistake](#a-mistake-in-configjson). What runs goes on, but may not start again | [Go back to an earlier configuration](day-to-day.md#go-back-to-an-earlier-configuration) |

Several services down together have one cause, more often than not. Look at these three first: **PostgreSQL**, **RabbitMQ**
and **Saxo connection**. Until they are back, restart nothing that trades.
[When a service stops](../start/how-it-works.md#when-a-service-stops) says what no longer happens meanwhile, and what still
does.

## The console does not open

1. **`Forbidden`**: the console is well, and your address is not in its list. See
   [Access to the console](access.md#when-it-refuses-you).
2. **`Bad Gateway`**: the console is starting. Wait a minute.
3. **`404 page not found`**: it is not running. Look at the server, as below.
4. **Nothing at all**: if you come through [the tunnel](access.md#from-a-phone-or-an-address-that-changes), check that it is
   on. Then sign in to the server with SSH. SSH goes through the tunnel too: if it fails, try once more with the tunnel off.
   If it still fails, the server is down or cut off: look at your provider's own site.

On the server, run `watastatus`. Each container should read `Up`:

| `watastatus` shows | What to do |
| --- | --- |
| A container is missing, or reads `Exited` or `Created` | Run `watastart`: it starts what does not run, and leaves the rest alone. `deploy-setup-1` alone is meant to read `Exited (0)` |
| A container reads `Restarting` | It fails as it starts. `docker logs --tail 50 trader1`, with its own name, says why |
| All read `Up` | Look at `traefik`, which stands in front: `docker logs --tail 50 traefik` |
| `Cannot connect to the Docker daemon` | Docker itself is stopped: `systemctl start docker` |

A browser that warns about the certificate, or says that it has expired, means that it could not be made or renewed: the
domain name must lead to this server, and port 80 must be open to everyone.

### A mistake in config.json

A service that finds one does not start, the console included. On the server, this says whether each service would start,
and what stops it:

```bash
watadeploy check-config
```

It does not check what one service alone reads, such as the `admin` part: `docker logs --tail 50 admin1` says what stops the
console.

Correct the file, or put back an earlier one. Each save made from the console left the file it replaced in the same folder,
with its date, in UTC. The newest is thus the file as it was before your last save, which is undone too. Compare them first:

```bash
ls /app/wata/etc/config.json.bak-*
diff /app/wata/etc/config.json.bak-20270312-091500 /app/wata/etc/config.json
cp /app/wata/etc/config.json.bak-20270312-091500 /app/wata/etc/config.json
```

Check again. Docker then starts by itself the services that were failing. Three are not among them: the price recorder,
Capital.com's feed and the TA engine start with such a file, and do nothing. Restart those yourself.

## Nothing is bought

Go through these in order, and stop at the first that fits:

1. On the **Dashboard**, **Next entry** lists what blocks an entry now: a pause, the hours, the day's limits.
2. In **Signals received**, the last signal reads **Refused** or **Failed**, with its reason.
   [The checks, one by one](../trading/from-signal-to-order.md) says what each is about, and where to change it.
3. The last signal is older than it should be: none reaches WATA. The source is to be looked at, not the trader.
4. In **System**, the trader is not up, or Saxo asks you to sign in.

## After the server restarted

WATA starts again by itself with the server. Once the console opens, look at four things:

- **Saxo's login.** If the server was off for long, Saxo asks you to sign in again. Until you do, nothing is bought or sold.
- **The open positions.** They are found again, and watched from then on. What their price did meanwhile is not known: a
  trailing stop goes on from the best that was written down.
- **The signals missed.** None is bought late: the trader takes only those of its last ten seconds. Your signal rules load
  their history first, for some minutes, and send nothing of what it holds.
- **The prices missed.** Saxo's and Capital.com's are lost for that time.

## Ask for help

Beside a service that is not up, a button asks [the AI agent](../ai/the-ai-agent.md): it reads the services' state, their
logs and this guide, and changes nothing.

To ask someone, or to report a fault in [WATA's repository](https://github.com/IOITI/wata/issues), give what one needs to
see it:

- what you did, what you expected and what happened, with the hour
- the release, from `watastatus`
- the lines of the log around that hour. Passwords and tokens are taken out of them, but not your trades: read them before
  you paste them in a public place

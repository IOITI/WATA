# Security and credentials

What protects WATA, where each password and key is kept, and how to change one.

<!-- pages: /config/credentials, /config/infrastructure -->

## Who can reach what

| Way in | Who it lets through | What they can do there |
| --- | --- | --- |
| **The webhook** | TradingView's four addresses, with the token | Send a signal, which goes through every check like any other |
| **The console** | The addresses you list, with your password and your code | Everything |
| **Claude's endpoint** | The same addresses, with a token. Closed when WATA is installed | Read your trades and the research, run backtests, keep scripts. Nothing there trades |
| **SSH** | Your key, and `root`'s password until you switch passwords off | Everything, including what the console refuses |

Nothing else of WATA listens on the internet. The database and the messages between services are reachable from WATA's own
containers alone. What the console and the webhook receive is encrypted, with a certificate that renews itself.

> [!IMPORTANT]
> SSH is the door to look after. Whoever is `root` on the server can read every credential and trade your account. Sign in
> with a key, never a password, and keep that key off any machine you share.

## Where the credentials are

What WATA uses to sign in elsewhere is encrypted in its database, for the services that need it and for them alone.
**Configuration**, under **Credentials**, has a card for each:

| Credential | What it opens | The services that read it |
| --- | --- | --- |
| **Saxo live app**, **Saxo simulation app** | WATA's app at Saxo | Trader, position monitor, watchlist manager, price recorder |
| **Telegram bot** | Your bot | The seven that can write to you |
| **TradingView webhook token** | The webhook | Web server, console |
| **Internal token** | What the services ask one another | Web server, trader, scheduler, TA engine, console |
| **Capital.com login** | Capital.com's prices | Capital.com feed |
| **Outside watcher** | The address that says WATA is alive | Position monitor |
| **Claude API key** | The AI agent's model | Console |
| **LuxAlgo account** | LuxAlgo's Library | Console |

A card never shows a credential again, but for the webhook's address, when you ask for it. It says when it was set, from
which address, its last four characters, and what each service last got from it.

Two things stay in files of the server instead:
[the passwords of the database and of RabbitMQ](#the-passwords-of-the-database-and-of-rabbitmq), and the keys of your
buckets, if you use any.

> [!CAUTION]
> The keys that open the credentials are on the server, in `/app/wata/keys`, and in no backup. Keep a copy of that folder
> somewhere safe and off the server: without it, every credential has to be entered again.

## Change a credential

1. Open its card. **How to get it** says where it comes from, step by step.
2. Choose **Replace**, or **Set** if it has none yet. Fill it in, then **Seal and save**.
3. The card names the services that read it as they start, with the button that restarts them. Claude's key serves at once.
4. Try it where the card offers it: **Send a test message** for Telegram, **Test the connection** for Claude.

### The two tokens WATA makes itself

Nobody types them. **Rotate** makes a new one. The web server takes it once it has started again, and the one before for a
while longer:

- **TradingView webhook token**: for an hour. Restart the web server first. Then choose **Show the address**, and put it in
  every alert of TradingView within that hour.
- **Internal token**: for 15 minutes. Restart the web server, then the other services the card names.

### The passwords of the database and of RabbitMQ

They are in `/app/wata/.env`, since nothing can be read from the database without them. Change one with the market closed
and no position open. Use letters and digits alone, since the database's goes in an address. On the server:

```bash
docker exec -it postgres psql -U wata -c "ALTER ROLE wata PASSWORD 'the-new-one'"
docker exec rabbitmq rabbitmqctl change_password trade-app 'the-new-one'
```

Write the new ones in `.env`, under `POSTGRES_PASSWORD` and `RABBITMQ_PASSWORD`. The database's goes in
`/app/wata/etc/config.json` as well, in `postgresql.dsn`. Then `watastop`, and `watastart`. With
[several servers](several-servers.md), give the second command on each, then `watastop` and `watastart` there too.

## If something was seen or stolen

Act in this order: cut the access first, then look at what was done, in the **Audit trail** and in **Orders**.

| What happened | What to do |
| --- | --- |
| A sign-in that is not yours | On the server, `wataadminpasswd`, then `wataadmintotp`: whoever was signed in no longer is. Then look at the addresses in `ADMIN_ALLOWED_IPS`, and at the tokens under **Claude**, in **System**: one made meanwhile still works |
| A phone or a computer is lost | For a computer, first take its key out of `/root/.ssh/authorized_keys`, and **Revoke** its token for Claude. Then [take it off the VPN](access.md#take-a-device-off), and run `wataadmintotp` and `wataadminpasswd` |
| Someone saw the webhook's address | **Rotate** its token twice, so that the one they saw is no longer taken, and restart the web server. Then give every alert the new address: no signal passes before |
| A token of Claude's | **Revoke** it in **System**, under **Claude** |
| The Telegram bot's token | Have @BotFather revoke it and give you a new one, then **Replace** it |
| Capital.com's login | Delete the key at Capital.com, make another, then **Replace** it. Whoever has it can trade that account |
| Claude's API key | Delete it on Anthropic's platform, make another, then **Replace** it |
| The app's secret at Saxo | Make a new secret in Saxo's portal, remove the old one there, then **Replace** it and restart the four services |
| The server itself | Sell what is open at Saxo, then remove WATA's app in Saxo's portal. Revoke every credential above where it was made, and the keys of your buckets. Then install WATA on a new server |

## Make the console read-only

To look without any risk of a wrong click, or while someone else uses it, set these two to `false` in
`/app/wata/etc/config.json`. They are in its `admin` part already, at `true`:

```json
"actions_enabled": false,
"config_edit_enabled": false
```

Then `docker restart admin1`: the console says **Read only**.

- The first stops what acts on trading and on the server: selling, sending a signal, the pause, taking a rule live, restarts
  and releases. Signing in to Saxo is stopped with them: use `watasaxoauth`, on the server.
- The second stops every change of the configuration and of the credentials.

What costs nothing is still possible: switching a live rule off, or removing a script or a run. Neither line can be undone
from the console.

## What WATA takes care of

- **Secrets never reach a log**: what looks like one is taken out of each line before it is written.
- **The backups hold no readable credential**: they are encrypted there too.
- **The console cannot run a command on the server.** It can only ask for what is on a short list: restarts, a release
  already installed, a cleanup, the orders of a cluster.
- **The AI agent and Claude** can neither read a credential, nor trade, nor change the configuration.
- **What is done is written down**: each action on trading, the configuration, the credentials or the server, with the
  address it came from. Telegram says it too.

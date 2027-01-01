# Install and start

Put WATA on a server of yours, from an empty Ubuntu machine to a console you can sign in to.

WATA runs on one Linux server, in Docker. You build a release on your own computer, send it to the server with one command,
and start it there. Every later release goes the same way.

> [!WARNING]
> WATA trades real money on the account you connect. Step 7 pauses new entries before WATA can reach that account: do it in
> that order.

## What you need

- **A server** with Ubuntu, an x86-64 processor (not ARM) and access as `root` over SSH, with a key. WATA's memory limits
  are made for 8 GB.
- **A domain name** for the signals and another for the console, for example `api.example.com` and `admin.example.com`.
- **On your computer**: a copy of WATA's repository, Go in the exact version that `go.mod` names, Node.js in the version of
  `admin_ui/.nvmrc`, Ansible and `zip`.
- **At Saxo**: an account, and an app made in Saxo's developer portal, of the grant type Code. You need its App Key and App
  Secret. Among its redirect addresses, write the console's: `https://admin.example.com/api/saxo/callback`.
- **On Telegram**: a bot, where WATA tells you what it does.

The commands below write `SERVER` for your server's address.

## 1. Prepare the server

Point both domain names to the server's IPv4 address first: the certificates are asked for when WATA starts. Give them no
IPv6 address (no AAAA record): over IPv6, the console would not see your address, and would refuse you.

Then install Docker and `unzip`, from the root of the repository on your computer:

```bash
scp deploy/tools/install_docker_ubuntu.sh root@SERVER:
ssh -t root@SERVER bash install_docker_ubuntu.sh
ssh -t root@SERVER apt-get install unzip
```

The script removes the Docker packages that Ubuntu ships, then installs Docker's own.

> [!WARNING]
> WATA's installation turns the server's firewall on, with SSH's usual port 22 and the web ports open. If your SSH listens
> on another port, allow it before step 4 or you will be locked out, for example with `ufw allow 2222/tcp`. Step 4 then
> needs `ansible_port=2222` after your server's address.

## 2. Write the server's two files

WATA needs two files of yours on the server **before** the first release: `.env` holds the passwords and the domain names,
`config.json` how WATA trades. Start both from the examples:

```bash
ssh root@SERVER mkdir -p /app/wata/etc
scp deploy/.env.example root@SERVER:/app/wata/.env
scp etc/config_example.json root@SERVER:/app/wata/etc/config.json
```

On the server, fill in these lines of `/app/wata/.env`. Take away the `#` in front of the last four. A name that comes
several times in the file is filled in once, where it comes first.

| Line | What to write |
| --- | --- |
| `POSTGRES_PASSWORD` | The database's password: long and random, as `openssl rand -hex 24` makes one |
| `RABBITMQ_PASSWORD` | Another one in place of the example's, for the messages between WATA's services |
| `ACME_EMAIL` | Your email address, for the certificates |
| `API_DOMAIN` | The name that receives signals, `api.example.com` |
| `COMPOSE_PROFILES` | `admin`, which starts the console |
| `ADMIN_DOMAIN` | The console's name, `admin.example.com` |
| `ADMIN_ALLOWED_IPS` | The addresses that may open the console: yours alone, as `203.0.113.10/32` |
| `SAXO_REDIRECT_URL` | The address you gave Saxo's app, `https://admin.example.com/api/saxo/callback` |

In `/app/wata/etc/config.json`, change one thing: in `postgresql.dsn`, replace `POSTGRES_PASSWORD_OF_ENV` with the
database's password. How WATA trades is set from the console later.

> [!IMPORTANT]
> To try WATA on Saxo's simulation account, add `"saxo_auth": {"env": "simulation"}` to `config.json` now. Choose before the
> first start: changed later, the positions of the two accounts would be mixed in one database.

## 3. Build the release

On your computer, at the root of the repository:

```bash
./package.sh
```

It builds the console and the programs, and leaves them in one file, `wata_app_v` followed by the version. The server
compiles nothing.

## 4. Send it to the server

The first time, tell the deploy script where your server is:

```bash
cp deploy/tools/ansible/inventory/inventory_example.ini deploy/tools/ansible/inventory/inventory.ini
```

In that new file, write your server's address in place of `192.168.1.1`, and keep `ansible_user=root` after it. Then:

```bash
cd deploy/tools
./deploy_app_to_your_server.sh
```

The release is unpacked on the server, its images are built, and it is checked against your `config.json`. A release that
fails is not installed: the command then ends with an error, and the line with `fatal` above it says why.

On a new server, the end reads `no container (watastart makes it)` for most services. That is expected: nothing runs yet.

## 5. Start WATA

On the server:

```bash
watastart
```

The first start makes the database and asks for the certificates. `watastatus` lists each service and its state. Two things
there are expected:

- `deploy-setup-1` reads `Exited (0)`: its work is done.
- `trader1`, `position_monitor1` and `watchlist_manager1` start again every few minutes, until Saxo is connected in step 7.

If it stops on `address already in use`, or `port is already allocated`, another program of the server has port 80 or 443.
Move that program elsewhere: the certificates need port 80, and TradingView calls no other than these two. If you cannot,
`HTTP_PORT` and `HTTPS_PORT`, in `/app/wata/.env`, give WATA two others. A router or a proxy in front must then send 80 and
443 to them.

## 6. Open the console

1. On the server, run `wataadminpasswd` and choose a password of 12 characters or more. Until you do, nobody can sign in.
2. Run `wataadmintotp` too. It shows a key to add to an authenticator app, which then gives a code for each sign-in.
3. Open the console's address in your browser, `https://admin.example.com`.

If the page does not open, your address is probably not in `ADMIN_ALLOWED_IPS`. Correct the line, then have the console's
container made again, as [Access to the console](../operating/access.md#let-an-address-in) says. That page also puts the
console on your phone.

Any other change of `.env` is read after `watastop`, then `watastart`. Once WATA trades, do that with no position open:
while it is stopped, it sells nothing.

## 7. Connect Saxo, with new entries paused

1. On the **Dashboard**, choose **Pause new entries**. WATA still looks after open positions, but opens none.
2. In **Configuration**, open **Credentials** and enter Saxo's app and the Telegram bot. They are stored encrypted, each for
   the services that need it.
3. On the same page, choose **Make it here** under **Internal token**. WATA's services show it to one another: without it,
   no signal reaches the trader. If your signals come from TradingView, make the **TradingView webhook token** too.
4. On the server, run `watastop`, then `watastart`: every service starts again with what you entered. Then sign in to the
   console again.
5. In **System**, under **Saxo connection**, choose **Open Saxo's login**, sign in and accept. Saxo sends your browser back
   to the console, which hands the login to WATA's services. If you land anywhere else, copy that whole address, paste it in
   the panel and choose **Hand the code over**.

**System** should now show Saxo as **Authorised**, and nothing as down. The database's backups read as unknown until the
first night, and so do the optional services you have not added.

Go through the limits in **Configuration** before you resume entries from the Dashboard: how much is bought, the losses you
accept in a day, and the [exits](../trading/exits.md). WATA then waits for signals, from your
[signal rules](../signals/signal-rules.md) or from TradingView's alerts.

## Add the optional services

Four parts of WATA start only when you name them in `COMPOSE_PROFILES`, separated by commas: `admin,recorder,capital,ta`.
All but the console have a switch in **Configuration** too.

| Name | What it adds | Its switch |
| --- | --- | --- |
| `admin` | The console, and restarts from it | |
| `recorder` | Saxo's prices of the turbos, recorded for the backtests | **Record Saxo's prices** |
| `capital` | The Nasdaq 100 from Capital.com, for the charts and WATA's own signals | **Record Capital.com's prices** |
| `ta` | WATA's own signals, from your [signal rules](../signals/signal-rules.md). It needs `capital` | **Run the signal rules** |

A service reads its switch as it starts, so go in this order:

1. Turn its switch on. For `capital`, enter the **Capital.com login** in **Credentials** as well.
2. Add its name to `COMPOSE_PROFILES`, in `/app/wata/.env`.
3. On the server, run `watastart`: it starts what is missing and leaves the rest alone.

## If the installation refuses

| What it says | What to do |
| --- | --- |
| `Unzip the application package` fails | `unzip` is not on the server (step 1) |
| `POSTGRES_PASSWORD is not set in /app/wata/.env` | Fill the line in (step 2) |
| `did not pass its checks` | Look for the lines that begin with `FAILED`: they say what is wrong, in `config.json` or in the release |
| `config.json is not there: nothing was changed` | Copy yours to the server (step 2), then send the release again |
| `config.json is a folder` | Docker makes one when it looks for the file and does not find it. Remove it with `rmdir /app/wata/etc/config.json`, then copy the file (step 2) |
| `Inventory file ansible/inventory/inventory.ini does not exist` | Copy the example first (step 4) |

## The next releases

Repeat steps 3 and 4. WATA goes on running meanwhile: each service that the release changes is replaced alone, when it is
safe to. Those that trade or record prices wait until the market is closed, and those that trade until no position is open.
**System** shows what waits, under **Release**: apply it there once the market is closed.
[Releases](../operating/releases.md) says the rest, and how to go back to the one before.

## Before it trades with real money

- [Send the backups off the server](../operating/backups-and-disk.md#send-them-off-the-server), and keep a copy of your
  files.
- Give it an [outside watcher](what-you-need.md#accounts-you-may-add): nothing else tells you that the whole server is down.
- Read [If a position is open](../operating/when-something-goes-wrong.md#if-a-position-is-open) once, before the day you
  need it.

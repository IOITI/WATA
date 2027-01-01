# Several servers

Keep a second server in step with the first, so that WATA goes on trading when one of them fails.

<!-- pages: /system/cluster -->

On one server, a failure leaves your positions without a stop-loss until you repair it. With a **cluster**, one server
**leads**: it trades, exactly as a WATA alone does. Another holds a copy of everything and waits. When the leader is lost,
the other takes over by itself: about 20 seconds to be sure, then a moment to start trading.

None of this exists until you set it up, and WATA on one server goes on as before.

## What you need

**A second server like the first**: Ubuntu, an x86-64 processor, 8 GB of memory. Take it in another data centre, or it will
fail together with the first.

**A vote.** Two servers cannot tell a dead server from a broken line between them: each would think the other gone, and both
would trade your account. Something else has to say who leads:

| | A storage bucket | Three servers |
| --- | --- | --- |
| Servers to pay for | Two | Three. The third may be a small one that only votes |
| What votes | One small file, which one server at a time can replace | Two servers out of three |
| Someone else to rely on | The storage provider | Nobody |
| Takes over by itself | From the second server on | Once the third has joined |

- **The bucket** must be able to refuse a write that comes too late. Cloudflare R2 does, and a cluster stays within its free
  allowance. Take a provider that hosts neither server, a bucket for this alone, and a key that opens this bucket alone. It
  holds names, addresses and numbers, no secret. WATA tries it before it relies on it.
- **A server that only votes** holds none of WATA's data and none of its secrets. 1 GB of memory is enough.

**A way between them**: TCP port 7443, if a provider has a firewall of its own. On the servers themselves, WATA opens that
port to the other servers of the cluster alone, and to anyone for the minutes when a new one is awaited.

## Add a second server

Take an evening, with the market closed and no position open.

### 1. On the server that runs WATA

1. Install the newest [release](releases.md), and leave nothing waiting.
2. In **System**, open **Cluster**. Under **Set up a cluster**, name this server, give the address where the other will
   reach it, and choose **The vote**. For a bucket, fill in its address, its name and its key.
3. Choose **Set up the cluster**, then slide **Slide to set it up**. WATA stops for a minute or two while its containers are
   made again. Then sign in again: the page says that this server leads.

If it was cut short, the page says so: **Go on** does the steps that are left.

### 2. On the second one

1. [Prepare it](../start/install.md#1-prepare-the-server) like the first, with names of its own that lead to it, such as
   `api2.example.com` and `admin2.example.com`. Write no `config.json`: the leader gives it, with its keys.
2. On your computer, add its address to `deploy/tools/ansible/inventory/inventory.ini`, under the first one. A server that
   only votes goes under `[wata_vote]` instead.
3. From `deploy/tools`, install the release there, with the new server's address in place of `SERVER`. For one that only
   votes, leave `-e joins=true` out:

   ```bash
   ./deploy_app_to_your_server.sh --limit SERVER -e joins=true
   ```

4. On the new server, write its own names in `/app/wata/.env`. The leader fills in the rest:

   ```
   API_DOMAIN=api2.example.com
   ADMIN_DOMAIN=admin2.example.com
   SAXO_REDIRECT_URL=https://admin2.example.com/api/saxo/callback
   ```

5. Add that last address to the redirect addresses of your app, in Saxo's portal. You could then sign in to Saxo from this
   server too.

### 3. Let it in

1. On the page, choose **Add a server**, then **Get a code**. It is good once, for 15 minutes.
2. On the new server, run the command that the page shows, with the name you want:

   ```bash
   watacluster join CODE --name srv2
   ```

3. It prints its key, and the page shows the key of the server that asks. Choose **Let it in** only if the two are the same:
   from there on, it holds every secret of WATA.
4. Wait for the page to say that it is ready. The first copy takes as long as your database needs to travel.

### 4. Prove it once

With nothing held, choose **Have srv2 lead**, watch it trade, then give the lead back. A cluster that was never tried is a
hope, not a protection.

## When a server fails

| What happens | What WATA does |
| --- | --- |
| The leader dies, or is cut off from everything | The server that is ready takes over by itself |
| The line between the two breaks | The leader goes on. The other is no longer ready, and Telegram says so |
| The vote does not answer | The leader goes on, and nobody can take over until it is back. Restart neither server meanwhile: one that starts again waits for the vote before it trades |
| The leader reaches neither the vote nor the other server | It stops trading within 15 seconds. The other takes over if it reaches the vote |
| The leader no longer reaches Saxo, and the other does | It gives the lead after 20 seconds |
| The leader's database no longer answers | It lets the lead go after 20 seconds |
| The server that waits dies | Trading goes on. A purchase in those very seconds can be held up, and given up after 8 |
| The old leader comes back | It waits, and copies what it missed. It does not take the lead back |
| The lead changed by itself three times in a day | It no longer does: something else is wrong, and it waits for you |

Telegram says each change of the lead at once, and a trouble once it has lasted 30 seconds.

## Day to day

- **Releases** go the same way. With both servers in the inventory, the one that waits takes the release first, and the
  leader last: a release that does not start never reaches it.
- **The console** answers at each server's address, and shows the leader's pages from any of them.
- **To stop a server for maintenance**, have the other lead first. Nothing watches a position for about half a minute, so
  the page waits until there is none, unless you tick **Move the lead anyway**.
- **Stopping WATA yourself**, with `watastop`, is not a failure: the other server does not take over.
- **Backtests**, paper days and studies run on the server that waits, which leaves the leader's processor to what trades.
- **Backups**: each server copies its own database every night. The leader alone sends its copy
  [off the server](backups-and-disk.md#send-them-off-the-server).
- **Automatic takeover**, on the page, switches off what the other server does by itself. You can still move the lead by
  hand.

## Know its limits

- **While the lead changes, no stop-loss is watched.** Count on up to a minute.
- **TradingView's alerts call one server**, by its name, and the other answers to its own alone. When the other takes the
  lead, they are lost until you give each alert its address: **Show the address**, in **Configuration**, under
  **Credentials**. Signals of your own [signal rules](../signals/signal-rules.md) need nothing: they are raised where WATA
  leads.
- **The last two seconds of what you saved** in the console before a crash can be missing on the server that takes over.
  Once the old leader is back, they are there, in `/app/wata/cluster/aside`.
- **A leader that dies in the very second when it renews Saxo's login** makes you sign in to Saxo again.
- **Each server holds all of WATA's secrets**, but for one that only votes. It needs the same care as the first.
- With a VPN, each server is a tunnel of its own.

## When nobody leads

The console of a server that waits then shows the **Cluster** page alone. It says which of these is true:

- **The leader trades and only its console is away**, as during a release. There is nothing to do.
- **Nobody trades**, and why.
- **The leader cannot be reached from here.** It may still trade: look before you force anything.

### The leader is lost, and the other was not ready

On the server that is left, ask for the lead:

```bash
watacluster lead
```

If it is refused because the others do not answer, switch the old leader **off** in your provider's panel, make sure it
stays off, then:

```bash
watacluster lead --force
```

> [!CAUTION]
> This can have two servers trade the same account: a leader that was only cut off would go on beside this one. Never force
> the lead while the other server may be running. The same goes for `watacluster leave --alone --force`.

What its copy lacked is lost. Where the servers vote, the old leader has to join again before it comes back. With a bucket,
it waits and copies again by itself.

### The servers vote, and the others are gone for good

The same command, on the server that led last, makes it vote alone. It stops trading for some seconds if it still trades, so
wait until nothing is held. Then remove the others on the page, and add new ones.

### The bucket is lost, or its key

Nobody can take the lead any more, and the leader trades only until its server starts again, or until the other one is
switched off. Do what follows with nothing held. [Go back to one server](#go-back-to-one-server) on the one that led last,
with `watacluster leave --alone --force` as its second command and the others off for good. Then set the cluster up again
with another bucket.

### Bring back a server that was left behind

Where the servers vote, a server that was off while another took the lead by force says so when it returns, and trades no
more. On it:

```bash
systemctl disable --now watacluster
watacluster leave
```

Remove it on the page, choose **Add a server**, and have it join with `--replace` at the end of the command: the leader's
data take the place of its own, which are set aside.

## Remove a server

Choose it on the page's map, then **Remove it**. It is cut off at once, but it keeps what it had: a copy of everything, your
credentials included. If that server is no longer yours, [change them all](security.md#if-something-was-seen-or-stolen).
With a bucket, go back to one server as well, then set the cluster up again with another key and another folder in the
bucket.

### Go back to one server

With the market closed and no position open: have the server you keep lead, remove the others, then on the one that is left:

```bash
systemctl disable --now watacluster
watacluster leave --alone
watadeploy full
```

WATA stops with the first command and trades again after the last. If that one is held back though nothing is held, add
`--force`.

> [!CAUTION]
> Keep the servers you removed off for good, or erase them. Switched on again, one that was left behind could trade beside
> this one.

## When it doesn't work

| What you see | What to do |
| --- | --- |
| **The agent of this server does not answer** | On it, `systemctl status watacluster` says why, and `journalctl -u watacluster` what it did |
| *Not by itself*, under **Can srv2 take over?** | The list under it says what is missing: its copy, the vote, or the link |
| The new server never appears on the page | Its code is over 15 minutes old, or port 7443 is closed between the two |
| A command answers that another server leads | It changes data or uses Saxo's login, which only the leader may: run it there |
| The set-up or the joining stopped half-way | `watacluster start` does the remaining steps again |

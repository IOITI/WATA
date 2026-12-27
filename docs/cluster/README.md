# WATA on several servers

One server **leads**: it trades, as a WATA alone does. The others **wait**: the same release, their programs started but held at a
gate, the database and the files copied from the leader all the time. When the leader is lost, one that is **ready** (its copy holds
everything that was confirmed) takes over by itself: about 20 seconds to decide, and trading again a moment later.

Nothing of this is there until you set a cluster up. A WATA on one server goes on as before.

- [What you need](#what-you-need)
- [Setting it up](#setting-it-up)
- [What happens when](#what-happens-when)
- [Day to day](#day-to-day)
- [When nobody leads](#when-nobody-leads)
- [Leaving](#leaving)
- [How two servers never trade at once](#how-two-servers-never-trade-at-once)
- [Limits to know](#limits-to-know)

## What you need

**A second server like the first**: Ubuntu, x86-64, 8 GB of memory, in another data centre, or it fails with the first one.

**A vote.** Two servers cannot tell a dead server from a broken link between them: each still reaches the internet, and both would
trade the same account. So something else has to say who leads. Two ways:

| | A storage bucket | Three servers |
|---|---|---|
| Servers | Two | Three; the third may be a small one that only votes |
| What votes | One small file, which one server at a time can replace | Two servers out of three |
| Outside service | The storage provider | None |
| Takes over by itself | From the second server on | Once the third one has joined |

- **The bucket** needs S3's conditional writes: Cloudflare R2 has them, and its free allowance is more than a cluster uses. Take a
  provider that hosts neither server, a bucket for this alone, and a key that opens this bucket alone. It holds names, addresses
  and numbers, no secret. WATA proves it before it is used: one that takes an outdated write is refused.
- **A server that only votes** is given none of WATA's data or secrets. 1 GB of memory is enough.

**TCP port 7443** open between the servers, if a provider has a firewall of its own. The one on each server is WATA's to set: it
lets the other servers of the cluster in, and nobody else.

## Setting it up

Take an evening, with the market closed and no position open: every container is made again once on each server.

1. **Deploy this release** on today's server with `-e full=true`: its database has two more folders to mount.
2. **System › Cluster › Set up a cluster**: name the server, give its address, choose the vote. WATA stops for a minute or two,
   comes back leading its cluster, and you sign in again.
3. **Install the release on the new server.** Add it to `deploy/tools/ansible/inventory/inventory.ini` beside the first one (under
   `[wata_vote]` if it only votes), then from your computer:

   ```bash
   cd deploy/tools
   ```
   ```bash
   ./deploy_app_to_your_server.sh --limit <new server> -e joins=true
   ```

   It needs no `.env`, no `config.json` and no key: the leader gives them. One that only votes needs no `-e joins=true`.
4. **Add a server**, on the page: it shows a code, good once and for 15 minutes. On the new server:

   ```bash
   watacluster join <code> --name srv2
   ```

   with `--vote-only` for one that only votes. `--address` says where the others reach it, when that is not the address it comes from.
5. **Compare the two keys.** The new server prints its key, and the page shows the key of the server that asks. Let it in only if
   they are the same: from there it is given every secret of WATA.
6. **Wait for the page to say that it is ready.** The first copy takes as long as your database takes to cross. The backtests and the
   history of prices may go on crossing after that: the lead is given by order once all of it is there, not older than ten minutes,
   and taken in need without.
7. **Prove it once**: make the new server lead, look at it trade, and give the lead back. The page has the button.

Automatic takeover is on as soon as a server is ready. **Hold** switches it off for as long as you want.

The same from a shell: `watacluster create`, `invite`, `join`, `let-in`, `status`, `lead`, `hold`. `watacluster` alone lists them.

## What happens when

| | |
|---|---|
| The leader dies, or is cut off from everything | The ready server takes over by itself. |
| The link between the two breaks | The leader goes on. The other is no longer ready, and the page and Telegram say so. |
| The vote does not answer | The leader goes on, as long as the ready server agrees, there is none, or takeover is switched off. Nobody can take over until the vote is back. Leave both servers and their agents running meanwhile: one that starts again knows nothing of the lead before the vote answers it, and nothing would trade until then. A deploy stops by itself before it touches one. If it never will, the others or the bucket being lost for good, see [When nobody leads](#when-nobody-leads). |
| The leader reaches neither the vote nor the ready server | It stops trading within 15 seconds. The other takes over if it reaches the vote. |
| The leader does not reach Saxo for 20 seconds, and the ready server does | It gives the lead. |
| The leader's database does not answer for 20 seconds | It lets the lead go. |
| A server that waits dies | Trading goes on. A purchase in those very seconds waits until that server is counted on no more, some 5 seconds; after 8 it is not made. |
| The old leader comes back | It waits, and copies again what it needs. It does not take the lead back. |
| The lead changed by itself three times in a day | It no longer does: something else is wrong, and it waits for you. |

A change of the lead is said on Telegram at once, a trouble once it has lasted 30 seconds, and again if it gets worse.

## Day to day

- **Deploying** is the same command. With every server in the inventory, the release is installed everywhere, then applied on those
  that wait, one after the other, and on the leader last: a release that does not start on one of the others never reaches it.
- **The console** answers at each server's address, and shows the leader's from any of them.
- **Stopping WATA on purpose** (`watastop`, `watadeploy full`) says so first, and no other server takes over. `watastart` goes on.
- **Maintenance of a server**: make the other one lead first, from the page, or with `watacluster lead` on that other one. For about half
  a minute nobody watches an open position: the page waits until there is none, unless you insist. The command does not ask.
- **Commands that write or use Saxo's login** (`watasaxoauth`, `watawebtoken`, `watavault`…) run on the leader, and say where it is
  from the others.
- **Backtests**, days on paper and studies run on the server that is ready to take over, on its copy: the leader's processor is left to
  what trades. If that server is lost, takes the lead or cannot do it, they are made on the leader again.
- **Backups**: each server dumps its own copy every night. The leader alone sends one outside.
- **What each server has of its own**: its domain and ports in `.env`, its logs, its caches, RabbitMQ, its Traefik certificates.

## When nobody leads

The console of a server that waits shows the Cluster page alone for as long as it cannot show the leader's. The page says which of
the two it is: nobody trades, with the server that is missing and why the others did not take over; or the leader trades and its
console alone is away, as while a deploy makes it again. Then there is nothing to do.

- **The leader is lost and the other was not ready.** `watacluster lead` asks for the lead in order. If the others do not answer and
  the old leader **is off and stays off** (switch it off in your provider's panel first), `watacluster lead --force` takes it
  without them. What the copy lacks is lost, and a leader that was only cut off would trade beside this one until it hears of it:
  this is the one way to have two of them.
- **The servers vote, and the others are lost for good.** The one that led last has the newest data. It has stopped, too few of them
  being left to vote; or it still trades, nobody being able to take over any more, and would not once it starts again. In both cases,
  if the others **are off and stay off**, `watacluster lead --force` on it has it vote alone. If it still trades, that stops for some
  seconds: wait until no position is open. Then remove the others, and add new ones. When it could not lead within two minutes, for
  want of its database, it says so, and takes the same command again. Only you know whether another server led while this one was
  off: made to lead by itself, it cannot tell, and what was written meanwhile is lost.
- **The bucket, or its key, is lost for good.** Nobody can take the lead, nor be removed, and the leader trades only until its agent
  starts again. Go [back to one server](#leaving) on the one that led last or, if you lost it too, on the one that held its copy.
  With the others **off for good**, type `watacluster leave --alone --force` in the place of the second command. Then set the
  cluster up again, with a bucket that answers.
- **After a lead taken by force**: with a bucket, the old leader waits once it is back, and copies again what it needs. Where the
  servers vote and this one had to go on without their votes, they were left behind: one that comes back hears of it, trades no more
  and says so. To have it again, take it out and in again. On it:

  ```bash
  systemctl disable --now watacluster
  ```
  ```bash
  watacluster leave
  ```

  Remove it on the page, choose "Add a server", then on it `watacluster join <code> --name <name> --replace`. It had a WATA of its
  own: `--replace` says that the leader's is to take its place, and sets it aside.
- **Setting up, or joining, was cut short**: `watacluster start` does the remaining steps again. The page has "Go on".
- **To see what an agent says**: `watacluster status`, then `journalctl -u watacluster`.

## Leaving

- **A server you no longer want**: "Remove" on the page, or `watacluster remove <name>` on the leader. It is cut off at once. It had a
  copy of all of WATA's secrets: change them if the server is no longer yours. With a bucket, whoever has its key and the cluster's own
  secret can write who leads: go back to one server too, as below, and set the cluster up again with another key.
- **Back to one server**: with the market closed and no position open, since WATA stops with the first of these commands and trades
  again after the last. Make the server that you keep lead, and remove the others. Those that were left behind by a lead taken by
  force have to stay off for good, or be erased: nobody will be there to tell them that it is over. Then on the one that is left

  ```bash
  systemctl disable --now watacluster
  ```
  ```bash
  watacluster leave --alone
  ```
  ```bash
  watadeploy full
  ```

  The last one is held back with the market open, or when the database does not run and cannot say whether a position is open:
  `watadeploy full --force` then, since nothing trades any more.

## How two servers never trade at once

- **Who leads is one small signed document**, replaced only if it is still the one that was read. The leader renews it every 4
  seconds and may act for 15 seconds from the *start* of an accepted write. The others wait for 18 seconds without a change.
- **Each program holds at a gate** until its server leads, and ends when it no longer does.
- **An order asks once more at the very last moment**, after everything that it waited for.
- **A purchase leaves once the ready server has its row**, and Saxo's login is renewed the same way. A server frozen by its host for a
  minute, and woken up while the other one trades, can then neither buy nor use the login up. A sale waits for nobody: were two sent,
  Saxo would refuse the second.
- **Servers know each other by their keys**: one port, encrypted both ways, each server's key pinned by the others. No database and no
  Docker is opened to a network.

`.github/workflows/cluster.yml` makes such clusters from nothing, by the playbook above, and has them live through all this
(`conformance/whole_cluster.py`): after each story, no order was placed twice, no login used twice, and every position was managed.

## Limits to know

- During a takeover, an open position has no stop-loss from WATA. Count on up to a minute.
- The prices of that minute are missing for good, and a signal due in it comes late or not at all.
- What was saved in the console in the last 2 seconds before a crash is not on the server that takes over. Once the old leader is back,
  it is in `/app/wata/cluster/aside` there, as is whatever else it alone had: the last two times are kept. Where the server that took
  over may lack more than that (its copy of the files was late, or cut short), nothing is removed for it on the other: what it lacks
  stays there, and comes back with the lead.
- If the leader dies in the very second in which it renews Saxo's login, you have to log in to Saxo again.
- You sign in to the console again after a change of the lead. With WireGuard, each server is a tunnel of its own.
- Every server but one that only votes holds all of WATA's secrets, and needs the same care as the first.

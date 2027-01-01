# Backups and disk

Keep copies of what WATA holds, away from the server too, bring one back when it counts, and keep room on the disk.

<!-- pages: /system/disk -->

WATA copies its database each night by itself, on the server. That helps against a mistake. It doesn't help the day the
server itself is lost: for that, the copies must also leave it, and you set that up once.

| What you would lose | Where it is | Copied by itself |
| --- | --- | --- |
| Your trades, orders and signals, the prices recorded, the credentials (sealed) | The database | Each night |
| How WATA trades, and the server's passwords: `config.json` and `.env` | `/app/wata` | No |
| The keys that open the sealed credentials | `/app/wata/keys` | No |
| Your scripts and signal rules, the console's password, the AI agent's memory and conversations | `/app/wata/var/lib/admin` | No |
| Your backtests, portfolios and experiments | `/app/wata/var/lib/backtests` | No |

## The copies made each night

At 02:17 UTC, the container `pg_backup1` copies the database into `/app/wata/var/lib/backups`:

- **Each night**: everything but the recorded prices, as `wata-2027-03-09.dump`. The last 14 are kept.
- **On Sundays**: everything, as `wata-2027-03-14-full.dump`. The last 4 are kept.

**Database backups**, in **System**, shows the last one, and warns when more than a day went by without any.

Now and then, check that the newest can be read. This restores it beside the real database, counts its trades, then removes
it again:

```bash
docker exec pg_backup1 sh /pg_backup.sh check
```

Before a change you are unsure of, make one at once:

```bash
docker exec pg_backup1 sh /pg_backup.sh now
```

> [!WARNING]
> A copy is named after its day, in UTC: one made now takes the place of last night's. If you suspect that the database is
> already damaged, put last night's file somewhere else first.

## Send them off the server

You need two things: a **key**, which encrypts each copy before it leaves, and a **bucket** at a storage provider that
speaks S3, such as Scaleway, Backblaze, OVH or AWS. Take another provider than your server's.

1. On your computer, install [age](https://age-encryption.org): `brew install age` on a Mac, `apt install age` on Ubuntu.
   Then make the key:

   ```bash
   age-keygen -o backup.key
   ```

   It shows the key's public half, which begins with `age1`. Keep the file itself in two safe places, such as your password
   manager and a USB stick. **Without it, no copy can ever be opened**, and the server doesn't have it.
2. At the provider, make a bucket for this alone, and an access key that opens this bucket alone.
3. On the server, fill in these lines of `/app/wata/.env`, without the `#` in front:

   | Line | What to write |
   | --- | --- |
   | `BACKUP_AGE_RECIPIENT` | The public half of the key, `age1…` |
   | `BACKUP_S3_BUCKET` | The bucket's name |
   | `BACKUP_S3_PROVIDER` | The provider, as the program rclone names it: `Scaleway`, `AWS`, or `Other` |
   | `BACKUP_S3_ENDPOINT` and `BACKUP_S3_REGION` | The address and the region that the provider gives for S3 |
   | `BACKUP_S3_ACCESS_KEY_ID` and `BACKUP_S3_SECRET_ACCESS_KEY` | The access key |

4. Have the backups' container made again with them. Nothing else stops:

   ```bash
   docker stop pg_backup1 && docker rm pg_backup1 && watastart
   ```

5. Make a copy, then list what is in the bucket:

   ```bash
   docker exec pg_backup1 sh /pg_backup.sh now
   docker exec pg_backup1 sh /pg_backup.sh offsite
   ```

**Database backups** then says that the last copy was sent off the server, and warns after two nights without one. The
bucket keeps 14 nights and 8 Sundays.

> [!TIP]
> Whoever takes your server finds the bucket's key on it. If the provider allows it, make a key that cannot delete, have the
> bucket keep the former versions of its files and remove the old ones itself, then set `BACKUP_OFFSITE_KEEP` and
> `BACKUP_OFFSITE_KEEP_WEEKS` to `0`: WATA deletes nothing there.

### Copy the files too

The database is not all. Run this on your computer, with the public half of your key in place of `age1YOURKEY`:

```bash
ssh root@SERVER "tar -C /app/wata -cz .env etc keys var/lib/admin" | age -r age1YOURKEY > files-$(date +%F).tar.gz.age
```

It makes one encrypted file of your settings, keys, scripts and rules, named after the day. Then list what it holds, with
that day's name: when the connection fails, a file is made too, with nothing in it.

```bash
age -d -i backup.key files-2027-03-14.tar.gz.age | tar -tzf -
```

Do it again after any work that you would not want to do twice. Add `var/lib/backtests` after `var/lib/admin` to keep your
backtests, portfolios and experiments, which can be large.

## Bring back a copy

Do it with the market closed and no position open. The database in use is not erased: the copy takes its place, and you can
still go back.

1. On the server, choose a copy in `/app/wata/var/lib/backups`. One from the bucket is opened on your computer, with
   `age -d -i backup.key -o wata-2027-03-09.dump wata-2027-03-09.dump.age`, then sent to that folder.
2. Stop all that uses the database. The command says "No such container" for the services you don't have, and stops the
   others:

   ```bash
   docker stop trader1 position_monitor1 watchlist_manager1 scheduler1 web_server1 telegram1 admin1 service_control1 price_recorder1 capital_feed1 ta_engine1
   ```

3. Restore the copy beside the database in use:

   ```bash
   docker exec pg_backup1 createdb wata_restored
   docker exec pg_backup1 pg_restore --no-owner --exit-on-error -d wata_restored /backups/wata-2027-03-09.dump
   ```

4. A night's copy has no recorded prices. To have them back, add those of the last Sunday's:

   ```bash
   docker exec pg_backup1 sh -c 'pg_restore -l /backups/wata-2027-03-07-full.dump | grep -E "TABLE DATA public (price_bar_10s|capital_bar_10s|price_volume)" > /tmp/prices.list'
   docker exec pg_backup1 pg_restore --data-only -L /tmp/prices.list -d wata_restored /backups/wata-2027-03-07-full.dump
   ```

   Months that you no longer keep give an error each, and the others are restored all the same.
5. Swap the two databases, then start WATA again:

   ```bash
   docker exec pg_backup1 psql -d postgres -c 'ALTER DATABASE wata RENAME TO wata_before' -c 'ALTER DATABASE wata_restored RENAME TO wata'
   watastart
   ```

6. Open **System**. Saxo may ask you to [sign in again](../start/connect-saxo.md#when-saxo-asks-you-to-sign-in-again).

What happened after the copy is missing: the trades of the day, the prices recorded since. Three things deserve a look
before the market opens:

- **A pause** set since is gone: [pause entries again](../trading/protections.md#pause-new-entries).
- **A credential** replaced since is the old one again: [replace it](security.md#change-a-credential).
- **A token** revoked since works again: revoke it once more.

Once you are sure of the result, `docker exec pg_backup1 dropdb wata_before` gives back the space of the former database.

With [several servers](several-servers.md), you would rather have the other one lead: it holds everything up to the last
second. These steps are for a server alone.

### Move to another server

The same steps serve when the server is lost, and when you leave it for another.

> [!CAUTION]
> First make sure that WATA no longer runs on the old one, and never will again. Two WATA on the same account would both
> trade it.

1. [Prepare the new server](../start/install.md#1-prepare-the-server), and point your domain names to it.
2. From your computer, put your files in place of the examples:

   ```bash
   ssh root@SERVER mkdir -p /app/wata
   age -d -i backup.key files-2027-03-14.tar.gz.age | ssh root@SERVER "tar -C /app/wata -xz"
   ```

3. [Build and send the release](../start/install.md#3-build-the-release), then run `watastart`. WATA starts with an empty
   database.
4. Put the newest copy in `/app/wata/var/lib/backups`, and bring it back as above, from step 2. The console's password, the
   credentials and the rules come with your files and the copy: only Saxo asks for a new sign-in.

## The disk

**Disk**, under **System**, says what takes the server's disk, and where it goes at this pace. It is measured every hour.

| The page says | What it means |
| --- | --- |
| **Fine** | Nothing to do |
| **Low** | Less than 15 % is free, or the critical level comes within 14 days at this pace |
| **Critical** | Less than 5 % is free |
| **Not sampled** | No measure for three hours: run `watadisk now` on the server, which says why |

Telegram says once that the disk turns low or critical, then each morning while it is not fine. The levels are in
**Configuration**, **Reporting**.

> [!WARNING]
> A full disk stops the database, and much of WATA [stops with it](../start/how-it-works.md#when-a-service-stops). Act while
> it is only low.

### Keep less

The recorded prices are what grows: about 35 MB a trading day for Saxo's turbos alone, and as installed every month is kept.

1. In **Where it goes**, type how long you would keep each kind, then choose **Project**. It only computes: the chart shows
   the space that would be left, in a year for example.
2. Change what you chose where it is set: each field leads there.

Backtests can only run on the days that are kept.

### Give space back at once

**Give space back** lists what can go without changing how long anything is kept:

- **Older releases and Docker’s leftovers**: **Clean up** removes the releases that nothing needs any more. It says which
  ones it keeps, and why.
- **Pine answers kept**: **Empty it** removes what WATA kept of your scripts' earlier runs. The next backtest of each script
  is slower, once.

Backtests stay until you remove them, in **Backtests**. WATA's logs never take more than 64 MB a service.

## When it doesn't work

| What you see | What to do |
| --- | --- |
| **Database backups** says that the dump failed, or that there is none since a date | `docker logs pg_backup1` says why. Often, the disk is full |
| "No copy sent off the server since…" | `docker logs pg_backup1` too: an access key that was refused, or a wrong endpoint |
| "database is being accessed by other users", at step 5 | A service still runs: stop it, then do step 5 again. Nothing was renamed |
| **Clean up** gives little back | The space is elsewhere: **What takes the disk** says where |

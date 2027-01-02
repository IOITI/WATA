---
paths:
  - "internal/cluster/**"
  - "internal/lease/**"
  - "internal/elsewhere/**"
  - "internal/admin/cluster/**"
  - "internal/admin/standby/**"
  - "internal/admin/clustered.go"
  - "internal/admin/elsewhere.go"
  - "internal/postgres/standby.go"
  - "internal/postgres/tosell.go"
  - "internal/monitor/tosell.go"
  - "cmd/watacluster/**"
  - "cmd/wata-away/**"
  - "admin_ui/src/features/cluster/**"
  - "conformance/whole_cluster.py"
  - "conformance/fakes/cluster.py"
  - "conformance/services/test_several_servers.py"
  - "conformance/admin/test_cluster.py"
  - "conformance/admin/test_elsewhere.py"
  - "docs/guide/operating/several-servers.md"
  - ".github/workflows/cluster.yml"
---

# WATA on several servers

One server leads and trades, another holds its copy and takes over. How the operator sets it up is the guide's page, `docs/guide/operating/several-servers.md`. A server that is alone has
nothing of it.

## What the programs do for it

**WATA on several servers: what the programs do for it** (since v1.3.0; nothing of it on a server that is alone, whose `lease.Lead` is nil):

- **The gate** (`internal/lease`, `program.run`): the ten services but the control service wait until this server leads, before they read their configuration, and end with the lead: told as by Docker's stop, they have `inHand` (2 s), then `os.Exit`. The server's agent writes `/run/wata/lease.json` (`lease.Write`; read-only in the containers, the folder made at each boot by `tmpfiles.d`): this server leads, for which term, until when by the machine's own clock (`lease.Clock`, `CLOCK_BOOTTIME`). `WATA_CLUSTER=on`, kept in the pins file, says that there are several: a missing file then means wait, never alone. A program that waits starts again when `config.json` changed: its container still shows it the file of before. A command run by hand has the lead of its server, or none (`lease.Of`).
- **The last look** (`saxo.Options.Leads`): asked right before an order's bytes leave, after its turn, a limit's reset and the connection; the order is then a `saxo.NotSent`, no refusal of Saxo's. What an ended program left on that connection is dropped by the system (`SetLinger(0)`), or a line that comes back would still deliver it.
- **What the server that would take over has to know first** (`DB.Confirmed` in `internal/postgres/standby.go`): a purchase's row (`Records.Confirm`) and, before each renewal of Saxo's login or use of its code, a mark in the write-ahead log (`login.Options.Sure`). PostgreSQL says that all went well to a commit cancelled while it waits for the other server: one that came through once its time had run out is not confirmed. A sale waits for nothing. The recorder's bars and the feed's do not wait for the other server either (`postgres.HereAlone`). A code of Saxo's login that never left is given back (`giveCodeBack`), to be tried again by whoever leads.
- **What is to be sold is in a table** (`position_to_sell`, `internal/monitor/tosell.go`), on one server too: written beside the sales, never before it was read, and taken up by the monitor that starts next, which looks for a sale at work first. For `looksFirstFor` (60 s) after its server took the lead, a monitor does so before each sale, the urgent ones too. A sale at work is one that rests on no position: the position's own protective stop is none. What waited in this server's queue since it led some days ago is passed over without a word: the close of a position that is not open any more, the report of another day (`isOver`, `dayGone`).

## Who leads

**WATA on several servers: who leads** (since v1.3.0):

- **The rules** (`internal/cluster`, pure): `Rules` is owned by one goroutine, told what is seen (`Saw`, `Asked`, `Promised`) and asked what to do (`Next(Sight) Orders`). Orders but `Read`, `Write` and `Ask` are states to be in, safe to carry out again. A lead counts from the **start** of an accepted write (`Lead` 15 s); the others wait `Wait` (18 s) on their own clock: the 3 s between them are what a program takes to end (`inHand`) and what clocks may drift, so none of the three is changed alone. A copy is waited for before it is named ready, and let go only once an accepted write says it is not. A write without an answer is sent again the same, never another in its place.
- **Of two documents, the later one is told by its term, then by its serial** (`Edition.After`): servers left behind by a lead taken by force go on counting serials of their own.
- **`stories_test.go` lives through made-up failures**, and rules broken on purpose must fail there; what chance meets too seldom is in `rules_test.go`. A change of a rule needs both.
- **The vote** (`internal/cluster/vote`, one `Store`): `Bucket` (S3's conditional writes, signed with the standard library; `Prove` before use) or `Quorum` (`hashicorp/raft`, known by this package alone). A store reads a paper's serial, never its document: a server that only votes has not the cluster's secret. After an error nobody knows whether a write was accepted, nor whether it still will be. A server that does not reach the one that orders the votes asks the others to hand its request on, once (`Quorum.ask`, `handsOn`). One that was just chosen to order them answers a read once it knows of all that was voted before (`Quorum.knows`). `Close` ends its connections first: Raft waits for what it asked, 10 s of a server that is off, and an agent that begins again has 15 s to take up its lead. The bucket is spoken to over connections of its own, a request at a time on each (`direct`): one that is dead ends with its request.

## The agent and the link

**WATA on several servers: the agent and the link** (since v1.3.0; `cmd/watacluster`, on the host, as root, `watacluster.service`):

- **The link** (`internal/cluster/link`): one port (7443), TLS 1.3 both ways, each server's ed25519 key pinned by the others (`Key.Print`, the sha256 of its public half). What a connection is for is its ALPN protocol. A key that is not known is refused, but for `Join` while an invitation is open. Past 16 handshakes that are not over, or four connections that ask to come in, the oldest is closed: whoever opens many keeps no server of the cluster out. A server removed loses what it had open too (`Port.Drop`). One that was left behind before it was removed may still ask (`Document.Behind`), to be told who leads, and nothing else.
- **A made-up server of a test listens at `clustertest.Address`**, never at a port that the system chose and that is given back until the server starts, or while it is stopped: any connection of the machine may have it by then, and the test fails now and then.
- **The agent** (`internal/cluster/agent`): one goroutine (`Run`) owns the `Rules`, steps every 200 ms and writes `lease.json`; what waits is done by `beside`, whose answer comes back through `tell`. A context given to `beside`'s work ends with it: what it hands back uses the agent's own. An answer that fails leaves everything as it was.
- **Coming in** (`invite.go`): a code holds the leader's address, its key and a word good once, for 15 minutes and five wrong tries, kept in memory alone. The newcomer is given nothing before the operator says its key (`let-in`). A server that only votes gets neither the secret nor the bucket: it learns who the members are from the others (`/hello`).
- **Where the servers vote**, only the one that leads has a vote until they are three, and all of them from then on; the others are told what is voted meanwhile. With two votes, the end of either would leave none. The leader settles it (`settles` in `votes.go`), one change at a time (`nextTurn`, pure), and makes none after which nobody could decide.
- **The database** (`internal/cluster/replica`, `Keeper`): PostgreSQL 16's own streaming copy, through a socket of each server and the agents' link; `Lets` hands on nothing but a physical copy, under the name of the server that asks (a first copy under another: it would confirm rows for a server that has none of them). At each turn it does the next step to the state that the rules want. Its settings are `wata.conf`, included by `postgresql.conf`, written whole; nothing uses `ALTER SYSTEM`. `/run/wata-postgres`, where the sockets are, is entered by root alone: PostgreSQL asks whoever reaches its own for no password.
  - **A commit waits for a server only once that was seen** (`proves`): PostgreSQL says so up to 0.3 s before it does.
  - **A leader that gave the lead in order follows as it is**: it stopped, its control file says so, and the next leader received past its last record. That is written in `given.json`, in the agent's own folder, where no container writes, and holds until the database is started as a leader's again. Any other former leader is copied again, its data kept beside (`data.before-<time>`, the newest two).
  - A copy that receives nothing for 20 s from a leader that is there is made again, beside, and put in place once whole. It receives once it stays connected for 3 s: one that asks for what the leader has no more connects each second. Each next copy waits longer (`putsOff`: from a minute to half an hour after one that was of no use, from 5 s to 5 min after one that failed).
- **The files** (`internal/cluster/mirror`): two sets, every 2 s (settings, keys, the console's) and every minute (backtests, prices: the server that trades reads all of these folders to list them), or as soon as asked: when another server leads, before the lead is given, and for a program that runs here for the leader. What each server has of its own is in `but`; a day's file that is only added to is copied under the name that it has meanwhile (`grows`). A new folder of `var/lib` that another server needs is added there. Containers write in these folders as root: each is opened in the one before it, never through a link (`internal/plain`).
  - **`files.json`** (`held`), in the agent's folder, says whether this server has all of a set. It may lack some when it never had them all, when a copy failed or was cut short, or when its last one was of a while ago as it began to lead (`leadsWith`). It then says so with its list (`Whole`), and the others remove only what it listed before and lists no more (`mirror.Copy.Once`): what it never had is not to be lost with it. It lists nothing before they are its own.
  - **What a server had of its own is kept** in `aside/<term>-<leader>` as it begins to follow another one, the newest two: what it wrote last may be nowhere else.
  - A server that begins to take the lead leaves its files as they are from there on (`Copy.Still`).
- **A leader lets go** when its database answers nothing for 20 s (`Timing.Silent`), and gives the lead when it did not reach Saxo for 20 s, four looks at least, and the ready server does: once in ten minutes at most (`givesForSaxo`).
- **The lead is given only to a server that can take it** (`cannotLead`): it answers, reaches the internet, and the vote answers both. By order, it also has to have all of the files, and of lately (`lacksFiles`, `cluster.FilesLast`, by which the Cluster page judges them too); when it takes the lead by itself, nobody is there to ask.
- **`lead --force` where the servers vote and no majority is left** has this one vote alone (`vote.Alone`), under a term that the others cannot reach by themselves, the time of day (`Rules.byOrder`), and writes them down as `Lost`: they have no vote, no copy and no lead until they leave and join again. One that comes back hears of the later term from the others (`hears`), has no part any more, and remembers it (`Settings.Over`). Where a bucket holds the vote it gives that lead to all: the former leader waits, and copies again. An order to lead is refused while the leader answers, or a server that knows of a later lead.
  - **The last that led takes the order too**, and a leader that goes on without the vote, since nobody could take over when that ended: it would not lead again once its agent began again, and nobody is removed without a vote (`takesTheVoteOf`). Its programs stop as it begins to vote alone, under a later term. An order that could not be carried out within two minutes leaves a server that votes alone and leads by another one only (`Rules.AwaitsOrder`, `State.ByOrder`).
  - **What an agent knows as it begins** (`Settings.knows`) is all that these orders go by, the vote answering nothing: who leads, and who was left behind, are kept beside the members.
- **An agent that is made again takes up the lead that was written down** (`takesUp`), so an install, which restarts it, is not noticed by what trades. One that is stopped lets it run out.
- **Nothing trades unasked** (`Host`, `host.go`): on a server that knows that another leads, a container of WATA made without `WATA_CLUSTER=on` is stopped; nobody is invited while there is one on the leader. A container without a `WATA_APP_ROLE` is a command that a deploy runs, and is left alone.
- **The firewall** (`Admits`) lets the other members alone reach the port, and anyone while an invitation waits. It changes only the rules of ufw that it made.
- **`.env`** (`env.go`): `shared` is the leader's everywhere, `firsts` given once, the rest each server's. A new line of `.env` that every server needs goes in one of the two.
- **`create`, `join` and `start` end in the same steps** (`starts`), each of which may be done again. `join` refuses a server that has a WATA of its own, which `--replace` sets aside for the leader's. `leave --alone`, on the last one left, has its programs ask nobody any more and its database wait for nobody (`isAlone`). With `--force` it does so though others are in the cluster still, a bucket lost for good letting nobody be removed: on the one that led last, or that holds its copy, which is then the database (`replica.FollowNobody`), once neither the bucket nor any of them answers (`tradesAlone`).
- **The operator's orders** come through a socket in `/app/wata/cluster`, root's alone; the bucket's key is asked for, never an argument, which the shell would keep.

## The console

**WATA on several servers: the console** (since v1.3.0; `internal/admin/cluster`, `internal/admin/standby`, `internal/admin/clustered.go`):

- **The agent runs on every server**, one that is alone too: it waits there for a cluster to be set up, from the page or by `watacluster create`. `State` (`internal/cluster/state.go`) is all that it says, to the console, to the other agents and to `watacluster status`.
- **The sockets** (`/run/wata-console`, made at each boot, the admin's container alone has them): `agent/agent.sock` takes a fixed list of orders (`internal/cluster/agent/console.go`), each checked again by the agent, which answers 504 when nobody knows whether one is done (`unsure`): the audit says so; `agent/leader.sock` leads to the console of the server that leads, through the agents' link; `own/admin.sock` is the console's own, which another server's agent leads its operator to. The agent opens the console's only as a real socket, never through a link (`replica.Socket`). A new order is added to the agent's list, to `Pages`, and to `newer` of `internal/admin/doors_test.go`.
- **`Judge` says what a state comes to**, once for the page, the health and Telegram: the title, what would happen, the trouble, and each server's checks. Whether a server trades is what it says itself (`Own.Leads`, `State.Acts`): the document names a leader whose lead may have run out. The page only draws it (`admin_ui/src/features/cluster/clusterModel.ts` for the map). A check added there gets its label in `CHECK_LABEL`.
- **`Watch`** (the health's `cluster`, Telegram, the event `cluster_changed`): a change of the lead once, a trouble once it lasted 30 s, said again when it gets worse or milder (`Judged.grade`) and never for its words alone, what was said kept in `var/lib/admin/cluster/said.json`.
- **A move of the lead and a set-up are held back** while a position is open, as a restart of the trading path is; `force` is said in the audit. The bucket's secret goes to the agent and is kept nowhere else: neither log nor audit has it.
- **A server that waits has a console too** (`program.RunMeanwhile`, `Waiting`): it hands every request to the leader's, with the address that it saw itself, which the leader believes from that socket alone (`standby.Led`). Once three looks in a row found none, it serves the sign-in, `/api/session` with `standby: true` and the cluster's routes, reading no database; `RequireAuth` then shows `StandbyPage.tsx` in place of the pages, which says why there are none (`standing` in `clusterModel.ts`: only the leader's console is away, nobody trades, this server was left behind). One request that fails before is answered 502, the pages staying as they are.
- **What is not known is said so**: the shell's states are one, "No answer", once the health was not answered for a while, and the live pill says nothing of positions nor of the next entry (`stateItems.ts`, `LivePill.tsx`). A sign-out asked while no server answers is remembered, and done once one does (`signOutWish.ts`).
- **Made up**: `FAKE_CLUSTER=ready|behind|no-vote|no-leader|coming|three|alone npm run dev:api` (`conformance/fakes/cluster.py`, which `conformance/admin/test_cluster.py` uses too, against the real console).

## Backtests on the one that waits

**WATA on several servers: backtests on the one that waits** (since v1.4.0; `internal/elsewhere`, `cmd/wata-away`):

- **`wata-away` stands before the program** (`onTheOther` in `internal/admin/elsewhere.go`, given to the launchers of the runs and the measure of the turbos as `Before`, `studyOnTheOther` to the studies') when a server is ready to take over and its console runs this one's release. It sends the files that the program names (`--run`, `--out`, `--request`), brings back what the program writes as it writes it, and ends as it ended. Its command line names the program: a deploy's guards count it.
- **The other console** (`Host`, while it waits) starts the program on its own copy, once its database holds what the leader's did and a copy of the files began after the question (the agent's `/copy` has one made at once). Only `Programs` run there; its lead, or 15 s without a question, ends them.
- **Whatever goes wrong, `wata-away` becomes the program and it runs here**: no answer for 22 s (more than those 15), five answers in a row that were cut, another release, a query that PostgreSQL ended for what the leader wrote, and a program that failed without writing why (`--answer` names the file where it would have): a full disk or a database that stopped there says nothing of the run. An answer is put in place whole, and may take long to cross as long as something of it comes. What it came to there counts for nothing either when that database cut a read meanwhile (`Host.Unbroken`: it started again, or cancelled a read for what the leader wrote; a script may go on without a series that it was not given, its result then wrong), nor when the program says that its answer may be its server's doing (`elsewhere.Doubtful`: a study whose runner the kernel stopped, or that could not read a series).
- **A study, whose answer somebody waits for**, waits there for 10 s at most, and only where the memory that it needs is free (`--room-mb`). It is not made here by `wata-away` (`--or-say`), but by who asked for it, once this console has that room, and its time then counts from there.
- The way: `agent/ready.sock`, the link's `Works`, `own/works.sock`; the agent of the server that waits lets the leader's through alone. A program that reads another set of files, or writes in another place, says it in `onTheOther` or `startProgram`.

## Installing and deploying

**WATA on several servers: installing and deploying** (since v1.3.0):

- **Installing**: `install_package.sh --joins` on a server that is to join (its `.env`, `config.json` and keys come from the leader), `--vote-only` on one that only votes (no Docker). `/run/wata-postgres` holds the two sockets of the copies, which the database's container alone mounts. The command `watacluster` is the newest release's; where one from before 1.3.0 was installed since, it is that of the newest one here that has it: a server is in its cluster all the same.
- **`watadeploy` where another server leads** (`several.go`): no position nor market holds anything back, a program is at work once it runs, nothing is dumped. No release before 1.3.0 is taken by a server of a cluster. `watadeploy gate` is watacluster's to ask.
- **WATA stopped by hand** (`watastop`, `watadeploy full`): the agent is told first (`rests`) and after (`resumes`), whatever became of it; automatic takeover is off meanwhile, and the agent leaves the database's container alone.
- **The playbook** installs on every server, then applies on those that wait, one after the other, and on the leader last. An agent is made again only while the vote answers its server (`watacluster may-renew`): while it does not, the leader goes on by the promise of the ready server's agent, and one that was made again gives none (`Rules.Asked`), since it may have been taking the lead as it ended.
- A command that writes or uses Saxo's login goes through `watatool`, which refuses on a server that does not lead.

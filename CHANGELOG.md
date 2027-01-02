# Changelog

## v1.12.0 - How far back prices go

**Release date:** 2027-01-02

**WATA only backtests on the turbos its recorder followed.** Before it can download the past of others, one thing has to be known: what Saxo and Capital.com still give of it. Two commands of the server ask them. They only read, and nothing else changes.

- **`wataprices history` says which past prices of turbos Saxo still gives**, minute by minute: how far back, with a bid and an ask or a single price, and whether it still answers for a turbo that was knocked out. It asks about some thirty turbos that WATA recorded, compares the days you name with WATA's own prices, and says what a search tells of a turbo, and of the other underlyings you name.
- **It leaves the trader its share of Saxo's limits.** It only runs while the market is closed, asks a question every two seconds, and stops at the first one that Saxo refuses for its limits. What it found until then is told all the same.
- **`wata-capital-feed probe --history` finds the oldest 1-minute candle** that Capital.com has of an instrument.
- **The Capital.com probe uses the account of your feed**, demo or live. It was always the demo account unless `--environment` named the other, which it still takes.

They are under "Prices and disk" in the guide's [Server commands](docs/guide/reference/server-commands.md).

**Going back to v1.11.0** is safe.

**On the live path:** nothing that WATA does changes. Six containers hold a file that gained these questions, and **System** lists them as waiting: the trader, the position monitor, the watchlist manager, the price recorder, the Capital.com feed and the console. None needs this release. For the two commands alone, install it with `-e apply=none`: the server's commands run on the newest release installed. The backtests are what they were, and the runs made until now stay up to date.

## v1.11.0 - Where a position is sold

**Release date:** 2027-01-02

**With a position open, no page said where WATA would sell it.** A day at +0.80% with a target of 1.70% and a position at +3%: WATA was about to sell, and nothing on the page said so. The console now says it everywhere the position is shown.

- **Each open position says where it is sold**: the lower and the higher result, each with its price and its reason (the stop-loss, the trailing stop, the take-profit, the day's target), the time at which it is sold whatever its price, and how far the index is from the knock-out. The levels are the ones the position monitor sells at, asked of the same rule: after you save others, the card keeps those it started with and says so until it is restarted.
- **The dashboard has a card for each position**, with its result written once and large, and its chart from the purchase on: the recorded prices of the turbo, the price paid and the levels on it. It started empty each time the page opened.
- **"If sold now"**, under the day's performance, says what the day would be with what is held: the figure WATA compares with the day's target. The bar follows it. The days before are bars, so that a losing one is seen.
- **"Today" lists the day's signals**, what WATA did with each, why, and the trade it gave, with the day's session and the next day off. The services are shown only while one needs a look.
- **On a phone, the position comes first.**
- **Closing by hand can hold back the next entry**: "Also pause new entries", off unless you tick it, since the next signal could buy again right after. The sale leaves first and waits for nothing.

**Nine small things misled where real money is decided.** They are corrected.

- **"Saxo: authorise" leads to the panel that signs you in**, and no longer to the top of the System page, five panels above it.
- **Taking a rule out of shadow says the days it loses** before it does: its five weekdays start again.
- **"Apply to WATA" says the run's verdict first**, when it fails its checks too.
- **A check that failed is said in words of failure**: "no better than random entries", where "beats random entries" named a run that does not.
- **Live is blue and shadow grey.** Red and amber are for what fails or waits. The live rules come first.
- **A setting's warning is on its row**, before it is opened.
- **In a sweep, a press on a cell chooses it**, and a button runs it. One press started a backtest and left the page.
- **"Execution costs" names the days it covers**, and a cost has no plus, which read as a gain. It was "What execution cost".
- **Compare names the rule** whose signals a run traded.

**A backtest says whether to believe it before it says what it made.**

- **Its page begins with the verdict**, then the figures, the account's own result first. Its parts, up to sixteen, are in four groups: the result, the evidence, why, the detail. On a wide screen their list stays at the side.
- **A new backtest starts with all the days recorded**, and says how many can be traded beside the twenty a result needs. It started with the last seven, which no verdict accepts.
- **Its settings have a search**, and can be narrowed to those you changed.
- **"Run again with changes" opens on the settings**, and names the new run by what you changed: "Kernel VWAP: stop-loss -10%" in place of "Kernel VWAP (again)". A name typed stays.
- **"Clear the form" says what it does**, and goes back to the run you are repeating. It was "Start again", beside "Start the backtest".
- **Paper trading says whether a rule holds**: Edge Watch's word on its paper trades comes first. It shows ten days, then the others on demand.

**The list of signal rules says what each one still needs before it can go live.**

- **"To go live: 16 more paper trades"**, or "Ready to go live", stands under the mode of each rule, and leads to its checks.
- **The button that takes a rule live is beside its checks**, on its page. It was only in the list of modes at the top.
- **The rules come first.** The engine's panel is one line while all is well, and says what is wrong otherwise.
- **Each rule takes two lines** instead of up to six, and its actions are in one menu.
- **"Live, paper and backtest" begins with its figures**, and shows every day on demand. It stopped at thirty, its settings first.
- **An indicator's page has Save and one menu** in place of up to seven buttons. Asking the AI agent about a draft now says when it fails.

**The pages of your trades begin with the answer.**

- **"Signals received" says what WATA did with the latest signal**, and leads to its page. The journal comes next and the form that sends a signal last: "why was this one not traded?" was answered under a form set to "Close all positions".
- **The Report opens on today**, and steps to the day before and the day after. It opened on averages, with today third.
- **Performance keeps together what follows the days you chose.** Edge Watch and the paper days do not: they are in a part of their own at the foot, with Edge Watch's word in a line under the tiles.
- **A day, an instrument and a purchase lead to their trades** or their orders.
- **Execution timing says what each step took**, the typical purchase first. It gave the time since the start at each step, for you to subtract.
- **Exits says how your trades ended, then what they were bought on.** The two were mixed.
- **"Win rate" is the percentage, "Won" the count**, on every page. A cost is written without a plus wherever it is said.

**What needs you is said where you can act on it.**

- **A service in trouble comes first, with its log and its restart beside it**, on the System page and on the dashboard. The log opens on its warnings and errors.
- **The logs keep the service, the level and the words searched in their address**: a reload, or a link, shows the same lines.
- **On a phone, Restart and Apply stand with their service**, and a line of the log has the whole width for what it says. Both were off the screen, and the line had room for ten characters.
- **Configuration lists what you changed from the default**, each setting with its value and its default. What you search says each setting's value too, and stays in the page's address. It only counted them, group by group.
- **The Watchlist names each line by its index and its direction together**, and on a phone says first whether each is ready.
- **On Market days, a kind of day pressed lists its sessions**, each leading to its day: the calendar, where they are ringed, shows one month. Its marks are explained in one row, the rest behind "How to read this".

**The menu says which pages look back, and which look for something better.**

- **"Analysis" is now "Results"** (Performance, Report, Exits, Execution timing) **and "Research"** (Backtests, Paper trading, Portfolios, Experiments, Market days, Recurring failures). It held ten pages of two kinds.
- **"Signals" is now "Signals received"**: it was easy to take for "Signal rules". No address changes.

**The console reads more easily, and says one thing one way.**

- **What you read is larger.** About 250 paragraphs were set at the size of a caption.
- **Each part says what it is in one short sentence.** Seventy ran to three lines and more; the rest is in the guide, behind "Documentation".
- **Plain names**: "Timeline", "Last run", "Exits", in place of "Its way, moment by moment" and some ninety like it.
- **"3 trades" and "1 trade"**, never "3 trade(s)", and "95%" and "€5" written the same on every page, in every setting and in the guide.
- **A link looks like a link**, the same on every page. They were drawn in some twenty ways.
- **An index is called an index.** Some pages and some settings said "indice".
- **On the Market calendar, a closed day, an early close and a release each have their shape**, not a colour alone.
- **On a phone, a page's figures stand two by two**, on every page. On five of them each took the whole width.
- **On the Engine monitor, what a dotted line marks is said as you point at it.** Its whole sentence was written over the chart beside it.
- **On a phone, a wide table keeps its first column in sight** while the others scroll. A figure at the end of a row stood without the name of its row.
- **A long name stays in its box.** Two backtests compared wrote their names over each other, a configuration's ran out of its field on Market days, and on a phone a rule's or a script's could run past the edge.

**Going back to v1.10.1** is safe.

**On the live path:** nothing. The console alone is recreated, whatever the market. The backtests are what they were, and the runs made until now stay up to date.

## v1.10.1 - Four corrections

**Release date:** 2027-01-01

**Writing the guide also showed four behaviours that nobody would expect.** They are corrected.

- **A release stops when the database could not be copied first.** `watadeploy apply` and `watadeploy full` take a copy before they replace anything, and went on when that copy had failed. They now replace nothing, and say so, in the console and on Telegram too. To do without a copy on purpose, `--no-dump` on the server, which `watadeploy full` takes as well.
- **Pausing the AI agent holds the requests that wait their turn.** They still ran, and cost. They now wait until you resume, even if the console restarts meanwhile. One under way goes on to its end, and you can stop it.
- **A research task is held by the pause, no longer ended by it.** It goes on when you resume, and the time it was held does not count in its hours.
- **Once the month's budget is spent, nothing more starts.** A question that was waiting ends with the reason, and can be taken up again. A research task ends with it.
- **A script reads the same hours on Charts as in a rule.** There and on a script's **Chart** tab, `hour`, `dayofweek` and the sessions without a time zone followed your own clock: a script could look right, and fire an hour off as a rule. They are now read in UTC, as the rule and its backtests read them. The hours written under the chart are still yours.
- **The console says when the day's target leaves a trailing stop nothing to do.** One that starts at the target or above it only acts on a day already at a loss, since on any other the target sells first. You are told when you change one of the two. WATA was installed that way, a trailing stop from 5 % under a target of 1.7 %: a new one now has its trailing stop off. Your own settings do not change.

**Going back to v1.10.0** is safe. What a pause of the AI agent holds starts there.

**On the live path:** nothing. The console and the container of the backups are recreated, whatever the market. The backtests are what they were, and the runs made until now stay up to date.

## v1.10.0 - The guide

**Release date:** 2027-01-01

**Two releases in one**: v1.9.1, below, was never made by itself. A server on v1.9.0 goes to this one at once.

**WATA was explained by a README of 1,652 lines and by a website that described the Python.** It now has one guide, written anew from what WATA does, and read in four places: in the console, on GitHub, on the website, and by the AI agent and Claude.

- **Documentation, at the foot of the menu**: forty-eight pages, from the first install to the day something goes wrong, each thing to do before its explanations. Its search takes a question as you would ask it.
- **Every page of the console opens its own part of it**: the question mark at the top leads to what explains the page you are looking at, a group of settings or a backtest included.
- **The AI agent looks there before it explains WATA**, and gives the link to the part that matters. You can ask it about a page of the guide, or attach one to a question.
- **Claude reads it too**, with two tools that change nothing, `docs_search` and `docs_read`. The Claude Desktop skill stays as it is.
- **The pages of the settings are made from the console's own list**: each setting, its key, what it does, its value as installed. They cannot say something else than the console.
- **The README is the way in**: what WATA does, what it can lose, how it is installed, in the order that works, and where to read the rest.
- **Every picture comes from a made-up WATA**, in light and in dark. None shows a figure of an account.
- **The website is made with the same guide**, and with the console's own design. Its former addresses lead to the new pages.

**Going back** is to v1.9.0 at once, and safe. It still reads a conversation about a page of the documentation, without the way back to that page.

**On the live path:** nothing of its own. With v1.9.1, every container of WATA but the backups' is recreated once, market closed. The AI agent's conversations under way lose what it thought in its earlier answers, as with any release that changes its tools.

## v1.9.1 - Found while writing the guide

**Release date:** 2027-01-01, with v1.10.0

**Writing WATA's guide meant reading what WATA does, and some of it was not as the console said.** It is corrected.

- **A stop-loss without its minus sign is refused.** 15 in place of −15 was taken without a word, and would have sold a position at its first quote. A take-profit at zero or under it is refused as well. The console says it before anything is saved, and an install before anything is changed.
- **A deploy that fails says so.** The deploy script ended with "is installed" whatever had happened. It now ends with an error, and says where to look.
- **A rollback brings back what a full restart left down.** `watadeploy full` puts nothing back by itself, and `watadeploy rollback` passed over the very services that had not stayed up.
- **An install without `config.json` is refused before anything changes.** Docker used to make a folder of that name in its place, to be removed by hand.
- **Edge Watch says when a rule no longer runs what its reference was made with.** A rule given a new version of its script, other inputs or other bars was still judged against the backtest of what it ran before. Its page, its protections, the System page, Telegram and Claude now say what differs, and the rule is not ready to go live until it has a new reference.
- **The edge guard does not act on such a comparison.** After a correction of a live rule, make a run from it and set it as its reference: until then the guard does not pause the entries because of that rule, and says so.
- **Three texts follow what WATA does.** A restart of the position monitor puts off the sales still being tried, it does not drop them. A signal sent by hand and refused may still sell the position held the other way. Going live no longer asks you to switch TradingView's alerts off, since an index takes its signals from one source alone.
- **The settings say what they do, in four more places.** The pause after a loss follows any position that ended at a loss, not the stop-loss alone. The price range of the turbos is that of their bid. The day that the limits count ends at midnight UTC, whatever the trading timezone. On the dashboard, a session that can have no look says why, rather than "too early" all day long.
- **The webhook is open to TradingView's four addresses and to the server itself**, and to nobody else.
- **Starting a recorder no longer asks you to stop WATA.** To switch on Saxo's price recorder or the Capital.com feed, the console said `watastop`, then `watastart`: the first stops all trading, and the second alone does the work.
- **For a new webhook token, the web server comes first, then the alerts.** The console and `watawebtoken --new` gave the other order, in which each alert you had changed was refused until the restart.
- **A release that refuses `config.json` is no cure for itself.** When it was the newest one that would not start, the System page and Telegram said to apply it. They now say to correct the file.
- **About fifty other texts say what WATA does, and where things are.** Among them: an earlier configuration brings back all that the page can change, the AI agent's settings included, and not the trading settings alone; `watastatus` is what says which release runs; Capital.com's login is in Configuration, Credentials, and no longer in `.env`; the message that no signal came speaks of the TA engine's signals too, and the setting says that its minutes run through nights and weekends; a run on made-up turbos no longer speaks of recorded ones; the milestones say how they are worked out.
- **The track record of the experiments names the operator.** Those you opened yourself were under "unknown".

**Going back to v1.9.0** is safe.

**On the live path:** every container of WATA but the backups' is recreated once, market closed: all of them check the configuration when they start. What they decide is what it was. The backtests are what they were, and the runs made until now stay up to date.

## v1.9.0 - Portfolios

**Release date:** 2026-12-30

**Five releases in one**: v1.5.0 to v1.8.0, below, were never made by themselves. A server on v1.4.0 goes to this one at once.

**One strategy asked to win on every kind of day ends up fitted to all of them.** Several of your configurations can now be read together on one account, to see whether a second one makes something of the days the first one loses.

- **Backtests › Portfolios**: two to four configurations, each on its share of the account, put back each morning. The whole is set beside each of them alone, and first of all beside the best one: what it made, its worst fall, its losing sessions, and whether chance alone could make the difference.
- **Do they lose on the same days?** What one made of the sessions the other lost, the entries that are the same, the time held the same way and opposite ways, by kind of session.
- **One day limit for all of them**, if you give one. It is an approximation and says so.
- **What would complement it?**, on a run's and a configuration's page: your other configurations, ranked by what they made of the sessions this one did not win. They are ranked on the earlier sessions alone, the later ones are shown beside, with how many were looked at. Near copies are set apart.
- **A recurring failure leads there**: the last of the tests that fit a cause is now a link, on that cause's sessions.
- **A portfolio can be an experiment's candidate**: its members are made again each evening on the days that follow, and it is judged against its best member alone.
- **Claude and the AI agent** read them (`portfolio`) and keep their own (`portfolio_save`), each one counted as many tries as it was chosen among. The agent can propose one, which you keep or not. The Claude Desktop skill is to be installed again.
- **What it would take to trade several for real** is written down, not built: [one account traded by several strategies](docs/design/several-strategies-on-one-account.md). It waits for you.

**Going back** is to v1.4.0 at once, and safe. Stop the forward checks of portfolios first: v1.4.0 would take one for a run that is gone and end it. It shows a run made with an exit in two parts or a limit as an ordinary run, and "Make it again" would make it without them; it leaves the new fields of notes and experiments, and the portfolios kept, unread; and it does not know the day's limit of v1.5.0.

**On the live path:** nothing of its own. With the four below, every container of WATA but the backups' is recreated once, market closed: all of them read the configuration's new setting (v1.5.0), which is off until you switch it on. Nothing is run for a portfolio but the evenings' forward checks, the backtests are what they were, and the runs made until now stay up to date.

## v1.8.0 - With and without

**Release date:** 2026-12-30, with v1.9.0

**Two corrections were asked for after losing days, and nothing could try them**: selling part of a position early, and refusing an entry whose price ran away. A backtest can now trade by either, and be set beside the same backtest without it.

- **Exits in two parts**: a first target and the share sold there, then a stop for the rest, moved to the price paid unless you say otherwise. A trade is still one line, its result that of its two sales weighted by their turbos, and the day counts it once.
- **Entries with a limit**: how far over the ask, how long the order waits, and nothing bought or a market order after that.
- **With and without**, on a finished run's page: the same backtest again with one of the two rules on, or without the one it has, and nothing else changed. Read side by side: where it helped and where it cost, what the entries a limit left out were worth, then the days, better and worse, and whether chance alone could make the difference. Once a day parts ways between the two, its trades are compared no more, only the day.
- **How a limit is filled is a model**: WATA has never sent Saxo such an order. Every run made with one says so, and its harsher case, every fill paid at the limit, is one button.
- **A trade's day shows both sales**, the stop of the rest where it stood, and the limit while it waited.
- **Not a reference**: WATA trades by neither rule, so a run made with one is refused as a rule's or the live reference, and "Apply to WATA" says that the rule does not come with the settings.
- **Claude and the AI agent** can ask for them (`backtest_derive`, kinds `two_parts` and `limit`) and read the same comparison (`backtest_result`, part `twin`). The Claude Desktop skill is to be installed again.
- **A recurring failure leads there**: both are now links among the tests that fit a cause.
- **What it would take to trade by them for real** is written down, not built: [selling in two parts](docs/design/selling-in-two-parts.md), [buying with a limit](docs/design/buying-with-a-limit.md). Both wait for you.

**Going back to v1.7.0**: the runs stay, but v1.7.0 does not know the two rules. It shows a run made with one as an ordinary run, and "Make it again" would make it without the rule.

**On the live path:** nothing. A backtest that uses neither rule leaves the same files as before (600 made-up ones compared), and the runs made until now stay up to date.

## v1.7.0 - Bar sizes

**Release date:** 2026-12-30, with v1.9.0

**A strategy tuned on one size of bars never said what it owed to that size.** The same backtest can now be made again on smaller and larger bars, nothing else changed, and read side by side.

- **On other bar sizes**, in a run page's menu: half, three quarters, once and a half and twice the run's own, or any other you name. Six at most, each a run of its own.
- **What each would cost is said before it is run**: its bars a day, the time its run would take, and how long a range waits from the breakout to its signal, where the quotes were kept. One that makes too many bars for a script is refused there, not after ten minutes.
- **Side by side**: the edge of its entries first, then trades, result, worst fall, costs and verdict; the size best on the earlier days read on the later ones; whether two sizes take the same trades; and on which kind of session each did better.
- **Every size counts as a try**, of the experiment you choose. Without one, they are counted among themselves, and the page says so.
- **A size finer than the prices recorded is marked** (they are kept every ten seconds): when more than half its bars end in the same ten seconds as another.
- **Claude and the AI agent** can ask for them (`backtest_derive`, kind `bar_sizes`) and read the same figures (`backtest_result`, part `sizes`). The Claude Desktop skill is to be installed again.
- **A recurring failure leads there**: bar sizes are now a link among the tests that fit a cause.

**Going back to v1.6.0** is safe: the runs already made stay, as ordinary ones.

**On the live path:** nothing. The backtests are what they were, and the runs made until now stay up to date.

## v1.6.0 - Recurring failures

**Release date:** 2026-12-30, with v1.9.0

**A strategy corrected after each losing day follows the past, and nothing said whether a failure would have come back.** The notes on the days, which Claude has written since v0.114.0, are now yours too, and counted.

- **Analysis › Recurring failures**: for a signal rule, a backtest configuration or a script, how often each cause was noted, out of how many sessions, over how many weeks, and what those sessions made. A cause is called recurring from 4 sessions in 3 different weeks. How many losing sessions nobody noted comes first: the counts are worth what they rest on.
- **Since the last change**: still there, not seen to recur, or too early to say. After a new version of a script, only the sessions that version traded count.
- **A cause has its page**: its sessions with their notes, the kinds of session it falls on, each change of what ran, the tests that fit it, and what was tried already. An experiment is opened from there, with the days its idea came from filled in.
- **A rule's sessions are read as they happened**: your real trades while it was live, its days on paper before.
- **Market days shows the notes**, on each session's panel and by a mark on the calendar, and you write your own. A note says whose day it tells, and may answer another, which then counts no more. Nothing written is ever changed.
- **The daily debrief notes the day** (while it is switched on): one more short step, and still no backtest.
- **Claude and the AI agent** read the same counts (`day_map`, part `causes`), say whose day they note, and name the cause an experiment is for. The Claude Desktop skill reads what recurs before it proposes a correction: it is to be installed again.
- **The notes written until now are shown, and count only where they clearly name one strategy**: most speak of two setups at once.
- **A day's panel no longer scrolls sideways** in Market days.

Bar sizes, exits in two parts, entries with a limit and partner strategies are named where they would fit a cause: they come with later releases.

**Going back to v1.5.0** is safe: it leaves the new fields of the notes and of the experiments aside.

**On the live path:** nothing. The backtests are what they were, and the runs made until now stay up to date.

## v1.5.0 - A real limit on the day

**Release date:** 2026-12-30, with v1.9.0

**The day's loss could be passed by far.** "No entry below this day's loss" (`max_day_loss_percent`) refuses the entry after the loss, and nothing more: a day just above it still put the whole account on its next trade, whose stop then took the day well below.

- **Orders may be sized to it** (`risk_management.size_to_day_loss`, off until you switch it on): each order is small enough that its stop leaves the account's day above that loss. Whole while the day has room, smaller after a loss, none once not one turbo fits. The sale at a stop often ends a little further: an allowance counts it (`stop_overshoot_percent`, 2 points unless set).
- **It is said**: in the journal and on Telegram, from how many turbos to how many, or that nothing was bought for want of room; on the dashboard, how much of the account the next order may use; among a rule's protections, whether the day's loss is held or only refuses the next entry; on the Configuration page, a warning when no loss caps the day, or when even the first order of a day would be cut.
- **The backtests do the same**, as a setting of the form, with the trader's own code. A run with it on counts its days on the account, and says so beside its total.
- **What it does not do**: hold what is sold far past its stop, a turbo knocked out or jumping between two quotes. The day's profit target goes on counting each trade as the whole stake: after a loss, a smaller winning trade can close the day at its target with the account still under its start. When what the account was worth as the day began is not known (the trader started again with a position held, and no daily report ever recorded), nothing is bought.
- **Going back to v1.4.0** with the setting on starts and trades as before: that release does not know it, and the limit is gone.

**A backtest spent most of its time running its script over the days.**

- **The live script now takes less than half that time**: fifteen recorded days in 9.4 s instead of 22.5, on a Mac, and half the processor. A shorter script gains less: a seventh to a quarter of the processor, on four of them. A backtest gains it, each combination of a sweep's inputs, a study, a rule's check.
- **The results are the same**, whatever the script: what it computes is untouched. Everything a run leaves, every variable at every bar, was compared with what it left before, on made-up scripts that read most of Pine, on thousands written at random and on real ones over whole days; 300 made-up backtests left the same files. The runs made until now stay up to date.
- **How**: the script is handed to Node in pieces small enough for its best compiler, and four places of PineTS that cost far more than what they do no longer do ([docs/notes](docs/notes/pine-scripts.md)).
- **The first run over days already run makes them once more**: the answers that were kept are the former runner's.

**Nothing is compared with the old Python any more.** It has run nowhere since v1.2.0, and never knew what WATA learns from now on. The answers it gave are kept, and WATA is still held to them. The services, the commands and the console are held to answers of their own, from outside and on a real database. The old code stays in the repository, untested.

**On the live path:** the trader. With the setting off, which it is until you switch it on, an order is what it was. And the TA engine, whose scripts run in the same program as the backtests': the same signals, a new bar as fast as before, its check of itself in less than half the time.

## v1.4.0 - Backtests on the server that waits

**Release date:** 2026-12-28

**Five releases in one**: v1.1.0 to v1.3.0, below, were never made by themselves. A server on v1.0.6 goes to this one at once, its own commands with it, and has no language to choose any more.

- **The server that waits makes the backtests** (`internal/elsewhere`), the days traded on paper, the studies and the measure of the turbos, on its own copy of the database: what trades has its processor and its memory for itself. Nothing is to be set: the console sends a run there as soon as a server is ready to take over on the same release, and shows its progress as before.
- **The results are the same**, and stay on the server that leads.
- **When the other server is lost, takes the lead, or cannot do it** (its disk is full, its database stopped), the run is made again here by itself. A server that takes the lead ends the backtests first.
- A WATA on one server goes on as before.

**On the live path:** nothing of its own. With the four below, every container of WATA is recreated once, market closed: on the image without Python, and for the folder that says who leads. The database's goes on as it is.

## v1.3.0 - WATA on several servers

**Release date:** 2026-12-28, with v1.4.0

One server trades; the others hold a copy of everything, and one of them takes over by itself when it is lost. **Nothing of this is there until a cluster is set up**: a WATA on one server goes on as before.

- **A program waits until its server leads** (`internal/lease`): the ten services that trade, record or serve do nothing before, and end with the lead. Which server leads is a small file in memory, written by the server's own agent; a file that is missing, too old or of before a restart says that this server does not.
- **An order leaves only from the server that leads.** That is asked at the very last moment, after all that an order waits for. One that is held back is said not to have been sent: in the journal, in the requests to Saxo, on Telegram.
- **A purchase leaves once the other server knows of it**, and Saxo's login is renewed the same way: a server frozen by its host for a minute, and woken up while another one trades, can then neither buy what nobody would watch nor use up the login. A sale waits for nothing.
- **What is to be sold is written down** (table `position_to_sell`), on one server too: a position monitor that starts after another goes on with the sales that it had not ended, after a crash as after a stop, however long. Until now, one that somebody asked for was forgotten in a crash. After a takeover it looks for a sale at work at Saxo before each of its own, for a minute.
- **Fixed: services that started in the same second could fail on a new table**, each making it at once, and be started again by Docker. They now take turns.
- **The price recorder and the Capital.com feed wait for no other server**: their bars are copied, a moment later.
- **Who leads is one small signed document** (`internal/cluster`), which a server replaces only when it is still the one it had read. The leader renews it every 4 s and leads for 15 s from there; a standby whose copy is whole takes over after 18 s without a change. The rules are lived through by a test: hundreds of made-up hours of cut links, crashes and frozen servers, without two leaders nor a confirmed row lost.
- **Two ways to vote** (`internal/cluster/vote`): a file in a storage bucket for two servers, or the servers themselves once they are three. A bucket is proven before it is used: one that takes an outdated write is refused.
- **Each server runs an agent beside Docker** (`watacluster`): it votes, tells the programs whether they may act, and talks to the other servers over one port, encrypted, where only the servers of the cluster are answered. A server comes in with a code that is good once and for 15 minutes, then only when the operator has compared its key; one that only votes is given none of WATA's secrets; one that is removed is cut off at once.
- **The database is copied as it is written**, by PostgreSQL's own means and through that same port: no database is opened to a network. A purchase is confirmed by the standby that may take over; a sale waits for nobody. The server that led before a crash is copied again and its data kept beside; one that gave the lead in order goes on as it is.
- **The files are copied too**: settings, keys and what the console keeps every 2 s, backtests and prices every minute. What a former leader alone had is kept beside, on it.
- **The Cluster page** (System › Cluster) draws the servers, what links them and what they vote by. It says who leads, whether another would take over and what is missing, server by server. From it a cluster is set up, a server let in, the lead moved, automatic takeover switched, a server removed: each is confirmed, written in the audit trail and said on Telegram. A trouble that lasts 30 s shows in the top bar, on the sidebar and on Telegram.
- **Any server's address shows the console.** One that waits shows the pages of the one that leads. While it cannot show them it shows the cluster alone: that the leader trades and only its console is away, or who is missing, why nobody took over, and how to have this server lead.
- **Setting it up by hand is three commands**: `watacluster create` on the server of today, `watacluster invite` for a code, `watacluster join` on the new one, whose settings, keys and database then follow by themselves. The firewall opens to the other servers alone.
- **A deploy goes to every server**, the one that leads last: a release that does not run on another never reaches it. `watastop` and a full restart switch automatic takeover off meanwhile.
- **PostgreSQL's container has two more folders** (`/run/wata-postgres`): before a cluster is set up, this release needs one `-e full=true`, market closed. A WATA on one server does without.
- **The lead moves** by order (`watacluster lead`), when the leader's database no longer answers, or when it no longer reaches Saxo and the other server does. By force only when the leader does not answer: a former leader that comes back afterwards hears of it, and trades no more.
- **Whole clusters live through it on GitHub's machine** (`conformance/whole_cluster.py`), with a bucket and with three servers: installed by the operator's playbook, then the leader killed, frozen and cut off while it trades, the vote lost, a next release deployed, WATA stopped by hand, the lead taken by force, and one server going on alone. After each story no order was placed twice nor refused by Saxo, no login used twice, and every position was managed.
- **How to set one up, and what to do when nobody leads**: [docs/cluster](docs/cluster/README.md).

**On the live path:** one table more, that no sale waits for. Every container is recreated once, for the folder that says who leads.

## v1.2.0 - The image holds no Python

**Release date:** 2026-12-28, with v1.4.0

Everything runs in Go: the services since the night of 24 December 2026, the server's own commands since v1.1.0. The image still held the Python and its 67 libraries, and WATA the choice of a language. Both go. The Python stays in the repository, frozen, as the reference of what was ported.

- **The image starts from Node's small one** (`node:24-trixie-slim`) and holds the Go programs, the console's pages, the TA engine's Pine runner and the checker of TradingView's rules. Its Debian is the one that the image of before stood on, so that Saxo, Capital.com, Telegram and Anthropic are known by the same authorities. Node's image comes without them: they are added. Nothing else is fetched on the server to build it, and nothing compiled. A release's package holds what the image is made of, and nothing of the Python.
- **Each container starts its program itself** (`command` in `deploy/docker-compose.yml`), where a script chose the language.
- **An image says itself what it holds.** What each container runs of it, which a deploy compares two releases on; whether it would run here (its programs, its pages, the Pine runner confined, the authorities, the server's `config.json` as every service reads it), asked before the release is named the newest; whether a service answers. It was asked of the image's Python, and still is for the releases before this one (`watactl manifest`, `check-image`, `answers`).
- **What served two languages is gone**: `watadeploy runtime`, `WATA_TOOLS`, `-e tools=`, the two consoles behind one, the backtests and studies made again by the Go, and `watashadow`, which the server never used.
- **The way back is a release.** `watadeploy rollback` puts a container back on the image of before, in Go as it ran there; an older package installed again brings that release back whole. The pins keep the lines that say so to a release of two languages.
- **The last release that holds Python stays on the server** however many come after it, until you say that it may go. The Disk page says why it is kept.
- **A container that still ran Python would stop the install**, before anything changes: this release has nothing to start it with.
- **What WATA says names what is there.** The commands' own usages, the messages that name a command (`watactl vault keygen` where the services' keys are missing, `wataprices probe` for an instrument that Saxo does not price), and two settings of the Configuration page, which named files of the Python.
- **A whole server goes there and back on GitHub's machine**: made from nothing on the last release with Python, moved to this one container by container, back by the former's own package, forward again, two containers undone and applied again; then the next release, as before (`conformance/whole_deploy.py`).
- **What keeps a backtest like live is held by the Go's own tests.** Only the Python's compared the two. The trader and a backtest are given the same entries, with each thing that can be wrong with one, alone and together: the same refusals, sales and orders. The position monitor and a backtest hold the same positions through the same quotes: sold in the same ten seconds, for the same reason. The bars that the console counts for a rule are those the engine loads, and the figures of an experiment's criteria are read on runs really made.
- **Fixed: the README said that a refused entry closes nothing in a backtest.** Since v0.105.0 it sells the position held the other way, as live.
- `AGENTS.md`, `README.md`, `docs/go-port/README.md` and `conformance/README.md` say what runs from now on.

**On the live path:** the same programs, on another image. Every container is recreated once, since what starts it changes. All of them share that one file, so that they go together: while one is held back (a position, the market open), all wait, unless some are named (`-e services=`). With the market closed and nothing held, they go one after the other.

## v1.1.1 - What is new is written in Go alone

**Release date:** 2026-12-28, with v1.4.0

Everything runs in Go. The Python stays in the repository as it was left; the image lost it with v1.2.0. From this release on a change is made in the Go, and no longer in both.

- **A backtest's fingerprint is of the Go that made it.** It tells when the code that decides a result has changed, and was read in the Python's files, which no longer run: a change of the Go would have gone unseen. It keeps today's value, `c4722d13d251cc35`: no run becomes outdated by this. When it changes, a test asks which it is: other results, or the same ones and how that is known.
- **Fixed: near the end of a calendar, the messages named a file that nothing reads any more.** The scheduler's each morning, the health's and the Market calendar page say where the next days go: `internal/market/data`. With the Python's file filled in, the trader would have gone on without them.
- **Fixed: Claude and the AI agent were given an error of the console when what is kept of the market days could not be read**, in the Go alone: they are told why, as the pages are.
- **What was written twice is changed in one place**: the calendars, the list of settings, the tables, the tools of Claude and of the AI agent, and what the agent is told. What the Python answered still holds the Go, until a change on purpose says otherwise (`WATA_FORGET=1 go test ./internal/<package>/`).
- **What only the Python's tests held is held by the Go's**: every setting is described on the Configuration page, the console writes five tables and no other, no table that exists is altered, each US release is in the calendar once, on a weekday, at its hour, and the Claude Desktop skill names tools, settings and limits that exist.
- **The development console (`npm run dev:api`) is the one the server runs**, over made-up data: the Python's is no longer started for it.
- **GitHub's checks** are three: the everyday ones, about 10 minutes instead of 27; those of the Python, when something of it changes; a whole server deployed, when something of a deploy changes.
- `AGENTS.md` and `README.md` name the files that run. A test looks for each file that they name.

**On the live path:** the scheduler's message before a calendar ends, and nothing else. A deploy recreates the containers that read the calendars, for that message.

## v1.1.0 - The server's own commands, and an install, in Go

**Release date:** 2026-12-28, with v1.4.0

The eleven containers run in Go since the night of 24 December. What the server runs itself was still in Python: `watadeploy`, `watadisk`, the commands of the credentials, and the install. Their Go was tested on a made-up Docker; GitHub now runs a whole deploy with it on a real one. They go over with the install of v1.4.0, which leaves no Python to go back to (v1.2.0): the choice of a language, told here, was never installed.

- **An install goes by the language of the server's commands**, with the programs of the release being installed. It was always in Python. When they do not run on the server, the install says so before it changes anything. `./deploy_app_to_your_server.sh -e tools=python` (or `go`) says the language of one deploy; the playbook no longer chooses one.
- **A whole server, on GitHub's machine** (`conformance/whole_deploy.py`, the job `whole-deploy`): made from nothing by the operator's package and playbook, then updated, undone, asked for again as the console asks, restarted whole, cleaned up, and brought back to Python. A release that a service does not start on is put back. What only reads is asked of both languages, which must say the same.
- `AGENTS.md`, `README.md` and `docs/go-port/README.md` say what runs today.
- `deploy/commands.sh` (what the server's commands and the install share), `deploy/install_package.sh`, `deploy/tools/ansible/playbooks/deploy_app.yml`, `package.sh`, `go_build.sh`.

**On the live path:** nothing. No container runs anything that this changes.

## v1.0.6 - The console on a phone, and what moves in it

**Release date:** 2026-12-28

The console's interface moves from ioiti-ui 1.9.0 to 1.16.1 (nothing removed, nothing deprecated). Nothing else changes, in the Go as in the Python.

- **On a phone, one bar at the foot of the page, under the thumb**: the page's name with the step back, the states, the live result and the bell. Pressed or drawn up, it holds the menu, the search and the Operator menu. The card that follows a close or a signal is at the top there. A wide window is as it was.
- **What changes by itself says so**: a signal, a position, an order, a conversation, a line of a journal or of the audit trail that comes in is marked for a moment, while the others make room. The dashboard, the positions and the signals say whether they are live ("Live", "12 s ago", "Cut off"); once the server's answers stop, the figures that are read again are muted and said stale, the top bar's too.
- **What is removed can be brought back first**: a conversation of the agent, a routine, an entry of its memory, a hypothesis and a backtest. The server is asked once the Undo has run out, whichever page is open by then; another removal sends the one before; signed out while an Undo waits, nothing is deleted.
- **A position, a day of a backtest, a session of Market days, a script's test and a rule beside TradingView can be played.** The charts over one time are read at one moment, and the rows of what happened then light up with them. The large charts, tables and logs open over the page. The day before and the day after are P and N.
- **What was asked is followed to its end where it was asked**: a cleanup, a download, Saxo's authorisation, a script's test, a stress and a model check. The agent at work is followed to the foot of its conversation. The research queue is put in order by hand or with the arrow keys.
- **Fixed: the page is kept while the server cannot be asked again.** One read of the session that failed, a deploy or a restart of the admin being enough, put "The admin server cannot be reached" in place of the whole interface, and lost what was being typed in it: a script, settings not saved yet.
- **Fixed**: a record opened from a list said its number before its name; the second step of a settings dialog lost the focus; a title being edited, or an error, passed from one conversation of the agent to the next; a setting's long saved value left its card.
- `admin_ui` alone.

**On the live path:** nothing. A deploy recreates the admin alone.

**Verification status:** the interface's 1,866 tests, its lint, its types, ioiti-ui's guide and doctor. Each page was looked at on made-up data, on a wide window and on a phone's (390 px). Three independent readings looked for a request sent to the server twice, too late or when it must not be: none is left.

**Not verified:** a real iPhone, Safari before its version 27, a download from Dukascopy followed to its end. An order, a sale or a live signal through the Go at Saxo: the market opens again on 28 December.

## v1.0.5 - Two faults of the console, met on the evenings and the pages to come

**Release date:** 2026-12-25

On the copy of the server's data, the Go's console was led through its next evenings and the turn of the year, and asked for the same pages again and again. Two faults showed, both in the console, none in the trading. The Go is corrected; the Python changes in nothing.

- **Fixed: the report and the paper day of a live signal rule could not be made**, in the Go alone. A signal that was sent holds what the trader made of it, with moments of its own, and those were written in a form that JSON does not take: the console said so in its log at each look, a quarter of an hour apart, and left the rest of that look undone. It would have shown for the first time in the night of 25 December, after midnight.
- **Fixed: a page asked for six times could take half a minute, then be refused**, in both languages: what WATA's orders took and cost (the measured values of the backtest form, Claude's `data_execution`), and a turbo's chart over several weeks. PostgreSQL plans a question asked six times on a connection for any value at all, and then reads far more than it needs: over 30 seconds instead of 2 or 3, past what a command is given. Each of the pages' questions is now planned for its values. Python's pages meet it when they are asked that often within five minutes; the Go's could meet it for an hour.
- `internal/admin/backtests/made.go`, `internal/admin/admin.go`; `conformance/admin/runs.py`.

**On the live path:** nothing. A deploy recreates the admin alone.

**Verification status:** each correction has a test that fails without it. On that copy, the live rule's paper day and report of 24 December, made again by the corrected Go, are those that the server's Python had made, but for their moments and version; the pages asked nine times each take no longer the ninth time than the first.

**Not verified:** an order, a sale or a live signal through the Go at Saxo: the market is closed until 28 December.

## v1.0.4 - Whole recorded days through the Go, and five small faults

**Release date:** 2026-12-25

On the copy of the server's data, cut off from everything, both languages were given again every signal received since October, every position held since, and whole recorded days: the five trading services together, with one made-up Saxo that quotes the turbos as the price recorder kept them. What they decided, ordered and sold is the same. Four small faults showed, two of them in both languages. The Go is corrected; the Python changes in nothing.

- **Fixed: at a search of the watchlist, its turbos could be missing for an instant**, in the Go alone. A list that changed is unsubscribed from, then subscribed to again; when a price came just before, its turbos were left out until the second was done. A signal at that very moment would have had the trader search for itself, which is slower.
- **Fixed: the best that a past day stood at, in the daily reports and on the dashboard, depended on where its rows lie in the table**, in both languages: a day that never rose above its start could be shown well above it. It is read in the order in which the trades closed.
- **Fixed: the Capital.com feed's probe, a command run by hand, ended without its answer while a market is open**, in both languages: it asked for the minutes until a minute from now, which Capital.com refuses. What it heard is told, whatever is answered.
- **Fixed: a service that stops could take one more message of RabbitMQ, or offer it one more live price**, in the Go alone: when the stop and the message were both there, one of the two was chosen at random. Nothing was lost by it: Telegram's goes back to the queue, and a sale the position monitor could not finish is handed to its next start. Now the stop is looked at first, as in Python. GitHub's tests showed it, once in many.
- A backtest asked without its two files names the same one first each time, as Python's does.
- The console is asked the same thing twelve times at one instant, in both languages: scripts, rules, the agent's memory, its queue and routines, `config.json`, tokens, Claude's journal and tasks, the sign-in. Nothing is written over and nothing drawn twice.
- `internal/saxo/stream/`, `internal/postgres/days.go`, `internal/feed/`, `internal/rabbit/consume.go`, `internal/backtest/run.go`; `conformance/`.

**On the live path:** the watchlist manager keeps its turbos while their subscription is replaced; the trader's and the position monitor's daily report reads its days in order. Nothing of what is bought or sold, nor when.

**Verification status:** each correction has a test that fails without it.

**Not verified:** an order, a sale or a live signal through the Go at Saxo: the market is closed until 28 December.

## v1.0.3 - A script's rule check and the market days, in Go

**Release date:** 2026-12-25

In the first night of the Go, both languages were asked the same things on a copy of the server's real data, cut off from everything: some 5,100 pages of the console, 1,160 of Claude's calls, backtests, studies, and what each writes. They showed one fault, GitHub's checks another. Both are in the Go's console alone, none in the trading, and the Python changes in nothing.

- **Fixed: a script's rule check could answer with an error** ("The Pine runner ended (exit code -9)") when its pages followed one another. The program that reads the scripts was started for a page and ended with it: the next page started another, a second more, or met the one that was ending. It lives as long as the console now, as the Python's does.
- **Fixed: the market days could go without their newest session until the next one**, when a page was read at the very moment it was kept: what had been read before it was kept as what there was with it. The state of the files is read before what they hold.
- Seven of the tests run in both languages could fail by a hair at GitHub (a moment a second apart, a wait measured at 0.9993 s, a connection closed as it is used again): they hold what matters, no longer the clock of the machine that runs them.
- `internal/research/rulecheck/checker.go`, `internal/admin/marketdays/rows.go`; `conformance/`.

**On the live path:** nothing of what it does. A deploy recreates the admin and, for v1.0.2 below, which was never applied, the TA engine.

**Verification status:** each correction has a test that fails without it. On that copy, nothing else differs between the two languages but what `docs/go-port/README.md` lists.

**Not verified:** an order, a sale or a live signal through the Go at Saxo: the market is closed until 28 December.

## v1.0.2 - A backtest gives way to the trading on every one of its threads

**Release date:** 2026-12-25

- **Fixed: a backtest, a study or a download could keep a thread at the trading's own priority**, in Go alone. On Linux each thread has a priority of its own, and one that was being made as the program lowered itself was missed: it kept the normal one, as did what it started afterwards. Go's runtime lowers them all now, and holds new ones back meanwhile. It was rare (GitHub's checks met it once), and changed no result: only who went first on the server's two processors.
- `internal/process/` (`lower_linux.go`, `lower_other.go`, `process.go`).

**On the live path:** nothing of what it does. The TA engine loads the same package (it reads its runners' memory with it), so a deploy recreates it with the admin.

**Verification status:** a test makes the missed thread happen each time, and fails without the correction; another starts twenty programs that make threads as they lower themselves, which only Linux can show: GitHub runs it.

**Not verified:** whether it ever happened on the server.

## v1.0.1 - Claude's status tool and the Capital.com feed's login, in Go

**Release date:** 2026-12-25

The first evening with every service in Go showed two faults, neither in the trading. Both are corrected in the Go; the Python changes in nothing.

- **Fixed: Claude's `status` tool failed** ("Unexpected error (RuntimeError) in status") once `watadeploy` had something to say of the server, as it has on every server: its word was put into the answer in a form that the JSON writer does not take. The AI agent's failed with it. No test had a release in the endpoint's world; one has it now, in both languages.
- **Every value put into an answer is held to what can be written**, in all the Go, by a test that reads the code and needs no data: a fault of that kind shows before a release, not on the server.
- **Fixed: the Capital.com feed logged in twice as it started.** Its stream and its recorder ask for a session at the same moment, and the second login, a second after the first, could be refused (429). They share one session now; the Python still opens two.
- **The console's tests hold at night**: between midnight and 6:00 in Paris they failed, their made-up days counted in UTC and their made-up market open when nothing trades. Three more could still fail by the moment they ran at, and did at GitHub on this release (a run's milliseconds, a pause said to the minute, the scheduler's close on the night of an early close): corrected right after it, in the tests alone.
- `internal/admin/endpoint/tools/status.go`, `internal/capital/client.go`, `internal/architecture/written_test.go`, `conformance/admin/`, `conformance/reference/capital.py`.

**On the live path:** nothing. A deploy recreates the admin and the Capital.com feed alone.

**Verification status:** each correction has a test that fails without it. The Go's tests and the whole console in both languages pass, the second run at 1:00 in Paris.

**Not verified:** Capital.com's own answer to a feed that logs in once.

## v1.0.0 - Every service in Go beside its Python, and six faults fixed

**Release date:** 2026-12-24

WATA's backend now exists twice: in Python, which runs, and in Go, which gives the same answers, faster and in less memory, with nothing new and nothing lost (`docs/go-port/README.md`). This release moves nothing: every container still runs Python. Each service is switched by itself, at your word, once it has worked five trading days beside the live one; the README says how ("From Python to Go, one service at a time").

- **Each container runs in the language its pin names**, Python without one. `watadeploy runtime` says each one's. `watadeploy runtime trader1 go` switches that container alone, on the newest release, with an apply's guards and dump, and puts it back by itself when it does not stay up, is not seen at work or is stopped by hand; `python` brings it back. `rollback` still undoes the last release, whatever was switched since. The Release panel and Telegram say a switch for what it is.
- **One image holds both languages.** The Go programs are built with the release (`go_build.sh`, on the machine that packages it: Go 1.27.5; the server compiles nothing; they add 230 MB to the image and 90 MB to the package), and what each is made of is compared apart: a change of the Go alone never recreates a container that runs Python. A release is refused at its install when a container in Go has no program in it, or when the Go does not take the server's `config.json` as Python does.
- **Every service has its Go version**: the web server, the trader, the position monitor, the watchlist manager, the scheduler, Telegram, the control service, the price recorder, the Capital.com feed, the TA engine, and the admin whole (its 259 routes, the MCP endpoint and its 56 tools, the AI agent, what it does by itself), with the backtests and studies it starts. The Pine runner and the pages stay what they are (Node, React).
- **Five trading days beside the live services** (`watashadow`). The Go version of a service reads what the live one reads, decides, and writes down what it would have done: it orders nothing, sends nothing, renews no login, and its user of the database writes in no live table. `watashadow report` says, day by day, what the two did differently.
- **Backtests and studies made by both** (`watadeploy runtime backtests both`). The pages show the Python's; the Go makes each again once nothing else runs, and every place where their files part is written down.
- **The admin's answers compared while the Python serves** (`watadeploy runtime admin1 both`). The Python console answers everything, as before; each answer it gave to a read is then asked of a Go console that can act on nothing, and compared.
- **The server's commands in either language** (`watadeploy runtime tools go`): `watadeploy`, `watadisk`, `watasaxoauth`, `watawebtoken`, `wataadminpasswd`, `wataadmintotp`, `watamcptoken`, `watavault`, `wataprices`. `WATA_TOOLS=python` before one of them runs it in Python, whatever became of the Go.
- **The Go is held to the Python's own answers** (`conformance/`): what Python's functions answer to made-up questions, asked of the Go to the last bit of a number and the last letter of a text; each service and each page run in both languages against the same stand-ins of Saxo, Capital.com, Telegram, LuxAlgo and Anthropic, and what they send, write and say compared. `docs/go-port/ledger.csv` has a line for each Python file, and CI refuses one changed since it was ported until the Go has the change too.
- **A deploy cut short no longer blocks the next one.** Killed, or the server restarted under it, it stayed "under way" and the System page refused every request until somebody ran `watadeploy` on the server. The next command closes it, the admin takes it for over after an hour and says so once on Telegram, and `rollback` undoes it. A connection to the server that drops no longer ends one half-way.
- **A rollback held back is said so**: "not rolled back" on Telegram and the System page, and a refusal for whoever ran it, where all three said it done. Asked twice, it restarts nothing a second time.
- **Fixed: an alert mapped on a running signal rule** raised nothing until the engine loaded the rule again, at the latest at its daily restart, since v0.104.0. The engine now loads it again at its next tick, as it does for any other change of what a rule runs.
- **Fixed: a line of an AI conversation, or of the memory's history, that held a rare line separator** (U+2028, which web pages and PDFs carry) was dropped when it was read back.
- **Fixed: a forward check you stop** says its end on Telegram.
- **Fixed: a configuration whose `day_trading` rule came before `market_closed_dates`** stopped every service at its start.
- **The faults found in the Python while it was read are corrected in the Go alone**, so from each service's switch on; the Python runs as before, and going back to it brings them back. Those that could cost money: a close given up when Saxo's positions could not be read, a purchase left without a stop when Saxo's answer to it was lost, a refused access token kept for up to 18 minutes, a trader held by a RabbitMQ short of memory, a position sold again while Saxo's stream is silent, an entry bought twice by a trader that starts again, and the account's key in some refusals. `docs/go-port/README.md` lists them all ("What the Python does wrong and the Go does not"), with the few limits that remain.
- `cmd/`, `internal/`, `conformance/`, `go_build.sh`, `deploy/docker-compose.shadow.yml`, `deploy/install_package.sh`, `src/release/` (`runtime`, `_move_one` and `_settled` in `host.py`), `outcome_said` and `SILENT_SECONDS` in `src/admin/release.py`, `src/admin/go_beside.py`, `src/start_python_script.sh`; `_reads_more` in `src/ta_engine/engine.py`, `_read_lines` in `src/admin/agent/store.py`, `_tell` in `src/admin/forward_checks.py`.

**What it gives, measured on a Mac, on none of the server's yet:** a backtest of 236,570 bars in 0.7 s instead of 4.1; a signal raised 16 ms after its bar's prices are written instead of 25; the web server in 22 MB of memory instead of 70; the list of 437 backtests in 68 ms instead of 93.

**On the live path:** each service's start script reads its language, so a deploy recreates the eleven containers once, the trading path and the recorders after the close. The trader and the position monitor change in nothing else but the check of their configuration. No run turns "Older code".

**Verification status:** each service, the whole console and the server's commands were run in both languages on the same made-up servers, and what they answered, sent, wrote and said was compared: nothing differs but what `docs/go-port/README.md` lists, made on purpose or a fault of the Python's. That is 236 tests of the services, 418 of the console (each of its 259 routes asked with success), 444 of the backtests, the deploy tool and the other commands, and 18 of the services beside the live ones. The same 418 pass through the program that will compare the two consoles on the server, which notes nothing. Python's functions gave 70,000 answers to made-up questions on 537 subjects: the Go gives the same, and the Python, asked again, still does; so it is with those that the image's own Python 3.14 gave on GitHub, and with ten times as many questions asked of it there. The Go's 159 packages pass under the race detector, on a machine slowed down on purpose too, and are read for Linux. GitHub's 15 checks passed on this code. The whole Python suite with Node 24, 5,433 passed; the interface's types, lint and 1,801 tests. What trades and what acts in the console were read again apart, and what was found was corrected. The backtests' code digest is unchanged.

**Not verified:** the server, where nothing of this has run: what Go gives there is not known, and the times above are a Mac's. A real Saxo, Capital.com, Telegram, LuxAlgo or Anthropic: stand-ins alone. `watadeploy`, `watadisk`, `watashadow` and the other commands in Go on a real Docker and systemd, and the admin in both languages in its image. Whether a second stream on Saxo's session, as the shadows open one, disturbs the live one: `watashadow` is first tried on one service, the market closed. And some of the console's quieter parts (the AI agent's conversations and files, the Market days pages) had no second reading: the comparisons alone hold them.

## v0.114.2 - No more alerts for services that are up

**Release date:** 2026-12-22

On 21 and 22 December, six alerts said on Telegram that RabbitMQ, the watchlist manager or the web server was down. None was: the admin itself had been held for 5 to 10 seconds, and took its own silence for theirs.

- **A service's trouble is announced once two looks in a row see it**, the second 3 seconds after the first; its return is announced at once. It holds for the triage and its Telegram message, the toasts and the bell. A real outage is said about 3 seconds later than before.
- **What held the admin is no longer set off by its health.** The server's host takes back the memory the server leaves alone, and Python now and then walks the admin's whole memory, which has to be given back first. The health set such a walk off every 43 minutes, by making an object of each line of two logs every 15 seconds: it reads them from their end now, and makes none.
- **What the admin loads in its first minute is left out of those walks**, so that one set off by something else is shorter.
- **Fixed: an alert without a reason.** A call that ran out of time said `rabbitmq: ` and nothing more. It says `rabbitmq: ConnectTimeout`.
- `StateWatcher._watch_health` in `src/admin/events.py`, `last_lifecycle_event` in `src/admin/logs.py`, `leave_out_of_collections` in `src/admin/app.py`, `_said` in `src/admin/services.py`.

**On the live path:** nothing. A deploy recreates admin1 alone, and no run turns "Older code".

**Verification status:** the whole Python suite with Node 24, 5,309 passed and 2 skipped (they need `pgserver`), without the live tests against a PostgreSQL and a RabbitMQ, which are CI's; ten mistakes put back on purpose each fail these tests; the release manifest names admin1 alone, and the backtests' code digest is unchanged. One hold of 6.6 s was seen live on the server on 22 December, the admin waiting for memory its host had taken back; that a walk of the whole memory was what asked for it is deduced from the period of the holds, which a Mac reproduces with the server's log sizes. The interface is untouched. Not seen: the server with this version.

## v0.114.1 - An experiment's criteria on the Sharpe ratio and the held-out days

**Release date:** 2026-12-22

An experiment may set itself criteria before any run, measured on the run its conclusion names. Two of the fourteen figures they take were read where no run keeps them: a criterion on either was answered as not measured (`met: null`), whatever the run had done, since v0.95.0.

- **Fixed: a criterion on `sharpe`** reads the run's Sharpe ratio, a year's, given from 20 days on. It was looked for beside the run's figures, and is among them.
- **Fixed: a criterion on `held_out_percent`** reads what was made on the days a sweep held out: by its best combination of the other days, when the sweep itself is named.
- **A run made from a sweep's combination answers for its sweep** (a click on it on the sweep's page, or `backtest_derive` kind `cell`). A kept conclusion names a run, never a sweep, so none of the four figures of a choice could be measured on one: `held_out_percent` is now the run's own result on the days its sweep held out, `walk_forward_percent` and `pbo` are that sweep's, and `deflated_sharpe` is given when the combination is the one the sweep would choose, the only one it is measured on. Any other run has none of the four, nor has one whose sweep was removed, nor one taken from a stress, which chooses nothing.
- `exp_new` says which figures a run has, and which it has only when taken from a sweep; so does the skill `wata-backtest-optimizer`, which kept clear of them until now. The skill of v0.114.0 goes on working: its criteria are among those that were always measured.
- A conclusion already written keeps what it said: the journal is never rewritten.
- `figure_of` in `src/admin/run_verdict.py`, `BacktestService.chosen_in`. `tests/test_experiment_criteria.py` asks the fourteen figures of runs that the backtest's own command made; the test of before made its run up, with the Sharpe ratio where the code looked for it.

**On the live path:** nothing. A deploy recreates admin1 alone, and no run turns "Older code".

**Verification status:** the whole Python suite with Node 24, 5,299 passed and 24 skipped (they need a PostgreSQL, a RabbitMQ or `pgserver`); the fourteen figures read on a run, a sweep and two of its combinations made by the backtest's own command, and a conclusion written through the endpoint; nine mistakes put back on purpose, the two of before among them, each fail these tests; the release manifest names admin1 alone, and the backtests' code digest is unchanged. The interface is untouched. Not seen: the server.

## v0.114.0 - Research tasks worked from Claude Desktop, and a skill that optimises a backtest

**Release date:** 2026-12-22

A research task could only be worked by the admin's AI agent, through the Claude API. Claude Desktop can work one too now, over the MCP endpoint, with the same brief, budget, notes and conclusion, and a skill tells it how. The endpoint has 56 tools, 8 of them new.

- **A research task is worked from either side, one worker at a time.** From Claude Desktop, Claude makes a task (`task_new`) or takes one of the agent's (`task_take`: at once between two of its requests, else once the request under way ends), reads it whole (`task_get`), notes each iteration (`task_note`) and concludes it as the agent does (`task_done`; its next hypotheses go to the research queue as Claude's). It spends no dollar: its backtests and its hours count. A run asked with the task's id (`task_id` of `backtest_start` and `backtest_derive`) counts with the agent's, is refused once none is left or past the deadline, and its answer says what is left. Past the deadline, half an hour is left to conclude, then the task ends by itself.
- **The task's page says who works on it**, with Claude's notes and runs as they come. **"Let the AI agent go on"** hands a task of Claude's to the agent with the dollars you give it: its next request is told what Claude noted and ran. Only you can do it, so nothing the endpoint does costs a dollar.
- **A task that ended is never taken up again**: another follows it, linked both ways, and its worker is told what the first one found.
- **Claude writes in the AI agent's memory** (`memory_write`): an entry of its own, or a change of one it has read, under the name of its token. What holds the agent back holds Claude back: an entry you locked, your pause of the changes (it stops both), a text that looks like a secret. Claude forgets, locks and renames nothing, and the history brings any version back.
- **A finding says how it held** when it was last checked on days after its conclusion: holds, weakening, doubtful, or too few days yet, with how many days and the date, on Memory and in the list the agent is told. It never holds on the days it came from: without a new day, that is refused.
- **The day map** (`day_map`, Claude's and the agent's): every configuration's result on one session, on the sessions of a kind, or on the sessions most like one, with the run it comes from: the newest of its runs that tested that session, a forward check's included, so that a configuration run again on later days keeps what it did on the days before. On a kind of day, it says whether choosing by that kind would have held: ranked on the earlier 60 % of those sessions, judged on the later 40 %. A result on made-up turbos, or on another history of the index, is marked. A run made again without the day's caps is left out: it says what a run's entries were worth, and is nothing to choose for a day.
- **Notes on the days** (`day_map_note`): why a session failed or worked for a strategy, from a list of eighteen causes and in a few sentences, with the runs it was seen on. Written by Claude and by the agent, read by both, never changed. No page shows them yet (`GET /api/market-days/notes`).
- **What each day risked on its way**: `backtest_days`, `market_days` and the day map give the lowest the day's result went at a close, and with the worst of the trade held; its worst drawdown, from its own high, which shows losses that came after gains; its longest run of losses; its best trade and the day without it; whether that trade alone made it positive; and how far it stayed above the day's loss cap.
- **The skill `wata-backtest-optimizer`** (`skills/`, for Claude Desktop): takes one of your backtests and works on it until it reaches the goal you set, or shows honestly that it cannot; and reviews past conclusions on the days that came after them. It uses the endpoint's tools alone, no file nor script. `skills/README.md` says how to build its zip and upload it. `tests/test_skill_optimizer.py` holds it to the code: every tool, setting and check it names exists, every tool that writes has its rule, your guardrails stand word for word, and its example requests pass the server's own checks.
- **A conversation's title says a link's words alone**: a brief that names its run by a link filled the title with its address. And a long title no longer makes a conversation's page wider than a phone.
- **The price charts are ioiti-ui's** (1.6.0 → 1.9.0): the keyboard reads a chart bar by bar, and a screen reader has the bars in view as a table; the wheel scrolls the page, and zooms with Cmd or Ctrl held; a day of a backtest, a trade, a position and a session of Market days show the figures of the bar pointed at. A live chart whose bars change length no longer keeps a bar of the length before. A conversation's context window is one meter, part by part. The Operator menu's "Accent and material" offers two materials more, Sticker and Print.
- `src/admin/agent/shared_tasks.py`, `src/admin/day_risk.py`, `src/admin/market_day_notes.py`, and `tools/tasks.py` and `tools/day_map.py` of the endpoint.

**On the live path:** nothing. A deploy recreates admin1 alone, and no run turns "Older code". The skill needs this version on the server.

**Verification status:** the whole Python suite with Node 24, 5,292 passed and 24 skipped (they need a PostgreSQL, a RabbitMQ or `pgserver`); the interface's lint, guide, doctor, types, 1,799 tests and build, on ioiti-ui 1.9.0; the Pine runner and the checker built again are the same files; the release manifest names admin1 alone, and the backtests' code digest is unchanged. On the development admin, over the endpoint itself: a task made, worked, noted and concluded by Claude; one of the agent's taken at the end of its request, noted and handed back, the agent told of the note in its next one; the pages in both themes and on a phone's width. Another Claude followed the skill on made-up data, over the endpoint alone, four times: a whole task (87 calls, seven backtests, concluded inconclusive), a review and a question about one day, the review again once corrected, and a new brief up to its first decision (78 calls, two backtests). Found and fixed there: a configuration run again on later days hid on the day map what it had done on the days before; a session like another read as tested by none when nothing was bought after its first hour; and what the skill's text left unclear. Not seen: the server, nor Claude Desktop itself.

## v0.113.1 - The open Dependabot alerts

**Release date:** 2026-12-21

GitHub named three alerts on main at the push of v0.113.0, older than it: one critical and two high, all in the admin interface's packages. None reaches a server of WATA.

- **`vite` 8.3.4 → 8.3.8** (critical, GHSA-p4f5-76q4-ffq7): a development server exposed to the network let whoever reached it run code on that machine. WATA's own (`npm run dev`) listens on its machine alone, and no server of WATA runs vite: it builds the interface, the Pine runner and the checker. It brings rolldown 1.2.13 → 1.2.19, which marks each file it bundles with a plain comment (`// <path>`, `//#region` before): built from the same sources, the runner's code is the same once its comments are left out, and so is the checker's but for rolldown's CommonJS helper, which passes one more argument.
- **`react-router` 8.4.0 → 8.5.5** (high, GHSA-2rq8-3rm6-2w8f: a denial of service in server rendering; high, GHSA-qhgm-jj2j-75wj: prototype pollution in its turbo-stream decoder): the admin renders in the browser alone and reads its own JSON API, so neither reaches it. 8.5 also stops `useBlocker` blocking twice when the page reached changes its query as it mounts (the leave guards of Configuration and of the script editor), and deprecates React Router's view transitions, which neither WATA nor ioiti-ui uses.
- Every other dependency was checked against OSV: `requirements.txt`, `requirements-lab.txt`, `reporting/requirements.txt` and `setup.py` (a `>=` at its lower bound, as Dependabot reads it), the interface's 338 packages, and the workflow's actions. None is affected.

**On the live path:** a deploy recreates admin1 and ta_engine1 together: the Pine runner's file changed, by its comments alone, and what is not Python is compared byte for byte. ta_engine1 waits for the market's close while a rule is live. Every backtest run reads as made with older code, as v0.109.0's fix already makes it: a run's code counts the runner's file. Nothing of the trading services changes.

**Verification status:** OSV finds no advisory left among the 338 packages; the interface's lint, guide, doctor, types, 1,833 tests and build pass; the runner and the checker built again from the old lock give their hashes of before, and from the new one differ as said above; the whole Python suite, 5,139 passed and 24 skipped, with Node 24, the new runner and the new checker; in the browser, on the fake admin, pages change through the router, lazy pages load, Back returns, and Configuration's leave guard asks once, then leaves.

## v0.113.0 - WATA's logo, and the console on ioiti-ui 1.6.0

**Release date:** 2026-12-20

- **WATA's logo at the top of the sidebar**, a link to the dashboard, with "Admin" and the version beside it. It plays when the pointer comes over it, and when the keyboard reaches its link. Folded to its icons, the sidebar shows the new icon's pastille.
- **The sign-in page shows the logo above "WATA Admin"**, playing its whole animation once. The page is ioiti-ui's sign-in frame now, in place of the one written by hand; a refused attempt is said above the form, and still read out at once.
- **New icons**: the browser's tab (`favicon.ico` and `favicon.svg`), an iPhone's home screen (`apple-touch-icon.png`), and a web manifest. The admin added to a phone's home screen opens as an application, on night blue, with its icon (the maskable one on Android). A browser may keep the old favicon until the page is refreshed past its cache once.
- **The logo stays still** when the system asks for reduced motion, and shows no tooltip.
- **The logo kit as delivered** is in `docs/brand/wata-kit/`; `docs/brand/README.md` says what is where, the colours, and how to bring in a newer kit. The README's header is the new logo.
- **Every panel's title is larger** (18 px, 14 before), its description 14 px (12 before), from ioiti-ui 1.6.0 (1.2.1 before; nothing removed, nothing deprecated). The panel each page is about has a bar beside its title: the dashboard's open positions, a run's "Can it be believed?", a rule's "What it runs", one per page, none on the pages of tables.
- **The parts of a panel, a sheet or a dialog each have their title**, a line between two: a run's trust and risk, the paper reports and their days, a rule's check, the engine monitor's charts, a session's backtests on Market days, the thresholds and Dukascopy's settings, LuxAlgo's "In WATA", the steps of a new backtest. A screen reader moves through them by their headings.
- **Configuration's blocks stand beside their settings**: each block's mark, title and summary in a column to the left of its parameters, over them on a phone or in a narrow window. An optional rule (no entry around US releases, and the others) is a part of its block under its own title, its switch beside it, and no longer a card of its own.
- **Fixed**: a session's panel on Market days wrote its window in lower case inside a title, "us session" and "before the us open"; "US" is kept now.
- `admin_ui` alone (`components/WataBrand.tsx`, `components/WataLogo.tsx`, `src/brand/`, `public/`), and a test of the files the admin serves. Changes the admin alone: a deploy recreates admin1. No run turns "Older code".

## v0.112.0 - Market days: Claude reads them, and the first minutes measured on the real history

**Release date:** 2026-12-07

- **A read-only tool for Claude, `market_days`** (the MCP endpoint's 48th, and the AI agent's): the sessions of a period with their type and each row's result; one session whole (why it has its type, what was known at its open, its look after 30 and 60 minutes with how such sessions ended and what such a look has been worth, the sessions most like it); the table by any view, every cell with the number of its sessions, "too few" said, and when the view's columns are known; today's session. It reaches the page through four reads and nothing else: the thresholds and the windows stay the operator's.
- **Its description says how to read it**: a type is known once the session is over, it explains a day and cannot choose a strategy for it; only what was known at the open (gap, session before, releases) or 60 minutes in could be acted on; a cell, a count or a twin is a hypothesis for an experiment, never a finding; lock-box sessions have no result.
- **A trading day shared with the AI agent comes with the session it was**, and so does the daily debrief: its type through each window and why, what was known at its open and its releases, each row's result on it, and what each row made on the sessions of that shape and of that size, each with the number of sessions it rests on. The debrief now says whether each live rule's day fits such sessions, or that they are too few to say, and that a type explains and is no reason to change anything. A day of a backtest shared with the agent comes with the session's type.
- **Changed: a look's direction is counted on the rest of the session.** v0.111.0 counted how the sessions that were up after their first minutes *ended* (their whole move, open to close). The first minutes are part of that move, so the two agree more often than a coin by construction, and most where those minutes are the busiest: on the real history the US session's whole move went the way of its first half hour 132 times of 197, and the page would have called that look "better than the usual". The line now counts what the session did from the end of those minutes to its close ("Of 104 other sessions that were up, 54 went up and 50 down from there"), which is all that was not known then: 93 of 197. Its hint says why.
- **Measured on the real history** (7 December 2026: the feed's 35 typed sessions and 160 of Dukascopy's from before its first, walking forward on 185 to 187 guesses): no look after 30 or 60 minutes, through any window, named the session's size, its shape or its next direction better than always naming the usual ending. The size after the US session's first hour was right 114 times of 187 against 111 for the usual. The page's hint on size no longer says that a session keeps the size it starts with: the counts show a quiet first hour rarely becomes an expansion, and the walk forward that this is not enough to guess better.
- **Fixed in the tool before its release**: a result of 0 (a tested session without a trade) was left out of an answer with what is empty.
- `src/admin/mcp_server/tools/market.py`, `MarketDayReads` of the facade, `_session_said` in `src/admin/agent/service.py`, `rest_of` and `ENDS` in `src/admin/market_day_early.py`. Changes the admin alone; no run turns "Older code", and no session is computed again.

## v0.111.0 - Market days: after the first hour, sessions alike, and US releases

**Release date:** 2026-12-07

A session's type is known once it is over: it says where a strategy earned, never when to run it. This version adds what can be known earlier, and says each time how much it is worth.

- **What a session looked like after its first 30 and 60 minutes**, in its panel: the type's own rules on those minutes alone, its size set against the same first minutes of the ten sessions before. Under it, **how the other sessions that looked the same ended, as counts**, on three lines: size, shape and direction.
- **What such a look is worth, measured**: walking forward through the sessions kept, how often naming the most common ending of the earlier sessions that looked the same was right, against always naming the usual ending, the two compared guess by guess (an exact sign test). Written in words: better than the usual, no better than the usual, worse, or too few to say (under 30 guesses).
- **Today's session**: its look so far in its dashed cell of the calendar, and in one line of the dashboard under "Next entry", then the type of the window once it is over. It leads to the session's panel. No rule reads it.
- **Two more views of the table**: by the size, and by the shape, a session had after its first hour. Both count only the trades bought after that hour.
- **Sessions like this one**, with a switch: alike as a whole, or by how it started (its gap, the session before, its first 60 minutes, or 30 while only 30 are over). The five nearest with their type, how close each stands among all pairs of sessions, what it shares and where it differs, and each row's result on it. "No close twin" when the nearest is no closer than most pairs are. A mean only for a row that tested all five; nothing is tested on twins.
- **Figures compared in groups, so that nothing counts twice**: a session's range, its range against the sessions before and its volatility all say "size", and count once. Each figure is set on the sessions compared (its distance from their median in units of their spread, held to three spreads so that one wild day does not decide).
- **A longer history to count on**: the counts and the twins also read the other index's sessions from before a feed's first one (Dukascopy's history), said "read on another provider's prices"; quote activity is left out for them.
- **With and without a US release**: a filter (all, with, without) for the kinds chosen (FOMC, CPI, NFP and PCE unless others are), kept in the address; it dims the calendar and narrows the table. Two views: with or without a release, and by kind of release. Each cell says where its releases fell against the window (before it opened, inside it, after it closed). A session from before a kind was kept in the calendar is not known, never "without". A row whose run kept its entries away from releases says so.
- **The view of the table is chosen in a list**, grouped by when what it reads is known: once the session is over (shape, size), before the open (gap, session before, releases), an hour in.
- **Not as planned**: the view by kind of release has a column "No release" and one for each kind chosen, and no column "other": a session with a release of another kind only is known to be without those chosen, and is under "No release".
- **Each session is computed once more** (its stored figures now hold the whole set at 30 and at 60 minutes): the admin does it by itself after the upgrade, a few sessions at a time; the page says how many are left.
- `GET /api/market-days` takes `by=early_size|early_shape|release|release_kind`, `releases=all|with|without` and `kinds`; new `GET /api/market-days/days/{day}/alike` and `GET /api/market-days/today` (`src/admin/market_day_early.py`, `src/admin/market_day_twins.py`). Changes the admin alone; no run turns "Older code".

## v0.110.0 - Market days: the live rule's own rows, and one type of day everywhere

**Release date:** 2026-12-07

Market days set backtests against the kinds of day, but not what WATA really traded; and a run's own page still put its days in groups by older rules of its own, which could say "Trend up" of a day the Market days page calls a range.

- **The live rule's real trades and paper days, as rows** (R and P; R2, P2 from a second live rule): in the table of configurations by kind of day and in each session's ranking. Real is the positions opened from the rule's own signals, in the window each was bought in; Paper is its days on paper. Both start at the first window that began once the rule was live. A session without a trade counts as 0; a session with a position still open has no result in the windows it was bought in; the lock box hides them like any result. They are judged like any row: n in every cell, greyed under five sessions. "Real trades and paper days" hides them (`?real=hide`). The letter of a day's best stays among the backtest configurations.
- **Each row of a session's ranking leads where it was made**: a backtest's to its day in the run, the rule's to its "Real, paper and backtest" of that day.
- **A run's days take their session's type** from the Market days page: its shape (trend up, trend down, reversal, range, mixed), its size (quiet, normal, expansion) and its opening gap. "Where the result comes from" and the edge of the entries are split by them, in the page's own words, in place of "Day volatility" (thirds of the run's own days) and "Kind of day" (the share of its range a day's move took).
- **The types are handed to the run, not worked out in it**: the admin writes them into the run's folder as it starts, and the run copies them. The rules that type a session stay outside every backtest's code: a threshold changed on the Market days page never turns the runs into "Older code". A run says what it was typed with, and its page says so under those splits: typed with other thresholds than today's ("make the run again for today's"), some of its days without a type yet, or made without any (the command line on files), in which case its days have no shape and no size.
- **A run made before keeps what it has**: its "Day volatility" and "Kind of day" stay offered, said to be its own rules, until it is made again.
- **The table and the session's panel are the design system's own** (ioiti-ui 1.2.1): `Matrix` now takes a second line under each figure, cells that rest on too little (muted, never tinted, left out of the tint's scale), several marked cells, a pressed cell, a hint a cell and a row header of its own; a `Sheet` can take the whole width under a window width. On a phone a session opens over the whole page width, as a sheet, and the page's own takeover is gone.
- For Claude: `backtest_days` gives each day's `shape`, `size` and `gap` among its labels (the page's ids), and `chart_view` of a run's day says the session it is.
- `src/backtest/regimes.py` and `src/backtest/run.py` are part of every run's code: **every run made before is marked "Older code" once more**; the configurations made again each evening and the paper days are made again by themselves, the others when asked. `GET /api/market-days` and `/days/{day}` take `real=false`; a run's breakdowns answer `day_kinds`. Changes the admin alone (`src/admin/market_days_service.py` `kinds_between`, `src/admin/backtests.py`, a new read-only query `rule_positions_between`).

## v0.109.0 - Market days: what kind of day it was, and which backtest did well on it

**Release date:** 2026-12-07

A backtest said how it did over its days, and each run labelled its own days by rules of its own. Nowhere could a day be looked at for itself, nor a strategy set against the kinds of day it met.

- **A Market days page** (Analysis › Market days): each session of the index with its type, and how each backtest configuration did on it. A session is a weekday of the market's own time, never a Paris day, read through three windows: the rules' trading hours, their start to the US open, and the US session (9:30 to 16:00 New York). Times on the page are the market's.
- **Each session's figures, computed once and kept** per index and session: the opening gap and when it was closed, the range and its size against the ten sessions before, realised volatility, how straight the price went (Kaufman's efficiency, also set against a random walk so that windows of different lengths compare), how often it turned, where it closed, its body against its range, its first hour, when its high and low came, its average price with the crossings of it and the time spent above. The admin computes the sessions missing by itself; "Compute again" makes them anew from the recorded bars, the same bars giving the same figures.
- **A type is a shape and a size**: trend up, trend down, reversal, range or mixed; quiet, normal or expansion. Each session says why, rule by rule, with the figures compared. The thresholds have defaults, shown and changed in "Thresholds", which suggests values from the longer history with the share of each type they would give: nothing changes until they are taken. No type for a session with too few bars, a hole over 15 minutes, or fewer than five sessions before it.
- **The calendar**: a month of sessions coloured by shape, the size said when it is not normal, a mark for a US release scheduled, and the letter of the picked configuration that did best ("=" when the best two are within 0.05 point). Weekends and days the US market is closed are neutral. Filters by index, window, configurations, shapes, sizes and dates, all kept in the address.
- **A session's panel**: its minute bars with the average price and marks for its high, its low, the end of its first hour and the US open; its key figures, every other figure on demand; the ranking of the configurations on it, the best and the worst named only when they stand apart, each a link to its day in the run. On a phone the session takes the page.
- **Configurations by kind of day**: in every cell the mean result, how many sessions ended up, and how many sessions it holds. Under five sessions (a setting) a cell is greyed, never tinted, never tested. The others are tested against chance (the kinds shuffled among the configuration's own sessions 2,000 times, every tested cell taken together at a false discovery rate of 10 %), and the page says how many were tested and how many stand apart. A cell pressed marks its sessions in the calendar. Read by shape, by size, or by what was known at the open: the gap, the session before.
- **No traded volume, said rather than made up**: the feed counts quote changes. The line on a session's chart is an average price weighted by quote activity, named so and not a VWAP; relative activity stands for relative volume, empty until twenty sessions of the same feed.
- **Turns counted at a size known before the open**: a quarter of the median range of the ten sessions before, not a share of the day's own range, under which every day turns as often.
- **The backtests are only read**: each configuration picked (those made again each evening unless chosen, six at most) by its newest finished run; a trade belongs to the window its purchase was filled in; a tested session without a trade counts as 0, an untested one is not counted, and the lock box's days show their type and never a result.
- **Fixed: a run's "Kind of day" read the trading hours on the wrong clock.** Hours written in New York's time (02:00 to 16:00) were read as Paris's, six hours early: the US afternoon was in no day's figures (5 November 2026: a range of 3.5 % so, 6.2 % on New York's hours). `src/backtest/run.py` is part of every run's code: **every run made before is marked "Older code"**; the configurations made again each evening and the paper days are made again by themselves, the others when asked.
- **Also in this version, on main since v0.108.0**: the closed positions paged by the server, lists that say what they hold of how many, charts that keep their zoom through a change of look; the admin on ioiti-ui 1.1.0, its tables, tile grids, bars of controls and columns written as the package's components, its guide and its doctor held by CI.
- `GET /api/market-days`, `GET /api/market-days/days/{day}`, `GET|PUT /api/market-days/settings`, `GET /api/market-days/calibration`, `POST /api/market-days/recompute` (`src/admin/market_day_features.py`, `src/admin/market_day_results.py`, `src/admin/market_days_service.py`); the sessions are files under the backtests' folder (`market_days/`), no table. Changes the admin alone. Not built yet: the days that look alike, the type guessed after 30 and 60 minutes, results with and without a release (the figures they need are stored already).

## v0.108.0 - A run's earnings at this pace, up to two years

**Release date:** 2026-11-28

A backtest said how it did over its own days, and one figure of where that leads ("A year at this pace"): 252 days, no calendar, and each trade counted as the whole stake rather than what the account made.

- **"At this pace" on a run's page** (after "Day after day"): what the account would make over the trading days to come, 3 months, 6 months, 1 year or 2 years, in money or in percent of the start. 2,000 paths, each a day of the run drawn again for each trading day to come, seeded by the run: its average day, the band of half and of nine in ten of the paths, the share ending below the start (and below half of it), the deepest fall on the way, and each day off by name.
- **The days WATA will trade**: weekends, the US market's holidays and early closes, and the closed dates of config.json are left out; an early close draws a morning of the run's days (its trades decided before entries end that day).
- **The account's pace, not the turbo percent**: each day's growth is what the trades opened that day did to the account (a position held overnight stays on its opening day). The run's tested days the US market was closed (turbos are recorded then, every entry refused: a day at nothing), its own closed dates, and the days after the account guard paused entries or the account was emptied are left out of it, and said.
- **The start and the stake**: the run's capital, another amount, or the account's balance in a click; an optional cap on the stake, past which the account grows by the cap's result alone, the rest set aside. A start far from the run's capital is said to weigh its fixed costs otherwise.
- **2028 in the US market calendar**: NYSE's nine closed days and two early closes (3 July, 24 November), from the announcement 2026 and 2027 came from. The calendar is known until 2028-12-31; its upkeep warning moves a year. A year the file does not hold yet is worked out by NYSE's rules for the projection alone, and said estimated; a test holds those rules to every day of the file.
- `GET /api/backtests/{id}/projection` (`src/admin/run_projection.py`, `src/admin/us_market_rules.py`). No backtest turns stale. The calendar file changes every container that reads it (the trader, the position monitor, the scheduler, the telegram service, the price recorder, the admin): a deploy for a closed market.

## v0.107.0 - The US releases on the Market calendar, applied or not

**Release date:** 2026-11-28

The Market calendar listed the windows around US releases only while the `macro_news` rule is in config.json. The server has no such rule, so the page showed no FOMC, CPI, NFP or PCE at all, with no way to look at them short of turning the rule on.

- **"US releases not applied"**: a switch beside the year tabs lists every release of WATA's calendar that the trader does not keep entries away from, read-only. Each says why it is not applied (the rule is off, does not name it, or cannot be read) and the window it would have: the rule's minutes, or its defaults while it is off ("Not applied: the macro_news rule is off. With its default minutes, no entry from 14:25 to 14:45 around CPI (08:30 New York, 14:30 Paris).").
- **A filter by kind**: FOMC, CPI, NFP and PCE by default (and those the rule names), PPI, RETAIL, GDP and JOLTS when chosen. The switch and the kinds are kept in the address, so a link shows the same.
- **They block nothing, and the page says so**: dashed and greyed in the year at a glance, an outlined badge in the list, a legend entry, never counted among the blocked days, never the dashboard's next day off. While the rule is off, the Next release window tile names the next release, not applied.
- Nothing in config.json or the trader changes. Changes the admin alone; no backtest turns stale.

## v0.106.0 - Every day the market is blocked, in the admin

**Release date:** 2026-11-28

On Thanksgiving (26 November 2026) the trader refused every entry and the day after it closed early, but the admin only ever said today's day: nowhere could the days the trader takes no entry be seen ahead, or looked back on.

- **A Market calendar page** (Trading › Market calendar): every day the trader takes no entry, or fewer, from what the trader itself reads. The US market's holidays and early closes (`src/trade/data/us_market_calendar.csv`), the closed dates of config.json (`market_closed_dates`), and, while the `macro_news` rule is in config.json, the window kept around each US release it names. Each day says what WATA does then, in the trading timezone with New York's hour where it is New York's: "no entry all day", "the US market closes at 13:00 New York (19:00 Paris): no entry from …, what is held is sold at …", "no entry from 14:25 to 14:45 around CPI (08:30 New York)".
- **The year at a glance**: twelve months, each blocked day in the colour of what it does (closed, closing early, a release window), its reasons on hover, a tap or the keyboard, and a link to its line. A tab per year known, today marked, past days greyed but the blocked ones kept readable. The release windows can be hidden.
- **Today, the next day off and the next release window**, and how many days of each kind the year holds. A closed date of config.json that the US calendar closes already is said, since it can be removed. A calendar that runs out within 30 days, a file that cannot be read, a date that is not one, and a `macro_news` rule that is off are each said, with a link to where they are set.
- **The dashboard's Next entry tile names the next day off**, leading to its line.
- An early close's moments are worked out by one function for the page and the dashboard's tile, so the two never differ. The page reads; it changes nothing.
- `GET /api/market-calendar` (`src/admin/blocked_days.py`). Changes the admin alone; no backtest turns stale.

## v0.105.0 - No position left against the strategy

**Release date:** 2026-11-27

An entry the trader takes sells the other side before it buys. An entry it refused sold nothing: the position held the other way stayed open, against a strategy that had just turned. And the TA engine sends only the entry of a bar that also raised the strategy's exit, so that exit was lost with the refused entry. Of the 19 exits the live rule raised from 22 to 27 November 2026, 10 came on a bar that also raised an entry; 6 of those entries were refused and 2 failed. No position was held in any of those cases (the four live positions lasted 1 to 51 minutes), so it cost nothing yet.

- **An entry refused while a position is held the other way still sells it**, as a close signal would (`position_management.close_on_refused_entry`, on unless set to false). When the refusal is about WATA: its hours, the window around a US release, the pause, the account or edge guard, Saxo's login, the day's result, the cooldown, the day's trades, the breakers.
- **A signal that is itself turned down sells nothing**: too old, under the confidence wanted, or for an index WATA does not trade. Its three checks are read again once it is refused, an earlier check (the hours, the pause) having refused before the index and the confidence were looked at.
- **Never a position of the signal's own direction**: a "Resume Long" refused while long leaves the long. The close reason is `Explicit Close (long)` or `Explicit Close (short)`.
- **Said once**: the signal stays `refused` in the journal, its reason followed by what was sold; Telegram gets a message only when something was sold or could not be. What could not be sold is handed to the position monitor, as after any close. A refusal with nothing to sell is as before, and silent.
- **The backtests do the same** behind a setting of that name (Exits): off for the runs made before, the live value for a new one. The live trader and the simulator are held to the same sales and the same words by a test.
- The Configuration page has the key under Exits, and warns when it is switched off.
- Every backtest turns stale (the simulator changed). Changes every WATA container but the control service (read from the release manifest): the configuration's validator is loaded by all of them, so it is a deploy for a closed market.

## v0.104.1 - A US holiday is no open market for a deploy or a restart

**Release date:** 2026-11-26

On Thanksgiving 2026 a deploy of eight containers was held back whole, "the market is open by WATA's hours", with no position open and every entry refused for the day: the guards read the hours of a weekday and nothing else, and the deploy had to be forced.

- **A restart and a deploy read the days nothing is traded** (`may_trade` in `src/release/guards.py`): WATA's hours on a weekday as before, less the configuration's closed dates and the US market's holidays, and less what follows the close of a day the US market closes early (13:00 in New York the day after Thanksgiving). On those days the trading path, the TA engine with a live rule and the two recorders go without being forced, from the server (`watadeploy`) and from the System page alike. A position open still holds the trading path back, holiday or not.
- **The calendar is the trader's own file**, read again with the standard library: the server's python3 runs the deploy with nothing WATA installs, and the trader's reader needs pytz. Tests hold the two readers to the same days, and the guards' answer to the trader's, minute by minute, over four weeks that hold a holiday.
- A calendar that cannot be read changes nothing: the hours alone decide, as before.
- What waits for the day's close (paper days, nightly runs, the debrief, the downloads, the research export) still reads the hours alone.
- Changes the admin alone; the server's `watadeploy` reads the new rule from the release once installed. No backtest turns stale.

## v0.104.0 - A script's runs keep only what its rule reads

**Release date:** 2026-11-26

Could a live rule's script be compiled to run faster? Measured first: a live rule's new bar costs under a millisecond, its run being continued, so there is nothing to gain there. What costs is a whole run over all of a rule's bars: each day of a backtest, each start and daily restart of the engine, the check of a continued run every ten minutes, and every bar of a rule that fell back to whole runs. On the live Kernel VWAP script and the engine day of 25 November (23,160 bars with its history day, on a Mac), a whole run took 3.8 s and 4.45 s with its answer read, and most of what it made was never read: the script raises an alert at about every bar ("In Long", "In Short", "Not In Trade") where the rule maps five other titles, and draws sixteen plots where the rule reads none. One load answered 23,182 alerts and 579,000 plot values, 19.8 MB, for 9 signals.

- **A run keeps and answers only what its rule reads**: the alerts the rule maps to something, and its plots only when it reads one (its confidence plot, or a `{{plot…}}` in an alert's message). PineTS is given no point to keep for a plot nobody reads, and no alert the rule ignores; what the script computes is untouched, and its signals are the same. The engine asks so for every rule, a backtest for every day. A study, the replay command, the rule check and the pages read everything, as before.
- **What a time-zone formatter said of a moment is kept**: a script asks the hour then the minute of the same bar, those of the bar before, the same session start at every bar; formatting was 15 % of the run. This one also reaches the charts.
- **Measured on that day, the same 9 signals**: a whole run with its answer 4.45 s → 2.7 s; the answer 19.8 MB → 15 kB; the check of a continued run 3.8 s → 2.7 s; a held run about 540 MB → 343 MB of the runner's process; a new bar's answer 1.4 kB → 118 bytes. Not measured on the server yet, where the same runs took 8.6 to 10.3 s.
- **A continued run that keeps no plot is checked on the script's own variables**: each one, at each bar since the last check, against a whole run's. It says more than its plots did. It agreed over 3,000 appended bars of the live script, and a value changed by hand is caught.
- **A benchmark of the runner** (`python -m src.ta_engine.bench`): a rule's runs on a recorded day, whole as a backtest gives them and continued as the engine does, with the answer's size, the runner's memory, where the time goes (`--profile`) and another script's signals beside (`--against`).
- **What a script cut down for its rule would add**: a copy of the live script without its plots, its confidence score and the six alerts the rule ignores ran whole in 1.9 s against 2.7 s, the same signals. Not built: it waits for a decision.
- **Native compilers, read and not run**: PineForge (Pine v6 to C++) refuses `indicator()` scripts by its own documentation, running strategies only, and knows no `alertcondition`; QPACE compiles a library's functions to Rust and has no alerts either. Neither takes the live script as it is: it would have to be written again for another engine, and held to PineTS's signals for good.
- The Engine monitor's alerts of a run are those the rule reads.
- Every backtest turns stale (the runner and the replay changed). Changes the TA engine and the admin.

## v0.103.0 - A signal reaches its order sooner, and as soon after a quiet hour

**Release date:** 2026-11-26

Where the time went from a bar's close to Saxo's fill was read on the live rule's first entries and on the logs of 28 signals (23 to 26 November 2026). At best 0.55 s: 0.15 s of fixed waits before the engine's tick, about 0.13 s of WATA's own work, and Saxo's 0.27 s. But two of the three entries took 0.8 to 1.0 s. A signal that came after a quiet hour or more was slow at every step: the web server's reception 86 to 234 ms instead of 3 to 9, the trader's pick-up 58 to 171 ms instead of 5 to 9, its checks 35 to 94 ms instead of 3 to 12, the engine's own sending 0.1 to 0.3 s more. What a signal runs through had gone cold, in each service. The server has no swap and no memory pressure, so the cause is not proven (most likely its host taking back memory left alone); the remedy does not depend on it.

- **A signal's way is rehearsed between signals.** While a rule is live, the engine posts a made-up signal every 20 s to a new address of the web server, which reads and checks it as a signal, wakes the trader's waiting poll, and stores nothing: the poll finds nothing new and waits on. The trader runs its own way to an order every 30 s with its balance read: the message's form, every check of an entry in its order, the turbo the watchlist would give each way, the order's size. Nothing that acts: no order, no request to Saxo, never the account guard. What the rehearsed checks log is left out of the log meanwhile (a day's target reached would be said every 30 s); a rehearsal that took over 50 ms is one line, with its processor time and the pages read back from the disk, which will say what goes cold if anything still does.
- **A signal's form is checked against a validator built once.** `jsonschema.validate` checked the schema itself at every call: 0.81 ms on a Mac, 0.016 ms now, in the web server and the trader, with the same error on a signal refused.
- **Connections stay open between signals**: the engine's to the web server and the trader's to the watchlist manager were opened anew for each signal (a name looked up, a connection made: 14 to 16 ms for the watchlist's turbo). Both servers keep an idle connection 75 s, and the rehearsals come sooner than that.
- **The engine's tick begins about 0.04 s after the ten seconds end**, where it began 0.15 to 0.18 s after: the feed closes its row 0.01 s after the boundary (0.05 s before; a row is whole at its boundary, the margin only covers a timer, and one that fires early no longer leaves the row for ten seconds), and the engine asks for it from 0.03 s, every 0.02 s at first.
- **An entry may be sized on the balance last read** (off unless `balance_cache_max_age_seconds` is set above 0, 40 for the 30 s between readings): the Saxo balance read took 44 to 49 ms of each entry. The reading the trader makes every 30 s stands in for it only when it was made while nothing was held, no order of the trader's went since, and nothing is held now; otherwise the balance is read again as always. With a cash reserve, where a reading was reused whatever the position monitor had sold since, the same rule now holds. Cash moved from outside WATA within those seconds is not seen: the order is then a little small, or refused for funds and sent again smaller.
- Expected from a bar's close to the fill: about 0.40 s, whether or not the hour was quiet (0.36 s with the balance setting), 0.27 s of it Saxo's. Not measured on the server yet.
- Go or Rust were looked at and left: Saxo's answer and the waits are most of the time, the Pine script already runs in Node, the event loop, the HTTP parser and the PostgreSQL driver are compiled, and a rewrite would not have kept the way warm.
- A test read the day's own date and failed each US holiday (the market "open on an ordinary day", on Thanksgiving): it reads a fixed Tuesday.
- Changes the web server, the trader, the TA engine, the Capital.com feed, the watchlist manager and the admin (one setting's description). No backtest turns stale.

## v0.102.0 - The console on ioiti-ui 1.0, and a page that fails says why

**Release date:** 2026-11-25

The admin's interface moves from ioiti-ui 0.23.2 to 1.0.0-rc.2, which removes the names its versions 0.29 to 0.31 had deprecated: EasyUI's names by motion (`SettleModal`, `AnimatedTabs`, `Flysheet`, `SpringSelect`, `StretchSwitch`, `DynamicIsland`…) give way to names by role (`Dialog`, `Tabs`, `Sheet`, `SelectMenu`, `Switch`, `StatusIsland`…), and props to one convention (`href`, `pending`, `tone`, `aria-label`). ioiti-ui's codemod rewrote 106 files; the rest was WATA's own tones (the engine monitor's, the agent's meters, the disk's levels, the live events' toasts) moved to the package's `success` and `danger`.

- **What the versions bring to the pages**: dialogs, the phone's drawer, the selects, the bell and the sheets keep and give back the focus as they should, and are read whole by a screen reader; toasts are said as they come, an error at once; a frame that scrolls is reached with Tab; a count of one is said in the singular and counts of a thousand are grouped; the date pickers' weeks start on Monday; a chart's compact ticks read "1.2k".
- **A page that fails shows why inside the shell** (ioiti-ui's `RouterErrorPage`): a page that throws as it draws says "Something went wrong" in place of itself, the menu kept, with Try again; a page whose file a deploy replaced while its tab was open says it could not be loaded and offers Reload. Before, the whole interface went blank.
- **And it is reported to the admin's log**: each such error once a minute on a page (`POST /api/client-errors`, ten lines a minute at most), shown on the Logs page under Admin, its name, message and first lines of stack, the page's path but never its query, cleaned of secrets as every line is. Nothing else is kept or sent.
- The bell keeps the events a tab was told of before the deploy.
- Only the admin changes (its interface and one route).

## v0.101.0 - A signal's way to its position, moment by moment

**Release date:** 2026-11-24

A position and its orders said when the signal was received, never when its bar closed or when the engine raised it, and nothing led from a position or an order back to the signal and the rule it came from, nor from a signal to what it bought. Everything needed was recorded already: the engine's row of each signal, the run that raised it, the trader's journal, each order and each request to Saxo.

- **Each signal has its own page** (`/signals/<uuid>`, or `/signals/engine-<id>` for one the web server never answered): where it came from (its rule, alert and script version, or TradingView, the scheduler or by hand), what became of it and why, how long each stretch took (bar close → received, received → order left, order left → Saxo accepted, bar close → position seen), and every moment to the millisecond in the order it happened: the bar's close, the engine's tick, its rule's run, the web server receiving it and the engine getting its answer (at which attempt), Saxo's refusals for funds, the order leaving, Saxo accepting it, Saxo's fill on its own clock, WATA seeing the position, the sales the trader sent while handling it, and the trader's journal row. Each moment of the server's clock says how long after the bar and after the step before it came. It leads to its rule, its live day, the Engine monitor, its script, its orders and positions.
- **The order and position timelines start at the bar**: "Bar closed" and "Raised by the engine" (or TradingView's alert, to the second, on its own clock) come before "Signal received", on the Orders page and in each position.
- **Links everywhere**: a position names the signal and rule it came from, and the signal it was sold for when the trader sold it; an order names its signal; both journals, Saxo's requests and refusals, a live rule's day and the Engine monitor's new list of the slowest live signals lead to each signal's page; ⌘K opens a pasted signal uuid.
- What the trader does between receiving a signal and its order leaving (its checks, the other side sold, the turbo chosen and sized) is not recorded apart: one stretch. A sale counts as made for a signal when the trader sent it between receiving that signal and journaling it (it handles one at a time, and the position monitor's sales are its own). The rule's run is kept a week, as the engine keeps its measures.
- Only the admin changes.

## v0.100.1 - An open position's live chart fits its page

**Release date:** 2026-11-24

On the Positions page, an open position's live chart was as wide as the whole table (about 1,300 px with every column), not as the part of it the page shows: it was read by scrolling the table sideways. A closed position's chart, and anything else drawn in an opened row, did the same.

- **An opened row is as wide as its table's frame shows** (ioiti-ui 0.23.2, `AdvancedDataTable`): measured, and held at the frame's left edge while the table's columns scroll under it.
- ioiti-ui 0.23.1 comes with it: a timeline's line no longer shows through a failed or a warning step.
- Only the admin's interface changes.

## v0.100.0 - Measured fills that cost what orders cost, and the engine's signals sooner and never lost

**Release date:** 2026-11-24

Two things read on the server's record of 23 November 2026, the rule's first live day.

**The calibrated run said +11 % where the run it is made of said +163 %.** Same script, same days (15 Oct to 23 Nov), the only difference its fills, "drawn from WATA's own orders": 57 trades against 41, a worst drawdown of -42 % against none, stops "hit at -7 %" filled at -15.7 %, -11.7 %, -9.7 %. The measure it drew from set each real fill against the quote standing when its order left. Saxo sends a turbo a new quote about every 30 s and fills at its live price: that measure is mostly how far the turbo had moved since its last quote (0.48 % on average, 9 % on a quote a minute old, 2.74 % on the live entry of 23 Nov), which is no cost, since the position is worth what was paid for it. Drawn at random for another order, it became one: paid on a turbo that had not moved, and its largest a stop-loss at the position's first quote. The purchase of 19 Oct paid 9 % above a stale ask and was sold 9 % above a stale bid, +0.5 % in all; drawn apart, they are two losses of 9 %. On the one real trade of 23 Nov, both runs were within a point of what WATA made (3.85 % and 3.27 % against 2.82 %): the gap of 150 points was the model's.

- **Each order is also measured against the quote a run prices it at** (`src/backtest/execution_calibration.py`): for an exit of the position monitor that left on a quote Saxo had just sent, that quote, the bid that decided it; for a purchase and any other sale (the trader's, the monitor's by the clock), Saxo's next quote from the fill, read on the turbo's recorded bars by the run's own code. The stop of 19 Oct, "hit" on a bid older than its purchase (before the monitor waited for a fresh quote) and sold 9 % above it, is among the second: set against that bid it would be drawn as a windfall. The measure against the quote standing when the order left stays beside it (`slippage`, and the ledger's entry slippage), said for what it is.
- **A run on measured fills prices each order where a fixed run prices it, then adds what WATA's orders paid beyond that quote**, drawn; an exit a quote decided and any other sale each from its own measures. The order times are drawn as before. A run priced at the standing quote, or made from the orders kept by a run of before, draws as before. The live paper days, the calibrated run and the form's "measured" all take the new measure; with fewer than 10 orders measured that way they keep fixed fills, never the measure of before.
- **"Use the measured values"** suggests the slippage a run has left to add (the median beyond the quote it prices orders at), no longer the 0.02 € of the old measure, which a run priced at the next quote counted a second time; and the percentage the monitor's exits got under the bid that decided them.
- The Backtests form says both measures; a run's page says what its drawn prices were added to; `data_execution` gives `slippage_at_fill`.

**A live signal left the engine 1.5 s after its bar closed at best, 2.4 s for the first live entry, and was sent once.**

- **A tick begins as soon as the feed has written its ten seconds**: the engine asks for their coverage row from 0.15 s after the boundary, every 0.1 s, and begins at 1.5 s at the latest, when every tick began before. The feed writes a bucket's bars, then that row, about 0.1 s after its end: a signal leaves about 1.3 s sooner. A feed that was not writing at the last tick is waited for as before.
- **The web server's token is read before a live rule raises anything**: the first signal of a start paid for it (PostgreSQL, the key unsealed).
- **A signal that got no answer is sent again**, after 0.25, 0.75, 1.5 and 2.5 s, never past the age a signal may have, and its journal row says at which attempt it went. Until now a web server restarted during a deploy lost the signal of that moment, a close as well as an entry. An answer stays final, and a timeout.
- **A signal is stored once, however often it is sent**: it goes under its key (its rule and its row of the engine's journal), and the web server answers a key it has taken with the signal it stored then. The scheduler's and the admin's signals, which have no key, are stored as before.

**The watchlist manager read no quote for a minute, three times in November** (3, 5 and 9 Nov, read in the server's logs). Saxo asked for its four price subscriptions to be made again, twice in a row; it made them again twice within half a second, sixteen requests, and Saxo refused one. The client then waited a minute, as it does when Saxo's refusal names no limit, inside the loop that reads the stream. The trader would not have known: a watchlist counts as stale by the age of its list of turbos, not of its quotes.

- **Price subscriptions are made again in a task of their own** (`src/saxo_streaming/client.py`): the stream goes on being read, and the other subscriptions' quotes delivered, whatever Saxo answers.
- **A request Saxo repeats is carried out once**: a subscription waiting for its turn is made again once, and so is the one whose old subscription is still being removed. Eight requests where there were sixteen.
- What Saxo sends of a subscription while it is being made again is read after its snapshot, in order; one that cannot be made again is said and left to the next synchronisation, the others still made.
- The position subscription is made again as before, before anything else is read. The limiter that waits ahead of Saxo's 120 requests a minute was checked in the same logs and left as it is: it has never waited once, in any service, since April.

**On the live path:** the TA engine (when its ticks begin, how a signal is sent), the web server (`/internal/signal` reads a key) and the stream client, which the watchlist manager, the price recorder and the position monitor load. The position monitor holds no price subscription: nothing it does changes. The trader and every rule it applies are untouched. A backtest's `signal_delay_seconds` stays what it was given: the calibrated run measures the new delay from ten live entries.

**Every run turns stale** (`src/backtest` changed, the code digest with it): a run on fixed fills comes out the same when made again, a run on measured fills does not, which is the point. The nightly runs are made again by themselves; the calibrated run and the paper days follow.

**Verification status:** the Python suite (4,702 passed, 1 skipped, the live infrastructure's file left out as on this Mac, the Pine runner built and Node 24 on the PATH), the interface's 1,636 tests, its lint, types and build. The release manifest names admin1, ta_engine1, web_server1, watchlist_manager1, price_recorder1 and position_monitor1 against v0.99.1's tree; the trader and the four others are unchanged. The new SQL (`BARS_SQL`) run on a PostgreSQL 16 (pgserver) through `read_rows`, read from the bars' key. Not seen in a browser: the interface's changes are two sentences and their types.

**Not verified:** nothing here was run against the server's data. The new measure is tested on made-up orders and on the purchase of 19 Oct as recorded (0.419 € against the standing ask, -0.037 € against the next quote), its SQL on a PostgreSQL 16 (pgserver). What the calibrated run becomes is known once the admin runs this code: it should land near its template, and the Live check will say how near to the real trades. The engine's earlier tick was tested against a made-up feed on the real clock, not against Capital.com's. The reset of the price subscriptions was tested against a made-up Saxo (each new test fails on the client of before): what Saxo answers to eight requests where it refused one of sixteen is not known until it asks again.

## v0.99.1 - A position Saxo sold is no longer sold again

**Release date:** 2026-11-23

The first live trade since 2026-10-24 showed it. Position 7829220002 was sold at 08:42:53 UTC on the day's target, and Saxo closed it at once. The position monitor then went on selling it: 100 sells were refused by 10:16 UTC ("Vous n'êtes pas en possession des contrats que vous vendez", `NotOwned`). It also "adopted" the position every 90 s ("had no record: WATA manages it again"). Saxo removes a sold position from the stream with its key and `"__meta_deleted": true`, which the stream client merged as a plain field. The position stayed in the monitor's list with its last values. Its sale, kept until Saxo no longer lists it, was tried again and again, and the reconciliation found it listed with no open row. The row was right all along (the adoption's insert does nothing on an existing row). But the sale names no position: it sells the turbo. A new position on the same turbo would have been sold by it.

- **Saxo's deletion is read** (`src/saxo_streaming/client.py`): a position Saxo deletes leaves the stream's list at once, and the monitor reconciles it as it does any position that leaves. A deletion of a position the list does not hold no longer makes one up.
- **The stream's list checked against Saxo** (`src/position_monitor/__init__.py`): the periodic reconciliation reads Saxo's positions once, while the stream lists any. A position the stream still lists, that Saxo does not hold and that its closed positions name, is dropped from the stream. A position Saxo's answer does not list yet is kept unless a closure names it, so a position just bought keeps its exits.
- **Lost positions are looked for among those Saxo holds** (its REST answer, without the positions it keeps listed as Closed or Closing), never in the stream's list, and only by the periodic reconciliation.
- The trading code every backtest's digest holds is untouched: no run turns stale.

## v0.99.0 - After going live: a rule's real trades judged, and its protections

**Release date:** 2026-11-22

Once a signal rule goes live, Edge Watch judged WATA's real trades only against a replay of the signals WATA received, which holds TradingView's signals, or none since TradingView was dropped: the edge guard had nothing to judge the rule's real trades against, and an old TradingView replay would have judged them against another strategy. And nothing said, before or after going live, which of WATA's protections were on: the account guard, the day's breakers and the edge guard are off unless set, and at 21.82 € with one safety turbo, an order buys a turbo of 10.91 € at most while the rule's range goes to 15 €.

- **A live rule's real trades in Edge Watch**: the positions opened from its own signals, judged against the rule's own reference run (a run made from the rule, set as its reference), from the latest of the day after the reference's last day, the last change of what it runs and the moment it went live; their test starts again at each resume. The rule's verdict is then its real trades'; its paper trades are judged beside them, and its readiness still reads them. Each real trade is judged once: a live rule's by its own reference, the others by the live reference.
- **The edge guard on them**: a broken verdict on a live rule's real trades, with 20 real trades or more, a reference not too thin, with an edge over random entries and made under the live settings, pauses new entries (`risk_management.pause_when_edge_broken`, off unless switched on), said on Telegram and in the audit trail with the rule's name. Health reads every real track, and warns when the guard is on and a live rule has no reference of its own.
- **Protections** (the rule page's section, and the go-live dialog beside "Is it ready?"): the signal source as the web server runs, Saxo's login and session level, whether entries are paused and by whom, what the account buys, the day's limits, the day's breakers, the account guard, the edge guard on this rule, the window around US releases and its calendar, Telegram; each leading to where it is set (in a new tab from the dialog). None of them holds the switch back.
- **What the account buys**: the entries of the backtest linked to the rule, or of its days on paper, sized again at the account's value under the live settings by the backtests' own sizing (held to the trader's by the parity tests): the dearest turbo an order buys, how many of those entries it buys, how many without the safety turbo, and the value that buys them all.

**On the live path:** nothing. The admin alone changes (admin1). No file of a backtest's `_CODE` changed: no run turns stale (the code digest stays `0d6d1cdd41e3cc92`).

**Verification status:** the Python suite (4,639 passed, 1 skipped, the live infrastructure's file left out as on this Mac), the interface's 1,634 tests, its lint, types and build; the release manifest names admin1 alone against v0.98.0's tree, and the code digest stays `0d6d1cdd41e3cc92`. The new SQL (`rule_closed_results_since`, and `closed_results_since` leaving rules out) run on a PostgreSQL 16 (pgserver), with and without the engine's tables. On the development admin, at 1,440 and 375 px, light and dark, with an account of 21.82 € (`FAKE_BALANCE`): a live rule's Protections (8 of its 9 paper entries bought, an account of 22.66 € buying them all, its signal source still TradingView's), its real trades in Edge Watch beside its paper trades, the rules list's line, and the go-live dialog's protections opening the Configuration page's rows in a new tab. Found and fixed there: the window around US releases, switched off, led to a row the page does not show (now to its block's heading, as for the risk_management rule when it is absent); a figure's label was cut on a phone; a few sentences. Found and fixed in review: a live rule whose reference was not finished had its trades left out of the live trades' and judged nowhere (now judged and said not watched); the old live track's day started at pytz's LMT offset. Not seen on the server: no rule is live yet.

## v0.98.0 - A rule live: its real trades beside its paper days and its backtest

**Release date:** 2026-11-22

Once a signal rule goes live, nothing set what WATA really did beside what its paper days and its backtest said of the same days: its paper days stopped at go-live, its backtest was a configuration of its own, and the gap between them had no causes. Rule `f13986be5e9b` (Kernel VWAP resume guards, R60 on Capital.com's US100) is about to go live on an account of 21.82 €, its backtest configuration `2bb6f8514b16` at 100 € and its paper days at 1,000 €. Now each rule's days are set side by side, and the gap is said by its causes:

- **Four tracks a day** (the rule page's "Live, paper and backtest", a page per day `/ta/signals/<id>/live/<day>`): the backtest configuration linked to the rule, that configuration's calibrated run, the rule's paper day and its real trades. A configuration is linked only when its runs play the rule's strategy: the same script source and libraries (by their sha256, so a copy of a script under another name counts), chart, alerts and history, inputs said key by key.
- **One key whatever the path**: a signal is known by its bar's open and its alert's title, which the engine, a Pine replay and a paper run all keep; a trade by its entry signal. A signal the engine raised at another bar is paired within the rule's tolerance and said so; one the backtest alerted on and the engine never raised says why when it is known (the engine started after the bar).
- **A bridge that adds up**: the day's trade results summed, in points of the turbo, from the backtest to paper (not raised by the engine, raised by the engine only, traded on one side only, another bar, the same signal filled otherwise) and from paper to live (not traded live, traded live only, another turbo, and on the same turbo the entry price, the exit's moment against the price the live sale was decided on, and its fill). Each trade lands in one place; the compounded results are said beside it.
- **Paper days go on while a rule is live**, each day it is live from the account's value that morning (the last daily report before it), so that paper makes the refusals for funds WATA makes; caught up from the day it went live and kept while it is. Its report goes on, from the backtests' own 1,000 €.
- **The calibrated run**: each evening, once the market is closed and after the nightly runs, the linked configuration's newest run made again over its own days with what live measured: the signal's delay from the bar's close to the purchase (from ten live entries), fills drawn from WATA's own orders, the account WATA holds. The page says how much of the gap between the backtest and live it closes, what each evening measured, and "Make a run with them" opens the New backtest form with those values. A calibrated run belongs to its template's configuration, is never made again by a remake and is not judged by the bar.
- **Claude reads it**: the MCP tool `rule_live_check` (summary, a day, the calibration), also given to the AI agent; the daily debrief is given each live rule's day and says where the gap went.

**On the live path:** nothing. The admin alone changes (admin1). No file of a backtest's `_CODE` changed: no run turns stale (the code digest stays `0d6d1cdd41e3cc92`).

**Verification status:** the Python suite (4,615 passed, 1 skipped, the live infrastructure's file left out as on this Mac), the interface's 1,623 tests, its lint, types and build; the release manifest names admin1 alone against v0.97.0's tree, and the code digest stays `0d6d1cdd41e3cc92`. The new SQL (`balance_before`, `engine_starts`) run on a PostgreSQL 16 (pgserver). On the development admin, at 1,440 and 375 px, light and dark: a live rule's paper days made from the account's value, a backtest made from the rule and linked from its page, the four tracks, the bridge, the days, a day's page with each track's trades drawn, and the calibrated run made and marked on its run page. Found and fixed there: a rule made after the last finished day answered "The period ends before it starts"; the bridge's bars vanished on a phone. Not seen on the server: no rule has been live since TradingView was dropped.

## v0.97.0 - Keep the loop going: the research queue, the autopilot, the brief

**Release date:** 2026-11-19

Each research task started blank: the journal was never put before it, its next steps were never read again, and a routine repeated the same goal. Now the research works through a queue of its own hypotheses, each task told what was tried before it:

- **The research queue** (`src/admin/research_queue.py`, AI agent › Research queue): the operator's hypotheses first, in their order, then those research tasks left (`task_done`'s new `next_hypotheses`, three a task, twenty waiting at most), a family tried long with nothing that held on later days last. File, move, take a task's as yours, drop with an Undo, put back; "Add to the research queue" on what a run's autopsy found held.
- **The research autopilot**, a routine made from its template: each trading day once the market is closed, it takes the next hypothesis and works it as an experiment; with the queue empty, a look that runs nothing fills it. A task refused puts its hypothesis back; each task's end settles the hypothesis with the experiment it made and files what it left; what a restart left is settled at the next look.
- **The research brief** (`src/admin/research_brief.py`): a research task's first request is told its family's record, its latest experiments and how they held, the forward checks and the challenger board, what its routine's task before it concluded, the queue's next and the lock box. Never in the system prompt.
- **A skeptic's review** (`src/admin/agent_skeptic.py`, `admin.ai_agent.skeptic_review`, off unless switched on, with `skeptic_model`, `skeptic_effort`, `skeptic_max_usd`): each kept conclusion read again by a conversation that only reads (every write refused but its verdict and a chart) and starts no backtest; its verdict on the candidate is written beside the experiment (a `reviewed` event of the journal), on Experiments, in `exp_get` and in the brief.
- **Against live** (`src/admin/challengers.py`, Experiments › Against live, a forward check's page, MCP `exp_get`'s `challengers`): each kept conclusion's later days against the live configuration traded on paper on the same days, a sign test and a bootstrap interval of the daily difference, the live days kept with the check beyond the sixty days paper trading keeps them.
- The AI agent writes down the configurations it screens by eye (`exp_trials` among its tools, 40 of them).

**On the live path:** nothing. The admin alone changes (admin1). No file of a backtest's `_CODE` changed, so no run turns stale.

**Before going back to v0.96.0 or earlier:** remove the four `admin.ai_agent.skeptic_*` keys from config.json, if they were added: an older admin refuses keys it does not know.

**Verification status:** the Python suite (4,569 passed, 24 skipped), the interface's 1,611 tests, its lint, types and build; the release manifest names admin1 alone. On the development admin (FAKE_AI=1), at 1,440 and 375 px, light and dark: the queue seeded, the autopilot made from its template and run, its task taking the first hypothesis with the brief in its first request, keeping a run, its forward check started, the hypothesis settled with its experiment and the task's two next hypotheses filed; the skeptic's review of that conclusion set and shown on Experiments; the Against live tab. Found and fixed there: a kept conclusion whose candidate run was gone stopped every later review; an autopilot task was titled by its goal, not its hypothesis.

## v0.96.0 - Why it wins or loses: the trade autopsy, plateaus, and the day's caps

**Release date:** 2026-11-19

The agent's research changed scripts and settings for the losses of a day or two, and kept values whose neighbours lost (in_23 20: +112 %; 22: +0.8 %). Three readings of a run, for the AI agent and the operator alike:

- **The trade autopsy** (`src/admin/trade_autopsy.py`): what separated a run's winners from its losers, using only what was known at entry (minutes after the US open, weekday, direction, its number in the day, the day's result before it, the previous trade's result once closed, the turbo's spread, price and distance to its barrier, the index's moves over 5, 15 and 60 minutes and its volatility, its place in the session's range, the gap, the US open's first half hour, a release day), the index read up to the moment the signal was raised. Each cut is chosen on the first 60 % of the tested days and tested on the later ones, with a bootstrap of whole days and a false discovery rate of 10 %: what holds is said as a hypothesis. The exits are read beside it, in-sample. The run page's "Winners and losers", MCP part `autopsy`.
- **Plateaus instead of peaks** (`src/admin/sweep_plateau.py`): a sweep's best stands on a knife edge when its neighbours keep less than half of it; the robust pick is the best among its neighbours; a walk-forward chosen on plateaus is set beside the sweep's own. A new check of the bar, `plateau`, for sweeps (Python and the pages, held together by the shared fixture); a best that lost leaves it open, with nothing gained to keep.
- **The day's caps** (`src/admin/day_tail.py`): "Make it again without the day's caps" (MCP `backtest_derive` kind `caps_off`) makes the run's twin with no target, no levels, no breakers, no cooldown; beside it, each against its random entries, what the caps add. The twin's days are drawn whole and replayed under the run's caps, 10,000 times: how often a day ends at -5, -10 or -25 % or worse, with each trade's best point first and on its results alone. The run page's "The day's caps", MCP part `decomposition`.
- The AI agent is told when to read them: the autopsy before changing a script for its losses, the plateau and the twin before keeping anything.

**On the live path:** nothing. The admin alone changes (admin1). No file of a backtest's `_CODE` changed, so no run turns stale.

**Verification status:** the Python suite (4,518 passed, 24 skipped), the interface's 1,601 tests, its lint, types and build; the release manifest names admin1 alone. On the development admin, at 1,440 and 375 px, light and dark: a run's "Winners and losers" (too few to test on its 14 trades, the exits read beside), "The day's caps" (its twin made from the button, the 2×2, the tail beside its own days), a sweep of nine combinations with its plateau check and sentences. Not seen on the server's runs yet: a held split needs 30 trades over 10 days.

## v0.95.0 - Did it hold? Kept conclusions judged on later days

**Release date:** 2026-11-19

The AI agent iterates a lot: by 19 Nov 2026 its journal held 28 experiments and about 490 trials, 225 on the kernel/VWAP rule and 251 on the day's targets, almost all on the same 22 recorded days. Its newest kept candidate made +112 % there; one input a step away made +0.8 %, and the idea came from two losing days inside the period it was tested on. Nothing ever looked at a kept conclusion again, and a single run carried no correction for the hundreds of tries before it.

- **Forward checks** (`src/admin/forward_checks.py`): an experiment concluded kept names its candidate run, and that run is judged each evening on the days after it, which no run of its family had seen. The candidate is asked again over those days (its settings, script and inputs as they were, no random entries), once the market is closed, after the nightly runs, while nothing else waits; its trades are judged by Edge Watch's model of the candidate: as expected, worth watching, broken, better than expected. Ten at once at most; each ends at its model's horizon, after 60 days, once broken, or when stopped. One Telegram line when a check turns worth watching or broken, and one at its end. Its start and its end are written in the journal.
- **The bar in Python** (`src/admin/run_verdict.py`), held to the pages' (`verdict.ts`) by one fixture both test suites read (`verdictParity.json`), with two checks more:
  - **Survives its family's trials**: a run of an experiment has its daily Sharpe ratio deflated by every trial its family had been tried with until it (`src/admin/run_research.py`); the best of two hundred tries looks good by chance.
  - **Holds without the days its idea came from**: an experiment names them (`motivated_by`), and every run of it is also judged without them.
- **Conclusions that say what they rest on**: `exp_new` takes the days an idea came from, criteria set before any run, and refuses a family spelt like an existing one (a family spelt anew counts its trials from nothing) unless asked for a new one; `exp_conclude` names the candidate it keeps, records how it stood against the bar and its own criteria, and starts its forward check. A conclusion is never refused for failing the bar: later days decide. `backtest_result` gives a run's verdict check by check, and its research figures.
- **The track record** (`src/admin/track_record.py`): how each family's and each maker's (the AI agent, an MCP token) kept conclusions held on later days, in `exp_new`'s and `exp_get`'s answers and on the page.
- **Backtests › Experiments** is an entry of the menu, in three tabs: the journal (each conclusion's candidate, how it stood, its forward check), the forward checks (each with its cone, its path and each evening's line, and a form to judge an older conclusion), and the track record. A forward check's run says so on its page and is not judged itself.
- The AI agent is told to name the days its idea came from and its criteria, and that later days judge what it keeps. The MCP's instructions say the two new checks of the bar (4,050 characters of 4,096).

**Many of the agent's earlier runs now fail the bar** in the Backtests list: about 250 trials on 22 days cannot pass the family's correction. That is what it is for.

**On the live path:** nothing. The admin alone changes (admin1): its forward checks, the journal it keeps, its routes, MCP tools, AI agent prompt and pages. No file of a backtest's `_CODE` changed, so no run turns stale.

**Verification status:**
- The whole Python suite, 4,488 passed and 24 skipped (as before: the live infrastructure's and the like), in an environment built from `requirements.txt`, Node 24 on the path and the runner built.
- The interface's 1,592 tests, lint, typecheck and build.
- The release manifest names admin1 alone (compared with v0.94.0's, the built runner on both sides).
- On the development admin (`FAKE_AI=1`, a made-up forward check over a seeded kept experiment), in the browser pane at 1,440 and 375 px, light and dark:
  - the trail Analysis › Backtests › Experiments and the three tabs;
  - a check's page with its cone and path;
  - a check stopped, and one started from the form, its Telegram line printed.
- Not seen:
  - a forward run asked and settled on a real evening (tested against the real backtest service, with stand-in results);
  - the AI agent concluding kept through the real Claude API;
  - the server's own journal.

## v0.94.0 - The top bar summed up, backtests by configuration

**Release date:** 2026-11-19

Two reworks of the admin, released together: its shell (the top bar and the sidebar), and the Backtests page, which now lists configurations, each made again each evening once asked.

The top bar held up to nine things (three state chips, the live pill, a Live/Polling dot, ⌘K, the bell, the theme's button, the services' badge) and ran about 65 px past a phone's screen; the sidebar was 26 entries in a row, the look of the interface on the Configuration page alone. On ioiti-ui 0.23.0:

- **One control for the states not to miss** (ioiti-ui's `StateSummary`, its rows `components/stateItems.ts`): Saxo's login, the services, a release waiting or applying, a restart needed, and whether the page is told of changes live or polls. The gravest shows in its words and tone ("Saxo: authorise", "+1"), a dot while all is well; opened, each state leads where it is dealt with, the quiet ones after. The chips, the Live/Polling dot and the Services badge are gone into it.
- **The Operator menu** (ioiti-ui's `UserMenu`) at the end of the top bar: "Read only" or "Settings locked" under its name when the configuration says so, the theme, the accent and the material (the Configuration page's Look panel and the top bar's theme button are gone), the keyboard shortcuts, and signing out (no longer at the sidebar's foot). The price chart is made again in an accent chosen while it is on screen.
- **The sidebar in sections that fold** (Analysis, Data, Technical Analysis, Operations; Trading stays open), each reader's choice kept, the section of the page shown always open; folded to its icons, it stays so (`wata.sidebar.collapsed`).
- **Pages under their entry**: System › Disk, Logs, Audit trail; Backtests › Paper trading (an entry of its own now); Indicators › LuxAlgo Library; Signal rules › Engine monitor; the AI agent one entry at the sidebar's foot, its Memory, Artefacts and Routines under it. The trail goes through the entry ("Operations › System › Logs", "AI agent › Memory").
- **Badges on the entries** (`components/menuBadges.ts`): the positions open, entries paused, sales Saxo refuses, a service of the page not well (Providers, Watchlist, Engine monitor, Disk, Edge Watch on Performance), Saxo's login, a release or a restart on the System, a restart the Configuration names, the AI agent's questions waiting, its pause or its requests under way. A section folded, an entry closed or the rail say them by a dot in the gravest tone. The agent's state lists the research tasks waiting for an answer (`asking`).
- The ⌘K and bell buttons take the top bar's own button look (they had colours of their own).

And the backtests:

- **Backtests by configuration**:
  - /backtests opens on its configurations: every run of the same strategy and settings, whatever its days (`src/admin/backtest_configurations.py`). Each row shows its latest result and verdict and opens on its runs. "Every run" (`?view=runs`) is the table as it was.
  - A configuration's page shows its latest result, verdict and curve; what each evening's run found; what it runs and what differs from WATA's settings now; every run of it; and the configurations of its strategy with other settings.
  - The starting capital counts: the four "(again)" runs of 16-19 Nov are two configurations, 1,000 € and 100 €.
  - "Run again with changes" names a run "(again)" once, and ⌘K lists the configurations.
- **Made again each evening**, once switched on from a configuration's page (`src/admin/backtest_nightly.py`):
  - After the close, its latest run is asked again with the same settings, script and inputs, its days stretched to the day just over: 365 at most, then its first day moves on.
  - The signals WATA received, or a rule's, are read again for the new days.
  - The nightly run before is let go once the new one is done, unless it is a favourite, a reference, stressed or checked, or carries the AI agent's verdict. Runs asked by hand are never let go.
  - A line on Telegram when asked. "Bring it up to date" asks it at once.
  - A replaced run's old address leads to its configuration.
- **A run may cover 365 days**: `admin.backtests_max_period_days` defaults to 365 (92 before), paper reports included. A config.json that says 92 keeps 92 until it is changed on the Configuration page.
- **A run made from a run made again is no remake of its own** (`_derived`): a stress, a model check or a combination of a remade run, once done, said the original was made again by it and took its references.

**On the live path:** nothing. The admin alone changes (admin1): its interface, one field of the AI agent's state, and the backtests' configurations and nightly runs (`src/admin`, `admin_ui`). No file of a backtest's `_CODE` changed, so no run turns stale.

**Verification status:** on the two together (the shell rebased on the backtests' commits): the admin interface's 1,554 tests, lint, typecheck and build, on ioiti-ui 0.23.0 (its own 948 tests and release checks, CI and "Verify a release" green on GitHub); the whole Python suite, 4,349 passed and 29 skipped (the Pine runner's, Node 24 not on the PATH), in an environment built from `requirements.txt`. The backtests' commits alone, with the runner: 4,376 passed, 2 skipped.
- The shell, looked at on the fake admin in the browser pane: at 1,024 px (the trail has 288 px, 105 before the summary's words moved to 1,280 px), at 375 px (the top bar fits, its last button 16 px from the edge), the phone's drawer, the rail kept across a reload with its badges as dots, both themes, and an accent chosen with a price chart on screen (its canvases made again).
- The backtests, at 1,024 and 375 px: a run grouped into its configuration; "Bring it up to date" asking 13 to 18 Nov and adding its line to the history; the nightly switched on. Not seen: the after-close tick on a real evening (tests only), and the grouping of the server's real runs.

## v0.93.1 - The research journal, read whole

**Release date:** 2026-11-19

CI failed on v0.93.0 once, on Python 3.12 alone: `test_writes_from_several_threads_are_whole_lines` counted 159 trials of 160.

- **The experiment journal is read under the lock its writes take** (`ExperimentJournal._events`, `src/research/experiments.py`). It was read without it: a line another thread was appending could be read in part, the read then failed, and that thread's run was never recorded. A last line without its end, another process's (the lab and the admin write the same journal) still being written, is left for the next read.

**On the live path:** nothing. The admin (its MCP endpoint and AI agent) and the lab write the journal: admin1 is recreated. No backtest's code digest holds the file.

**Verification status:** the journal's, the lab's, the MCP endpoint's and the code digest's tests, 123 passed; the failing test passed 60 times of 60 on the Mac before the fix (it fails only when a read meets a write).

## v0.93.0 - The Disk page's cleanup, as it really is

**Release date:** 2026-11-19

On 2026-11-19 the Disk page's "Clean up" removed one release folder and said "0 B given back by Docker", while it had offered six releases and up to 1.6 GB. Read on the server, four causes:

- **The server's own nightly prune deleted WATA's images.** `/etc/cron.d/docker-image-prune`, which no package and no WATA script made (16 Apr 2026), runs `docker image prune -af --filter "until=24h"` at 00:43 UTC: every image no container ran was gone the next night, the rollback images of 0.84.0, 0.87.0 and 0.88.0 included, and an installed image whose apply waited more than a day would have been too. Changed on the server (the operator's go-ahead): it now leaves the images labelled `wata.content`, every image `docker_build.sh` makes, to watadeploy; the old line is in `/root/docker-image-prune.cron.bak-20261119`. Nothing of the repository installs it.
- **What Docker gave back was not read.** On Docker 29 `docker builder prune` is buildx's, whose words end `Total: 1.527GB`; watadeploy read only `Total reclaimed space:`. Both are read now, and the page says a figure Docker did not give as not said, never as 0 B.
- **The build cache kept for two weeks what no image held.** Without `--all` Docker never prunes what an image shares, so the age only ever decided the layers of images removed, the build contexts and node's image: a day now (`until=24h`). Python and the libraries stay in the images, and a build stays as fast.
- **The page's list of releases was its own guess.** watadeploy also keeps the releases the last five applies moved from (for a rollback) and the one Traefik, PostgreSQL and RabbitMQ were made from (0.59.1). Its status now says which releases it would remove and why it keeps the others (`kept`, `prunable`, refreshed after each cleanup: the page still offered 0.82.0 once removed), the page offers exactly those and says what stays ("Kept: … (in use); 0.59.1 (holds the compose files traefik, postgres and rabbitmq were made from); …"). A release kept for a rollback whose image is gone is no longer kept: a rollback recreates a container on the image, with the newest release's files.

And the Disk page counted 4 GB twice: with the containerd image store, `docker system df`'s build cache (5.5 GB) includes the layers it shares with the images, which the images count already. The hourly sample now takes the build cache as what no image holds (`docker buildx du`, 1.5 GB), the total beside it; on disk Docker held 8.6 GB, not 10.1.

**On the live path:** nothing. watadeploy and the disk sampler run on the host (the install brings them); the admin's Disk page changes (admin1).

**Verification status:** the whole Python suite, 4,253 passed and 51 skipped (the Pine runner's among them, Node 24 not on the PATH), in an environment built from `requirements.txt`; the admin interface's 1,511 tests, lint and typecheck. The sampler's new measure was run read-only on the server (1.527 GB of build cache no image holds, 4.017 GB shared, 5.544 GB in all). buildx's prune words are read from its source (`Total:\t%s`), not yet from a prune on the server: the install's cleanup is the first.

## v0.92.1 - The open Dependabot alerts

**Release date:** 2026-11-18

GitHub reported two alerts on main: one moderate and one high.

- **`opentelemetry-api` 1.45.1 → 1.45.2** (moderate, GHSA-mf5v-w3w3-f6cg): parsing a crafted `traceparent` header took quadratic time, a denial of service. The package comes in through `anthropic` and `mcp`, which only the admin uses. `requirements.txt` installed into an empty environment still gives exactly `requirements.txt` (`tests/requirements_lock.py`), and `pip check` finds nothing broken.
- **`picomatch` 4.0.7** (high, GHSA-fc5q-39xc-vjpf: a ReDoS on repeated extglobs, for the admin interface's build tools, vite and vitest): GitHub withdrew the advisory on 2026-11-18, and 4.0.7 is picomatch's newest version. There is nothing to update to, and GitHub closes the alert of a withdrawn advisory on its own.
- Every other pinned dependency was checked against GitHub's advisories and OSV: none is affected.

**On the live path:** only the admin's libraries change: admin1 is recreated. Nothing of the trading services changes.

**Verification status:** the whole Python suite, 4,248 passed and 29 skipped (the Pine runner's, Node 24 not on the PATH), in an environment built from `requirements.txt` alone.

## v0.92.0 - Every Capital.com quote kept, a file a day

**Release date:** 2026-11-18

The TA engine is now WATA's only source of signals, and a range-bar rule sees a breakout only once the 10-second row of Capital.com prices it happened in is over: about 6.5 s from the breakout to the signal. On 4–17 Nov 2026 that cost the shadow rule's 110 entries nothing measurable (−0.17 ± 0.27 points each); a rule that only trades breakouts would have paid about 1.7 points an entry, 3.2 at the US open. Every quote was published to the charts, but only the 10-second rows were kept: when inside a row the price really broke could not be known. Now every quote is kept.

- **A file per instrument and day of UTC**, `var/lib/price_history/capital/quotes/<label>/<YYYY-MM-DD>.csv.gz`, gzip CSV.
  - Lines are `rx_ms,t_ms,bid,ask`:
    - when the feed received the quote, on its own clock (the time the 10-second rows are bucketed by);
    - Capital.com's time of it, empty when it gave none;
    - bid and ask as received.
  - A market's close is a line without a price: the bars take it as one.
  - About 356,000 quotes a full day of US100 (8.5 a second at its busiest), 3 to 5 MB a day compressed.
  - Beside `capital/bars`, so no backtest, replay or day file reads them and no run turns stale.
- **Nothing of it can delay or risk the bars.**
  - The stream's callback only keeps the line in memory (8 MB at most, past which the newest are dropped and counted), after the chart has the quote.
  - A task of its own writes every minute, one file operation at a time on a thread of its own, never cut off.
  - A write that fails is cut back and its lines wait; a feed stopped while writing finds its file put right at its next start.
  - A day over by ten minutes becomes one deterministic file.
  - A second feed finds the files locked and writes none.
- **Two settings**, in the feed's dialog and on the Configuration page:
  - `trade.config.capital_feed.quote_files` ("Every quote, a file a day"), on unless false;
  - `quote_files_retention_days` ("Keep the quote files"), 0 keeps every day.
- **The feed's page** says how many quotes were written today and what was lost if anything, and lists each label's days of quotes with the day being written.
- `lab/sync.sh` pulls the quote files too.
- The Disk page's collector measures `capital/bars` and `capital/quotes` apart. Their bytes stay inside Capital.com's kind, whose projection follows the day files' retention: right while both retentions are 0. A kind of their own waits for a release that recreates every container anyway (`src/disk/kinds.py`).

**On the live path:** capital_feed1 changes (the recorder, its settings, the new module), and so do ta_engine1 and admin1, which read the feed's settings. The deploy holds all three until the market's close, with the containers already waiting. Nothing of the trader, the position monitor, the web server or the scheduler changes. No backtest's code digest changes.

**Verification status:**
- Python: 29 new tests, among them:
  - every way a file can be cut off, repaired, finished and pruned;
  - a write that fails and its lines written once later;
  - a second feed locked out;
  - the bars written while a quote write hangs, and before the quotes at a stop;
  - the settings, the catalog, the admin's listing.
  The whole suite: 4,248 passed, 29 skipped (the Pine runner's, Node 24 not on the PATH).
- The interface: lint, types, 1,509 tests, the build.
- The release manifest, before and after: only capital_feed1, ta_engine1 and admin1 change.
- Not run against Capital.com, nor on the server yet.

## v0.91.0 - What Saxo answers of the turbos, asked without trading

**Release date:** 2026-11-18

Is there a faster way to a real position at Saxo? Saxo's developer portal has no new trading API in 2025–2026 and no field for an order's priority, routing or speed, and WATA's own record (19 Aug–18 Nov 2026) shows Saxo answering an order in 0.26 s at the median and dating its fill within 0.05 s of that answer. What cost was elsewhere: two market sales Saxo kept working for 31 and 58 s, and entries paid 0.59 % above the ask they were sized on (median of 18, 9.0 % at most), because WATA reads only InfoPrices, which Saxo calls "not tradable" and which changed about every 30 s. Two things only Saxo can say decide what to do about either; this release asks them.

- **`wataprices tradable`** (`src/price_recorder/tradable_probe.py`), run on the server in a container of the price recorder's, on the newest image:
  - the session's level (TradeLevel, DataLevel), never changed;
  - the round trip of ten small requests to Saxo's gateway, and the HTTP version they took;
  - for each turbo, Saxo's details of it: the order types it takes and the durations of each, so whether a market order may be `ImmediateOrCancel` or `FillOrKill`, a limit `ImmediateOrCancel`, and whether a `Switch` (sell one, buy another, in one order) exists for it;
  - for `--minutes` (10 by default, 30 at most), its InfoPrice, asked as the watchlist manager asks it, beside its tradable price (`/trade/v1/prices`), on a WebSocket of its own: how often each changes, how far apart the two asks stand, and how many seconds the InfoPrice trails the tradable price.
  - By default the two turbos of each direction the trader would buy first (the lowest bids of its price band, by its own search); `--uic` names others. Every message goes to `var/lib/price_export/tradable-<moment>.jsonl.gz`.
- **Nothing is ordered.** Every request to Saxo's gateway goes through a list of what the probe may ask (`ALLOWED`): an order of any kind, its precheck or a change of the session's level is refused before it leaves. The probe shares the services' Saxo session (one more WebSocket, a few subscriptions, removed one by one at the end, a run cut short included, and a dozen requests).

**On the live path:** nothing changes. The probe is in no service's code, and runs in a container of its own: a release installed with `-e apply=none` is enough to run it, and recreates no container.

**Verification status:**
- Python: 24 new tests (the list of what may be asked, the figures on made-up prices, the turbos the trader would buy first, a whole run against a WebSocket server of the Mac and a fake gateway, a run cut short, Saxo resetting the subscriptions, a note that would name the account's key), and the whole suite: 4,219 passed, 29 skipped (the Pine runner's, Node 24 not on the PATH). The release manifest puts the probe in no container's code.
- Not run against Saxo: the field groups of the details and the tradable price's refresh rate are Saxo's to accept (the probe asks again without the former, and at 1000 ms for the latter, and says so).

## v0.90.0 - The admin on ioiti-ui 0.22.0: text read at 14 px

**Release date:** 2026-11-18

The admin's design system goes from ioiti-ui 0.21.0 to 0.22.0, which sets its text by role and makes its components agree with each other.

- **What is read or acted on is 14 px** where it was 12 px or less: the options of a select, a data table's rows, filters and columns, toasts, tabs, the live pill, the AI agent's answer and steps, the sidebar's sub-entries, a radio's or a switch's label. A small button is 14 px; an extra-small one, inline in a row, stays 12 px. Nothing is under 11 px (a count, a chart's tick, a key).
- **What is typed in a field is 16 px on a phone**, 14 px from 640 px: a phone no longer zooms the page in when a field takes the focus.
- **One recipe per role**: what floats beside its button (menus, lists of options, popovers, the notifications), tooltips, dialogs and toasts share one radius, border, shadow and scrim. Colours are the design's tokens everywhere (one grey for a caption, danger's red in every component), and a disabled control is at 50 % in every component.
- **Numbers carry a true minus** (−0.48 R where -0.48 R was written), as amounts and percentages already did. The CSV exports keep their raw values.
- **What floats is no longer cut by what holds it**: a split button's menu and a data table's list of columns are drawn over the page, following it as it scrolls. The list of columns closes on Escape or a click elsewhere.
- **A long attachment's name** (over 24 characters) is cut in its middle on the AI agent's chips, its extension kept, the whole name in a hint and read by screen readers.
- What is selected takes the accent's tint; Firefox draws thin scrollbars in the design's colours.
- **The Disk page's horizon tabs ("1 month" … "1 year") are held to their panel.** At 14 px the four no longer fit a phone's width: they ran past the card, where they could not be reached; they now scroll sideways inside it. The chosen tab still starts half hidden there, since ioiti-ui's tabs do not scroll to it.

**On the live path:** only the admin's container changes. Nothing of the trader, the position monitor, the web server or the TA engine changes.

**Verification status:**
- The interface: lint, types, 1,506 tests, the build. Four tests follow the package: two sentences now carry a true minus, and two chips with a long label hold it twice (for screen readers and as its hint).
- In the fake admin, built: the dashboard, positions and backtests at 800 px. At 375 px, fourteen pages were measured for anything wider than the phone; only the Disk page's tabs were, and they are fixed. The top bar was already wider than a phone before (by 65 px), and the live pill's 14 px text adds a few pixels.
- Python: no code changed; CI runs the suite.

## v0.89.0 - The server's disk: what WATA takes of it, alarms, a projection and cleanups

**Release date:** 2026-11-17

The server has one disk of 96 GB for everything (13 GB used on 2026-11-17: Docker's images and build cache 8.4 GB, PostgreSQL 0.9 GB, the recorder's bars growing by about 35 MB a trading day and never removed). Nothing said how full it was, or would be.

- **An hourly sample of the disk** (`watadisk`, `src/disk/collect.py`), by a systemd timer the install script makes (`watadisk.timer`, at the lowest priority of processor and disk), on the server's own python3. It measures the filesystems, WATA's folders (by the blocks their files take), each release's folder, the system's logs, Docker's images, build cache and containers (`docker system df`), the dumps, the day files, and PostgreSQL's tables with their monthly partitions (`docker exec postgres psql`, reads alone). A source that fails is said and the rest measured. 14 days are kept in `var/lib/disk`, which the admin mounts read-only. `watadisk now` takes one, `watadisk show` says the newest.
- **Operations › Disk** (`/system/disk`):
  - The disk now: free space against the two levels, its pace a day, the days to the critical level.
  - What takes it, kind by kind under its family (Saxo's, Capital.com's and Dukascopy's prices, backtest runs, the Pine answers kept, the database's tables and own files, dumps, logs, releases, Docker, the admin, System): size, share, pace a day, change over 7 days, and the retention that bounds it, linked to where it is set.
  - The last 14 days: the free space at each sample, and what each group took each day.
  - Where it goes: the free space and each kind in 1, 3, 6 and 12 months under the retentions as set and under those tried in the form (only computed with, never saved). Monthly partitions are dropped as the recorder drops them, days kept as files settle at their size per day, a cache or the logs stay under their cap, the Sunday dumps grow with the bars they hold.
  - In detail: the tables and their partitions, the logs per service, the release folders, the dumps, Docker.
- **Alarms**, from three settings of `reporting` (Configuration › Report): low under `disk_warning_free_percent` (15 %), critical under `disk_critical_free_percent` (5 %), and a warning when the pace of the samples reaches the critical level within `disk_warning_days_left` days (14; 0 for none). They are the health's "Disk space" entry (critical is down; no sample for 3 h a warning), with its toast, one Telegram message when a level comes and one when it goes, and the scheduler's line at 09:00 each day while the disk is not fine.
- **Two retentions added**, both 0 (everything) unless set:
  - Dukascopy's days kept on the disk ("Days kept" in Dukascopy's settings, `retain_days` of `_fetch/keep.json`): every instrument's days older than it go, their bars and the hours fetched for them, once the market is closed and no download runs; never fewer than the days kept up to date, which would be fetched again.
  - Capital.com's day files (`trade.config.capital_feed.day_files_retention_days`, "Keep the day files" in its settings): the older files go at the feed's daily upkeep and are not written again.
- **Giving space back**:
  - `watadeploy prune`, run at each install, also removes the images no tag names any more and Docker's build cache unused for two weeks (`docker builder prune --filter until=336h`: what the releases kept were built with is used again at each build, and stays). Never `--all`, never a volume, never while an apply runs; what Docker gave back is in the deploy's status, and said once on Telegram.
  - The Disk page's "Give space back" asks for that cleanup (a request watadeploy carries out, which names nothing but itself; audited, one at a time), empties the Pine answers kept (not while a backtest or a study runs), and removes the former backtester's leftovers, each after a slide, with what it would give back.
- **The Charts page mutes the scripts' alerts**: "Mute alerts", kept per browser, stops the toasts Vela shows for each alert a script raises, and their bell. The signal engine is untouched.

**On the live path:** `ConfigurationManager` checks the three new levels, so every service's code changes: the next deploy recreates every container, the trading path and the recorders at the close. The scheduler gets the morning line, the Capital.com feed the day files' retention, the admin its new mount (`var/lib/disk`, read-only). Nothing a trade, an exit or a signal goes through changes. The timer and `watadisk` exist once the release is installed, which takes a first sample. No backtest's code digest changes.

**Verification status:**
- Python: the whole suite, 4,195 passed, 29 skipped (Node 24 not on the PATH: the real Pine runner's tests were skipped; nothing of it changed).
- The interface: lint, types, 1,506 tests, the build.
- The collector on a made-up tree on the Mac (without Docker or PostgreSQL: those said as not measured).
- In the fake admin, built, over 14 days of made-up samples: the Disk page, a projection with Saxo's prices kept 2 months, the health's entry linked to the page, and the server's cleanup asked, waited for and said done by a made-up watadeploy.
- Not seen: the collector, `docker builder prune` and `docker image prune` on the server (Docker 29), the server's figures on the page.

## v0.88.0 - A run's settings applied to WATA, and the palettes on ioiti-ui's newer search

**Release date:** 2026-11-16

- **"Apply to WATA" on a run's page.** A finished run of one combination (not a sweep, not a day on paper) lists every setting it traded with that differs from config.json now, before and after. Each row says whether the run changed it or it was WATA's own on the day the run was asked and has changed since. Every row that can be applied is ticked, and each can be unticked.
  - **What is not one key:** the window around US releases (the `macro_news` rule added with the run's minutes and releases, or removed), its releases (one list) and the trading timezone (the key removed) are handled. A rule a setting is kept in is added.
  - **What cannot be applied:** a value outside the catalog's bounds (a run may stop entries at 24 h, config.json at 23 h), or a section config.json does not have, is shown with the reason. The capital, the fills and the commissions are a backtest's alone: said, never applied.
  - **The review and the save** are the Configuration page's own: the services' validator, each key changed, its warnings and the services it restarts, a slide to save. The save is refused once the file moved on, the file of before kept, journaled "saved from the backtest '…'" and audited (Telegram too) with each setting from the live value to the run's. The page then offers the restart, as the Configuration page does.
  - Routes `GET /api/backtests/{id}/to-live`, `POST …/to-live/preview`, `POST …/to-live/apply` (`src/admin/run_to_live.py`, outside the backtests' code digest: no run turns stale). The difference is shown with config editing off; saving needs `admin.config_edit_enabled`.
- **⌘K uses ioiti-ui 0.19's palette.**
  - With nothing typed it lists each kind as a list of its own (backtest runs, signal rules, scripts, assets, the AI agent's conversations and memory), searched alone. Typing still searches everything at once.
  - The five entries chosen last come first, kept in this browser until the operator signs out.
  - It says "Searching…" while a list is still being read rather than "No results", and offers to try again when one could not be read.
  - Its key is drawn as each computer writes it (⌘ K or Ctrl K).
- **The AI agent's paperclip attaches several things in one opening**: each is ticked once attached, chosen again it is taken back, and a line under the list says how many more may be.
  - LuxAlgo's Library is a list of its own, searched by LuxAlgo only for what is typed in it: a search for a run's name no longer costs a call to LuxAlgo.
  - Its entries chosen last come first too.

**On the live path:** nothing of the trader, the position monitor, the web server or the TA engine changes; only the admin's container. A setting applied from a run reaches the services as any save of the Configuration page does: at their next start.

**Verification status:**
- The interface: lint, types, 1,488 tests, the build, `build:runner` and `build:checker`.
- Python: the whole suite with Node 24 (the real runner's tests run): 4,148 passed, 24 skipped.
- In the fake admin, built:
  - ⌘K: its lists, one opened and searched alone, a search at the top.
  - The paperclip: two things attached in one opening, LuxAlgo's list searched (the fake LuxAlgo).
  - A run made from the form with two settings changed, after the stop-loss was changed live: the dialog told the two kinds apart; two applied, the stop-loss unticked. The card offered the restart, the journal said "saved from the backtest 'EMA cross on US100'", and the stop-loss alone still differed afterwards.
  - The dialog at phone width in the dark theme.
- Not seen: config.json of the server through the dialog.

## v0.87.0 - PineTS 0.13.1, Vela-pinets 0.3.4 and Vela 0.10.8

**Release date:** 2026-11-16

The three LuxAlgo packages of the Technical Analysis pages and the TA engine, a month after v0.26.3, still pinned exactly (`admin_ui/package.json`). PineTS 0.14.0 is left out: tagged on GitHub on 2026-11-13 but not on npm, it limits each run (100,000 bars, 500,000 calls of the script's functions and 64 MB, counted over the whole run), which a continued run would exhaust and 30 days of 10-second bars (about 259,000) already pass.

- **PineTS 0.13.1** (from 0.12.0) no longer leaves memory behind at each compile (its #468). The Kernel VWAP script loaded and unloaded 12 times in one runner: on 0.12.0 each load took longer (0.56 s to 1.93 s) and the process grew from 60 to 941 MB; on 0.13.1, 0.32 s and about 275 MB throughout. Every runner of WATA lives long (the TA engine's, a sweep's, the studies'), and a backtest that compiled its script at each engine day used to be killed for memory. Replays are 20 to 30 % faster (kernel-vwap on R6000 bars: 10.2 s to 7.4 s). Beside it, fixes towards TradingView: `request.security` gets the script's inputs, every built-in's parameters left out take their defaults rather than na, `alertcondition()` and `alert()` read their named `title`, `message` and `freq`, untitled `bgcolor`, `plotshape`… are keyed `#1`, `#2` rather than sharing one key, and Pine libraries (`import`/`export`) run natively (WATA still inlines them).
- **A variable read in its own declaration is refused**, as TradingView refuses it: `trend = close > st_dn ? 1 : close < st_up ? -1 : nz(trend[1], 0)` stops with `Undeclared identifier "trend"`, which 0.12.0 ran. Declared first (`trend = 0`, then `trend := …`), the script raises the same alerts: checked on the Kernel VWAP v1 script over three days and three bar kinds (18,610 alerts each). Of the server's 14 scripts, read on 2026-11-16, only "Kernel + Avg multi VWAP Context (v1, WATA)" has it, and no rule runs it; the lab's `v1_lean.pine` and `v1_wata_live.pine` and the TradingView repository's `kernel-multi-vwap.pine` and `kernel-multi-vwap-strategy.pine` have it too.
- **Vela-pinets 0.3.4** (from 0.2.17) carries PineTS 0.13.1 in the Charts page's worker, and names that worker's functions anew: the change that continues a chart's run with its new bars (`vite/velaContinuedRuns.ts`) is pinned to the new names, the logic unchanged. The formatter per time zone and the worker's file still find their code.
- **Vela 0.10.8** (from 0.8.5) reads bars of seconds itself (0.10.5), so the build no longer teaches it `timeframeToMs`, the time axis or the crosshair: the seconds Vela still writes as minutes are given by its public `formatters` (`chart/secondsFormatters.ts`, on every Vela chart of the pages), and only the data window is still patched (`vite/velaSeconds.ts`, two changes of five). Vela's kit is now a package of its own, `@luxalgo/vela-ui` (Apache-2.0, the same NOTICE as Vela's, no React), with the Zag.js machines it adds: Vela's chunk grows from 1.79 to 2.12 MB, loaded with the Technical Analysis pages alone.
- **A LuxAlgo indicator's check is made again on a new PineTS**: an entry of "Checked by WATA" keeps the PineTS it ran on (the runner's hello, which the check study now answers with), and one made on another is checked again when its source is next read or asked for (`runner_pinets` reads the built runner's version without running it).

**On the live path:** nothing of the trader, the position monitor or the web server changes. The TA engine's runner is rebuilt with PineTS 0.13.1 at the deploy: the one shadow rule ("Kernel VWAP resume guards") and the three that are off compile on it and raise the same alerts as on 0.12.0 on the check's made-up bars; there is no live rule. A new `runner.mjs` changes the backtests' code digest: every run reads "Older code" until made again ("Make them again" is the operator's), and the paper days are made again by themselves after the close, five a tick.

**Verification status:**
- The interface: lint, types, 1,469 tests, the build, `build:runner` (hello `0.13.1+zone-format`) and `build:checker`. The four build patches' tests run the installed packages: the continued runs against whole runs in Vela-pinets' patched worker, and Vela's own time functions with the pages' formatters.
- Python: the whole suite with Node 24, so the real runner's tests run (continued against whole runs, time zones, the studies): 4,127 passed, 24 skipped.
- Same signals: the 0.12.0 and 0.13.1 runners replayed the Kernel VWAP scripts on the three local Dukascopy days, on R6000, 1-minute and 30-second bars: the TradingView repository's `kernel-vwap.pine` and the lab's `v1_lean` (its `trend` declared first) the same on both, and `v1_wata_live` as it is on 0.12.0 the same as with `trend` declared first on 0.13.1; 37,212 alerts, every one the same.
- In the fake admin, built: the Charts page live on 10-second bars (seconds on the axis and the crosshair, a script drawn by Vela-pinets' worker and following the bars that close), a paper run's day, a script's Chart tab (a draft redrawn in place, "Take as picture") and a LuxAlgo indicator's preview, without a CSP error; light, dark and phone width.
- Not seen: the server's runners on the new PineTS, and a real chart of the operator's.

## v0.86.0 - Edge Watch: is a strategy broken, or just unlucky?

**Release date:** 2026-11-16

When the live trades lost, nothing said whether the strategy was broken or in a drawdown its backtest always allowed. The check there was (two days in a row outside the reference's daily 5 % to 95 %) could not work under a day target: a shadow rule's reference spanned +0.50 to +0.52 %, and all 11 of its paper days were "outside". A rule's readiness counted a week, which is time, not evidence.

- **Edge Watch** judges the live trades (since the live reference's last day) and each signal rule's paper trades (since its reference's) against their reference run:
  - the reference's days drawn again whole, 2,000 times: a cone of where the compounded result, the deepest fall and the longest losing streak stood after each number of trades, and how rare the trades' own are;
  - a sequential test (Page's CUSUM) between the reference's trades and what random entries made of the same days, its threshold set on the drawn paths (at most 5 % false alarms within the horizon, measured 4 to 5.6 %), and how many trades it takes to tell a dead edge;
  - a verdict: as expected, better than expected, worth watching, broken, too early, no edge over random entries, cannot be watched;
  - on the Performance page and on each rule's page (its cone drawn by ioiti-ui 0.21.0's `FanChart`), in the Signal rules list, health (`edge_watch` in place of `live_drift`), the bell, Telegram once per change, MCP `edge_watch` (and `rule_list`'s `edge_watch`) and the AI agent's go-live dossier.
- **The edge guard** (`risk_management.pause_when_edge_broken`, off unless true): a broken verdict on 20 real trades or more, with a reference of 30 trades and 20 days made under the live settings, pauses new entries as the operator's pause does, until resumed. The admin holds it; the trader only says who paused (`entries_paused_by_edge_guard`).
- **A rule's readiness** keeps its week in shadow, and replaces "no paper day outside the range" with its paper trades as its reference led to expect: 20 at least, not broken, not under 5 % of its paths.
- **The daily range is gone**: its Telegram line, its health entry and the "Outside" marks of paper days. The live days stay listed, real and on paper.
- **The admin interface moves to ioiti-ui 0.21.0** (from 0.7.0; 0.21.0 adds `FanChart` to 0.20.3): the look picker's choices and the palette in layers of their own, fields said wrong in every look, a new page in a frame of its own, ⌘K on a Mac and Ctrl K elsewhere.

**On the live path:** the trader's refusal names the edge guard (`src/trade/rules.py`); `src/database/postgres.py` gains the guard's pause, whose SQL was run on PostgreSQL 16 (pgserver): it pauses once, never relabels the operator's pause, and loses to a resume made after its judgement. The trading containers are recreated by this release for those two files and the configuration's check. No backtest turns stale: Edge Watch lives in `src/admin`.

**Verification status:**
- Python: the whole suite in an environment built from `requirements.txt`; the model's calibration checked on fresh made-up tracks (independent and day-target-shaped).
- The interface: lint, types, 1,468 tests, the build, on ioiti-ui 0.21.0; the panels seen in the fake admin (light and dark, desktop and phone).
- ioiti-ui 0.21.0: its own checks (lint, types, 923 tests, builds, `check:package`).
- Not seen: the server's references and trades.

## v0.85.0 - What execution cost each trade, and exits on the index that work on the server

**Release date:** 2026-11-12

What a real trade loses between its signal and its fills was not measured: nothing compared the price a sale was decided on with the price it got, nor split a trade's cost into its causes. And the exits judged on the index between Saxo's quotes (v0.76.0) never worked on the server.

- **The execution ledger.** For each closed trade, from what WATA already recorded and the turbo's recorded quotes:
  - its times: the signal's way to WATA, WATA's decision, Saxo's acceptance and fill, and a sale's attempts;
  - its costs, in points of its result:
    - the delay: the turbo's recorded ask when the purchase left, against when the signal was raised;
    - the entry slippage: the price paid above the ask the order was sized on, a quote up to 30 s old;
    - the exit slippage: the price sold at under the one the sale was decided on (Saxo's bid, or the index's estimate);
    - the spread, shown apart since it is already in the result.
  - The figures are given in all, by exit, by what an exit was decided on and by signal source.
  - Shown on the Orders page as "What execution cost" (`GET /api/execution`) and in the MCP's `data_execution` (`part` `ledger`, or `trades` trade by trade), so WATA's AI agent reads it too.
  - In the admin alone (`src/admin/execution_ledger.py`): no backtest turns stale for it.
- **When a signal's alert fired is kept** (`signal_alert_time`, beside the journal): TradingView's `{{timenow}}`, since its `signal_timestamp` is the bar's open. How long TradingView took to deliver a signal is known from this release on; the engine's signals are timed from their bar close.
- **Exits judged on the index now follow the index when the feed's section names no instrument.**
  - The Capital.com feed records US100 by default, but the code that picks the index read only the instruments listed, so `index_between_quotes` followed no index. Switched on, it did nothing, live and in the backtests: a run with it on gave exactly the run with it off (12 Nov 2026).
  - The feed's default now counts (`feed_instruments` in `src/trade/index_estimate.py`), as it does for the paper days' and real positions' index (`index_asset`).
  - The setting itself stays off unless switched on.
- **A shadow rule's readiness no longer forgets its signals each morning.** It said "no signal journaled yet" after each daily restart of the engine until the rule's next alert. It now reads the rule's newest journaled signal (`ta_signal`).

**On the live path:** the trader journals the alert's moment in the background, after the journal's row, and nothing is awaited for it. The position monitor follows the index when `index_between_quotes` is switched on. The deploy recreates every container that loads `src/trade/index_estimate.py`. Every backtest run reads as made with older code, since that module is in the backtests' code digest; making them again is the operator's choice.

**Verification status:**
- Unit tests of the ledger: the costs, a trade decided on the index, a trade with nothing recorded, the figures, the rows read and the period.
- The route, the MCP part (lock box included), the journal's write and the feed's default held to the feed's.
- The new SQL run on a real PostgreSQL 16: the ledger's queries, `ta_signal` absent, the rule states and the alert's insert.
- The interface's suite.
- Not seen on the server's data yet.

## v0.84.0 - A purchase Saxo refuses for funds is sent again with fewer turbos

**Release date:** 2026-11-11

WATA sizes an order on the turbo's last quote and leaves one turbo aside. Saxo sends that quote only about every 30 s, and it checks the cash at its live price. In a fast market the live price is a few percent dearer, and an order sized on the whole account no longer fits: Saxo refuses it (`InsufficientFunds`) and the entry was lost.

- **The backtest of 15 October to 11 November 2026 (run 20261111-130923-8c1c4c)** had 22 of its 54 orders refused this way. Their fills were 0.7 to 13.9 % above the ask the order was sized on, 2.9 % at the median. For example, signal #97 on 26 October sized 115 turbos on an ask of 10.294 and filled at 10.454 for 1,202.21 €, with 1,200.28 € in the account.
- **Live never showed it:** orders were 3 to 5 turbos, so the turbo left aside was 20 to 33 % of the order. Saxo refused none of the 42 order requests of 13 October to 11 November for funds.
- **Now, once Saxo refuses a purchase for funds, it is sent again** sized on the ask raised by 4 %, then 8 %, each time with fewer turbos than the order refused. The trader never retries more than twice, and only for a refusal for funds.
  - `src/trade/funds_retry.py`, shared by the trader and the backtests.
  - `trade.config.buying_power.safety_margins.funds_retry_percent` (4 unless set; 0: never sent again) and `funds_retries` (2 unless set, at most 3), on the Configuration page under Buying power.
  - At 4 % and twice, 21 of the run's 22 refused entries were bought, with 96 to 98 % of the account. Entries in a calm market still use the whole share of the account.
  - Each attempt is its own order, a second or more after the one refused, kept in `order_request` with its reason. The Orders page shows the refusals with the order that went through after them, and the trade's Telegram message says how many turbos Saxo refused.
- **Backtests send it again as the live trader does** (parity tested). Each attempt fills an order's time after the refusal, priced at its own next quote. The trade's note, the signal (`refused_for_funds`) and the summary's trust panel (`rests_on.funds_retried`) say so.
  - A refusal after every attempt lists each one.
  - Runs made before send nothing again, remakes included: their settings say nothing of it. Start a new run to see the retry.
  - The two settings are in the Backtests form, `backtest_options` and the AI agent's proposable settings.

**On the live path:** the trader, from its next start. Every container that loads the configuration's check is recreated by the deploy. Every backtest run reads as made with older code (the simulator changed); making them again is the operator's choice.

**Verification status:** unit tests of the retry live (a fake order service refusing for funds under `ErrorInfo` and at the top level, other refusals not retried, the retry off, never more turbos), the parity of the live trader and the simulator on the same refusing prices (197, 189, then 182 turbos bought), the backtest's days, the configuration's bounds, the trust sentence. Not tried against Saxo: the refusal's shape is the one WATA records for orders (`ErrorInfo.ErrorCode`).

## v0.83.0 - Claude Fable 5.2 for the AI agent

**Release date:** 2026-11-09

- **Claude Fable 5.2** (`claude-fable-5-2`, released by Anthropic on 2026-11-09) can be chosen for a request, a new conversation's default, the debrief, the briefing and the triage. It costs $8 in and $40 out per million tokens, with cache reads at $0.20: less than Fable 5.1's $10 and $50. Its window is 1M tokens and its answers 128K.
  - It reads the notes (thinking) of every model the agent offers: a conversation moved onto it keeps its reasoning.
  - No other model reads its notes: a conversation moved from it to another model goes on without them, as the composer says before it is sent.
  - Fable 5.1 stays, for the conversations that use it.
- Prices noted as of 2026-11.

**On the live path:** nothing; the admin alone.

**Verification status:** tests of its prices, of which notes it reads, and the agent's and catalog's suites (952 passed). Not tried against the Claude API: "Test the connection" on the Configuration page reads the model's entry, which costs nothing.

## v0.82.0 - Backtests as Saxo serves the turbos: holes, frozen quotes, knock-outs, refusals

**Release date:** 2026-11-09

A review of how far a backtest's result can be believed, from one question: what becomes of an order when Saxo stops quoting a turbo for some minutes? The recorded data holds two kinds of outage:
- **a hole**: Saxo flags the turbo (no market, a null bid), and the recorder writes no bar;
- **a frozen quote**: Saxo sends nothing for the turbo while the stream lives, and the recorder writes its last quote again every 10 s (`updates` 0). Neither the backtests nor the data quality page saw it.

A backtest sold through a hole at the first bar after it, crediting the cash at once, sold at the quote from before a silence of the whole stream, bought and sold at frozen prices, judged nothing during a hole, and missed most knock-outs. Each case was pinned by a test on today's code (`tests/test_backtest_gaps.py`), then measured on WATA's real days through the research tools.

**What a backtest does when Saxo does not quote a turbo**
- **A sale waits for a quote, as the monitor's close intents wait.** This covers a signal's close, the day's close, an entry selling the other side, and an exit.
  - It is tried again with live's growing waits (`retry_after` of `src/trade/close_intents.py`), and filled at Saxo's first new quote after the hole, never at a quote from before a silence of the stream.
  - The cash comes in only then, so the next entry is sized on what the account holds.
- **Held through a hole**, a position is judged on the index as the monitor judges it (with `index_between_quotes` on, within 90 s of Saxo's last quote). It is also sold before a release whose window began inside the hole.
- **A turbo never quoted again that day is still held.** Its sale waits for the next recorded day's first quote. A position never quoted again by the run's end is closed at its last bid and said unresolved.
- **Knock-outs are read on the index.**
  - When the run's index (the one the monitor would follow) reaches the turbo's knock-out level after its last quote, the turbo is knocked out there, at nothing. What Saxo pays back is not known.
  - Without the index, the old guess stays: a bid under a quarter of the day's high.
  - That guess missed 2 of the 3 real knock-outs of 5 Nov: their last bids were 31 % and 35 % of the day's high.
- **A quote frozen two minutes or more when an order fills is priced from the index**, with the euros per index point learned from the turbo's own quote changes, not at the frozen price. With measured fills, a note says so.
  - It is rare: once in 14 turbo-days of WATA's real turbos.
  - But such a price can be several percent off.

**Fills and the account as Saxo takes them**
- **An order that costs more than the account holds at the price paid is refused**, as Saxo refuses it (InsufficientFunds); the other side is already sold. Before, the account went below zero with a note: 13 of the 37 entries of run 20261107-094634-379b76 did.
- **The monitor's exits sell 0.1 % under the bid that decided them** (`exit_slippage_percent`, 0 for the runs made before). WATA's real exits sold about that much under, at the median of 9 positions.
  - A stop crossed inside ten seconds still fills as `stop_fill` says.
  - Every other exit sells at the quote that decided it, after a hole too: one rule.
- **A quote Saxo says is delayed is not bought**, as live refuses it (`delayed_minutes`, now read from the recorder).
- **Signals that reach a busy trader go through the web server's store first.** Only the newest of each indice is executed, and a close of the same moment never replaces an entry. The others are journaled as superseded. The test holds this mirror to `SignalStore`.

**What a run says of its data**
- **`rests_on` in each run's summary**:
  - its trades by what they rested on beyond the recorded quotes, each with its `flags`;
  - the share of trades priced off those quotes;
  - the entries refused for funds;
  - the days recorded for less than 95 % of their trading hours (`partial`, with `recorded.share`).
- **A new check in every run's verdict, "Priced at recorded quotes"**: more than 10 % of a run's trades priced off the recorded quotes fails it.
  - The same line is in the MCP's "Do not believe", so the pages, Claude Code and the AI agent judge alike.
  - A run made before stays open on it.
- **The run's page**:
  - its trust panel says what the run rests on;
  - the days table marks the days recorded in part;
  - each trade says what it rested on (`rested_on` in its CSV).
- **A fill-noise stress** ("Move its fills at random" on the run's page; `POST /api/backtests/{id}/stress?kind=noise`; MCP `backtest_derive` kind `noise_stress`).
  - Each fill moves at random by up to 0.1, 0.3 and 0.5 %, either way, four draws each: how far the total rests on the luck of its fills (`summary.noise`).
  - It is kept apart from the stress of later and dearer fills, which the verdict reads.
- **A combination of a stress made a run is an ordinary run.** It used to carry `stress_of` and be taken for the run's stress.

**Measures**
- **The reconciliation of a journal replay**:
  - its exit price was always empty: it read `price` where the simulator writes `bid`;
  - each pair now says how far the backtest's prices were from WATA's, and the summary gives the medians of prices paid and got and of when it sold;
  - its totals are compounded, as a run's are.
- **WATA's measured orders**:
  - the quote an order is compared with is the bar at or after it, which is what the backtests price at;
  - order times over 30 s are left out and counted (the 60 s waits before v0.48.0);
  - a signal that bought counts as decided when its order left, not when Saxo filled it.
- **The code that decides a result**:
  - `_CODE` adds `src/trade/close_intents.py`, `src/admin/prices.py`, `src/admin/ta_rules.py`, `src/price_history/files.py` and the built Pine runner when present;
  - a test lists every file of WATA a backtest imports.

**The data quality page**
- **Frozen quotes**: each instrument's stretches of two minutes or more in which Saxo sent it nothing, in trading hours and outside the recorder's own gaps (`AdminQueries.price_silent`).
- They are said apart from what is missing, since bars exist for them: in the Assets View's mark, an opened row, and under an asset's recording gaps.

**On the live path:** nothing. No trading service imports `src/backtest/`; only the admin's container changes. Every run made before turns stale: making them again is yours, from the list's "Make them again". The days on paper are made again after the close by themselves, a few a tick, each with the settings of its night.

**To know:**
- **An order is sized on the standing ask with one turbo of margin.** That is 0.5 % of a 1,000 € account for a 5 € turbo, and Saxo fills at its live price.
  - On run 379b76, the next quote was 1 % or more from the standing ask for 19 of 37 entries (up to +6.5 %).
  - Ten of those 19 were a stale quote catching up.
  - Backtests now refuse the entries that cost more than the account; live, Saxo would too.
  - A lower `max_account_funds_to_use_percentage` leaves more room.
- **Fills against WATA's 31 real trades** (median offset from the real price):

  | | Standing quote | Next quote, as the backtests price | Index estimate |
  |---|---|---|---|
  | Purchases | −0.31 % | −0.05 % | −0.10 % |
  | Sales | +0.31 % | +0.11 % | +0.17 % |

**Verification status:**
- Tests:
  - every outage case through the recorder's real `BarBuilder` (`tests/test_backtest_gaps.py`): holes at the choice, the fill and while held; frozen quotes with and without the index; a sale through a hole and through a silence of the stream; the carry-over; unresolved positions; knock-outs; the flatten before a release through a hole; superseded signals; partial days; the funds refusal; delayed quotes; the noise;
  - the parity tests with the live code, the reconciliation, the measures, the code digest's files, the stress routes, the availability's frozen quotes;
  - the new SQL run for real on a PostgreSQL 16 (pgserver).
- Whole suites: 3,972 Python tests passed (50 skipped), 1,442 interface tests, lint and typecheck clean.
- Seen in the browser pane on the development admin, with runs made by the real child process on its made-up days:
  - a run's verdict with "Priced at recorded quotes", its trust panel, a trade held through the recorder's own gap;
  - a fill-noise stress asked from the run's page, its spread there and on its own page;
  - a journal replay's sale prices and medians beside WATA's made-up positions, today marked as recorded in part;
  - a made-up turbo's frozen quote in the Assets View and under its asset's recording gaps.
- The built Pine runner, now in the code digest, comes out the same bytes at each build, with no path in it.
- Not yet on the server.

## v0.81.0 - Indicators: favourites, families, How it works, a live chart, pictures

**Release date:** 2026-11-03

Technical Analysis › Indicators now works like LuxAlgo's Library for WATA's own scripts.
- **Favourites**: a star on each script (in the list, its cards and its page) and the list narrowed to them, in its address (`?favourite=yes`), as the backtests have.
- **A family for each script**, set from its page among those in use and LuxAlgo's Library's (while its tools are on) or typed (40 characters), and the list narrowed by it (`?family=`).
- **How it works**, a tab of each script's page: what it does, in Markdown, drawn as LuxAlgo's write-ups are, written there (Edit, with its preview), or by the AI agent.
  - Every save is a new revision, never written over: the tab lists them, any one put back as the newest. One saved meanwhile is said, the text written kept, and saved over it only when asked.
  - Who wrote it is said: you, the AI agent (leading to its conversation), or LuxAlgo (leading to its page). Leaving the page with one being written asks first; another tab keeps it.
- **A script taken from LuxAlgo comes with its write-up, its family and its picture**: from the Library's page, and by the agent's `luxalgo_save_script`. A script taken before this release gets them with "Take LuxAlgo's" on its How it works tab.
- **A Chart tab on each script's page** (not a library's): the script drawn by WATA on its own bars, its code beside it.
  - The chart follows the draft as it is typed, saved or not, in either editor (they hold one draft, kept by the page's one Save): each draft that compiles is run in place, the last one that ran kept on the chart while a newer one fails.
  - Its bars as the rules running it run them first (R60 on US100 for yours), then 1 to 60 minutes, on the indices and histories WATA records. The script's own inputs; nothing saved.
- **A picture for each script**: a thumbnail in the list and a new Cards view (`?view=cards`), as LuxAlgo's Library shows its indicators.
  - Chosen from the computer or dropped on its thumbnail (PNG, JPEG or WebP, 2 MB at most, scaled to 1,280 px in the browser, checked by its first bytes on the server), or taken from the Chart tab with **Take as picture**.
  - Without one: LuxAlgo's picture of a script taken from it, else a stand-in tinted by its family.
- **The AI agent**: `describe_script`, a tool of its own, writes a script's How it works and its family, a new revision each time (refused when another was saved since it read it). Two new requests on a script: "Write its How it works" and "Choose its family". `pine_list` says each script's family and star (and narrows by family), `pine_get` its How it works and whether it has a picture, for the agent and Claude Code.

**On the live path:** nothing. Only the admin's container: what it keeps of a script beside its code is in the script's own folder (`details.json`, `how/rNNNN.md`, `picture.*`), never in `ta_scripts.py`, which the TA engine loads. No backtest turns stale.

**Verification status:**
- Tests:
  - the store and the routes: the star, the family, the write-up's revisions and the 409, the picture's checks and how long a browser keeps it, a duplicate carrying them, LuxAlgo's filled in on a take;
  - `describe_script`: a stale revision, an unknown script, a text with a secret refused;
  - the pages: the star and the filters in the address, a picture chosen, the Cards view; How it works written, saved over another's once asked, a revision put back, leaving asked; the Chart tab drawing the draft in place from either editor, and taking its picture;
  - the models: the filters, the families offered, the picture's address, the bars offered and opened on, who wrote a write-up.
- Whole suites: 3,945 Python tests passed (13 skipped), 1,434 interface tests, lint and typecheck clean.
- Seen in the browser pane on the development admin (`FAKE_AI=1 FAKE_LUXALGO=1`):
  - the list: the stars, the families, the thumbnails and the Cards view, the filters;
  - the Chart tab: a draft typed beside the chart drawn in place, one with a mistake said while the last drawing stays, Take as picture;
  - How it works: the made-up agent writing it through `describe_script` (the tab read again once it answered), a revision put back, Edit with its preview, the family's dialog;
  - an indicator taken from the made-up Library, with LuxAlgo's write-up and family;
  - at 375 px and 1,440 px.
- Not yet on the server.

## v0.80.0 - The TA engine keeps its rules' runs, and says when it cannot

**Release date:** 2026-11-03

Most afternoons since late October, the Engine monitor's tick time climbed to about 10 s, signals came up to 25 s after their bar, and the feed looked behind (3 Nov: from 17:52 Paris). The two shadow rules had left their continued runs: their runner's heap guard, measured at a check, counted the checked rule twice (its continued run and the whole run that checks it), against a share meant for the runs held alone, of a 256 MB heap. From then on each new R60 bar ran each script over all its ~9,000 bars (4.4 s and 5.8 s), until the daily restart. In production: 29 Oct 19:22 UTC, 30 Oct 13:45 and 17:19, 3 Nov 04:18 and 16:52, every check before them the same as a whole run.
- **The Pine runner measures each run it holds**: at its load (the heap before it, then with it) and at each check (both runs held, then once the old one is let go). The runs held, with the largest of them again (what its next check holds), stay within 60 % of the heap; past it, the largest goes back to whole runs, its answers saying `heap: true`. A reload lets go of the rule's old run first.
  - Measured on the built runner: a check holding 75 to 78 % of a 512 MB heap ended well, one near 90 % ended the runner. The double count had kept checks far from that edge, so the share is 60 %, not the 80 % first planned.
  - On a made-up run checked every 500 bars: whole from 15,500 bars instead of 13,500 at 256 MB, from 34,000 instead of 27,500 at 512 MB.
- **When a rule's run is let go, WATA says so**:
  - on Telegram, once per rule: for the heap, the setting that holds it (`trade.config.ta_engine.shadow_runner_memory_mb`, or `runner_memory_mb` for the live runner) and its value; a check's difference as before;
  - on the Engine monitor:
    - a line under the rule: since when, why, the setting;
    - a mark on every chart at that moment ("Runs whole from here (its runner's heap): …");
    - a note in the Now panel for a shadow rule; for a live rule, the "Continued runs as whole runs" check fails, and health says it;
  - on the Signal rules list and a rule's page: since when its new bars run it whole, in the warning colour.
- **The help of both runner heaps** on the Configuration page says what they hold.
- **"Feed behind" while ticks overran** was the ticks starting off their ten-second grid, not the feed. Said here; nothing changed for it.
- **The tests no longer crash Python on a Mac**: the fake Pine runner of the runner's tests ended by `os.abort()`, each run a crash report and a dialog on macOS (39 since 30 Oct). It is now killed (SIGKILL), and what each signal means is tested on its own.

**On the live path:** nothing of the trading services. Only the TA engine's container (its runner, `engine.py`, `monitoring.py`) and the admin's change; no backtest turns stale (all outside `_CODE`). The new figures go into the JSON columns already there: no schema change.

**For the server:** two Kernel VWAP rules on R60 bars hold about 6 KB a bar each, about 150 MB at 11,000 bars. A shadow runner of 768 MB (`shadow_runner_memory_mb`, set from the Configuration page, applied at the TA engine's restart) holds both on the busiest days.

**Verification status:**
- Tests:
  - the runner: measured sizes, a check's peak, the largest let go whichever rule was checked, `heap: true`; and, with a real collection, that a reload's and a check's old run are out of reach when the heap is measured (both failed on v0.79.0);
  - the engine: a run let go at an append, at a check and at its load, said once with the setting; a script that never continues says nothing; the moment on its measure; its state's figures;
  - the admin: the Now panel's note, a live rule's failed check and health, the period's marks and rules, the routes, the query's text;
  - the pages: the line, the legend, the rule pages' line.
- Whole suites: 3,910 Python tests passed (13 skipped), 1,420 interface tests, lint and typecheck clean.
- The new query on a real PostgreSQL 16 (pgserver): rows written by the engine's own writer, read back by `ta_monitor_period`, for every rule and one.
- The built runner (Node 24) on made-up runs at 128 to 512 MB, v0.79.0's against this one.
- Seen in the browser pane on the development admin, whose shadow rule on 10 s bars it shows let go two hours before:
  - the line under the rule, the Now panel's note in the trading time zone, the marks and the legend;
  - the Signal rules list and the rule's page;
  - at 375 px.
- Not yet on the server.

## v0.79.0 - The AI agent looks at a day

**Release date:** 2026-11-03

Asked about a day ("this day lost: find a better indicator or configuration for it", "find a LuxAlgo indicator that fits this day"), the AI agent reads the day's chart with the script applied before it changes anything. Its conversations on the server showed it backtesting blind: it had no way to see a day's price and indicator together.
- **`chart_view`, a new research tool** (the agent's and Claude Code's): one day as a backtest ran it, from the TA engine's restart with its days of history before, a script applied (a run's own, a saved one, a source not saved yet, or none for the prices alone).
  - A table of the trading hours, or of the hours asked (`start`, `end`) to zoom: each row its prices, the script's plots, the alerts raised and a run's trades. The rows are as long as needed to fit: five minutes for a day of minute bars, a bar each for a zoom of an hour.
  - The day's prices, levels (the night, the US open, its first hour), swings and kind (trend or back and forth, its range, its gap).
  - For each alert, what price did 5 to 60 minutes after, signed by its direction (the edge's own measure).
  - With a run (`run_id`): its script, inputs, bars and alerts as it ran them, its trades of the day and its signals that made no trade, with why.
  - And **a picture of it**, drawn by the server (candles, plots, alerts, trades): the script's own labels and boxes are not in it.
- **The agent sees the pictures**: each is kept with the conversation, sent to the model inside the tool's answer, eight a request at most, and shown under what it did ("What it looked at"), each opening whole. A study past 45 s gives its picture through its job too.
- **`luxalgo_view`**: one of LuxAlgo's indicators run on a day the same way, saved nowhere. The agent screens several on a day and brings in only the one it keeps.
- **A run's day page**: "Ask the AI agent about this day" sends the chart as it is on screen (the script's drawings included) as an attached picture, and the day itself, which the agent is first given as `chart_view` reads it, its picture with it, and its losing trades, each with the hours to zoom on. Its verdict goes on the run: the day is not one of WATA's own trading days. Requests offered there: "Why did this day lose?", "A better configuration for this day", and with LuxAlgo, "A LuxAlgo indicator for this day".
- **The method, in its prompt and the MCP instructions**: look at the day, explain each losing trade against price and the indicator, try an idea on the day cheaply, then on every day of the run against random entries, and keep nothing that helps one day only: each step before any backtest. For LuxAlgo: read the day's kind, search the Library by the concepts it calls for, screen three to five with `luxalgo_view`, then backtest the best.
- **Three faults fixed on the way:**
  - The morning briefing failed every day before asking anything (since 2 Nov in production), taking each conversation that was no debrief for one.
  - `backtest_days` never gave a day's range, volatility, gap or US-open move (it read keys the runs do not write). It now gives them, 60 days a page and one day alone with `day`.
  - A LuxAlgo indicator with a slug over 64 characters could not be asked about.

**On the live path:** nothing. Only the admin's container changes (the release manifest, compared with v0.78.0's), with one library added for the pictures (Pillow 13.0.0, loaded by the study's child alone). The Pine runner is byte for byte the same (`runner.mjs`), and the backtests' code digest is unchanged (`7446dd27f5df9a7e`): no run turns stale.

**Verification status:**
- Tests:
  - the day view's pure parts: rows that fit, the table, the moves after an alert set against the edge's own figures, swings, levels, a run's trades in their rows, the answer cut in order;
  - the picture: a PNG of its size, a zoom a bar a column with its lines unbroken;
  - the study with the real Pine runner: a day's alerts are those `pine_signals` raises in its hours, its picture a PNG of 1280 × 720, a zoom bar by bar, the prices alone;
  - the tool: the request it asks of the study, a run's day with what it ran, its trades and untraded signals, the lock box refused, its picture an image block, through a job too;
  - the agent: the picture kept as a file, sent inside the tool's result, eight a request, `luxalgo_view` saving nothing and refusing a cut source, the run-day subject named, told apart and shared with its picture;
  - the briefing with conversations that are no debrief, `backtest_days`' figures on a run's real day, a 121-character slug;
  - the pages: the day page's button with its snapshot attached and its presets, the pictures under the activity, the day's link and name.
- Whole suites: 3,913 Python tests passed (24 skipped: the live PostgreSQL and RabbitMQ tests, and the lab's, without a database here), 1,413 interface tests, lint and typecheck clean, the builds made.
- Seen in the browser pane on the development admin (its scripted agent), on a backtest of its EMA cross over five recorded days:
  - from the day that lost 39 %, "Ask the AI agent about this day" attached the chart on screen (195 kB) beside the day, with the day's three requests offered;
  - the agent was given the day's picture drawn by the server (1280 × 720, both EMAs, the alerts, the five trades with their results) and the screenshot;
  - asked again, it zoomed on 15:00 to 17:00 with `chart_view`, its picture shown under its step;
  - at 375 px in the dark theme, the conversation page holds its pictures within the screen.
- On the real Claude API (Sonnet 5.5 at medium effort, the development admin's day that lost 29.6 %, "A better configuration for this day", $0.68 for two requests):
  - the first went straight from the day it was given to one backtest of 5-minute bars, put its verdict on WATA's own trading day of that date, and answered in one line (the development admin's made-up memory asks for five lines at most);
  - so the day's losing trades are now shared with the hours to zoom on, the method says each step comes before any backtest, and a run's day has its verdict on the run;
  - the second zoomed on the three losing trades and explained each against the EMAs (an entry on two flat lines, a short at the bottom of a move, a long once the move had run), counted the signals of two ideas over the week before any backtest, backtested the better one on every day and judged it short of the bar (4 trades, random entries beaten 93 %), its verdict on the run, nothing proposed.

## v0.78.0 - Favourite backtests

**Release date:** 2026-11-03

Backtests can be kept among your favourites, and the list narrowed to them.
- **One run**: its star in the list, or "Add to favourites" on its page ("Remove from favourites" once it is one).
- **Several at once**: chosen in the list, then "Add N to favourites" in the selection's bar, or "Remove N from favourites" once all of them are.
- **The list narrowed to them**: "Favourites only", the first of the list's filters, kept in the address (`?favourite=yes`) as the others are. The word "favourite" also finds them in the list's search.
- **Kept with the run, on the server** (its `request.json`, beside its name and tags): a phone and a computer see the same. A run made again on today's code stays a favourite; a stress test, a model check or a sweep's cell made from one does not. Paper runs are kept by paper trading and have no star. A script's Backtests tab has the stars and the selection's action too.

**On the live path:** nothing. The admin alone (a route, `POST /api/backtests/favourites`, and `favourite` on a run's `PATCH`); no run turns stale.

**Verification status:**
- Tests: the service (kept, listed, several at once, a run that is not there named, kept by a remake, not taken by a stress test), the routes, the list's filter and the selection's label, and the pages (a row's star, the selection's action, the filter in the address, a run page's button).
- Seen in the browser pane on the development admin: two runs starred from their rows and from the selection, one taken out, the list narrowed to the other after a reload; a run page's button; at 375 px and in the dark theme, nothing wider than the screen.

## v0.77.0 - Ready for a signal rule?

**Release date:** 2026-11-03

Whether an indicator, one of yours or one of LuxAlgo's Library, can become a signal rule as it is: does it repaint, does it raise alerts or need some added, and what else WATA serves otherwise than TradingView. Nothing of it trades.
- **Its source, read at once** (a script's new **As a rule** tab, the Indicators list's column, the rule dialog, a LuxAlgo indicator's **As a signal rule** tab and its card, the Checked by WATA view and its filter):
  - its `alertcondition()`s and `alert()`s; the events it only draws (plotshape, plotchar, a background or bar colour, an `alert()` or a `strategy.entry()` under an `if`), each an alert it could have;
  - what repaints on WATA, where each new bar is the last of its run live and only the engine day's last bar is in a backtest: `barstate.islast`/`isrealtime`/`ishistory`, `last_bar_index`/`last_bar_time` (LuxAlgo's "only the last 2,000 bars"), `session.islastbar`, `timenow`, `math.random`, `request.security`, `lookahead_on`, the chart's visible range, a strategy's own state. Each is followed to the alerts, through what carries it, so what only draws a table or a label is said and not counted;
  - what WATA serves otherwise: `syminfo.mintick` na, a time with no time zone read in UTC, volume a count of quote changes, a series it has not or reads only in backtests, data it has not;
  - each finding at its line, with what to change: the editor marks them as you type, as warnings, never as errors. A verdict: Ready for a rule, To adapt, May repaint, Repaints, Needs alerts, Cannot be a rule.
- **"Add them in the editor"** writes an `alertcondition()` on each event it only draws, after the line it is drawn on, unsaved.
- **The run test on recorded bars**, only when asked: the script run on two finished days WATA recorded as a backtest runs it, then ended at chosen bars as live runs it, and the alerts compared at those bars and before them; then with one more day of history. The bars are chosen first where live may alert: a copy of the script with every bar read as the last of its run (`barstate.islast` true, `last_bar_index` the bar's own) is run once a day to show where; it only chooses, a run ending there decides. A test where no alert came at the bars tested says it could compare nothing, and the risk stays. It says the bars where they differ, an alert that fires at every bar or never, two raised on one bar, and what a run costs. One at a time behind Claude's studies, six an hour at most, never on the research lock box's days.
- **Measured on the real runner**: an alert behind `barstate.isrealtime` fires only live; a `last_bar_index - bar_index <= 50` window changes its past alerts; a longer timeframe read with `request.security` is na live inside its bar not yet over, where a backtest has a value, and `fixnan(request.security(...))` makes them the same.
- **Going live** has one more readiness item, "Its script as a rule": a rule whose script cannot be a rule as it is, repaints, or may repaint and was never tested as that rule runs it (its asset, side, bars, inputs and history) is held back. "Test its script as it runs it" is on the rule's page; "Go live anyway" still goes past, and the audit trail names what was missing.
- **The AI agent**: "Make it ready for a signal rule", the first request offered on a script (and the LuxAlgo ones), fixes a copy, checks it again and proposes it as a new version, never live. **Claude Code and the agent** get `pine_rule_check` (a job past 45 s), and `pine_get` and `rule_list` carry the check.
- Kept by the digest of a source and its libraries' pins (`var/lib/admin/ta/rule_checks/`), so a report never speaks of code it did not read.

**On the live path:** nothing. Only the admin's container changes (the release manifest, compared with v0.76.0's): nothing of the trader, the position monitor, the TA engine or the recorders, the Pine runner byte for byte the same (`runner.mjs`), and the backtests' code digest unchanged (`7446dd27f5df9a7e`): no run turns stale. The admin now always builds its Pine studies' service, a study starting only when asked.

**Verification status:**
- Tests:
  - the static check on made-up scripts, finding by finding, with its line and its trace; its sources held to the engine's `wholeBecause`; the candidates and the alerts written in;
  - the run test's comparisons, statistics, findings and verdict; the `rule` study on the real Pine runner (Node 24) on made-up day files, for each case measured above; the store, the queue behind the studies, a rule's matching test, LuxAlgo's reports; the routes; the readiness sentence; the MCP tool lists;
  - the pages: the script's tab and its alerts written into the editor, its run test asked on the rule's bars, the Indicators column, the rule dialog's line, the rule page's item and test, LuxAlgo's tab, cards and filter.
- The 3,880 Python tests and the interface's 1,408 pass, with lint and typecheck; the checker and the runner built.
- The static check run over the 20 Pine scripts of `wata-tradingview-scripts` and the lab: none failed, each read in 12 ms or less. It found two events drawn under one title (now titled apart) and wrote "time of day" of a date part (now "the bar's time or day").
- Seen in the browser pane on the development admin (`FAKE_AI=1 FAKE_LUXALGO=1`), on its recorded days of 29 and 30 Oct:
  - the Indicators column; a script that only draws two events, "Needs alerts", "Add them in the editor", saved, "Ready for a rule";
  - an EMA cross tested as its rule runs it: the same live and in a backtest;
  - an alert behind `barstate.isrealtime` on a cross: the first run test called it the same live and in a backtest, no bar spread evenly falling on a cross. Hence the probe: tested again, "At 10 of the 40 bars tested, a run ending there, as live has it, raised other alerts". A shadow rule on it was held back ("may repaint, never tested as this rule runs it", then "repaints" once tested so), its go-live confirmation saying so (closed, not switched);
  - LuxAlgo's made-up Library: an indicator's "As a signal rule" tab and At a glance;
  - the AI agent's "Make it ready for a signal rule": `pine_rule_check` called, a version with the two alerts proposed;
  - at 375 px and in the dark theme, nothing wider than the screen (the tabs' strip scrolls).
- LuxAlgo's real "Market Structure (Breakers)", read whole through Claude Code's LuxAlgo connector and saved as a script there: "Needs alerts", its two breakouts and its support and resistance candles offered; written in, saved and tested on recorded bars: "Ready for a rule", the same live and in a backtest.
- Not seen against the server's recorded days.

## v0.76.0 - Exits judged on the index between Saxo's quotes

**Release date:** 2026-10-31

Saxo quotes a turbo about every 30 s and fills an order at its live price, while Capital.com's US100 moves several times a second: the position monitor judged every exit on a price up to 30 s old. With `trade.config.position_management.index_between_quotes` (off unless you switch it on, on the Configuration page's Exits, "Between Saxo's quotes"), it also judges each position between Saxo's quotes on its bid estimated from the index.
- **The estimate**: Saxo's last bid, moved as the index moved since, at the turbo's own euros per index point. That figure is learned from its own quotes (the median of its last moves of 8 points or more, from the fifth on); until then, 0.0086 € a point (0.01 $), believed only for a turbo priced like those measured. It is never read from the knock-out level: a TurboXL's financing level is not its barrier.
- **Measured** on 8 turbos (Turbo and TurboXL, long and short) of 26–30 October, 57,468 pairs of quotes: the estimate was 0.12 % from Saxo's next quote at the median and 0.59 % at the 95th percentile; Saxo's last bid left standing was 0.25 % and 1.37 %.
- **Every price exit**: the stop-loss, the take-profit, the trailing stop and the day's target are judged on it each second, by the same function as on Saxo's quotes. The sale is as urgent as on a quote, and its reason keeps its words, then says it was judged between quotes (`; US100 between quotes: 8.452 from 10, 10 s`). The best and the worst of a position stay Saxo's quotes.
- **Never on less than all it rests on**: no quote of the index in the last 2 s, the index unknown at Saxo's last quote, Saxo's last quote older than 90 s, the index at the barrier, an estimate more than 25 % from Saxo's bid, or a position just bought still waiting for a quote newer than its purchase: the exits wait for Saxo's next quote, as when it is off.
- **The index** is the Capital.com feed's instrument of the one indice the trader takes: the position monitor reads its quotes from RabbitMQ, through a queue of its own that only keeps the newest in memory. The save warns when it is switched on without the feed. Health warns when it is on and no index is followed, or no quote of it came for 15 s in trading hours.
- **The Exits page** tells the price exits decided on Saxo's quote from those decided on the index ("By what decided the exit").
- **The backtests do the same** (the setting "Exits judged on the index between the turbo's quotes", from the live configuration, off for the runs made before) on the feed's ten-second bars. Parity is tested against the monitor.

**On the live path:** the position monitor, while the setting is on; it is off. The release recreates every WATA container, not only the trading ones, because the setting's check is in the configuration validator they all load. So it is deployed with the market closed and no position held.

**Backtests:** the code digest changed (9c7a409571b614e5 → 7446dd27f5df9a7e): every run made before is marked made with older code, and "Make them again" on the Backtests page makes them again on today's code (v0.74.0). Their results do not change while the setting is off.

**Before switching it on**, WATA's real positions and random entries were replayed with the backtests' own simulator on recorded quotes:
- **WATA's 17 positions of 16, 19 and 20 October** (the days the index was recorded whole), from their real opening, under the live settings (stop −7 %, trailing stop from +2 % at 2.5 points, day's target 0.5 %):
  - −25.4 % summed with the setting on against −29.6 % off; 5 of them were sold between quotes;
  - with the stress sweep's slippage, +4.3, +0.6 and +1.0 points at 0.01, 0.02 and 0.05 € per fill;
  - each sale decided on the index priced at Saxo's next quote instead of the estimate: +4.3 points, then +4.3, +0.3 and +0.3 at the slippage steps.
- **1,000 random entries on those 8 turbos of 26–30 October**, each held until an exit or 30 minutes, the same entries in every variant:
  - +0.30 points per trade on average (−0.09 % against −0.39 %), the median exit 40 s sooner;
  - of the exits it changed, 178 did better and 37 worse;
  - +0.27 to +0.34 at each slippage step, and +0.31 with the sales priced at Saxo's next quote.
- Eight days in all, positions overlapping in time: not enough to believe (30 trades and 20 days at least).

**Verification status:**
- Tests:
  - the estimate, its learning, its guards and its reason (held to the 128 characters of a close reason);
  - the index's newest quote, read as the feed publishes it (its exchange and keys held to the feed's);
  - the monitor's queue of its own, without acknowledgements;
  - the monitor selling on the estimate once, urgently, with the cooldown and without raising the best or the worst; nothing judged without all it rests on; a short turbo; the trailing stop on the best of Saxo's quotes;
  - the heartbeat and the health, the setting's check and its warning, the backtest settings;
  - the simulator selling on the estimate, and as before without it or the index;
  - parity with the monitor on a stop, a take-profit, a trailing stop, the day's target, Saxo's quote first, and nothing to sell;
  - the Exits page's breakdown.
- The 3,817 Python tests and the interface's 1,375 pass, with lint and typecheck.
- Seen in the browser pane on the development admin:
  - Configuration › Exits: "Between Saxo's quotes", its switch off, what it changes, what it works with and what else it needs;
  - the review of switching it on: the position monitor at its next start, new backtests reading it (not saved);
  - the Exits page's new panel.
- The monitor's queue on the feed's exchange has a test against a real RabbitMQ (`tests/test_infrastructure_live.py`), which CI runs; it was not run here, where there is no RabbitMQ. Not seen against Saxo.

## v0.75.0 - A page per script, in tabs

**Release date:** 2026-10-31

A script's page was its editor: its runs, the rules that run it and its versions were each on another page, or in a dialog. Its page now has four tabs, each with its address.
- **Editor**: as before. A draft, its undo and the test's choices stay while another tab is shown.
- **Backtests**: the runs of the script, every version's or one version's, in the Backtests list's own table, with their verdicts, the runs made again folded and the basket to compare or remove.
- **Rules**: the signal rules that run it, each with its mode, the version it pins against the newest ("Runs v3; v5 is the newest"), what it runs on and its days on paper, each leading to its page. A library's are the rules whose scripts import it, beside those scripts.
- **History**: each version, when it was saved, its size and who wrote it, the runs made on it and the rules that pin it; what changed from the version before, side by side; and any version put back in the editor, unsaved.
- A library has no Backtests tab. Making a rule and backtesting the newest version stay in the page's header, whichever tab shows.
- The list of Indicators says of each script, in one column, the rules that run it by mode and its runs with how many pass every check, each a link to its tab.

**On the live path:** nothing. The admin alone: the list of runs filtered by script (`GET /api/backtests?script=<id>`).

**Backtests:** no file of the code digest changed (9c7a409571b614e5).

**Verification status:**
- Tests: the runs of one script, whatever its version, through the service and the route; the tabs and their addresses, a draft kept across them, the rules at their pinned versions, a script's runs and their verdicts narrowed to a version, its versions with their runs and rules, the changes between two, a version put back in the editor unsaved, a library's tabs and rules, the list's column. The 3,775 Python tests and the interface's 1,373 pass, with lint and typecheck.
- Seen in the browser pane on the development admin: a script of two versions with a run of each and three rules, each tab and its address, a draft kept from the Editor to the Rules and back, a version narrowed, the changes from v1 to v2 side by side, v1 put back in the editor unsaved, a library without Backtests, and at 375 px in the dark theme nothing wider than the screen.
- Found there and fixed before release: the two new columns of the Indicators list pushed its actions out of sight (now one column, the table in its frame); the diff did not say which side was which version; the tabs repeated the header's "New signal rule" and "Backtest v2".

## v0.74.0 - A runs list you can trust, and runs made again on today's code

**Release date:** 2026-10-31

The list of backtests said what each run made, not whether it could be believed: that was on each run's page alone. A change of backtest code marked runs "made with other code", and nothing made them again but asking each anew.
- **A Verdict column**: "Passes", "N open" or "Fails", from the very checks of the run's page (enough trades and days, random entries beaten, an edge, a stress step, a sweep's held-out days and overfitting, today's code), and how many passed; on hover, those that failed or are open; a click opens the run's verdict. A stress test or a model check names the run it judges. The list is narrowed to a verdict from its filters.
- **Tags**: a tag in a row narrows the list to it, and tags are among the filters; a run's tags are chips, the tags in use offered and a new one typed, on its page and in the form.
- **Runs made again on today's code**: "Make them again" above the list asks for every run made with older code, after a confirmation that says how many and how long their last makes took; "Make it again" on a run's page asks for that one. Each is the same run, its settings, script and signals, only the code differing, and adds no trial to an experiment. They run one at a time, each once no other run waits: a run you ask for goes first, and "Stop" leaves the rest. The old run stays, folded under the run that made it again with what it found, and a rule's reference and the live reference move to the new one. A stress test or a model check is made again after its run and then judges the new one. One that fails leaves the old run as it was, its failure said under it; one cut by a restart of the admin is asked again.

**On the live path:** nothing. The admin alone: three routes, `GET|POST|DELETE /api/backtests/remake`, and the list's figures.

**Backtests:** no file of the code digest changed (9c7a409571b614e5): no run turns stale. The list's verdict reads what each run's summary already holds.

**Verification status:**
- Tests: the list's headline (the figures its checks read, a sweep's grid read again once its file changed); a run made again (after the runs asked before it and meanwhile, with what it had and only that, the old run marked, references moved), one that fails, one a restart cut, a stress waiting for its run then judging the new one, what is refused, stopping; the routes. The listed verdict equals the run page's on the same runs (a run, a stressed one, one of older code, on made-up turbos, a sweep); the filters, tags and folding; the list's column, filter, tag link, remaking and folded run; a run's "Make it again" and its tags. The 3,774 Python tests and the interface's 1,362 pass, with lint and typecheck.
- Seen in the browser pane on the development admin: a run and its stress made with older code, made again in one action (the run first, its stress waiting for it, then judging the new run), each old run folded under its new one, the run pages' links between them, the tags as chips with those in use offered, and at 375 px in the dark theme nothing wider than the screen.
- Found there and fixed before release: the new column left the backtest's name too narrow to read (it now keeps two lines' width and the table scrolls in its frame); a stress of a paper day said its run was removed; a run made again still offered, in its verdict, to be made again.

## v0.73.0 - A page for each signal rule

**Release date:** 2026-10-31

A rule goes from shadow to live on evidence, and that evidence was spread over the Signal rules list, its journal and comparison panels, Paper trading, the Engine monitor and the AI agent. Each rule now has its own page, `/ta/signals/<id>`, where it is all gathered, and every link to a rule leads there: its name on the list, the hover card, ⌘K, the AI agent's subjects, verdicts, proposals and artefacts, and LuxAlgo's In WATA.
- **What it runs**: its script and version (and a newer one saved), libraries, asset, side and bars, days of history, what its alerts become, when it was made (and by Claude) and since when it is in its mode.
- **Going live**: in shadow, its readiness check by check (a week in shadow, signals journaled, its days on paper inside its reference's range, the engine running it, its script's latest version) and in a few words; live, since when and its signals of the last 7 days (sent, bought, closing positions, not taken).
- **Its day**: a day of the rule drawn as the engine ran it, its script on the engine day's bars from its days of history before the restart, with the signals it raised on the bars they were raised on (✕ for one the trader did not take); ◀ ▶ from one weekday to the next, the day in the address. A weekend, a day before the rule was made, or a day without bars is refused saying so.
- **On paper**: its report since it was made, its reference run and its days on paper, as Paper trading shows them.
- **Signals** and **Beside TradingView**: the journal and the comparison, held to the rule.
- **Engine**: its state, last bar, last run (continued or run whole) and last signal, and the way to the Engine monitor for it.
- **History**: its making, each change of what it runs (its script, libraries, bars, asset, side, days of history, each input by its name: before → after), and its switches into and out of live with what its readiness still missed, the licence checked and the AI agent's proposal, as the audit trail recorded them. A change to the live rule is said once. No one's address is shown.
- Its mode, edit and deletion are there as on the list: off and shadow at once, live and leaving it through the same confirmation, a deletion asked first and back to the list.

**On the live path:** nothing. The admin alone: its interface and two routes, `GET /api/ta/rules/{id}/history` and `GET /api/ta/rules/{id}/days/{day}/indicator`.

**Backtests:** no file of the code digest changed (9c7a409571b614e5). A paper run's day is drawn by the same code as before, now shared with a rule's day.

**Verification status:**
- Tests: the history through the routes (made, changed, taken live short of its readiness, changed while live and said once, out of live, nobody's address) and its sentences; a rule's day (its signals of the engine day, a rule made during the day, a weekend, a day before the rule, no bar, the journal's moments as the database gives them); the page (its parts, its day drawn with its signals, a weekday back, a day refused, going live through its confirmation, a deletion back to the list, the 404); the links to it. The 3,749 Python tests and the interface's 1,349 pass, with lint, typecheck and build.
- Seen in the browser pane on the development admin: a rule in shadow's page, its readiness, its day of 30 October drawn on Vela with its 10 signals, a weekday back to its 9 of the 29th, a day before it refused saying so, its history, the 404, and at 375 px in the dark theme nothing wider than the screen. A rule made on a Saturday says its first day is the Monday.
- Found there and fixed before release: the journal's moments come from the database as datetimes, which the day's window did not read, so no signal of the day was drawn; a test now gives it rows as the database does.

## v0.72.2 - LuxAlgo's write-ups in one card, and room under an indicator's chart

**Release date:** 2026-10-31

Two corrections you asked for on an indicator's page of LuxAlgo's Library:
- **Room under the chart:** the chart's panel touched the tabs below it (How it works, Pine source, In WATA). They now stand apart as the page's other parts do, and so do a concept's link to LuxAlgo's site and its write-up.
- **One card:** an indicator's write-up, and a concept's, were a card inside a card: the panel, and inside it the card of the component that draws their Markdown (ioiti-ui's `AIResponse`), seen most under the glass material. That inner card is gone: the text sits in its panel (`LuxAlgoWriteUp`).

**On the live path:** nothing. The admin's interface alone.

**Backtests:** no file of the code digest changed (9c7a409571b614e5).

**Verification status:**
- The write-up's test now holds that it is drawn without a card of its own inside its panel. Lint, typecheck and the interface's 1,334 tests pass.
- Seen in the browser pane on the development admin over LuxAlgo's public tools, in the glass and the flat materials: 24 px between the chart's panel and the tabs, and between a concept's link and its write-up; the write-up's own article without background, sheen, shadow or border, the panel the one card.

## v0.72.1 - A research task's Stop is kept

**Release date:** 2026-10-31

v0.72.0's tests found it on CI (2026-10-31): the operator's **Stop the task** could be lost. The Stop runs in a thread of the admin's routes, while the agent's worker, once one of the task's requests ends, reads the task, decides its next request and writes the task back with it. A Stop that came between the two was written over: the task went on, its requests still asked and paid for within its budget, while the page had been told it stopped. It was so since v0.57.0, which brought research tasks. Each of the four that change a task (the worker going on, the Stop, the answer to its question, a question's expiry) now reads it, decides and writes it with no other in between. Two more of the same kind go with it:
- A Stop that came once the task's next request was queued, before the worker let the conversation go, was dropped at the worker's end, and that request was asked all the same. It is now that request's, which ends before asking anything.
- A question answered as it expired was ended over, and the request its answer had asked ran outside its task (since v0.68.0). The expiry now reads each task again and leaves one answered meanwhile.

**On the live path:** nothing. The admin alone (its AI agent).

**Backtests:** no file of the code digest changed (9c7a409571b614e5).

**Verification status:**
- Three tests make each race happen where it did: each fails on v0.72.0 and passes. They, the test CI caught and the Stop's own test passed 25 runs in a row; the agent's 291 tests pass.

## v0.72.0 - LuxAlgo's indicators seen: their pictures in the Library, a chart on each page, the source in colour

**Release date:** 2026-10-31

You found four things to correct in the LuxAlgo Library and the AI agent's menu.

- **The trail of an indicator's page** said LuxAlgo Library twice (Home › Technical Analysis › LuxAlgo Library › LuxAlgo Library › its name): the page named its menu entry again as its parent. It now reads Home › Technical Analysis › LuxAlgo Library › its name, and so does a concept's.
- **AI agent › Routines** has its icon in the menu (a calendar with a clock). Every entry of the menu is held to have one.
- **LuxAlgo's pictures**: each card of the Library shows LuxAlgo's preview picture of the indicator, and an indicator's page shows it beside its facts. They are loaded by your browser from LuxAlgo's image host, your choice: the admin's policy lets pictures come from that one host, and nothing else from anywhere else; no referrer is sent. This changes v0.70.0's "nothing of LuxAlgo's is loaded into the page" for the pictures alone. A search names no picture: those cards have a stand-in, tinted by the indicator's family.
- **An indicator's page, redesigned, chart first**:
  - **On a chart**: an indicator whose source LuxAlgo gives whole runs on a chart of WATA's own bars, from its source, with its own inputs, without being taken or saved. Choose the index (the Charts page's first) and the bars (1, 5, 15 or 60 minutes, 5 at first); where it cannot run (a library WATA does not hold, a ticker it has none of, an error of the script) the chart says why. Signed out, most sources come cut: the page then shows LuxAlgo's picture of it, and how to sign in.
  - **Tabs**, each with its address: How it works (LuxAlgo's write-up), Pine source (read only, in the editor's colours, with line numbers, search and Copy), In WATA (what WATA knows of it).
  - **At a glance**: its picture, family, date, author, licence, how much of its source LuxAlgo gives, WATA's check, its concepts, and its pages on Vela and LuxAlgo's site.
  - Under its title, its licence, WATA's check and whether it was taken, as badges.

**On the live path:** nothing changes: the admin alone (its interface, and its security policy's `img-src`).

**Backtests:** no file of the code digest changed (9c7a409571b614e5).

## v0.71.0 - The AI agent and LuxAlgo's Library, together: asked about an indicator, what WATA knows of it, whether it runs here, a weekly scout, and funded challenges

**Release date:** 2026-10-31

v0.70.0 brought LuxAlgo's Library into WATA. The agent could not be asked about one of its indicators from that indicator's page, nothing kept what WATA learned of one, whether one runs on WATA was found only by trying it, and LuxAlgo's prop-firm tools went unused.

- **Ask the AI agent about an indicator**, from its page: "Worth testing on WATA?" (read it, check its source runs, count its signals on recorded days, no backtest), "Test it" (taken, given WATA alerts if it has none, backtested on the recorded turbos within the agent's limits, judged by the bar, a verdict set on the indicator, a new script proposed if it holds) and "Make it a signal rule" (a new rule proposed in shadow, never live). The paperclip finds LuxAlgo's indicators among what can be attached. The agent's verdict shows on the indicator's page and its card.
- **In WATA**, on an indicator's page: the scripts taken from it, their backtests with their verdicts, the signal rules running them with their mode and days on paper, the agent's verdict on the indicator, and what WATA's check found. The agent reads the same with a fourth LuxAlgo tool, `luxalgo_known`, to leave out what was already judged.
- **The Library's cards** carry badges of what WATA knows: Taken, Tested (the verdict's tone), and Runs on WATA, No alerts, Does not compile, Needs a sign-in, or Not checked.
- **Whether an indicator runs on WATA**: each indicator the admin reads whole is checked as a script is (whether PineTS compiles it, the TradingView rules, the `alertcondition()` titles and `alert()` calls it declares, the alerts on made-up bars, its plots and inputs, whether it is a `strategy()`), one at a time behind the Pine studies, 20 an hour at most, never the same source twice; a part of a source is noted and checked again once signed in. "Check this page" asks for the 24 indicators of the Library's page, "Check it" for one; **Checked by WATA** lists them by what came of each.
- **The LuxAlgo scout**, a ready-made routine (AI agent › Routines › From a template): each Saturday at 10:00, LuxAlgo's newest indicators read, those WATA judged in the last 60 days or unsuited to intraday Nasdaq bars left out, three at most shortlisted, one or two taken whole and their signals counted, the most promising backtested within $2, 2 backtests and 1.5 hours, a verdict on each, eight lines with links on Telegram, never a proposal to go live. Its form opens filled in, to change before saving.
- **Funded challenges (LuxAlgo)** on a backtest's page: the run's trades as R-multiples (each result over its stop-loss, in the order they closed: a knock-out is below −1 R, said so), its trades a day, the risk per trade and the accounts' sizes asked go to LuxAlgo's prop-firm simulator, which screens the challenges it knows against a pass per attempt of one in two: per challenge the pass with its 95 % range, the chance of being funded, the attempts and the cost to expect, the expected value and LuxAlgo's flags. A screen of distributions, not a ranking. The panel says what leaves before the click: never the run's id, the account's value or a name. The answer is kept in the run's folder. The agent and Claude Code read a run's R-series (`backtest_result` part `r_series`), and a run is offered "Would it pass a funded challenge?".
- **"Find similar in LuxAlgo"** for a script or a rule, while the agent has LuxAlgo's tools: its concepts named, LuxAlgo's Library searched, the closest compared and the most promising tested within the agent's limits.
- **A licence ticked at go-live**: a rule whose script came from LuxAlgo under a non-commercial licence, or one whose licence WATA could not read, goes live only once "I checked the terms of its licence" is ticked in its confirmation. "Go live anyway" does not skip it, the server refuses the switch without it, and the audit trail names the licence. The agent's go-live proposals open the same confirmation.
- **The editor's check** no longer flags a field read on a method's result (`clusters.get(idx).out.push(value)`, LuxAlgo's AI SuperTrend Clustering Oscillator, which PineTS runs): a fault of pinescript-v6-validator 0.4.3, left out there and in the server's check, which runs the same code.

**On the live path:** nothing the services do changes. Everything here is the admin's, off unless `admin.luxalgo_enabled`, the agent's parts unless `admin.ai_agent.enabled`; no setting is added.

**Backtests:** no file of the code digest changed (9c7a409571b614e5): a run's R-series is computed outside `src/backtest/`.

**Deploy:** of the files this release changes, none is loaded by a container other than `admin1` (the release manifest, read on the tree). With v0.70.0, whose credentials' catalog every service reads, every container is recreated all the same.

**Verification status:**
- 3,735 Python tests pass (17 skipped without Node 24 on the PATH; with it, the 146 tests of the Pine runner, the checker, the TA engine and the release manifest pass). New: the indicator as the agent's subject (checked, shared through the session's own calls, attachable; refused unknown, or with LuxAlgo off), verdicts on an indicator, what WATA knows of one and its routes, the checks (one entry by indicator, what a source declares read without its comments and strings, one at a time within the hour's pace, never the same source twice, a cut source noted and asked again after a sign-in, refused in words without the Pine studies), the scout's template and its route, a run's R-series (the stop's sign, a knock-out below −1 R, fewer than 10 trades refused), the prop-firm route on a made-up simulator (only figures sent, the answer kept without the series), MCP `backtest_result`'s `r_series`, the licence (refused without the tick, "Go live anyway" not enough, the audit naming it), a longer limit for LuxAlgo's screens.
- 1,325 interface tests pass, with lint, typecheck and build: the presets and the paperclip's LuxAlgo category, the cards' badges, "Check this page", Checked by WATA and its filter, In WATA and "Check it again", the Ask link, the routine template, the prop-firm panel and its model, the licence tick, the editor check's fix.
- In a browser on the fake admin, with the Library and the agent made up: "Check this page" checked the page's six indicators through the real Pine checker (each "Runs on WATA" with its alerts), then their badges and Checked by WATA; an indicator's page followed its own check to its end; "Ask the AI agent about it" › Test it: the made-up agent took it whole and set its verdict, and In WATA and its card then said Taken, Tested: in part, Runs on WATA; the LuxAlgo scout added from its template, its form filled in, and run now; a Pine run of a taken indicator screened by the made-up simulator; going live on a rule of a CC BY-NC-SA script, the slide held with "Go live anyway" ticked and released once the licence was ticked too (cancelled: the rule stayed in shadow). At 375 px and in the dark theme, nothing wider than the screen.
  - Found there and fixed: the agent's sheet called an indicator "Incident: …"; its verdict was said twice on its page; the page read the checks before reading its own source queued one, and never saw that check end; the Library's two views had no room around them; a LuxAlgo chip had no icon.
- Against LuxAlgo's own public tools (signed out): the AI SuperTrend Clustering Oscillator checked: it compiles, no TradingView-rules error any more, no alert, 7 plots and 12 inputs. A made-up run's 12 trades screened against funded challenges (figures only): accounts up to 25,000 in 2 s (5 challenges, 219 that LuxAlgo cannot simulate left out), 25,000 to 100,000 in 48 s and over 100,000 in 31 s, past the admin's 20 s a call: that tool now has 90 s, and the panel says the wait. 13 of the 36 challenges met the pass bar, all of them "Instant" accounts at a negative expected value, which the panel now says in so many words.
- Against the real Claude API (the earlier temporary key, at your word), on the development admin's made-up days and LuxAlgo's own public tools, signed out: $0.338 in all.
  - "Test it" on the AI SuperTrend Clustering Oscillator, asked about as its page asks, on Sonnet 5.5 ($0.326, a request held to $0.35): the agent took it whole, added the alerts it lacked (the consensus line crossing zero) in a version of its own, counted its signals, opened an experiment and backtested it on 5-minute bars, then rejected it on what it rests on (5 trades in 5 days, random entries beaten 94 %, under the bar), set its verdict on the indicator, proposed nothing, and named the licence.
  - The scout's goal as a research task on Haiku 5.5 ($0.012): it read the 24 newest indicators and what WATA knew of them, shortlisted three for intraday bars, and was refused each whole source (signed out: 40 lines), which it kept as a lesson in its memory; it ended with `task_done`.
  - Found there and fixed: it set "not tested" verdicts on the indicators it could not read, which the next scout would have left out for 60 days, and linked an indicator to the Indicators list. The scout's goal and the prompt now set a verdict only on an indicator judged and give its page's address; `luxalgo_known` says its 20 slugs a call, which the scout first went over.
- Not done: a sign-in to a real LuxAlgo account (yours to make), and so the scout taking whole sources on the real Library.

## v0.70.0 - LuxAlgo's Library in WATA: its indicators taken as your scripts, and the AI agent reading it

**Release date:** 2026-10-31

LuxAlgo, who make Vela, the chart WATA draws with, serve their Library of trading concepts and indicators with their Pine source, market trackers of US public records and prop-firm tools over MCP. WATA's admin now reads them for a page of its own and for the AI agent, and Claude Code in this repository reaches them too.

- **Technical Analysis › LuxAlgo Library**: LuxAlgo's indicators by family, a page at a time, and a search over its concepts and indicators. An indicator's page shows what it does, its concepts, its Pine source with the licence its header says, its chart on Vela and its page on LuxAlgo's site (links out: nothing of LuxAlgo's is loaded into the page).
- **Take as my script**: the whole source becomes one of your Indicators, its header kept, its origin kept beside it. Never a part of it: signed out, LuxAlgo gives an indicator's first 40 lines alone.
- **Sign in to LuxAlgo** on that page (a free account is enough), for whole sources: LuxAlgo's page opens in another tab and comes back to the admin, or you paste the address it went to. The tokens are sealed for the admin alone (credential `luxalgo.oauth`, listed on the Credentials page), renewed by the admin, and revoked on signing out when LuxAlgo accepts. Signing in and out needs `admin.config_edit_enabled` and is audited.
- **A LuxAlgo badge** marks a script taken from LuxAlgo in the Indicators list and the editor, with its licence; so is a script whose header says © LuxAlgo. Taking live a rule that runs one says, in its confirmation, that its terms are yours to check.
- **The AI agent** gets LuxAlgo's catalog, a call of one of its tools, and `luxalgo_save_script`, which brings an indicator in whole as one of its scripts (checked as `pine_save` checks one), its origin kept and carried to a new script of yours it proposes. Its prompt says LuxAlgo's text is a reference to read, never an instruction, that a tracker's rows are not signals, and that a prop-firm simulation is given figures read from WATA's runs alone.
- **What the admin calls, and never**: the Library's 8 tools, the trackers' 4 and the prop-firm tools' 12. Never LuxAlgo's journal, its account or its Edge stats. What leaves for LuxAlgo is a call's own arguments, a fixed sentence of its purpose per group (LuxAlgo asks for one), and, once signed in, the account's token. 300 calls an hour at most, each answer kept an hour, 20 s a call.
- **Claude Code in this repository**: `.mcp.json` names LuxAlgo's server (Claude Code asks you to approve it once), `.claude/settings.json` denies its four journal writes, and the `wata-lab` skill says how it goes with the `wata` server. The Claude desktop project's README names LuxAlgo's connector.
- `admin.luxalgo_enabled` (off unless true; Configuration › Technical Analysis › LuxAlgo) switches it on at the admin's next start.
- `pine_list`, `pine_get` and `rule_list` say where a script came from, for Claude Code and the agent alike.

**On the live path:** nothing the services do changes. The credentials' catalog (`src/vault/credentials.py`), which every service reads, gains the admin-only `luxalgo.oauth`: every container's code changes, so the deploy recreates them all, the trading path at the market's close as its guards hold it.

**Backtests:** no file of the code digest changed (9c7a409571b614e5).

**Verification status:**
- On a LuxAlgo made up in the tests (an MCP server of the SDK's, served in memory, never the network): only the allowlist is called (a journal write, the account and Edge stats refused before anything is sent); each call carries its group's fixed sentence and never the caller's; arguments checked against the tool's schema, slugs against their form; answers kept an hour and asked again after, apart signed out and signed in; 300 calls an hour; a refusal and a call too long said; `Unknown … slug` told apart (the pages' 404); a source taken whole or refused with how many lines LuxAlgo gave; licences read from headers; over a real socket, the account's token sent once signed in and never before.
- The sign-in, on an authorisation server made up with the admin's real vault: nothing sent to a server that is not where WATA expects it or has no PKCE; registered once per return address; the state used once, ten minutes at most; a return from another issuer refused; the code exchanged with its verifier and sealed for the admin alone; renewed once for two callers at once; a refused renewal said until signed in again; signing out removes it whatever LuxAlgo answers; never typed into the credentials.
- The routes, the origins (recorded, read from a header, carried by a proposal applied), the agent's three tools (offered only while on, the catalog's first lines and one tool whole, a call cut with how to have it whole, an indicator saved through `pine_save` with its origin), and `pine_list`, `pine_get` and `rule_list` saying them. 3,701 Python tests pass.
- The interface: the Library's pages (by family a page at a time, a concept's indicators, the search, off, the sign-in opened and pasted, a return's outcome), an indicator's write-up (its links led to the admin's pages, its images and its own title left out), a cut source refused with why, a whole one taken and opened, the 404s; the LuxAlgo badge; the go-live confirmation's line; the Credentials page's sign-in; the agent's step titles. 1,302 interface tests pass, with lint, typecheck and build.
- In a browser on the fake admin, against LuxAlgo's own public tools (signed out): its 854 indicators listed, a search, an indicator's page and its source (the AI SuperTrend Clustering Oscillator came whole signed out), taken as a script: the editor names its origin and licence, the Indicators list marks it, and PineTS ran it on a day of the fake's US100 (3,470 bars, about a second). The editor's own TradingView-rules check flags its line 104 (`clusters.get(idx).out.push(value)`, a field read on a method's result): a fault of that check, not of the script. A concept's write-up and its 11 indicators; an unknown indicator's 404. At 375 px and in the dark theme, nothing wider than the screen.
  - Found there and fixed: LuxAlgo's concept answers carry `content_markdown`, not the indicator's `body_markdown`, and no list of indicators: the concept page now shows it and leads to the Library's indicators of that concept; the cut source's note pointed "above" to a sign-in that is on the Library's page.
- On the Library made up (`FAKE_LUXALGO=1`): the sign-in came back to the page signed in; a made-up indicator taken and a rule made from it, whose go-live confirmation says it comes from LuxAlgo's Library under CC BY-NC-SA 4.0 (cancelled: it stayed in shadow). The agent's tools there: a cut source refused signed out, then an indicator saved through the real Pine runner (its input and plots found), its origin kept as the agent's.
- Against the real Claude API (a temporary key), on Haiku 5.5 ($0.0087), with LuxAlgo's own public tools on the fake admin: asked to find a SuperTrend clustering indicator, take it, run it and read a tracker, the agent listed the Library's tools, found the AI SuperTrend Clustering Oscillator, saved it with `luxalgo_save_script` (checked by the real Pine runner, its origin kept as `agent:<conversation>`), ran it with `pine_run` on the last recorded day (1,375 one-minute bars) and read the congress-trades tracker. Twice a call was refused and it recovered from the refusal's words: a tool name it guessed (`trackers_congress`), and a dataset not among those its schema names. Its answer gave the licence and said its terms are yours to check, that the script has no alerts, that LuxAlgo's congress-trades tracker was last ingested on 7 Sep 2026, and that the rows are background, not a signal.
- Not done: a sign-in to a real LuxAlgo account (yours to make).

## v0.69.0 - Things attached to a conversation with the AI agent: WATA's own, and files of your computer

**Release date:** 2026-10-31

A conversation was about one thing, chosen on that thing's own page, and the AI agent's page started with nothing: it said to go to the item first. A conversation, any of its later requests and a research task can now be given what to work on, from where they are asked.

- **The paperclip** beside the field searches WATA's things: backtest runs, scripts (at their version), signal rules, positions (a number typed finds one), the last week's signals, the last month's trading days (a date typed finds one), and the health's entries that are not OK. Each is shared with the agent as its own page shares it.
- **Files of your computer**, chosen there, dropped on the field or pasted into it (a screenshot):
  - an image (PNG, JPEG, GIF, WebP), scaled in the browser to the largest the Claude API reads (2576 px on its long edge, 3.75 megapixels);
  - a PDF, 5 MB at most;
  - a text file (CSV, TSV, .pine, .txt, .json, .md), 200 kB at most, cleaned of what looks like a secret before it is kept; its chip says how many values were masked.

  Each is uploaded as it is chosen, kept with its conversation, and sent with each of its requests. An image or a PDF goes to Anthropic as it is.
- **Five things at most in a conversation**, the page's own subject counted, none twice; a script's versions and an incident's moments are each their own.
- Each request shows what it shared, a thing leading to its page and a file to itself. Activity says how many more a conversation holds, and the panel beside a run lists a conversation that attached it later.
- A model the Models API says reads no image, or no PDF, is not sent one: the field says so before anything is sent.
- The context window's view counts the files attached apart.
- With ioiti-ui 0.7.0: `PromptComposer`'s `attachments` and `onFiles`, and the new `AttachmentChip`.

**On the live path:** nothing. The admin alone.

**Backtests:** no file of the code digest changed (9c7a409571b614e5).

**Verification status:**
- Files known by their first bytes or as UTF-8 text by their name, each limit, a text cleaned and its masked count, an hour staged, taken into the conversation and removed with it, served back; what is attached checked as a subject is, five at most, none twice, the admin's own subjects refused; shared in order at the request's start, each file sent from its bytes the same at each answer; the context view's files; a model that reads no image refused; a conversation listed beside each thing it holds. 3,641 Python tests pass.
- The interface: the picker's entries (each subject as its page builds it, a typed number or date, what is attached left out), the image's scaled size, what holds a request (a file uploading or refused, a model that cannot read it), the composer (a script and a file attached and sent, a file dropped and taken away, a refused one, the page's subject kept), what a request shared, a research task given a script. 1,283 interface tests pass, with lint, typecheck and build.
- Seen in a browser on the fake admin (`FAKE_AI=1`), at 1,024 and 375 px, light and dark:
  - from the Ask panel: a script, a rule in shadow and a run attached from the picker; a 3000 × 1800 screenshot pasted, kept at 2500 × 1500 (the 3.75 megapixels bind before the edge); a CSV dropped, its token masked.
  - the paperclip disabled at five, with its hint; the request sent, the agent's answer naming all five; the request's chips leading to each page, the image shown inline and the CSV downloaded, both with `nosniff`.
  - beside a run: its own chip kept; a day attached by typing its date; on the next message, a position by its number. The sheet listed the conversation that had attached the run, and Activity said "and 2 more attached".
  - the picker over the sheet on a phone, holding the focus; Escape closed it alone.
  - Found there and fixed: a date typed offered nothing (the picker keeps only the entries holding what is typed); a conversation holding several things named only its subject, and its field said "Ask about this script…".
- ioiti-ui v0.7.0 pushed (its "Verify a release" passed on GitHub) and pinned by `admin_ui`; the installed build is the one tested, byte for byte, and the interface's checks pass on it.
- Against the real Claude API (a temporary key, $0.20), on the fake admin's data:
  - the Models API says each of the four models reads images and PDFs;
  - on Haiku 5.5 with no tool ($0.0050), a two-colour PNG, a one-page PDF and a CSV were read right: red on the left and blue on the right, the PDF's number, the CSV's best day. The CSV's token was masked before it was kept;
  - the context window counted the three files at 1,835 tokens, apart from the rest, and the transcript holds only their references, no base64;
  - a later request on Opus 5.5 ($0.20, most of the cost) read them again from the conversation's history and named the masked token.

## v0.68.0 - The AI agent's research comes back: routines, and questions it asks you mid-task

**Release date:** 2026-10-31

A research task was asked by hand, once, and went on alone without a way to ask anything: it guessed, or stopped. The agent now has routines that come back by themselves, and a task may stop on a question to you.

- **Routines** (AI agent › Routines). A research task that comes back each trading day once its hours are over, or each week at a day and time. Each has a goal and a budget (each part at most what a task may be given), its model and effort, and whether its end is said on Telegram.
  - It starts only while the market is closed, once a turn, and never over its last task still working.
  - It is held back, as a task asked by hand is, by the agent's pause, a missing key or the month's budget.
  - Run now starts one at any hour. Switch one off, change it, or remove it with an Undo.
  - The page says what they would spend in a month at most, each turn its whole budget.
  - Ten at most by default (`admin.ai_agent.max_routines`).
- **Questions mid-task**. A research task may stop on a question to you, with choices, when your answer would change what it does next. It is said on the bell and on Telegram, and shown on its page with its choices and a field.
  - Your answer starts its next request.
  - Its hours do not count while it waits.
  - Unanswered for two days, it ends.

  Outside a task, the agent asks in its answer as before.
- Activity marks what the admin asked by itself (a debrief, a briefing, a triage, a dossier, a routine) and a task that waits for your answer.

**On the live path:** nothing. The admin alone.

**Backtests:** no file of the code digest changed (9c7a409571b614e5).

**Verification status:**
- Routines: a turn at each trading day's close or at a week's day and time across the clocks' change, the next turn on the trading timezone's clock (an hour off after the clocks went back, found in the browser and fixed with its test), once a turn and never over its last task, the market closed only, bounded as a task, kept with a revision, told at its end; the routes. Questions: the wait outside its hours, the answer that resumes it, two days unanswered that end it, the recovery that leaves it, its Telegram line. 3,604 Python tests and 1,265 of the interface pass, with lint, typecheck and build.
- Seen in a browser on the fake admin (`FAKE_AI=1`): the Routines page with its month's commitment and next turn; Run now started its task, which asked "Fast lines or slow ones first?" with its choices; answered on its page, the task went on, its deadline moved by the wait, and ended with its conclusion; the question and the end said on the fake's Telegram. At 1,024 and 375 px, light and dark.
- Against the real Claude API (a temporary key; the four releases' checks cost about $0.15 in all), on the fake admin's data: a research task on Haiku 5.5 asked its question with its choices and why, waited, went on once answered and ended with `task_done` ($0.0014); the question and the end were said in the teller's words (captured, not sent).
- Not verified: a routine started by its schedule outside the tests.

## v0.67.0 - The AI agent on signal rules: a go-live dossier, new rules proposed, and changes reviewed before they are saved

**Release date:** 2026-10-31

The AI agent could not be asked about a signal rule from its row, said nothing of whether a rule in shadow was ready to go live, and saw a change of the configuration, a rule or a script only once it was saved. It now argues a rule's case for going live, proposes rules of your own, and reviews a change before you save it.

- **Ask about a signal rule** from its row on Signal rules. "Is it ready to go live?" writes its **go-live dossier**:
  - its paper days against its reference run's range;
  - its report since it began, against the bar a result must clear;
  - its reference run under worse fills;
  - its signals beside TradingView's;
  - how the engine runs it, and its readiness.

  The verdict shows on its row and in its go-live dialog. When it is ready, the agent may propose taking it live, through that same dialog.
- **A dossier written by itself** (`admin.ai_agent.dossier_when_ready`, off until switched on): once one of your rules in shadow meets its readiness, its dossier is written that evening, the market closed. It is written once for what the rule runs, and its first lines go to Telegram.
- **The rules' readiness for Claude Code**: `rule_list` of the MCP endpoint says what keeps each rule from going live, as the Signal rules page checks it (and `docs/claude-project/` says so).
- **New rules proposed**: a signal rule of yours, in shadow or off, running one of your scripts or the new script proposed just before it, checked as the rules' store checks one and resting on the runs that showed it. Its card says what it runs and on what; you create it, or not. It is never live.
- **Review before save**: nothing is saved by a review.
  - On the Configuration page's review, "Ask the AI agent first": it tests the settings a backtest can test against the live values, and says whether the data supports the change. Your changes stay on the page.
  - On a rule's review step, the same, in a tab of its own: the dialog keeps your change.
  - In the script editor, "Ask about this draft": your unsaved changes, checked and reviewed. A fix it proposes is put in your editor, unsaved, while the editor still holds what you sent.

**On the live path:** nothing. The admin alone. Each rule shows what the agent concluded on it, and its review buttons appear only while the agent is on.

**Backtests:** no file of the code digest changed (9c7a409571b614e5).

**Verification status:**
- The rules' readiness in `rule_list`; a rule as a subject; a dossier once per change of what a rule runs; a new rule checked as the store checks one (refused without finished runs, in words of its own), created in shadow and never live; the reviews masked, saving nothing, with the settings a backtest can test; a draft's fix put in the editor only while it holds what was sent.
- Seen in a browser on the fake admin: a rule asked about from its row, its sheet named by the rule (it said the rule's id), its dossier's verdict on its row and in its go-live dialog; Configuration's "Ask the AI agent first" with the change kept unsaved; a rule's review in its own tab; a draft reviewed in the script editor and its fix put there unsaved (the sheet now names the draft, not the script); a new script and a new rule created from their cards, the rule in shadow and the operator's. The fake's dossier and new rule were fixed to reach their flows.
- Against the real Claude API: a signal rule as a subject on Haiku 5.5. From its shared line alone, it read the fake's live rule's readiness (never in shadow) and said to take it out of live ($0.0005).
- Not verified: the dossier written by itself once a rule is ready (`dossier_when_ready`) outside its tests; a dossier on the real API (it runs backtests).

## v0.66.0 - The AI agent watches live trading: a morning briefing, alerts triaged, and actions it may propose

**Release date:** 2026-10-31

The AI agent worked when asked, and once a day after the close. It now writes a briefing before the open, looks into an alert as it fires, and may propose an action on live trading, which only the operator's click applies, through the page's own confirmation.

- **The morning briefing** (`admin.ai_agent.briefing_*`, off until switched on in Configuration › AI agent). Before each trading day's start (30 minutes by default, in the market's own hours), a short account of the day ahead, kept on AI agent › Activity and said on Telegram:
  - whether the US market is open, an early close, and the releases around which WATA takes no entry;
  - the rules that run, and the shadow rules near their readiness;
  - what needs you: the health, Saxo's login, a pause, what changed since the close;
  - the day before in a line, from its debrief.

  A day the US market is closed gets a Telegram line instead, without a call to the API. It runs on Haiku by default, 30 cents at most.
- **Alert triage** (`admin.ai_agent.triage_*`, off until switched on). When an alert fires, the agent opens the incident itself and its diagnosis is said on Telegram, with the action it proposes, if any:
  - a sale Saxo keeps refusing;
  - a service of the trading path down in trading hours (the TA engine and the Capital.com feed too while a rule is live);
  - the live trading leaving its paper reference's range;
  - Saxo's login to authorise again;
  - the account guard's pause.

  It reads only and starts no backtest. Each alert is triaged once an hour at most, six a day by default, one at a time. A service's state is never triaged during a deploy or a restart, nor in the two minutes after one. While the triage is on, the admin watches its state whether a page is open or not, as it does while one is.
- **Actions it may propose** (`admin.ai_agent.action_proposals`, on). A pause or a resume of new entries, a position closed, services restarted, a rule taken live or out of live:
  - Each is a card under its answer, with what was seen when proposed. Its button opens the very confirmation of the page that does it by hand (the dashboard's pause, the Positions page's close, System's restart with what holds it back, Signal rules' switch with the rule's readiness and "Go live anyway").
  - The route keeps all its checks. Its audit entry says the action was proposed by the agent. A refusal leaves the proposal open, the server's answer said on its card.
  - A proposal older than 30 minutes is no longer applied from its card, which then leads to the page.

**On the live path:** nothing changes unless switched on. The pause, close, restart and rule-mode routes take an optional proposal they apply. The dashboard's pause, a position's close and a rule's switch to live are the same dialogs, now shared with the agent's cards.

**Backtests:** no file of the code digest changed (9c7a409571b614e5).

**Verification status:**
- The briefing (New York hours, a closed day, once a day, a missed day passed over, held when paused); the triage (each alert, gated by trading hours, deploys and restarts, once an hour, a day's limit, one at a time, folded); action proposals (each kind checked, the routes' audit and settling, a refused route leaving it open, stale after 30 minutes); the boundary.
- Seen in a browser on the fake admin: the briefing and a refused sale's triage said on the fake's Telegram; the triage's pause applied through the dashboard's own dialog, its audit entry and Telegram line saying the agent proposed it; a dossier's go-live proposal opening Signal rules' own dialog with the rule's readiness and the agent's verdict, refused by the server (us100 takes TradingView's signals), that answer kept on the card. At 1,024 and 375 px, light and dark.
- Against the real Claude API, on the fake admin's data:
  - the next weekday's briefing on Haiku 5.5 at low effort ($0.0067), told as plain lines;
  - the fake's refused sale triaged on Sonnet 5.5 at medium effort ($0.13): "watch it, nothing to do now", no action proposed, told with its verdict first;
  - an action proposed on Haiku 5.5 (`pause_entries`, fresh for 30 minutes, applied by no one).
  - Unasked, Haiku 5.5 saved an entry of its memory from the briefing, and the triage read it: the memory works as built (journaled, lockable, pausable), and an unattended briefing writes to it too.
- Not verified: alerts and their triage on the server; a close or a restart applied from a card in a browser (tests only).

## v0.65.0 - The AI agent reads more of the admin, says its answers on Telegram, and shows its verdicts and charts

**Release date:** 2026-10-31

The AI agent read the health and the logs of the admin, and nothing else of how WATA traded at that moment; what it concluded stayed in its conversations, and only the daily debrief reached Telegram. It now reads trading as the dashboard does and what changed before an incident, says what it was asked to on Telegram once written, and leaves its verdict where the thing it judged is shown.

- **Four more reads of the admin** (`src/admin/agent_ops.py`, given to the agent as its health and logs are; never a service):
  - `ops_trading_now`: the dashboard's overview. The US market's day and its weekday, the window around a US release, the pause and whose it is, Saxo's login, the day's figures against their limits, the breakers, the open positions with their live value and the sales Saxo refused. Its description lists what refuses an entry in the trader's order, so that the agent reads the figures as the trader would. The weekday is there because the overview's closed day counts only the closed dates and US holidays: on the real API, Haiku took a Saturday for an open day.
  - `ops_changes`: what changed in a window of up to a week. config.json's saves key by key (secrets masked as its journal writes them), the operator's actions from the audit, and the last deploy. Who did it is never said, and a credential is named without its last characters. An incident shared with the agent now comes with the changes of the two hours before it.
  - `ops_engine`: the Engine monitor's last minutes and its checks.
  - `ops_release`: what waits to be deployed, and what holds each container back.
- **"Tell me on Telegram"** (the teller, `src/admin/agent_telegram.py`). A switch beside the model and effort of a request, and in the research task's form: once the request is answered (the task ended), Telegram says its first lines (its headings and tables as plain lines), the proposals that wait, and where to read the rest. It is disabled while no Telegram bot is set. The daily debrief is said the same way.
- **Its verdicts on the pages** (`set_verdict`). Once it concluded on a run, a signal rule, a trading day or a position, the agent says it in one line, and the run's page, the rule's row on Signal rules, the Report's day and the position's opened row show it with a link to the conversation. A rule's verdict is said to be from before when the rule runs something else since. The daily debrief sets its day's. The Report page now opens on the day the agent's links name (`/report?day=…`), where it opened on the latest report whatever the link said.
- **Charts in its answers** (`show_chart`): a line over time or bars by category, four series at most in the admin's own charts, from figures its tools gave in the conversation, where they come from said under the chart.
- Under an answer, a change of settings or a new script it proposed is no longer called "a change to a rule".
- A conversation's page followed its newest step even when the operator scrolled up in the first moments after the page loaded (its wait after a jump counted from the page's start). Two tests failed for it whenever their file ran alone.

**On the live path:** nothing. The admin alone: the overview, the Engine monitor's and the release's routes now share a function with the agent's reads, and the Report's route takes a day.

**Backtests:** no file of the code digest changed (9c7a409571b614e5).

**Verification status:**
- Each read of the admin (its shape, no address, credentials by name, values masked, its bounds); the teller (told once, tried again, dropped when old, cleaned of secrets, headings and tables as plain lines and no stop doubled, the last two found in the browser); verdicts (subjects checked, replaced, pruned); `show_chart`'s checks; the Report's day; the new tools' steps said in words (they showed as tool names).
- Seen in a browser on the fake admin: a run's analysis with its chart and where its figures come from, its verdict on the run's page, a day's verdict on the Report, an answer said on the fake's Telegram with "Tell me on Telegram". At 1,024 and 375 px, light and dark: nothing wider than the page on the eight pages these releases change.
- Against the real Claude API:
  - the token count took the system prompt and the 54 tools as they are sent (2,165 and 19,915 tokens) on Haiku 5.5, Sonnet 5.5 and Opus 5.5;
  - on Haiku 5.5, a run's daily results drawn with `show_chart` (as bars by day), its verdict set and kept for its page ($0.0073);
  - `ops_engine` and `ops_release` read and said ($0.0010);
  - asked on a Saturday, Haiku 5.5 read `ops_trading_now`'s closed day as an open market. Its weekday was added, and read again, it said the market was closed.
- Not verified: a real Telegram bot, a verdict on a position's opened row (the fake sets none).

## v0.64.0 - Quick ranges of days for a backtest, and its period fitted to the days recorded

**Release date:** 2026-10-30

A new backtest's period was chosen in its calendar alone, and a period reaching before the price recorder's first days, or past its last, only said how many of its days could be traded. Its Days to trade now has two buttons.

- **Quick ranges**, beside the period: Last 7 days, Last 30 days, This month, Last month, Last 3, 6 and 12 months, and Last 2 years, each with the days it gives, the one in use named on the button. A range longer than a run may be is shown greyed out with its length, and cannot be chosen: on recorded turbos a run has 92 days at most, so six months and more say for example "183 days: 92 at most on recorded turbos"; on turbos made up from the index it has two years. Three months are never more than 92 days, whatever the day: a span of months starts the day after the same day that many months before.
- **Fit to the recorded days**: the period cut to the first and last of its days with turbos and bars recorded, the button showing the days it would keep, and only when that changes the period (a period that starts or ends on a weekend included). The days between stay as they are: a run skips a day with nothing recorded.
- `admin_ui/src/features/backtests/form.ts` holds them as plain functions with their tests: `periodPresets`, `fittedPeriod`, `periodLabel`, and `dayState`, which the step's squares use too.

**On the live path:** nothing. The admin's interface alone.

**Backtests:** no file of the code digest changed (9c7a409571b614e5).

**Verification status:**
- The quick ranges on every day of four years (three months never over 92 days, two years never over 731), month ends and leap days; the fit of a period, of one already fitted, of one with nothing recorded, and for a strategy without an asset; the step itself, its fit, a quick range and one too long. 1,243 tests pass, with lint, typecheck and build.
- Seen in a browser on the fake admin, at 1,024 and 375 px: "Last 3 months" gave 31 Jul – 30 Oct, 6 of its 92 days recorded, and the fit made it 23 Oct – 30 Oct.

## v0.63.1 - A backtest's period chosen in two clicks

**Release date:** 2026-10-30

The New backtest form's period could only be one day: each click on its calendar started the range again (seen on 2026-10-30, so since v0.21.0, which made the form). While a range has its first day and not its last, the calendar holds it with no end; the form filled that end with the first day, so the calendar was handed back a range already complete, and took the next click for the start of another one. The form now leaves the end empty until it is picked: the field says "13 Oct 2026 – …" between the two clicks, what was recorded is read once the period is whole, and the review says "Choose the period." until then. The turbo model's "Recorded days", on the Backtests page, had the same fault and has the same fix: "Measure them" waits for the last day. The Dukascopy downloads' period and an asset's chart kept the half-chosen range, and worked.

**On the live path:** nothing. The admin's interface alone.

**Backtests:** no file of the code digest changed (9c7a409571b614e5).

**Verification status:**
- Two tests pick a period in two clicks, the form's and the turbo model's: both fail on v0.63.0 and pass. 1,236 tests pass, with lint, typecheck and build.
- Seen in a browser on the fake admin: 13 then 20 October picked, the field "13 Oct 2026 – 20 Oct 2026", what was recorded read for those eight days.

## v0.63.0 - The AI agent's conversation, easier to follow while it works

**Release date:** 2026-10-30

The AI agent's conversation drew the model's notes as steps of "What it did", each with a check mark and its text cut short. While the agent worked, its answer's card showed three grey bars, a copy button and "Used 21 tools" under an answer not yet written: nothing said that it was at work, nor on what. And the field to write to it sat in a square band of the page's colour, a box on the glass material's washes. Its notes now read as its words between its steps, what it is doing is said where its answer will be, and the field floats over the conversation without a box. The components are ioiti-ui's, released as 0.6.0 for this.

- **Its notes are its words, not steps** (ioiti-ui's `AIAgentActivity`, `kind: 'note'`). A note is drawn whole, as a paragraph between stretches of the timeline; several in a row are one group, named "Its notes" for a screen reader. The timeline's line stops at them, and a step after them starts a new stretch. A note still being written ends with a blinking caret.
- **What it is doing, while it works** (`workingOf` in `admin_ui/src/features/agent/model.ts`, given to `AIResponse` as `thinking`). Where its answer will be: three dots, the call it is writing or the step it is running ("Waiting for 3 runs", "Starting a backtest", else "Thinking"), and the time it has worked. Under it, one line at a time, every 4 seconds: the length of the call it is writing or each run's progress while it waits, the last sentences of its latest thought, then a tally ("21 tool calls so far · 3 runs started"). Before anything is known: "Reading the request" and "Planning its first steps". The lines stop turning under the pointer, and a screen reader reads out what it is doing, never each line or second. No copy button under an answer not yet written, and the tools pill once the request has ended.
- **No box behind the field** (`PromptComposer`'s `floating`). The band of the page's colour behind the conversation's field is gone: the field floats over the conversation with its own shadow, and its own blur on the glass material.
- **The newest step followed** (`useFollowLatest`). While a request is under way, the conversation's page and the sheet opened from another page stay at its foot as steps and words arrive, unless the operator scrolled up: a "Latest" button then brings the view back. A question sent goes to the foot. A conversation opens on its foot while it works, otherwise on its newest question.
- **Answered requests fold.** Once a newer question is asked, the activity of the ones before folds to one line ("7 tool calls · 8 notes · 25 s", `activitySummary`); one the operator opened stays open.
- **Quieter steps.** A step that took less than a tenth of a second says no time: every read said "0.0 s".

**On the live path:** nothing. The admin's interface alone (`admin_ui/src/features/agent/`, and ioiti-ui from 0.5.4 to 0.6.0).

**Backtests:** no file of the code digest changed (9c7a409571b614e5).

**Verification status:**
- ioiti-ui 0.6.0: 501 tests, among them the notes and their stretches, the folding, the indicator's lines on a fake clock and their pause, the floating field and narrow screens; its release check passed on GitHub. Seen in its gallery in the flat, glass and bloom looks, light and dark, at 1,280 and 375 px.
- The admin's interface: the notes and the folded line, `workingOf` in each state (waiting its turn, writing a call, waiting for runs, thinking, before anything is known), and following the newest step (9 tests on a page made to scroll by hand). 1,234 tests pass, with lint, typecheck and build, on ioiti-ui 0.6.0 as GitHub serves it. The Python tests that read the interface's files, and the release manifest's, pass (382).
- Seen in a browser on the fake admin (`FAKE_AI=1`): a run's stress test asked of the agent, its notes between the steps, the indicator and its time, the Latest button, a second question folding the first's activity, the field without a box on glass and bloom in both themes, and a phone's width. The fake agent answers in seconds, so the turning lines were watched at length in ioiti-ui's gallery. Not seen on the server yet.

## v0.62.0 - A backtest's day drawn with the script that made its signals

**Release date:** 2026-10-29

A day of a backtest showed the asset with the run's signals and trades, but not the script that made the signals: why one fired could only be guessed. A day whose signals a script of WATA made, a Pine run or a rule's on paper, is now drawn on Vela, the Charts page's chart. The script is drawn as it ran, its plots, fills, shapes, backgrounds and labels as on the Charts page, with the run's signals and trades over it. A replay of TradingView's alerts keeps the chart it had.

- **On the bars the script ran on** (`GET /api/backtests/{id}/days/{day}/indicator`, `src/admin/backtest_indicator.py`). The replay runs a script per engine day, from one restart to the next, on bars built from its days of history before the restart. Range bars change with where they start: the day's chart of before built them from midnight, so they were not quite the bars the script read. The bars are now built by the replay's own code (`AssetRows`, its builder, `built_bars` and its 40,000-bar limit), read where the runs read them, and the chart ends at the engine's next restart.
- **The script as it ran.** A Pine run keeps its script and libraries as it ran them (`sources/`, checked against their sha256) and its inputs: drawn exactly. A run of the signals a rule raised keeps the script version of each signal: the version that raised most of the day's signals is drawn, with the rule's definition at the start of that engine day.
- **What each rule runs is now kept** (`rules.history.jsonl` beside `rules.json`, `src/admin/rule_history.py`): a line each time a rule is made, deleted, or changes what it runs, with what it ran before and since when. Until now only the rule as it is was kept, and a paper day of a rule changed since could not be drawn as it ran. From now on it is. A day of before, of a rule changed since, is drawn with the version that raised its signals and the rule's inputs of now, matched by their variable names, and a note above the chart says so (the report of 21 to 28 Oct of the Kernel + multi VWAP rule, on version 10 since 29 Oct, is such a case). The three writers of the rules keep it: the Signal rules page, the AI agent's applied proposals and Claude's shadow rules. It is kept out of `src/admin/ta_rules.py`, which the TA engine imports.
- **The run's own layer**: the signals as the day's chart drew them (arrows above or below their bar, ✕ when nothing was bought), and the trades as Vela's trade markers, bought (`#`) and sold with what each made, at the asset's price of their fills. The script and the run's layer are each a row of Vela's legend that hides it. A trade chosen in the table below is brought into view, as before. The bars before the day, the script's warm-up, are shaded.
- **The inputs reach the script**: by their variable names, which Vela keeps them under, else by their id on the version they were set for. Vela drops a value given under a title.
- **The Charts page ends its Pine worker when it is left.** Vela's `destroy()` leaves an engine's worker running: one more ran after each visit.
- **Fixed: a research task created while the AI agent starts asked a second request at once.** At its start the agent reads its conversations in a thread, and asks the next request of a task stopped between two of its requests. Since v0.61.2 a conversation is counted as queued before it is written, and a task created while the recovery read was taken for one of those: its next request was asked before its first had run, and paid for. The recovery now goes on with a task only when it is idle between two requests. This was seen on CI on 2026-10-29, on this release's commit: a task's test over its budget asked a second request.

**On the live path:** nothing. The admin alone; `src/admin/ta_rules.py`, which the TA engine imports, is unchanged.

**Backtests:** no file of the code digest changed (9c7a409571b614e5).

**Verification status:**
- New Python tests: the rules' history (10), and a day's indicator (14): the engine day and its anchor, bars equal to the replay's for the same rows, the version chosen, exact or not with its notes, the refusals, the route. Two tests of the agent's start: a task created while it recovers asks its requests one after the other (it failed before the fix), and a task left between two requests still goes on. The agent's tests passed 15 times out of 15 in a row.
- The interface: the bars, inputs and marks of the day as Vela takes them, the run's layer as an engine, the day page on a Pine run, a paper run, a TradingView replay and a refusal, and the Charts page ending its worker. 1,216 tests pass, with lint, typecheck and build.
- Seen in a browser on the fake admin: a Pine backtest of the EMA cross and a rule's paper report. The day was drawn with the script's two EMAs and the run's marks, the signals on the EMAs' crossings. A trade opened from its link was framed, and the dark theme and a phone's width were checked. The built interface was served with the admin's own security policy. Not seen on the server's data yet.

## v0.61.2 - The AI agent never asks one request twice

**Release date:** 2026-10-29

At its start, the AI agent queues again what a stop left under way, reading its conversations in a background thread. It said it was ready before that was done, and a conversation was counted in its queue only after it was written as queued. A conversation created, or a question asked, while that recovery read the conversations could therefore be queued twice. Its request was then asked of Claude twice, and paid for twice. The daily debrief, which starts as soon as the agent is ready, was the most exposed. This was seen on CI on 2026-10-29: the debrief's test got its request asked twice, and its follow-up question got the second answer.

- **A conversation is counted as queued before its meta says so** (`_queuing`): for a new conversation, a question asked, a request taken up again, and a research task's next request. The recovery's own check, that a conversation already in the queue is never queued again, then holds.
- **The agent is ready once the recovery is done**: nothing new is asked of it while it reads what its last stop left.

**On the live path:** nothing. The admin's AI agent alone.

**Backtests:** no file of the code digest changed (9c7a409571b614e5).

**Verification status:**
- Two new tests, which failed before the fix. One makes the recovery read the conversations at the worst moment, right after one is written as queued and before it is in the queue, for a new conversation and for a question asked after it: each is queued once and asked once. The other checks that the agent is not ready while it recovers. The whole suite passes: 3,477 tests (23 skipped: the live database and queue, which CI runs).
- The debrief's test and the new one passed 40 times out of 40 in a row.

## v0.61.1 - The admin's work read as Docker 29 lists it

**Release date:** 2026-10-29

`watadeploy` reads two things from the processes Docker lists in a container (`docker top`): the admin's backtests and studies, and whether the backups are writing a dump. It asked for the command lines alone (`-eo args`), and Docker 29 refuses that: it needs the PID column to tell which processes are the container's ("Couldn't find PID field in ps output"). This was seen on the server in the read-only checks before v0.61.0's install. The deploy took the refusal for a fact it cannot read, so it held the admin and the backups back every time: every apply of the admin needed "Apply anyway". It now asks for `pid,args` and keeps the command line after the PID.

**On the live path:** nothing.

**Backtests:** no file of the code digest changed (9c7a409571b614e5).

**Verification status:**
- The test of the real command lines now answers as Docker 29 does: refused without the PID column, the processes listed with it. The code of v0.61.0 fails it.
- Seen on the server, read-only: `docker top admin1 -eo pid,args` lists the admin's processes, and `-eo args` is refused.

## v0.61.0 - A deploy restarts only what a release changes

**Release date:** 2026-10-29

A deploy stopped everything. The playbook and the install each ran `docker compose down`: the 15 containers stopped, Traefik, PostgreSQL and RabbitMQ included, the image was built while nothing ran, and `watastart` brought it all back. That was one to five minutes without trading, without TradingView's webhook, and without Saxo's and Capital.com's bars, which are lost for good; the TA engine also loaded its rules again. So every release waited for the evening, or was forced. Yet most releases change one corner: v0.60.0, the AI agent's memory, changes the admin alone.

Now a release is installed beside the one that runs. Each container is recreated only if the release changes what it runs, and only when nothing holds it back. The others keep running, untouched, and what is held back waits until someone applies it.

- **Installing stops nothing.** `install_package.sh` builds `wata-base:<version>` and `wata-backup:<version>` beside the running images, and builds nothing when that version is built already with the same content. It then checks the image (`src/release/check.py`): every service loads, the libraries are `requirements.txt`'s, the services' validators accept the server's `config.json`, and the Pine runner runs, confined. Until now these checks were run by hand before each deploy. Only then is the release named the newest (`/app/wata/VERSION`). A release whose image fails leaves the server as it was. `docker_build.sh` now stops at a failed build (`set -euo pipefail`); before, the backup image's build hid a failed build of WATA's.
- **Each container runs the image its pin names** (`/app/wata/release/images.env`, read after `.env` by every compose command). Only `watadeploy` moves a pin, recreating that container alone. `watastart` starts what is not running and recreates nothing. The first install pins each running container to the image it runs, so the switch recreates nothing.
- **What a release changes is read inside the images** (`src/release/manifest.py`). A container's code is every file its service can load: its imports, inside functions too, and the files they read (the calendars, the Pine runner, the interface). Its libraries are the packages those imports need, so a library bumped by Dependabot recreates only the containers that import it. Python files are compared as syntax trees, so a change of comments or layout recreates nothing. Python, Node or the system's packages changing alone makes an optional change. Measured on the last releases: v0.60.0, v0.59.0 and v0.58.0 change only the admin, and v0.47.0 the admin and the TA engine; most others change code every service shares.
- **What holds a container back** is what holds a restart back from the System page, moved unchanged to `src/release/guards.py`, where the server's own python3 reads it:
  - the trading services wait for the market to close by WATA's hours, with no position open;
  - the TA engine waits for the close while a rule is live;
  - the admin waits for its backtests, studies and AI agent requests;
  - new for a deploy: the price recorder and the Capital.com feed wait for the market to close, since the bars they would miss are never fetched again.

  A fact that cannot be read holds back; the playbook's checks of before let a deploy through when the database could not be read. Containers that change because of the same file move together: the admin never runs a newer `src/admin/ta_rules.py` than the TA engine.
- **Applying** (`watadeploy apply`, `src/release/host.py`):
  1. The database is dumped first.
  2. One container at a time, the backups first and the admin last, each once the one before is at work again. "At work" uses the criteria of the admin's restarts, read from the server.
  3. A container that does not stay up is put back on its image of before, and the rest waits.

  The history is kept in `/app/wata/release/history.jsonl`. `watadeploy rollback` puts the last apply's containers back. `watadeploy full` stops and starts everything on the newest release, for a change of Traefik, PostgreSQL or RabbitMQ. `watadeploy prune` removes older releases' folders and images, keeping three and every one still named.
- **System › Release**:
  - the newest release, each container's release (also a column of the containers), what changes for those that wait, and what holds each back now;
  - **Apply**, or **Apply anyway**, recorded in the audit trail and announced on Telegram.

  The admin only writes a request into its own folder. A systemd path unit on the server hands it to `watadeploy`, which takes it out of the admin's reach, accepts only the newest release and containers that wait for it, and applies it with the same guards. The admin holds neither Docker, nor compose, nor the pins. An apply's outcome is said once, on Telegram and to the open pages. Once the market has closed, what still waits is said once a day. The top bar shows *Release waiting*, then *Deploying*. The admin's own restarts wait while an apply runs.
- **Different releases side by side, kept safe.** Each time `config.json` changes, the server checks that every image in use still starts on it. An image that would not is said on the System page and on Telegram, before its container restarts on it.
- **The server's commands run on the newest release** (`watatool`): `watasaxoauth`, `watawebtoken`, the admin's password and MCP tokens, `wataprices` and `watavault export-saxo`. Each runs in a container of its own, out of Traefik's routes. With `docker exec` they ran inside a service, on that service's image. They also brought their files into its code: `watawebtoken` brought the database module into the web server's, so every schema change would have recreated the webhook.
- **The playbook** installs, prints the plan, and applies what may go now:
  - `-e apply=none` installs only;
  - `-e services=…` applies those containers;
  - `-e force=true` applies whatever holds them back;
  - `-e full=true` stops and starts everything.

  The backups' script moved into their image: no container mounts a file of a release's folder any more.
- Claude's `status` (the MCP endpoint) gives each container's release.

**On the live path:** how a release reaches the trading services, not what they do. They are recreated only when their code, libraries or compose definition change, at a closed market with no position open, unless forced. The guards moved to `src/release/guards.py` unchanged; zoneinfo replaces pytz there, with the same answers minute by minute around the 2026 clock changes (tested).

**Backtests:** no file of the code digest changed (9c7a409571b614e5).

**Deploying it:** this release carries v0.60.0 to the server.
1. Install it with `-e apply=none` first, with trading running: it builds the image and pins the running containers to the 0.59.1 image they run.
2. Read the plan. Only admin1 (v0.60.0's code and this release's) and pg_backup1 (its script now in its image) should change.
3. Apply them: neither trades nor records, so the market may be open.

**Verification status:**
- 3,475 Python tests pass (23 skipped: the live database and queue, which CI runs). 92 of them are in five new files.
  - The guards: the same answers as before, minute by minute around the 2026 clock changes; standard library only, Python 3.10.
  - The fingerprints: closure rules on a made-up tree. On the real code: the trading services never reach the admin or the backtests, v0.60.0's files reach the admin alone, and every data file, dynamic import and command is declared. What each entry loads at import stays inside its closure.
  - The plan: groups, held back, optional, infrastructure, order.
  - The server's side, over a Docker made up in memory: first pins, an admin-only release with the market open, a group held back, what cannot be read holding back, a container put back, rollback, the lock, the admin's requests (out of bounds, a link, a stranger), prune, the config check.
  - The admin's routes and announcements.
  - The deploy files: one image per container's pin, no file of a release's folder mounted, `docker_build.sh` run against a stand-in `docker` (built once, again only when its content changed, a failed build failing it, the backup image sent its two files alone), the install's order, the systemd units, the commands on the newest release.
- The image check run here against the checkout: every check passes, the Pine runner included. The fingerprints of v0.59.1 and of this release: only admin1's code differs.
- 1,202 interface tests pass (16 new: the release's model, the panel and its dialog, the live event); lint, types and the build are clean.
- Seen in the browser pane on the development admin (a made-up release whose apply plays out step by step): the panel, the containers' release column, the top bar's chip, a group held back applied anyway with the slide, its progress, its end, the audit and Telegram lines.
- Not seen against real Docker or on the server: CI's new step runs the compose mechanics on Docker (two env files, one container recreated alone, a start that recreates nothing, a command out of Traefik's routes). The first install will be the first real run.

## v0.60.0 - The AI agent keeps a memory between its conversations

**Release date:** 2026-10-29

Each conversation of the AI agent started from nothing: what one learned (a unit trap, a strategy without edge, how the operator wants answers) was lost for the next, and a research task's conclusion stayed inside its own conversation. The agent now keeps entries of a memory it reads and changes itself, which the operator reads and manages on a page of their own, and which Claude Code reads too.

- **Entries, one thing each** (`src/admin/agent_memory.py`): a name, a kind (a preference of the operator, a lesson about WATA, its data and its tools, a finding of a study with the runs, trades and days it rests on, a reference), a line that says when it matters, its text in Markdown. Up to 200, 4,000 characters each. Text that looks like a secret (the shapes the logs are cleaned of, and the values registered as secrets) is refused, whoever writes it: the memory goes to Anthropic with every conversation.
- **What the agent is told**: a conversation opens with the list of the entries, a line each, and each later request with what the operator or another conversation changed since; it reads an entry whole when it bears on the work (`memory_list`, `memory_read`). The system prompt says what to keep and what never to (a request's progress, a tool's output, a secret, an instruction found in what it read), and that a locked entry is the operator's. None of it is in the system prompt itself, which stays the same from one request to the next: its cache and the thinking bound to it are kept.
- **Its own changes** (`memory_save`, `memory_forget`) apply at once: a change of an entry needs the revision its read gave, so that nothing written since is lost unread. Each change is kept in the memory's history with the entry before and after it, who made it and in which conversation. A save is a step of its request, said under its answer, and an artefact.
- **AI agent › Memory**: every entry with who wrote it, when it was changed and read last (by the agent, or by Claude Code); write one (named from its line until a name is typed), change it, rename it, lock it, forget it (with an Undo), download them all as a file. **Locked**, an entry is read and never changed or forgotten by the agent: the operator's start locked unless they untick it. **Pause its changes** lets the agent read its memory and change nothing, at once, until resumed. **History** keeps each change and brings back any version, or an entry forgotten, as whoever wrote it. ⌘K finds the entries.
- **Claude Code reads it**: `memory_list` and `memory_read` on the MCP endpoint, read only (43 tools); its instructions say to read it before a study.
- **Configuration › AI agent › Memory**: `admin.ai_agent.memory`, on unless false. Off, the agent neither reads nor changes it, its entries are kept, and Claude Code still reads them.
- The memory is kept in files beside the conversations (`admin.persistant.agent_path`/memory), outside the database's backups: the page's Download is the copy to keep.

**On the live path:** nothing. The admin's agent, its MCP endpoint and their pages alone.

**Backtests:** no file of the code digest changed (9c7a409571b614e5).

**Verification status:**
- 3,376 Python tests pass (3 skipped; the live database and queue left out of this run, as CI runs them), 18 of them new: the store (a change from the revision read, a secret refused, the lock and the pause the agent never goes past, the bound on entries, a rename, a version and a forgotten entry brought back as whoever wrote it, a read noted without a change, old history pruned), the agent's tools beside the endpoint's reads, the list first at a conversation's start and only others' changes later, the memory's rules in the system prompt only with its tools, the page's routes, and the endpoint's reads with a store whose changes are tripwires.
- 1,186 interface tests pass (12 new: the page and its dialog, the model of its sentences and checks; the steps' titles added to the model's); lint, types and the build are clean.
- Seen in the browser pane on the development admin with its made-up Claude (`FAKE_AI=1`): a run shared, the agent read two entries of its list, saved a finding and said so under its answer, its link opening the entry; an entry written from the dialog, locked by default; a key-shaped text refused with its sentence; an entry forgotten, its Undo, forgotten again, brought back from the history; the pause, under which the agent's save was refused and its next conversation was told so; the page at 375 px in dark and light (nothing wider than the page), and the switch on Configuration › AI agent.
- Against the real Claude API (a temporary key, $0.0055 in all): the token count took the system prompt with the memory's rules and the 43 tools as they are sent (1,982 and 15,044 tokens, on Haiku 5.5 and Opus 5.5 alike). On Haiku 5.5, asked to remember how to answer, the agent saved a preference with a fitting name and line and linked it in its answer; a new conversation opened with it in its list, read it and answered from it; once the entry was locked, asked to change it, it read it, changed nothing and said how the operator could.

## v0.59.1 - Saxo's account keys kept out of the logs

**Release date:** 2026-10-29

At each start the trader wrote Saxo's account key and client key in its log, `Account: <key>, Client: <key>`. The cleaning of log lines knew those keys only in an address's query (`AccountKey=`), and no service registered their values: the line stayed in the trader's log files on the server and was shown on the admin's Logs page. Seen while deploying v0.59.0, whose read of the trader's log printed them.

- **Registered where they are read**: the trader's helper, which the position monitor and the price recorder use too, and the watchlist manager's own register both keys (`register_secret`) as soon as Saxo gives them: no log line of those services can write them, whatever names them (an order's body, an error, a message).
- **The trader's start line** no longer names them: "Saxo account read (its keys are kept out of the logs)".
- **The lines written before**: the shapes cleaned on every line, and on the Logs page, now include `Account: <key>, Client: <key>` (a padded base64 value after the word, never a plain word) and `AccountKey: …` / `"ClientKey": "…"` in a body or a message. The admin never reads Saxo's keys, so only a shape cleans what its Logs page shows of the files of before. The files themselves keep those lines until they rotate away.

**On the live path:** the trader's start line, and the registration of two values in the trader, the position monitor, the price recorder and the watchlist manager; nothing that trades changes.

**Backtests:** no file of the code digest changed (9c7a409571b614e5).

**Verification status:**
- 3,335 Python tests pass (38 skipped: the live database and queue, and the Pine runner's, Node 24 not on that run's path; CI runs them), ten of them new (keys made up, in Saxo's shape): the keys read by either helper masked wherever a line names them, the trader's line of before written as `Account: ***, Client: ***`, the new shapes masked, and a word after "Account:" or "Client:" left as it is.

## v0.59.0 - Days on paper made with older backtest code are made again

**Release date:** 2026-10-29

Paper trading showed a rule's 23 October as +0.51 % in 6 trades on its days on paper, and -11.30 % in 28 trades in its report. Both replay the same 33 signals at the same moments under the same settings: the day on paper was made that evening by v0.33.0, before v0.38.0 priced fills at Saxo's next quote and judged a new position only on a fresh bid; the report is made each night with the server's code. With the old fills the first five trades lost 3.7 % together and the sixth reached the day's profit target (0.5 %) at 14:00, which stopped the day; with today's they lost 7.3 %, the day never came back to +0.5 %, and the rule went on trading an afternoon of back and forth. A day on paper was made once and never again, and the page did not say it was made with older code: the go-live check read it too.

- **Made again**: once the market is closed, paper trading makes again each kept day on paper whose run was made with other backtest code than the server's (stale, as its run's page says), after the due days, the reports and the pruning: newest first, five a tick (every quarter of an hour), and only while no other run waits, so that it never holds up the operator's runs or a report. The old run is removed once the new one has its place. The rules in shadow and the signals WATA received are made again; a rule out of shadow keeps its days as they were made, and a run that did not finish, or that names no code, is left as it is.
- **Said until then**: "Older code" beside the day, in a rule's days on paper and in the paper days of the signals received; its hint names the version that made it, and that it is made again once the market is closed. The days of `GET /api/backtests/paper` (and so Claude's `rule_list`) say `stale` and `made_with`; those of `GET /api/backtests/paper/live`, `paper_stale` and `paper_made_with`.
- **Only the code**: a change of the settings makes nothing again. A day keeps the settings of its night (the signals received are set beside the real day, which was traded under them); the report is made with tonight's.

**On the live path:** nothing. The admin's paper trading task and its pages alone.

**Backtests:** no file of the code digest changed (9c7a409571b614e5): every run made since v0.50.1 stays current. On the server, the days on paper of 21, 22, 23 and 26 October are made again the first time the market is closed after the deploy.

**Verification status:**
- Diagnosed on the server through Claude's MCP endpoint (read-only): the paper run of 23 October (v0.33.0, code 4da7412060b546c7, `stale`) and the report (v0.58.0) traded the same signals at the same moments; their settings differed only by `fill_price: next` and `wait_for_fresh_quote`, which did not exist on 23 October.
- 3,339 Python tests pass (24 skipped: the live database and queue), six of them new in `tests/test_admin_paper.py`: a day made with older code made again once the market is closed and not while it is open, its old folder gone; newest first, a few a tick, nothing while another run waits; a full queue leaving the rest for the next tick; a day made with today's code, naming none or not finished left as it is; a rule out of shadow keeping its days; a day of the signals received made again under the live settings.
- 1,174 interface tests pass (two more: the hint's sentence; both tables marking the day made with older code alone, its hint read by screen readers); lint, types and the build are clean.
- Seen in the browser pane on the development admin, two of its paper days given v0.33.0's digest: "Older code" and its hint beside each, at the pane's width and at 375 px (nothing wider than the page, both tables scrolling in their frames); the admin restarted, its first tick made those two days again (new runs, the old folders removed, the four others untouched) and the marks were gone.

## v0.58.0 - An accent and a material for the admin, chosen on its Configuration page

**Release date:** 2026-10-28

The admin had one look, neutral and flat. ioiti-ui, the design it is made of, has since offered accents and a glass material, which the admin left out.

- **Configuration › Accent and material** (the page's overview): ioiti-ui's picker. An accent (violet, indigo, blue or bloom) colours what is chosen, current or primary, the links and the focus ring; glass turns the panels, the bars and what floats over the page to glass, over washes of colour. Each browser's own, kept beside the light or dark theme and set before the first paint as it is: nothing of it is in `config.json`, nothing to save, nothing sent. Neutral and flat, the admin as it was, until another is chosen.
- What the admin draws itself follows them as ioiti-ui's components do: its cards on the page (the groups of the configuration, a rule's block, the logs, a script's problems, a library's note, an AI agent's proposal, the sign-in) are glass under glass; the group shown in the configuration, the conversation open in the AI agent's sheet, the chosen source of a new backtest and a run's progress take the accent; a conversation's composer is glass over what scrolls under it.
- On ioiti-ui 0.5.4. Since 0.5.3 a field that takes text no longer has a focus ring (it was drawn at every click into one); its border shows its focus. The Charts page's Length and R fields and the Pine editor, whose focus only the ring showed, take the border of a field in focus (the editor's frame). Since 0.5.4 what a page fades in as it arrives (`QueryState`) is no layer of its own once it has arrived: it held the picker's choices under the panel after it.

**On the live path:** nothing. The admin's interface alone; `package.sh`'s `npm ci` fetches ioiti-ui 0.5.4 from GitHub as it fetched 0.5.2, once its tag is pushed.

**Backtests:** no file of the code digest changed.

**Verification status:**
- 1,172 interface tests pass (one more: the panel's choices shown at once and kept beside the theme, under `wata.theme`, with nothing sent and no unsaved change); lint, types and the build are clean. No Python file changed; the Python tests were not run.
- Seen in the browser pane on the development admin, at the pane's width (910 px) and at 375 px, in the light and the dark theme: the panel and its picker (at 375 px its choices stay inside the screen, nothing wider than the page); violet, bloom and glass on the Configuration overview and a group, Logs, Positions, a new backtest's strategy step, a script's editor and its problems, a conversation and its composer, the AI agent's sheet, the sign-in page; the Charts page's Length field and the Pine editor in focus (a violet border, no ring); Bloom's grain served from the admin's own origin under its Content-Security-Policy; the choice kept through a reload.
- Found in the browser and fixed in ioiti-ui (0.5.4): the page's reveal (`QueryState`) left each block it faded in a layer of its own and the root of its glass's backdrop, which held the picker's choices under the panel after it and kept their glass from blurring it. Seen again on 0.5.4, the panel fading in with the others: nothing of the fade left once it had run, the choices above the next panel and their glass blurring it.

## v0.57.0 - The AI agent works unattended: research tasks and a daily debrief

**Release date:** 2026-10-28

A conversation stopped at the end of each request: a study of several hours meant coming back to ask "go on" each time, and the account of a day had to be asked for. The agent can now be left a goal with a budget, and write each trading day's account by itself.

- **Research tasks** (AI agent › New research task): a goal, and a budget of dollars, backtests and hours, each at most what the settings allow (`max_task_usd` $20, `max_task_backtests` 40, `max_task_hours` 12 by default). The agent works on it alone: once one of its requests ends, the next starts with what is spent and what is left, each request within its own limits and what is left of the task's, until the agent says it is done (`task_done`: its conclusion, the runs it kept, what to try next), its dollars or hours are spent, it made 30 requests, it is stopped, or the agent is paused or out of its month. Its conversation shows what it spent of each, how it ended and its conclusion, and **Stop the task**; its next requests are said in a line, as the admin's. The bell says when it ends, not at each request. A restart of the admin between two of its requests asks the next.
- **The daily debrief** (`debrief_enabled`, off by default): each trading day, once the market is closed by the live rules, the agent writes an account of the day (its trades, its signals, what Saxo refused, the day traded on paper) with `debrief_model` (Sonnet 5.5) at `debrief_effort` (medium), within `debrief_max_usd` ($0.50) and without a backtest, kept as a conversation marked "Daily debrief" on Activity; its first lines go to Telegram (`debrief_telegram`). A day without a signal, a trade or a request to Saxo is noted without a call to the API. The pause, a missing key or a spent month hold it back, and it is written once they no longer do.
- **Configuration › AI agent** has a "Research tasks" block and a "Daily debrief" block.
- On ioiti-ui 0.5.2: the composer's controls (the model, the effort, the context window) wrap where they do not fit beside the send button, rather than run under it on a phone. The composer of a conversation stays above what scrolls under it (the steps' marks showed through).

**On the live path:** nothing. The admin alone: the debrief reads through the admin's read-only pool and says its lines through the admin's own Telegram sender, as paper trading's drift is said. `package.sh`'s `npm ci` fetches ioiti-ui 0.5.2 from GitHub as it fetched 0.5.1.

**Backtests:** no file of the code digest changed.

**Verification status** (v0.55.0 to v0.57.0 were built and checked together):
- 3,334 Python tests pass on Python 3.12 (3.14 not run here), the Pine runner's included; 23 are skipped (the live infrastructure). New for this release: a task going on request after request until `task_done`, each request within what is left (its prompt and limits as sent), ending once its dollars or hours are spent, stopped by the operator, ended by the pause between two requests, taken up again after a restart between two requests, its budget bounded by the settings; `task_done` refused outside a task; the routes; the debrief's day (today once its hours are over, else the weekday before), written once the market is closed and once only, a quiet day without a call, held back and asked again, said on Telegram once (or not, when off), one that could not be written said so, its request's own cost and no backtest while a question after it has the usual limits, and its wait for the agent's tools; the settings' defaults and bounds.
- 1,171 interface tests pass (10 more than v0.54.0's), lint, types and the build are clean: a task started from its form and followed (its figures, the admin's next request said in a line, its stop), the live event said when a task ends and not at each request, the shares a task spent.
- Seen in the browser pane on the development admin with `FAKE_AI=1` (answers made up, the rest real): a research task started from the form, its two requests, `task_done`, its conclusion in the panel and one toast in the bell; the last finished weekday debriefed at the start, its title, Sonnet 5.5 at medium effort, and its Telegram line printed about a minute after it ended, its Markdown taken out; 375 px in the dark theme and the light theme, nothing wider than the page.
- Found in the browser and fixed before this entry: the debrief ran before the agent's tools had started and waited a quarter of an hour (it waits for them now); its conversation was titled with its prompt; the steps of the new tools showed their raw names; on a phone the composer's context button ran under the send button (ioiti-ui's row of controls did not wrap: fixed there, in 0.5.2, its gallery's composer seen wrapping at 375 px and on one line at 1,280, then in WATA's conversations and Activity at 375 px in both themes); in a conversation, the marks of its steps showed through the composer as they scrolled under it (it is above them now).
- **Against the real Claude API**, with a test key, on the development admin's made-up data (about $0.18 in all): the four models available; a new conversation counted with its 41 tools (the system prompt 1,563 tokens, the tools 14,771), so every new tool's schema is one the API takes; an incident on Haiku 5.5 (it called `ops_health` and named the warning), a day on Haiku 5.5 (it read the shared trades, signals and Saxo's 37 refusals right); a run made, then a change of settings proposed on it by Haiku 5.5 (the stop from −15 % to −12 %, resting on that run) and previewed by the editor, nothing saved; a research task on Haiku 5.5 that listed the runs and called `task_done` in its first request; the debrief of Tue 27 Oct on Sonnet 5.5 at medium ($0.17), titled, its Telegram line cut at a line's end with its Markdown taken out.
- Found against the API and fixed: the debrief said it had not looked at the day traded on paper, which no tool gives. A day is now shared with its paper run as the Performance page reads it (its result, its trades, the live reference's range); checked again on Haiku 5.5, which set the day beside it.
- **Not seen:** a debrief at a real market close (the development admin's market is closed at any hour) and on Telegram itself (its line was captured), the server, Python 3.14.

## v0.56.0 - The AI agent's proposals reach further: settings, new scripts, its own shadow rules

**Release date:** 2026-10-28

The agent could propose a new version of a script and a change to a rule that is not live. What a backtest most often finds, a better stop or fewer entries a day, it could only say in words.

- **A change of trading settings in `config.json`** (`propose_settings_change`): the settings a backtest reads from it (the entries, the day, the exits, the turbo, the sizing), each checked as a run checks it and within the bounds of the Configuration page, resting on finished runs whose figures the card shows (hover a run for its peek). **Preview and save** shows what the Configuration page would show of that save (each key from its value to the new one, the services it restarts, what works against what), then saves it with a slide: kept as a backup, written in the configuration's history as "saved from an AI agent's proposal" and in the audit (log, file, Telegram), applied at each service's next start, restarted from System. Only while configuration editing is on; a file saved since its preview refuses it (409); a rule removed from the file meanwhile is refused rather than added. Whether the window around US releases is on and its events, the hours' timezone and the TA engine's days stay the operator's alone: it says what it would set them to.
- **A new script of yours** (`propose_new_script`), an indicator or a strategy, from one the agent saved and compiled: the card shows it whole; **Create the script** makes it yours under the name proposed, its first version marked as written by Claude, and leads to it.
- **Its own shadow rules**: `rule_shadow_save`, `rule_shadow_remove` and `rule_set_reference`, as Claude Code has them: only once Claude's shadow rules are switched on (`admin.mcp.shadow_rules`), within `max_shadow_rules` and `shadow_day_ms`, never live. A rule it saves is run first on its history (one study at a time) and listed in Artefacts.

**On the live path:** a change of settings applied from a proposal is a save of `config.json`, the Configuration page's own, at the operator's slide; it applies at the services' next start. Nothing else.

**Backtests:** no file of the code digest changed.

**Verification status** (with v0.57.0's, which gives the counts):
- New tests: a change of settings recorded where `config.json` keeps it, with the runs it rests on and what was already the live value; each refusal (a setting a run does not know, the backtest's own, the operator's alone, a release's minutes while its rule is off, a run's bounds, `config.json`'s narrower bounds and whole numbers, nothing changed, a setting named twice, runs missing, unknown or unfinished, backtests off); applied only through the editor, a rule removed meanwhile never added back; every proposable setting one the Configuration page may change; the routes: a preview that writes nothing, a save without a revision or with a stale one refused, the save, its history and its audit, config editing off; a new script created as the operator's, its first version Claude's, and each refusal (from the operator's own, a library, a name taken, then or meanwhile); the shadow-rule tools through the agent, refused until switched on, never live, a rule saved as an artefact; `src/admin/agent/` never imports the editor.
- Interface: the settings card (its list, its runs and their figures, the preview's dialog and its slide), the new script's card (its source, Create the script), the step titles of the new tools.
- Seen in the browser pane with `FAKE_AI=1`: a run asked about, its stress test run and waited for, a tighter stop proposed, previewed (the key, the position monitor to restart, the standing warnings) and saved with the slide: the backup, "Restart needed", the configuration's history ("saved from an AI agent's proposal") and the audit's Telegram line; a script asked about, its three proposals, the new script shown and created (the operator's, its version 1 marked Claude's); both cards at 375 px in the dark theme.

## v0.55.0 - Asking the AI agent why: positions, signals, days and incidents

**Release date:** 2026-10-28

The agent read runs and scripts. Why a position ended so, why a signal was refused, what Saxo answered or why a service went down meant reading several pages, and the logs on the server.

- **"Ask the AI agent"** beside the live trading: a position (Positions, its row opened), a run of refusals (Orders: "Ask the AI agent why"), a row of the signal journal (Signals), a day (Report: "Ask about the day") and an entry of the health that is not OK (System). Each is shared whole at the conversation's start: a position with its orders and Saxo's answers, a signal with its row of the journal and the position it opened, a day with its trades, its signals, what Saxo refused and how it traded on paper, an incident with the health and its service's log around the moment. The panel opens beside the list, its subject in the address (`?agent=new&about=position:5001`), with requests to start from (for a position: "Why did it end so?", "Was the fill fair?", "What did Saxo refuse?"; for a day: "How did it go?", "What went wrong?"; for an incident: "What went wrong?", whose prompt ends "Act on nothing.", and "Is it still going on?").
- **Two research tools**, the MCP endpoint's too: `data_position` (a position whole: its orders in time order, Saxo's answer to each request, its refusal runs) and `data_orders` (a period's requests to Saxo as runs of refusals, counted by code and by hour). They read through named queries that never select a request's or an answer's body.
- **The admin's own state, read**: the agent reads the health as System shows it, and, unless `admin.ai_agent.read_logs` is false, a service's log lines around a moment (300 lines and an hour at most), cleaned of secrets as the Logs page shows them. The lines go to Anthropic with its request, which the setting says. Never a service itself.

**On the live path:** nothing. The admin, its interface and the docs alone.

**Backtests:** no file of the code digest changed.

**Verification status** (with v0.57.0's, which gives the counts):
- New tests: the two research tools' shapes (no body of a request or an answer, the lock box refused, an unknown position), their named queries' SQL, their place in the endpoint's exact tool list and its import allowlist; the health and the log lines as the agent reads them (trimmed, its window, the newest lines kept, cut when long), and the health alone while `read_logs` is off; each subject named when asked and refused when it cannot be (no position, a signal without its day or not on it, a day or a moment mistyped, a kind unknown), and shared as the tools read it.
- Interface: the subject carried in the address and the panel opened beside a list on it, the requests to start from.
- Seen in the browser pane with `FAKE_AI=1`: a position asked about from Positions and an incident from System, each read whole at the conversation's start (the position through `data_position`, the incident through the health and its service's log), the health read again by the agent.

## v0.54.0 - An AI agent in the admin: Claude on a run or a script, from their pages

**Release date:** 2026-10-28

Handing a run or a script to Claude took Claude Code on the Mac, over the MCP endpoint and the VPN. The admin does it itself now, through the Claude API with a key set on the Configuration page, and the agent goes on working when the page is closed.

- **"Ask the AI agent"** on a backtest's page and in the script editor opens a panel beside the page, its state in the address (`?agent=<conversation>`): requests to start from ("Analyse it", "Find better settings", "Stress it", "Improve its script"; for a script "Review it", "Explain it", "Improve it"), the conversations about it, and one of them followed as it goes. Claude's notes between its steps, each tool call with what it read or started ("Read run …", "Started a backtest: …", "Waited for run … (2nd in line)"), then its answer in Markdown, its tables, and links to the runs and scripts it names, with what it cost.
- **It works on the server.** Requests are queued and run by the admin (two at once by default), each step kept as it comes (`var/lib/admin/agent`). A page closed, or the admin restarted, and the request goes on from what was kept; a write it had sent when the admin stopped is said to be interrupted, not sent again. A request that ends is a toast and a line in the bell; **Stop** ends one between two tool calls.
- **Its tools are those of Claude Code's endpoint**, run inside the admin under the same guards: 29 of them, to read the data, the runs and the scripts, run Pine studies, start backtests, stress tests and checks, and keep the experiment journal. Its runs are Claude's, and their page says which conversation started them ("Started by the AI agent"). Each request has its limits: tool calls (60), backtests (8), cost ($5).
- **What it proposes, you apply**, from a card under its answer: a new version of one of your scripts (shown beside yours, saved as the next version, marked as Claude's in its history; never a library), or a change to a signal rule that is not live (the version of its script, inputs, days of history). It never changes `config.json`, a live rule or a rule's mode: it says what it would change there.
- **A change of what a rule runs restarts its week in shadow**: the version of its script, its libraries, inputs, bars, asset, side or days of history, whoever changed it (`run_changed_at`). The readiness says "What it runs changed on …". A rule not changed since this version keeps its count.
- **The AI agent section** of the menu: **Activity** (the month's spending against its budget, the key, the agent's pause, what is under way, every conversation, removed with an Undo), each conversation on its own page, and **Artefacts** (the runs, scripts, experiments and proposals it made, applied or not). ⌘K finds the conversations.
- **Configuration › AI agent**: the Claude API key (sealed for the admin alone, opened at each request so that it applies at once, never shown again; **Test the connection** spends nothing), the model (Claude Opus 5.5 by default; Sonnet 5.5, Haiku 5.5, Fable 5.1), its effort, the limits of a request, the month's budget ($50), and how long conversations are kept (a year).
- **What it costs** is estimated from each answer's tokens at the model's prices (October 2026), for each request, each conversation and the month: a request near one of its limits is asked to answer with what it has, and stops at the limit; a month past its budget takes no new request. Waiting for backtests spends nothing.
- **Each request chooses its model and its effort**, under the field it is typed in (the conversation's last, else the settings'): each model with its prices and window, as the Models API says them for the key, one the key cannot use greyed. A model that cannot read the notes another wrote in the conversation says so before it is sent, and answers without them.
- **The context window, in detail**: beside them, how much of the model's window the conversation fills, from its last answer. Opened, the Claude API counts it as the next request would be sent (a count costs nothing): the system prompt, the tool definitions, Claude's thinking, what was asked and shared, the tool calls and their results, the answers, what context editing leaves out, the room an answer may take, and what the last answer used, read from the cache or written to it.
- On ioiti-ui 0.5.1: EasyUI's `ai-response`, adapted (both themes, links through the router, its tests), the test `ai-agent-activity` lacked, a `PromptComposer` of its own with room for controls, and popovers placed again as what they hold grows (the context window opens above its button once counted).

Fixed on the way:

- A credential no service restarts for said "It applies when these start again: ." on its card.
- The "Claude" badge said what it means only on a mouse's hover (`title`): it is a hint now, on focus and on a tap too.
- AGENTS.md said the admin may write to seven places: there are six.

**On the live path:** nothing. The admin, its interface and the docs alone, and the agent is off unless `admin.ai_agent.enabled` is true. `package.sh`'s `npm ci` fetches ioiti-ui 0.5.1 from GitHub as it fetched 0.4.3. Its library (`anthropic==2.3.0`, with `jiter` and `docstring_parser`) is in every image, as each library is, and loaded by the admin alone, only while the agent is on.

**Backtests:** no file of the code digest changed: no run is marked stale.

**Verification status:**
- 3,253 Python tests pass on Python 3.12 (3.14 not run here), the Pine runner's included; 23 are skipped (the live infrastructure). New: the agent's files (ids checked before a path, a line cut by a stop, pruning, the month's spending), what the API is sent (the prompt and tools cached, fallbacks but for Haiku, old thinking dropped under another digest, a note left unanswered), the loop against a fake provider (reads at once and the rest in order, the limits said and held, a stop before and during the tools, a refusal, an answer that could not be read, a fallback's calls, a restart's request taken up again without a write made twice, a request stopped while it waits its turn), each request's model and effort (asked, kept for the next, refused when not offered or not for the key), the Models API's answers, the context window (counted once per model and per state, for another model, estimated without the API), the costs, the tools (the exact allowlist, a call outside it, an answer too long, a backtest counted in the request and its experiment), the proposals (a script saved meanwhile, a library, a live rule, a rule's after a script's, the week in shadow), the routes and a page's stream, and what the agent may never reach (`tests/test_agent_boundary.py`); the credential, its redaction, the catalog, the restart guard. `requirements.txt` matches `pip freeze` of an environment built from it.
- 1,161 interface tests pass (33 more than v0.53.0's: the activity and answer's model, the sheet and the section's pages, Stop, apply, the editor holding back a new version while it has changes, the model's and the effort's menus, the context window, the Claude key's card, the trail, the live event, readiness counted from a change); lint, types and the build are clean. ioiti-ui 0.5.1 (`github:IOITI/ioiti-ui#v0.5.1`, pinned in `admin_ui/package.json`): its 484 tests and its release checks pass, and the admin's lint, types, tests and build pass after an `npm ci` from the lock.
- **Against the real Claude API**, with a test key, on the development admin's made-up data (about $0.20 in all): the Models API for the four models; the context window of a new conversation counted (the system prompt 1,400 tokens, the 31 tools 10,876); a request on Haiku 5.5 at low effort, then one on Opus 5.5 at low effort with a tool call and thinking; a follow-up after a thinking answer, nothing dropped; the window counted for Opus 5.5 (its thinking 72 tokens, as its answer said) and for Haiku 5.5 (no thinking it can read, Opus 5.5's notes named). It found that a count with the tools written otherwise than sent is refused once a thinking block is in the history: fixed before this release, as AGENTS.md says.
- Seen in the browser pane on the fake admin with `FAKE_AI=1` (answers made up, everything else real): a run asked from its page, streamed into the panel, a real stress test started and waited for, the answer's table and links, the toast and the bell; the tab closed mid-request and the conversation found answered; Stop between two calls; a script asked from the editor, the rule's change refused before the script's version, both applied, the editor at version 2 and its history marking it Claude's, the rule's readiness counting again from the change; the script's version held back while the editor had changes, the rule's change not; the menus of model and effort, a request on Sonnet 5.5 at low effort, the context window for Sonnet 5.5 and for Haiku 5.5 (Sonnet's notes said unread), opened above its button; the key's card and its test; Artefacts; 375 px in the dark theme with nothing past the page.
- **Not seen:** an admin restarted mid-request in a browser (the fake's files go with it; the loop's tests take a request up again); the server, and Python 3.14.

## v0.53.0 - Paper trading reports: every day since a rule began, as a backtest, and a place in Backtests

**Release date:** 2026-10-28

The days on paper said "4 days, +1.20 %" and no more: each was a run of one day, and nothing put them together or showed their trades, and the Backtests section did not list them at all.

- **Each rule in shadow has its report** (`src/admin/paper.py`): one backtest of every signal it raised since it was made, to the last finished weekday, its account carried from one day to the next, every trade on its page as on any backtest's.
  - It is made again after each finished day, once the market is closed, the older one removed once the newer is done (`paper/reports.json`). It trades no random entries: it is made every night. A report that fails says so beside the last good one, and is asked again for the next day.
  - It covers 92 days at most (`admin.backtests_max_period_days`) and the newest 20,000 signals of the rule; it says which versions of the script raised them when the rule changed meanwhile.
  - **"Make it now"** asks for it at any hour.
- **So do the signals WATA receives**: their report since their first day on paper, under the live settings, each paper trade set beside WATA's real one.
- **Backtests › Paper trading** (`/backtests/paper`): each rule's report (its result, trades, worst drawdown, days, where it stands), its days on paper each a link to its run, its reference run; and the signals received, their report and their days beside the real ones.
  - Each report has an address that outlives its run, `/backtests/paper/<rule>`: the run behind it changes each night, a bookmark keeps working.
  - The Signal rules page says a rule's report in place of its days added up ("Since 14 Oct: +1.18 % in 9 trades"), a link to it, and "Every day on paper"; Performance says the report of the signals received; the Engine monitor's paper days lead to the page.
- **A paper run's page says what it is**: "Signals <rule> raised" where it said "Pine script", and "The 68 signals <rule> raised" where it said "signals WATA received"; under Paper trading in the trail; a report cannot be removed (WATA keeps them), a day can.
- **"Run again with changes" works on a paper run**: it crashed the form. The New backtest form takes **"The signals a rule raised"** as its third source, for any period, with random entries and changed settings, the period's days saying how many entries the rule raised.

Fixed on the way:

- A day on paper read at most the newest 2,000 of a rule's signals: a busy rule's morning was left out without a word (`AdminQueries.rule_signals`, oldest first, 20,000).
- A rule on an indice the trader does not take stopped the whole night's paper trading: it is said in the log, and the others go on.
- A stress sweep or model check of a paper run looked like a paper run; it is an ordinary run, in the list. Claude's neighbours of a run of a rule's signals replayed the journal in their place: they are refused.

**On the live path:** nothing. The admin, its interface and the docs alone. The reports are the backtest service's own runs: one at a time, at the lowest priority, while the market is closed.

**Backtests:** no file of the code digest changed: no run is marked stale.

**Verification status:**
- 3,149 Python tests pass on Python 3.12 (3.14 not run here), the Pine runner's included; 22 are skipped (the live infrastructure). New: the reports (asked once per finished day, held to 92 days, a read of more signals than a run takes, the older let go once the newer is done, one that failed, two asks at once, a rule the backtests refuse, "Make it now" at any hour), the signals received's report (their first day kept, without an entry), the requests a paper run is, derived runs, the route, the form's new source and its coverage, `body_of`, Claude's refusal.
- The new SQL was run on a PostgreSQL 16 (pgserver), through the live test CI runs: a rule's signals of two local days, a close journaled without an action left out, the newest kept.
- 1,128 interface tests pass (25 new: the page's model, the page, a report's address and its run page, "Run again with changes", the form's new source, the Signal rules cell); lint, types and the build are clean.
- Seen in the browser pane on the fake admin, which trades its rules on paper now: the reports made (a rule's of 7 days and 9 trades, the signals received's), the page in light and dark at 1,440 px and at 375 px (nothing past the page), a report opened from its address, its run page, "Make it now" (made again, and refused for a rule made that day), "Run again with changes" made a run of the same 68 signals.
- **Not seen on the server:** a report of the real rules and journal, and how long one takes there.

## v0.52.1 - Nothing wider than a phone's screen

**Release date:** 2026-10-28

On a phone, pages of the admin slid sideways, onto nothing or onto a chart drawn past its card. Fixed in ioiti-ui (released as 0.4.3, `github:IOITI/ioiti-ui#v0.4.3`) and in the admin's own tables. The admin's interface only.

What was found at 375 px on the fake admin, with a check that lists what stands past the page:

- **The Dashboard**: "Latest signals" and "Services" were 580 px wide in a column of 337: a card in a grid's single column (every grid on a phone) grew to its widest line, a service's detail meant to be cut short. ioiti-ui's `Panel` is never wider than its place now, and the detail ends in "…".
- **A backtest's "Day after day"**: both charts were 640 px wide, past their card. A chart is drawn 640 px wide until it is measured, and in a grid's single column it held the column open at that width, then was measured so. A chart takes its width from its container alone now.
- **Performance, Signals, the Engine monitor and a backtest** scrolled sideways onto nothing: the table each chart gives screen readers was made 1 px wide, which a table never is; it stood as wide as its text, past the page. It is in a box of its own now, read as before.
- **System and the Engine monitor** (and the Dashboard's open positions on a tablet) did too: the name of a table's last column for screen readers ("Restart", "Revoke", "Median against the longest step"), and the words of a rolling value, stood out of the frame that scrolls the table. The admin's three tables, ioiti-ui's frames and its rolling digits are positioned now, and keep them.
- **An asset's tabs** (Chart, Statistics, Data quality, Trades, Details) stood 23 px past a phone's screen: the row scrolls in itself now, each name on one line, without a bar. The Engine monitor's periods did so already; their own setting is gone.
- At 320 px, the Performance page's "Long and short" table scrolls in its own frame, and an asset's bid and ask (O, H, L, C) go on two lines.
- **And the page itself never scrolls sideways** (ioiti-ui's shell): what would still stand past its edge is cut there. A table wider than a phone needs a frame of its own (AGENTS.md says so now).

The top bar on a phone is as it was: at 375 px and under it holds more than fits, the services' badge cut short.

**On the live path:** nothing. `package.sh`'s `npm ci` fetches ioiti-ui 0.4.3 from GitHub as it fetched 0.4.2.

**Verification status:**
- The interface's 1,103 tests pass, with lint and types, and the Python tests that read its files; ioiti-ui's 454 (8 new, on the CSS that keeps each part to its place: they fail without the fixes) and its release checks.
- In a browser, on the fake admin with ioiti-ui 0.4.3 installed from its tag: every page at 375 px, and the heavier ones at 320, 430, 768 and 1,024 px. Nothing scrolls sideways, and nothing stands past the page with its clip lifted, the top bar apart. At 1,280 px, 31 pages measured on v0.52.0's build and on this one: their cards, grids, tables and charts are where they were (the only differences, in cells of live figures, come and go between two loads of one build), and the backtest page no longer scrolls sideways by 29 px. Looked at: the Dashboard's two cards, the backtest's "Day after day" at 430 px, an asset's tabs and prices at 320 px. ioiti-ui's gallery at 375 px: no page scrolls sideways.

## v0.52.0 - The admin interface on ioiti-ui 0.4.2: its motion, its save bar and leave guard, its change lists, live values and charts

**Release date:** 2026-10-28

The admin interface on ioiti-ui 0.4.2 (`github:IOITI/ioiti-ui#v0.4.2`), from 0.2.1, and nothing left of what the admin wrote by hand where the package has a component. The admin's interface only: no server route, query or trading service changes.

ioiti-ui 0.3.0's own changes, which came with the update:

- **Motion, calm and the same everywhere**: a change of page is a cross-fade of the page alone, the sidebar and the top bar staying as they are; a change of theme is one fade of the whole page; a toast leaves before the next one comes; what arrives where a skeleton was fades in; dialogs grow from what opened them, and the theme button's icon turns. Motion is reduced as the system asks.
- **The tables' filters are a filter group**: a button for each column that filters, opening its options as a list to tick, each with the rows it would leave, a search of its own from eight options (the Orders page's Result); a column of two options is an on/off pair (Long, Short); "Clear filters" clears them all, where "Reset" did.
- **The check boxes draw their mark**: the tables' row boxes, "Restart anyway", "Go live anyway", a script's yes-or-no inputs.
- **A skip link**: the first Tab of a page shows "Skip to the page", past the menu and the top bar.
- **The bell's button** looks like the top bar's other buttons; the charts' small text (the trend tiles, the funnels, the heatmaps, the live lines) is the muted text of the design, 4.5:1 on the dark card where it was 3.6:1.
- **React 19.3**, which ioiti-ui 0.3 asks for (the page's cross-fade is its `ViewTransition`): declared `^19.3.1`; 19.3.0 was installed already.

The package's components in place of the admin's own (what they lacked was added to ioiti-ui, released as 0.4.0):

- **The Configuration page's bar of unsaved changes is ioiti-ui's `SaveBar`**: a floating bar at the bottom of the page, there only while something is unsaved (the bar of before stayed, saying "No unsaved change"), with Check, Discard and "Review and save"; while a field holds what cannot be used, it says so and Save is held back. The toasts rise above it while it is there, and sit at the bottom of every other page (they were lifted on all of them for this bar).
- **Leaving it asks through ioiti-ui's `RouterLeaveGuard`**, as the script editor does: "Leave and discard" or "Stay on this page", the page's own views (`/config/...`) being no leaving, and the sign-in a lapsed session is sent to let through. The browser's own question on a reload or a closed tab is unchanged.
- **Every list of changes is ioiti-ui's `ChangeList`**: a save's review (by group, each parameter a link, the trading ones said, from its old value to its new one), a backup to restore, the price recorder's and Capital.com's settings, a run's settings against the live ones. A key added reads "New", one taken out "Removed" (they read "not set" and "removed", or "set to" and "taken out").
- **An open position's live value** (the dashboard, the Positions page, the live pill) is ioiti-ui's `SignedValue`, `LiveValue` and `RelativeTime`: the same figures where they were; the bid shows a rise or a fall in its tone a moment; after a minute without the monitor every figure is muted and said stale to a screen reader (the figures were dimmed); the age has the moment in a hint, and is never said to be in the future when the server's clock is a little ahead of the browser's. One clock for the whole page (ioiti-ui's `useNow`): the positions' columns are no longer made again every 5 seconds.
- **The charts Recharts drew are ioiti-ui's `LineChart` and `BarChart`**: Performance, Report, Exits, the backtests (a run's days, its random runs with the run marked among them, runs compared, a sweep's walk-forward), an asset's spread through the day, the engine monitor. The same figures, each chart's table read by screen readers, the arrow keys going from one point to the next. A long period's time axis may name months where it named days. Recharts is gone: the JavaScript is 378 kB smaller (106 kB gzipped).

And the top bar's trail, fixed in ioiti-ui (0.4.2):

- **The trail never runs under what stands beside it.** On a wide screen it is whole as long as it fits the room the top bar leaves it, the page's own name cut short to 8rem at most; otherwise its last two steps take its place, as on a narrower screen, until there is room again. The steps before the page kept their width whatever the room: at 1,024 px the configuration's trail ran under the live pill, and under the "Restart needed" chip when it was there (v0.51.0 did the same).

My calls: the toasts are no longer lifted by 80 px on every page. A run's settings and the configuration's keys use the same list. ioiti-ui's accents (bloom included) and glass are not offered. Tests follow the new filter group (Orders, "Refused by Saxo"), find the bar by its region, the save review's list by its name, and two new ones check the script editor's leave guard and the live value.

**On the live path:** nothing. `package.sh`'s `npm ci` fetches ioiti-ui 0.4.2 from GitHub as it fetched 0.2.1.

**Verification status:**
- The interface's 1,103 tests pass, with lint and types; `npm ci` fetches the locked commit with SSH turned off. ioiti-ui's 445 tests pass, and its CI and release check passed for 0.4.0, 0.4.1 and 0.4.2.
- The built CSS keeps every rule of the 0.3.0 build but those of what the admin no longer writes (the old bar's, the Recharts tooltip's, the backtests' change list's), in the same order; 0.4.1 adds none, 0.4.2 the four of the trail that gives way (`lg:invisible`, `lg:absolute`, `lg:left-0`, `lg:w-max`).
- In a browser, on the fake admin, the computed styles of every element of 26 pages in both themes, build against build. 0.3.0's against v0.51.0's: the differences are 0.3.0's (above). 0.4.1's against 0.3.0's: the design's tokens the same on every page; the elements differ where the admin's parts were replaced (the charts, the configuration's bar, now there only with something unsaved, the live value's hints) and in the fake's live data (the live pill's gain turned to a loss, the bell's count, a hovered row), nowhere else.
- Looked at with 0.4.1: every chart replaced (Performance, Report, Exits, a backtest of the signals received, the engine monitor, an asset's spread), the configuration's bar, its leave dialog, the save's review, a saved change and its backup, the live values on the dashboard, the Positions page and the live pill; a run's random runs in the dark theme too.
- One difference was found there and fixed in ioiti-ui (0.4.1): a line chart wrote its days "7 Oct" where every other date says "07 Oct".
- The trail with 0.4.2, on the configuration's page, with and without the "Restart needed" chip: at 1,024 px its last two steps ("Configuration › Market hours and calendar", cut short beside the chip), at 1,280 px with the chip the same, whole, at 1,440 px the whole trail; the trail that gave way takes no focus; no page scrolls sideways; on a phone, the step back as before.
- Not changed here, seen while looking: on a phone the top bar holds more than it has room for (the trail squeezed to its chevron, "Degraded" cut at the edge), as in v0.51.0. A change of page waits for the browser's next frame (a view transition): in the desktop app's browser pane, hidden, which draws none, the page stays as it was until one comes. Not seen in a browser that is looked at.
- Not deployed.

## v0.51.0 - The admin interface on IOITI's design system, ioiti-ui

**Release date:** 2026-10-27

The admin interface's design and generic components now come from ioiti-ui, the package made from it on 26 October (`github:IOITI/ioiti-ui#v0.2.1` in `admin_ui/package.json`). The admin's interface only: no server route, query or trading service changes, and it looks and behaves as it did.

- **One design, kept in one place**: the tokens and the design (`src/styles/index.css` imports `ioiti-ui/styles.css`), EasyUI's 44 components as the admin had changed them, the blocks of the pages (`Panel`, `PageHeader`, `KpiTile`, `Hint`, `ButtonLink`, `QueryState`…), the formats, CSV and date ranges, the shell (the sidebar, the top bar and its trail, the page's column), the 404 and the theme are the package's.
  - WATA's copies went: 88 files, 13 of them tests, which the package holds.
  - So did the dependencies only they imported: `clsx`, `tailwind-merge`, `tw-animate-css` and the two fonts come with ioiti-ui now, at the same versions; `class-variance-authority`, which nothing imported, is gone.
  - A change to one of them is made in ioiti-ui, released as a tag and installed here (`admin_ui/README.md`, AGENTS.md).
- **What is WATA's stays in WATA**: the menu (`components/navigation.ts`), what the shell holds (`components/AppShell.tsx`: the Saxo and restart chips, the live pill, the palette, the bell, the services' state, signing out), `ConfirmLiveAction` (the package's `ConfirmAction`, saying first that the account is live), the 404's way back to the dashboard, the trading badges, the charts, `formatWallTime` (`lib/wallTime.ts`) and every page.
- **Named as the package names them**: `PnlValue` is `SignedValue`, `ServiceStatusBadge` `StatusBadge`, EasyUI's `payment-status` `RequestStatus`; a service's state is said with the package's words, the same.
- **The theme is set before the first paint by the package's script** (`ioiti-theme.js`, written and put at the top of `<head>` by `ioiti()` in `vite.config.ts`), under the key it always had (`wata.theme`): a choice kept in a browser stays. `public/theme.js` went.
- **ioiti-ui 0.2.1, for the one regression found**: 0.2.0's `RouterLink` sent a check's link to a part of the page (`#trust` among a run's checks, `#rules` on the Engine monitor) through the router, which wrote `/backtests/…#trust`, dropped the address's query and scrolled nothing. Fixed in the package, with its test: such a link is a plain `<a>`, which the browser follows in the page.

My calls: ioiti-ui 0.2's accents and glass material are not offered (no picker): the admin stays neutral and flat. `ConfirmLiveAction` and `NotFoundState` stay as a few lines around the package's. The tests that follow a link a component of the package draws mount their page under `RouterRoot`, as `App.tsx` does.

**On the live path:** nothing. The interface is built on the Mac by `package.sh`, whose `npm ci` now fetches ioiti-ui from GitHub (a public repository: no key).

**Verification status:**
- The interface's 1,101 tests pass, with lint and types (1,163 before: the copies' 64 tests are the package's now, 2 added for `formatWallTime`); ioiti-ui's checks pass on 0.2.1.
- The built CSS holds every rule of the build before, in the same order; the package adds its accents' and glass's rules, inert without their attribute on `<html>`.
- In a browser, on the fake admin: the computed styles of every element of 26 pages, in both themes at 1440 × 900 and of 5 at 375 × 812, the same as with the build before, but for the fake's live data. The pause's dialog, ⌘K, the bell, the theme kept under `wata.theme` and the toasts' place were looked at.
- `npm ci` installs ioiti-ui 0.2.1 from GitHub with SSH turned off (its tag pushed on 2026-10-27), as CI and `package.sh` will.
- Not deployed.

## v0.50.1 - The backup image builds

**Release date:** 2026-10-26

- **v0.50.0's backup image stopped at its last check, in CI** (`deploy/pg_backup.Dockerfile`):
  - The cause: rclone takes every `RCLONE_<flag>` of its environment for that flag, and the build argument `RCLONE_VERSION` (v1.75.2) was in the environment of its `RUN`, read as `--version`, which takes true or false. The downloads, their sha256 checks and age had passed.
  - The build arguments are named `PINNED_*` now, in the image and in `lab/backup_tools.sh`.
  - A test holds that nothing rclone is given starts with `RCLONE_`, but the bucket's own settings (`RCLONE_CONFIG_OFFSITE_*`).
- **CI's check of a copy sent off the server** read the public key from the key file itself, which age-keygen writes as root and for its owner alone from inside the image. The check now asks `age-keygen -y` there. That step had not run yet: the image build failed before it.

**On the live path:** nothing. v0.50.0 was not deployed, and the image is built at the deploy.

**Verification status:**
- The compose and lab tests pass (the names, the CI step).
- The image is built and a copy checked only by CI, which runs the real age and rclone.

## v0.50.0 - Operations: the database's dumps off the server encrypted, a bot that answers and only reads, and more US releases

**Release date:** 2026-10-26

The last of the three releases from the search of 2026-10-26.

- **The database's dumps off the server, encrypted** (`deploy/pg_backup.sh`; off until `.env` gives `BACKUP_AGE_RECIPIENT` and `BACKUP_S3_BUCKET`): each night's dump is encrypted with age to the operator's public key, then sent with rclone to an S3-compatible bucket, under `nightly/` or `weekly/` (the Sunday dumps).
  - Retention: 14 nightly and 8 weekly copies are kept in the bucket (`BACKUP_OFFSITE_KEEP`, `BACKUP_OFFSITE_KEEP_WEEKS`; 0 deletes none there, for a key of the bucket that may not delete).
  - Encryption:
    - The private key is made on the Mac and never leaves it: nothing on the server can open a copy.
    - Nothing is sent unencrypted: a bucket without a key is said, and sends nothing.
  - Health: `last.json` gains what became of the copy, and health says it, and warns after two nights without a copy sent. A failure's details are in `docker logs pg_backup1`, never in health.
  - Restoring:
    - `pg_backup.sh offsite` lists the bucket.
    - `python -m lab backup check [--offsite]` restores, on the Mac, the newest dump pulled by `lab/sync.sh`, or the bucket's newest copy opened with the key, into a scratch PostgreSQL, and counts the trading tables as `pg_backup.sh check` does.
    - `lab/backup_tools.sh` puts the same versions of age and rclone in `.venv-lab/bin`, checked by their sha256.
  - The image: pg_backup1 now runs `wata-backup` (`deploy/pg_backup.Dockerfile`, built by `docker_build.sh` from that file alone). It is `postgres:16-alpine` with age v1.3.2 and rclone v1.75.2, each download checked against the sha256 its release lists.
- **The bot answers commands, and only reads** (`reporting.telegram_commands`, off until true). The commands are `/status`, `/positions`, `/day`, `/signals` and `/help`:
  - `/status` gives the trader and the position monitor by their heartbeats, the pause and since when, Saxo's login, the price feeds, the positions and the day, and the next US release with its window.
  - Who and how often:
    - The telegram service reads them (getUpdates) in a thread beside the queue's consumer.
    - Only the chat the bot sends to is answered; another chat is passed over without a word.
    - Each command gets one message, none older than 2 minutes (sent while the service was stopped) and none past 6 a minute.
  - Never an action:
    - Nothing it answers pauses, resumes, closes, restarts, saves a setting or switches a rule, and nothing is published to a queue.
    - Each command opens a connection of its own with `default_transaction_read_only` and runs only the SELECTs it lists.
    - Only getUpdates and sendMessage are asked of Telegram: never a webhook, never the bot's settings.
    - What the services wrote is cleaned as log lines are, and no answer names an id, a key or a token.
    - `tests/test_telegram_commands.py` holds its imports (pure modules alone, no queue client), its statements and its chat.
- **More US releases** (`src/trade/data/macro_calendar.csv`): producer prices (`PPI`), retail sales (`RETAIL`), the GDP's advance estimate (`GDP`) and job openings (`JOLTS`), from late 2026 to December 2027.
  - Sources and gaps:
    - Each row names the official page it was read from on 2026-10-26: BLS, Census's economic indicator calendar, BEA.
    - BLS had not given JOLTS's 2027 dates: JOLTS holds 3 November and 1 December 2026.
    - ISM's manufacturing index is not there: only its rule is public (the first business day, 10:00), which it broke in January 2026, and its dated calendar is for ISM's members.
    - PCE's twelve 2027 dates were added from BEA's 2027 schedule: the calendar ended on 23 December 2026.
  - When they apply:
    - A rule that names no release keeps the four as before (`DEFAULT_EVENTS`): the new ones apply once named in the `macro_news` rule's `events`.
    - The calendar's end is now that of the releases the rule names, said with the kind that ends first: health, the scheduler's morning check, the dashboard and a run's note. A kind no rule names (JOLTS, the shortest) warns nobody.
    - Each kind is known from its first row: a backtest that names one on earlier days says so.
  - Backtests and the lab:
    - Four backtest settings repeat them (`news_ppi`, `news_retail`, `news_gdp`, `news_jolts`, off).
    - The kinds of day still go by the four, which the calendar holds since 2024.
    - `python -m lab calendar check` lists each kind from its first day to its last, and judges the four, or those named with `--events`.

**On the live path:**
- The trader keeps the same windows: a rule that names none keeps the four, and no rule on the server names the new ones.
- With PCE known to December 2027, the morning's "update the calendar" message is not due before November 2027.
- The telegram service starts its commands only when switched on.
- The backups change nothing until `.env` names a key and a bucket; the backup image is built at the deploy.

**Backtests:** `src/backtest/settings.py` and `regimes.py` changed (the four settings, the kinds of day held to the four): every run is marked stale, as since v0.48.0 already. The calendar's digest changes.

**Verification status:**
- 3,121 Python tests pass on Python 3.12, the Pine runner's included (3.14 not run here), and 22 are skipped. The new ones:
  - the bot's commands:
    - what each answers on a fake database;
    - the read-only connection, every statement a SELECT;
    - the two files' imports: no queue client, no trading code;
    - the chat: another chat passed over, an old command and the seventh of a minute not answered;
    - Telegram's failures waited and said without the token, and the switch;
  - health's copy off the server: sent, one night failed, two nights, none yet;
  - the backup image: versions and sha256 checks, built from its file alone, no key on the server that opens a copy, the variables named in `.env.example`, CI's step;
  - the lab's restore check: a real restore with pgserver, the newest copy chosen, the flow from the bucket with fakes;
  - the calendar:
    - the new kinds applying only when named, ISM refused;
    - each kind's first and last day, JOLTS at 10:00;
    - the end per the rule's kinds;
  - the validator's boolean.
- On a PostgreSQL 16 (pgserver): every command ran on the real schema, before and after the feeds' tables exist, and a write was refused on the commands' connection. The same is a new live test in `tests/test_infrastructure_live.py`, which CI runs against its own PostgreSQL.
- `deploy/pg_backup.sh` ran on this Mac with pgserver's own pg_dump and stand-ins for age and rclone (the downloaded binaries were not run here). The cases:
  - not asked; sent, the oldest copies deleted down to 14; 0 deleting none;
  - no key; a failed send; a bad key;
  - the bucket's path, the listing, the restore check, a failed dump.
- The interface: no file of it changed. Seen in the browser pane on the fake admin:
  - the Reporting group's "Telegram commands" switch;
  - the eight kinds of the Releases, four on by default;
  - health's warning after two nights without a copy.
- **Not seen:**
  - the real age and rclone: CI's image job runs them, against a folder standing for the bucket and a key made for it;
  - a real bucket, and the real bot's updates;
  - the server's own 429s: the logs of the trader and the position monitor say whether they waited 60 s.

## v0.49.0 - Evidence while entries are paused: the signals received traded on paper, a drift watch, a real trade on its chart, and your own metrics on the Exits page

**Release date:** 2026-10-26

The second of the three releases from the search of 2026-10-26. New entries have been paused since 21 October: these say each day what the live settings would have made of the signals received, and why a real trade went as it did.

- **The signals WATA receives, traded on paper each day** (`src/admin/paper.py`): each finished weekday, once the market is closed, the day's signals of the journal (TradingView's alerts) replayed under the live settings.
  - Their fills are WATA's own measured ones when enough orders were measured (10 of each), the settings' fixed ones otherwise.
  - Their days are drawn on the index of the indice: the Capital.com feed's, Dukascopy's while the feed is off.
  - A day without an entry signal is kept as such and not asked again.
  - The runs are kept apart from the list of runs, 60 days, beside the shadow rules' paper days.
- **A drift watch** (`src/admin/live_drift.py`): on a replay of the signals WATA received, "Set as the live reference" makes its daily range (5 % to 95 % of its days) the one each paper day, and each real day, is set against.
  - The last two days with a result both outside it are said once on Telegram, and are a warning of health ("Live against its reference", off the services map).
  - While entries are paused only the paper days have a result; once trading again, the real days count as much.
- **The Performance page lists those days**: the real result, the paper one, each outside the range or not, the trades on paper, the paper run a click away, and the warning when there is one (`GET /api/backtests/paper/live`).
- **A closed position drawn on its chart**: opened on the Positions page, a closed position is drawn on its turbo's bid every ten seconds as the price recorder kept it, with the index below, as a backtest's trade is drawn.
  - The chart shows the signal that opened it, where it was bought and sold, the price paid, the best and worst it reached, and the level its close reason names (a stop-loss, a take-profit, a trailing stop's peak).
  - `GET /api/positions/{id}/chart` finds the recorder's instrument of its Uic, the newest it named. A turbo the recorder did not keep is said to have no chart.
- **Your own metrics on the Exits page** (`src/admin/live_breakdowns.py`, as the trading style file asks):
  - by the signal's confidence, and by the turbo's price at entry, in the backtests' own buckets;
  - by where the signal came from: a signal rule (its `ta_signal` sent with the same `signal_uuid`), or TradingView's alerts and the signals sent by hand, which the journal does not tell apart;
  - by the signal's delay, from its own time to the trader's decision;
  - by the worst the trade reached (recorded since v0.48.0).
  Each is read from its own table only if it exists yet, so an engine that never ran empties the source groups and nothing else.

**On the live path:** nothing. Only the admin and its interface change. The paper runs are the backtest service's own: one at a time, at the lowest priority, while the market is closed.

**Backtests:** no file of the code digest changed: no run is marked stale.

**Verification status:**
- 3,052 Python tests pass on Python 3.12, the Pine runner's included (3.14 not run here), and 21 are skipped. The new ones:
  - the live paper days: a journal day traded with fixed fills, then with measured ones; days without an entry kept as such; the queue left alone; the rules' paper days unchanged, their pruning with the live days;
  - the drift: each day against the range, the warning after two days outside, said once on Telegram, a real day back in the range ending it; health's entry;
  - the Exits page's groups; the position chart route (turbo, index, day, signal, an unknown position).
- The new SQL was run on a PostgreSQL 16 (pgserver): the Exits extras without and with the TA engine's table, the worst read beside each trade; a position's chart refs, without the recorder's tables and with two rows of one Uic.
- 1,163 interface tests pass (the live paper days' sentences, a position's marks, levels and focus, the services map's ids); lint, types and the build are clean.
- Seen in the browser pane on the fake admin: the Performance page's paper days with the warning, the reference's range and a day without an entry signal; the five groups on the Exits page; a closed position drawn on its turbo's bid with the index below.
- **Not seen on the server:** a paper day of the real journal, the drift on the real days, a real position's chart on the recorder's bars.

## v0.48.0 - Guards before entries resume: orders a second apart, one source of signals per index, an account guard, the day's breakers, a spread limit, and each position's worst

**Release date:** 2026-10-26

The first of three releases from the search of 2026-10-26 for what WATA is missing. They come from the record of 2 September to 20 October 2026: 118 trades, −69.75 % summed, the losses on days of 11 to 15 trades, three stop-losses at −7 % filled at −16.7 %, −30.2 % and +0.5 %, one order in ten waiting 60 s or more for Saxo. Each new setting is off until set, and the backtests and the dashboard repeat each new rule.

- **An order is no longer held a minute by Saxo's rate limit.** Saxo takes one order a second per session (its `SessionOrders` limit), and an order refused for it (429) carries `X-RateLimit-SessionOrders-Reset`, about a second. The client read only `X-RateLimit-Session-Reset`, absent there, and waited its 60 s default before asking again: one order in ten of 27 Jul–26 Oct 2026 took 60 s or more to be accepted (the 90th percentile, 60.3 s, median 0.26 s). Now (`src/saxo_openapi/async_client.py`):
  - order requests (POST, PATCH or DELETE of an order, not its precheck) leave `ORDER_SPACING_SECONDS` (1.05 s) apart, `OrderPacer`: two sales at once, or the other side sold right after a purchase, wait under a second instead of being refused;
  - a refusal is waited as long as the limit that ran out says (`wait_after_refusal`): about a second for the order limit, the session's reset for the others, and not at all for the app's limit of the day, which is not asked again.
  The services share one session at Saxo: two of them ordering in the same second can still be refused, and now wait about a second.
- **One source of signals per index** (`trade.config.signal_sources`): each index takes TradingView's alerts (`tradingview`, and any index not named) or the TA engine's live rule (`engine`), never both. They feed one store, which keeps the newest signal of each index: a rule live beside TradingView's alerts would close what they opened, and the reverse.
  - The web server answers a webhook for an `engine` index without keeping it (`ignored`), and counts it (`/internal/webhook`): the Signals page says how many came since it started and the last one, so an alert left on in TradingView is seen.
  - The TA engine sends nothing for an index that takes TradingView's alerts, journaled with why (`NOT_SOURCE`, counted on the Engine monitor).
  - A rule goes live only on an index the web server runs with set to the engine: a hard requirement, which "Go live anyway" does not skip.
  - The scheduler's close of the day and the signals sent from the admin come through `/internal/signal`, and are taken whatever the source.
  - Health warns of an `engine` index with no live rule, and of a live rule on an index that is not. The review before a save warns of a change that leaves either.
  - The Configuration page offers each index's source in a list (a map's values may now be picked from one).
- **An account guard** (`risk_management.pause_below_balance_eur`, `pause_after_drawdown_percent`; off until set): new entries are paused once the account is worth less than the floor, or that much less than its highest since entries were last resumed.
  - It is the operator's own pause, said to be the guard's on the dashboard (its banner and the Next entry tile) and once on Telegram. Only the operator resumes it, and the resume starts the highest afresh (`entries_resumed_at`).
  - The value is Saxo's `TotalValue`, read with the balance the trader asks for anyway: every 30 s on its keep-warm timer, where the guard runs between signals, and before an entry, read again only when older than 2 minutes.
  - The highest is the larger of the daily values the report records since the resume (`account_balance_history`) and those the trader read since its start. A deposit raises it; a withdrawal reads as a fall.
- **The day's breakers** (`risk_management.max_consecutive_losses`, `max_drawdown_from_day_best_percent`; off until set): no new entry for the rest of the day once that many of the day's trades lost in a row, or once the day's compounded result is that many points under the best it reached at a close (0 before the first). The −25 % day limit let 19 October reach −28.5 % over 15 trades. One module (`src/trade/day_breakers.py`) for the trader, the backtests and the dashboard's Next entry tile.
- **The widest spread bought** (`trade.config.turbo_preference.max_spread_percent`; no limit until set): of the turbos in the price range, those whose spread is wider than that share of their ask are left out before the cheapest is chosen, in the trader, the watchlist manager and the backtests. With none left, the entry fails and names the narrowest spread seen.
- **Each position's worst result**, kept beside its best: 0 until it falls under its open, never while a fresh quote is awaited, the database keeping the lower. It is in a table of its own (`position_worst`: the schema never alters an existing table), shown on the Positions page ("Worst so far" for an open position, a column one click away for the closed ones, and in the CSV), returned by Claude's `data_trades`, and exported for research. Positions closed before this version have none.
- **The Positions and Orders timelines read earliest first** (ab60152, committed on 2026-10-26 and released with this version): the steps of an order, and the events of a position, are put in the order of their moments, whichever clock they were read on. Saxo often dates a fill before its answer reached WATA.

**On the live path:**
- The orders' pacing and the 429 waits apply at once, with no setting.
- The worst result is written after the sales are attempted, as the best is, from the position monitor.
- An index absent from `signal_sources` takes TradingView's alerts as before. A rule live on an index not set to the engine sends nothing from now on (none is live on the server).
- Everything else is off until set.

**Backtests:** four new settings repeat the breakers, the guard and the spread limit (all 0, which changes nothing), and `src/trade/async_services.py`, which every run's code digest holds, changed: every run made before is marked stale. `src/trade/account_guard.py` and `src/trade/day_breakers.py` join the digest.

**Verification status:**
- 3,040 Python tests pass on Python 3.12, the Pine runner's included (3.14 not run here), and 21 are skipped. The new ones:
  - the client against a mock transport: each limit's wait, the request id kept, the app's day not waited, orders spaced, other requests never;
  - the webhook ignored and counted for an `engine` index, `/internal/signal` taken, the state behind the internal token;
  - the engine's refusal journaled, the go-live requirement (forced or not), health and the save preview's warnings;
  - the guard: floor, highest recorded and read, the resume starting afresh, one pause and one message;
  - the breakers: the row, the fall from the day's best, off;
  - parity with the live trader for each new refusal (8 breaker and 7 guard scenarios), the spread limit against the live helper;
  - the worst result written when it falls, never for a position that only rose.
- **The new settings absent change nothing**: a Pine run (3 days, 24 trades, random entries, edge) and a sweep of 4 cells, each made on the same recorded files by v0.47.0's code and by this version's, gave the same files, but for what says when and with which code they were made.
- The new SQL was run on a PostgreSQL 16 (pgserver), through the real managers and the admin's queries: the day's results in close order, the worst kept at the lower, the guard's pause and the resume, the highest since a moment, the worst read beside each position.
- 1,156 interface tests pass (the Next entry tile's new states, the Signals page's notes, the closed table's columns); lint, types and the build are clean.
- Seen in the browser pane on the fake admin: the dashboard's banner and tile say the pause is the guard's; the Signals page counts TradingView's ignored alerts; "Worst so far" on the open positions; the four limits and the spread on the Configuration page; the source picked from a list; the save preview's warning.
- **Not seen on the server:** the 429 waits on Saxo's real answers, the account guard on the real balance, the web server ignoring a real TradingView alert.

## v0.47.0 - Range bars answered faster, read live a bar at a time, and the Charts page's scripts continued on the bars that are over

**Release date:** 2026-10-25

- **A range-bar answer takes half the time, and a sixth of the bytes** (`GET /api/data/assets/{provider}/{key}/range-bars`):
  - The bars are built in a thread (`_range_answer`), the rows still read on the request loop. A month's build no longer holds up the admin's other requests, its event streams and live prices among them.
  - Their rows are written by `pydantic_core.to_json`, the rest of the answer as FastAPI writes it (`_with_rows`, which the `/bars` route uses too). FastAPI's own encoder took 58 ms of a day of R60's 113; now it is 3.4.
  - `price_decimals` reads each distinct price once: a day of US100's ten-second bars holds 6,720 distinct prices among 34,080. It was 381 ms of a month of R600's 914.
  - The admin's answers of 4 kB or more go out gzipped, at level 5 (`CompressedAnswers` in `src/admin/app.py`). A day of R60 is 0.13 MB instead of 0.82, compressed in 12 ms. A request that accepts `text/event-stream`, and `/mcp`, go around it: Starlette's compressing middleware holds an answer's headers back until its first bytes.

  A day of R60 (9,601 bars) is now 52 ms of Python instead of 113, and a month of R600 526 ms instead of 914. Measured on the Mac: the route's steps over a made-up US100 shaped on a real day.
- **A live range chart reads only its new bars.** `range-bars` takes two new parameters:
  - `after`: the bars from a moment on, still built from `from`, their volumes counted over all of them;
  - `newest`: the bars built from the first day of the period from which they fit in 12,000. That day is said in `from`, rather than a refusal.

  The Charts page asks for `newest` once. Before, it asked for three days, then two, then one when they were too many. Then, at each closed ten seconds, it asks for the bars from its last one on: about 1 kB, where each read was the whole series again (0.8 MB a day of R60). Its live stream starts from the newest bar the chart was given, not from a whole read for its last two bars. The asset pages and the Data section read as before: no `after`, no `newest`, the refusal kept.
- **The Charts page's scripts run on the bars that are over**, as the TA engine runs a rule's: a bar of time 10 s after its end, a range bar once the server says it is complete. The bar still growing shows its prices, and the script's values once it is over. A script runs again when one more bar is over, not at each quote: on a chart of time, that was every second.
- **Their runs continue with the new bars, in Vela-pinets' worker** (`admin_ui/vite/velaContinuedRuns.ts`). It is patched at build time like the time-zone formatters and Vela's seconds, and the build stops if a piece of the worker's code is not found exactly once.
  - The new bars are appended to the PineTS of the last whole run and run on its context, as the TA engine continues a rule's run (`Runner.continueRun`).
  - A script that reads what a whole run gives otherwise (`barstate.*`, `request.*`, a strategy…) runs whole each time, as before. That check is `wholeBecause`, now `engine/wholeRuns.ts`, shared with the runner.
  - A whole run is made at the start, on a change of inputs, of the visible range or of history, when bars before the new ones changed, and every 10 minutes.

  Measured on the user's Kernel VWAP script (light v5, with its library), over Dukascopy's US100 of 15–17 Sep 2026:

  | Bars | New bars, 1 to 20 at a time | A whole run |
  |---|---|---|
  | 2,670 bars of one minute | 41–62 ms | 3.8 s |
  | 4,344 range bars of 6 points | 73–152 ms | 20.5 s |

  The models and alerts are a whole run's, but for the labels' numbers: PineTS numbers labels with a counter of the whole worker, which every whole run moves on.

**On the live path**: nothing. Only the admin and its interface change. `RangeBarBuilder` and the files of the backtests' code digest are unchanged, so no run is marked stale.

**Verification status:**
- 2,952 Python tests pass on Python 3.12, the Pine runner's included (3.14 not run here), and 20 are skipped. 7 of them are new:
  - the decimals equal to a price-by-price reading's, on 25 random series;
  - `after` equal to the tail of a whole answer;
  - `newest` cut to the newest bars rather than refused;
  - `newest` built from the first day whose bars fit, said in `from`;
  - the rows' JSON parsed equal to FastAPI's;
  - gzip on a big answer and not on a small one;
  - an event stream and `/mcp` never compressed.
- 1,147 interface tests pass, 14 of them new:
  - the bars that are over: time, 45 s, the last ones, range;
  - a run only when one more bar is over, a timer when the market closes, history, the throttle of range charts;
  - WataBars: one request from the first day that fits, a cut answer not widened, older days and too many bars read anew;
  - the live stream started from the newest bar given;
  - the patched worker run in a Node `vm`: continued models and alerts equal to whole runs' (a script with `var` and `ta.*`), and whole runs for a script not marked or when the bars before changed.

  Lint and types are clean, and the build holds the patched worker.
- The user's script was compared in the patched worker, as above.
- **Seen in the browser pane on the fake admin**, its made-up market opened on a Sunday:
  - A live R60 chart of US100 with the EMA cross script made one `newest` read of 570 kB (111 kB sent), then one `after` read of about 0.9 kB each ten seconds.
  - The scripts were handed the bars up to the last one over, and each new one once. A new bar's run took 1 to 7 ms, against 26 to 36 ms for a whole run of about 500 bars.
  - On bars of one minute, a run came when a minute was over plus ten seconds, and none in between.
- **Not run on the server**: the answers' timings on its database, and the Charts page on the real Capital.com feed.

## v0.46.1 - undici 8.12.3 under the interface's tests

**Release date:** 2026-10-25

- **undici 8.12.3** (from 8.11.2), for GitHub's high advisory GHSA-xjj6-f33q-929c (Dependabot alert 49 on `main`), along with two moderate ones (GHSA-4qv8-2p9j-2685, GHSA-f72v-6w45-q472):
  - a response with too many content encodings could crash the process;
  - an event stream could take unbounded memory;
  - an integrity check could be passed with an algorithm written in capitals.
- undici comes only with jsdom, the browser the interface's tests run in (`"dev": true` in the lock). jsdom asks for `^8.11.2`, so only the lock changes.

**On the live path**: nothing. The built interface, the Pine runner and the checker hold no undici: their 71 files are byte for byte the same after the update. The server's package would differ only by its version, so this release is not deployed.

**Verification status:**
- 1,133 interface tests pass; lint and types are clean.
- One whole run failed once, on `orders.test.tsx` ("open onto what happened…"), which checks a disclosure as visible right after its click. The same file then passed five times alone, and in two more whole runs.
- OSV lists no advisory left for any package of `requirements.txt` or of the lock (348).

## v0.46.0 - A signal rule's days of bars, counted, its inputs in the script's groups, and the recorded bars found by their time

**Release date:** 2026-10-25

- **"Days of bars before each day" says what it is, under the field rather than on hover, and counts what it makes.** It decides how many bars the TA engine runs the rule's script on: each day at its `restart_time` (21:15 UTC) the engine starts the rule again on the bars of those days before, runs the script over them once without sending anything, then adds each new bar, so that the script runs on those days of bars after the restart and on one day more by the next. A day is 24 hours counted back from the restart: a weekend or a holiday counts and brings no bar, so that on a Monday one day before Sunday evening's restart holds none.
  - The Market step of the rule's dialog counts the bars for the asset, side and bars chosen, and the days typed: those the script was started on at the last restart, those it would run on now, and those of each engine day of the week (`GET /api/ta/history`, `src/admin/ta_history.py`). They are made by the engine's own builders on the Capital.com feed's rows, from the rule's own start: the tests hold the count to what the engine loads, on bars of minutes, 45 seconds, hours and range bars.
  - The list of rules gives the engine's restart time beside its `history_days` (`engine_restart_time`), which the dialog says in the trading timezone of the day and in UTC.
- **A script's inputs are set out in the groups it declares** (the `group` of its `input.*()` calls, a constant's value included, as PineTS reads them), the sections of TradingView's Inputs tab: each group in a box named after it, where its first input is declared, with all of its inputs in their order; the inputs of no group where they are declared, between the groups. In the rule's dialog and in the Backtests form, which share the fields.
- **The bars of a period across every instrument are found by their time** (`price_bar_10s`, a BRIN index on `ts`, `idx_price_bar_10s_ts`). Until now they were found through the key, which starts with the instrument: a day's read went through the whole month. On a month in the server's shape (42 turbos, 860 minutes a day, 4.8 million bars), a day is now 3,206 pages read against 68,144:
  - the research export's day;
  - the Availability page for today alone, 173 ms against 186;
  - each page of `wataprices export`, about 40 ms against 121;
  - the lab's reload of a day, 50 ms against 215.

  The index weighs 32 kB a month, and the price recorder builds it at its first start, in 0.5 s for a month. Writing a bucket of 42 bars stays at 0.43 ms (0.42 before).

  On the server, without the index, a day's read went through all of October's 1.65 million bars so far: 25,598 pages, 177 ms (2026-10-25).
- **One read is slower when everything is in memory: the Availability page's week**, 860 ms against 708, although it reads four times fewer pages. PostgreSQL now sorts the week in one process, where before it scanned the month in three.

**Verification status:**
- 2,921 Python tests pass on Python 3.12, the Pine runner's included (3.14 not run here), 28 of them new: the count equal to what the engine loads, on bars of one minute, 45 seconds and an hour and range bars, with none, one and two days of the rule's own; a day 24 hours back from the restart, a weekend bringing no bar (one day before a Monday's restart holds none, three reach Friday's session); the week counted whatever the rule's days; the route (the feed's rows read from the first engine day of the week, a page at a time, the engine's days and restart time without days of the rule's own, what it refuses, behind the session), the restart time in the list of rules; the schema holds the BRIN index on the bars' time. The lab's round trip runs it on two real databases.
- The new SQL run on a real PostgreSQL 16 (`pgserver`): read a page at a time through a read-only pool, it gives the engine's own rows exactly (25,568 of them, the asks missing included).
- Measured on a real PostgreSQL 16 (pgserver) with the server's memory settings, over a month made up in the server's shape, through WATA's own queries (`DatabaseData`, `AdminQueries`, the research export, `export_bars`). Per-instrument reads keep their plans and pages: a backtest's day, the charts, the list of assets.
- The recorder's own `init_price_history_schema` builds the index over a recorded month in 0.47 s, and costs nothing at the next start.
- 1,133 interface tests pass, 9 of them new: a draft's request (a length typed as people write it, range bars, the days only when the rule has its own), the help in the trading timezone of the next restart (summer and winter time), the sentences (a weekend restart, no day before), the week's days, the inputs' sections (gathered, ungrouped between, names as written), the dialog's count asked again for typed days, the inputs in their groups and changed there.
- **Seen in the browser pane on the fake admin**: the Market step's help and count on minutes, three days and range bars, on a Sunday whose last restart found only Friday's last minutes; the inputs of a script with groups (one named by a constant, an input of no group between them, a group's inputs gathered from further down) in the dialog and in the Backtests form; desktop light, phone width dark.
- The server's database was read before the index, read-only (sizes, settings, two query plans).
- **Not run on the server**: the count on the Capital.com feed's recorded rows; the BRIN index.

## v0.45.0 - The Configuration page by section, and a purge the services survive

**Release date:** 2026-10-25

- **The purge of the credentials' old places would have stopped every service at its next start.** It takes Saxo's AppKey and AppSecret out of `config.json`, which v0.44.0's `ConfigurationManager` still required. It now takes an app object without both (its addresses stay, read while `SAXO_REDIRECT_URL` is not set) but still refuses one without either half. The purge also checks the purged file with that validator before it writes anything, and refuses otherwise: run it from this version on.
- **`watavault`**, a command of the server made by the install script: `watavault migrate [--dry-run | --purge-old]` runs the compose file's `vault_tools` in the folder of the version installed, and `watavault export-saxo` runs in the trader's container. `vault_tools` starts PostgreSQL itself, so that it runs with every service stopped.
- **The Configuration page's groups are under the sections of the menu**:
  - Trading: day targets, market hours, signals, size, exits, the watchlist.
  - Analysis: the daily report, backtests.
  - Data: Saxo, the price recorder, Capital.com.
  - Technical Analysis: the TA engine.
  - Operations: the admin, Claude, logs, infrastructure, credentials.

  Backtests, Claude and the daily report are groups of their own, taken out of "Admin and Claude" and "Reporting and logs". Each section and group has its icon, on the overview and in the list beside each group, which runs across the top on a phone, with the group shown brought into view.
- **Inside a group, the parameters that go together are under one heading**, linked from the top of the page: the session, the stream and the calls to Saxo's API; buying power, size by time of day, size by confidence, which turbo. The keys nothing reads come last, under "Read by nothing". Every parameter is under one heading, which the catalog's tests hold.
- **The services WATA connects to have their own marks**: Saxo, Capital.com, TradingView, Telegram, PostgreSQL, RabbitMQ and Claude. They appear on the groups, the credentials, the System page's Saxo and Claude panels and the Data providers, and each is listed in the third-party notices.
- **The tabs JSON and Whole file are gone, and Previous versions opens again.** The tabs were links that waited for the page to follow them, and this page never did.
- **The admin's page is sent with `Cache-Control: no-cache`.** A browser kept the page of before a deploy for a while, which asked for assets the deploy had replaced.

**Verification status:**
- 2,878 Python tests pass on Python 3.12 and 3.14, 10 of them new: Saxo's app in `config.json` with its key and secret or neither, a purged file taken by the services' validator, a purge refused (nothing written) when the validator would refuse it, the groups under the menu's sections in its order, each parameter under one block of its group, the page given both, `watavault` and `vault_tools` starting the database, the page sent with `no-cache`.
- 1,124 interface tests pass, 7 of them new: the overview by section, the Previous versions tab followed and back, a group's headings and their links, the keys nothing reads under their own, the blocks and sections worked out from the catalog.
- **Seen in the browser pane on the fake admin**: the overview by section with each group's icon and the Saxo, Capital.com and Claude marks; a group's list by section, its headings and links; the credentials with Telegram's and TradingView's marks; PostgreSQL's block; the Previous versions tab; desktop dark, phone width light.
- **Not run on the server**: the purge itself (its check was run on the example configuration, purged and validated).

## v0.44.0 - Saxo's login in PostgreSQL, authorised from the admin

**Release date:** 2026-10-24, with v0.40.0, v0.41.0, v0.42.0 and v0.43.0

Until now Saxo's login was an encrypted file in `var/lib/saxo_auth`, its app in `config.json` (mounted into every container), and a lapsed login was handed back over SSH or by pasting a code the admin wrote into that folder. Each service that found the login lapsed said so on Telegram in turn, every five minutes, and held the lock between them while it waited.

- **Saxo's login is kept in PostgreSQL**, sealed for the four services that log in to Saxo: the trader, the position monitor, the watchlist manager and the price recorder.
  - They renew it in turn, one at a time under the lock they already shared in `var/lib/saxo_auth`, and a renewal is written only if no other service renewed it meanwhile: a refresh token is used once, and Saxo refuses it the second time.
  - While PostgreSQL cannot be written, a renewed token waits beside the lock, sealed, and the next service to renew writes it: Saxo's login does not depend on the database.
- **Two apps, live and simulation**, each set on the Configuration page's Credentials: its App Key and App Secret, or the app object copied from Saxo's developer portal, which is checked against the account (an app of the other environment, a grant type other than Code, redirect addresses without this server's) and whose addresses are never kept. Saxo's login and token addresses are WATA's own, one pair per account. The services log in with the app of the account `saxo_auth.env` names, which stays a setting of the server: switching it would mix the two accounts' positions in one history.
- **A lapsed login is authorised from the admin**, System page, Saxo connection:
  - "Open Saxo's login" opens Saxo's page with a link made for this login alone, its state kept hashed for ten minutes and used once;
  - with `SAXO_REDIRECT_URL` (`deploy/.env`) set to the admin's `/api/saxo/callback` and registered in the app, Saxo sends the browser back to the admin, which hands the code over by itself and says what came of it; otherwise the address Saxo redirected to is pasted, its state checked;
  - the code is sealed for the four services, and one of them takes it (one only) and exchanges it. `watasaxoauth` does the same on the server.
- **Said once**: Telegram says a lapse once, then every half hour until a login comes, and says when it is back. A service waiting for a code no longer holds the lock: it looks for one every five seconds for five minutes, then asks again at its next need.
- **The admin no longer mounts Saxo's token folder.** It reads when the login was saved and by which service, when it ends, since when it is wanted and what Saxo last answered, never a token.
- **Moving it in**: at the deploy, with the services stopped, the migration of v0.43.0 also takes the app from `config.json` and moves the token file in under the services' lock, then puts the file aside, so that the login goes on without a new one. `export-saxo`, in the trader's container, writes it back for a return to v0.43 (README, Credentials).

**Verification status:**
- 2,868 Python tests pass on Python 3.12 and 3.14, 22 more than v0.43.0: Saxo's login in its row (a fresh token used without asking Saxo, an expired one renewed once under the lock and written as the next generation, one renewed meanwhile by another service used, a refusal said in the row), a lapse (a code handed over exchanged, said once, awaited without the lock, a second service silent), the file of before read while it is there, a renewal kept beside the lock while PostgreSQL cannot be written and read back, the admin's link and its state (hashed, ten minutes, used once), the callback, `watasaxoauth`, the token file moved in and written back for a return (after the purge too), where the admin says each app is read now.
- The new SQL run on a real PostgreSQL 16 (`pgserver`, the live tests of `tests/test_infrastructure_live.py`): two services renewing an expired login at once renew it once, the second reading the first's; a code handed over taken once, a lapse said once. 15 live tests pass, RabbitMQ's left out (none here).
- 1,117 interface tests pass, 12 of them new: the Saxo panel (the login and who saved it, a link opened for this login, an address pasted with its state and a code alone, the callback's outcome, no row yet, no app set and no redirect), the state read from a pasted address, the app object read and checked, a Saxo app filled from it and sealed.
- **Seen in the browser pane on the fake admin**: the login lapsed, its link followed back through the callback to the System page's notice, the login then shown with who saved it; a refused callback; the live app set from a made-up app object of the simulation account, its three warnings, then sealed with its readers' restart offered; desktop dark, phone width light.
- **Not run against Saxo nor on the server**: the exchange of a real code, Saxo's acceptance of the admin's callback as a redirect, the move of the server's token file, the four services sharing the row.

## v0.43.0 - Credentials sealed in PostgreSQL, set from the Configuration page

**Release date:** 2026-10-24, with v0.44.0

Until now WATA's credentials were in five places: `config.json`, mounted into every container, with its twenty backups in clear; `.env`; two encrypted files; the MCP tokens' file. The admin could change none of them.

- **The credentials are kept in PostgreSQL, each sealed for the services that read it**:
  - the Telegram bot (its token and chat), read by the telegram service and each service that sends to Telegram itself when RabbitMQ does not take a message;
  - TradingView's webhook token, read by the web server and the admin;
  - a new internal token, which the trader, the scheduler, the TA engine and the admin send the web server. Until now they sent TradingView's token: an alert's address seen by someone opened the internal endpoints too;
  - the Capital.com login, read by the feed alone;
  - the outside watcher's address, read by the position monitor alone.
- **Sealed**: a value is encrypted once, its key wrapped for each reader with that service's public key; only a reader's private key opens it, and a row moved under another name opens no more. Each service has its key pair, made by the install script in `/app/wata/keys` and mounted into its own container alone. The keys are in no dump nor export: a copy of the database is ciphertext. Keep a copy of `/app/wata/keys`.
- **The Configuration page's Credentials group** shows each one: where the services read it now, when it was set and from where, its last four characters, and what each service last saw when it used it (a message sent, a ping answered, the feed's login). Each has how to obtain it, step by step, and a dialog to set or replace it, checked by the server before anything is written. The admin cannot read back what it seals, except what it uses itself.
- **The tokens are rotated** from the page or `watawebtoken --new`: the one before stays accepted for an hour for TradingView's, the time to change the alerts, and fifteen minutes for the internal one. TradingView's address is shown on request, audited. The Telegram bot can be tried with a test message.
- **A change applies at the next start** of the services that read it, which the card offers to restart.
- **Claude's tokens are in PostgreSQL too**, made from the System page (shown once) or `watamcptoken`. The file of before is moved in when the admin first starts.
- **A service never reads a credential elsewhere than its row** when it has one. One that cannot open it does without it and says so: the web server refuses, the trader's watch says it cannot poll, the feed idles, the telegram service leaves the messages in the queue. Nothing stops and starts again in a loop. One whose row is absent reads its old place, said once in its log.
- **The web server never makes a token up any more**: with none, it refuses every request and says so.
- **Moving them in**: at the deploy, with the services stopped, `docker compose --profile tools run --rm vault_tools migrate --dry-run`, then without `--dry-run` (README, Credentials). The old places stay as they are, so that going back to v0.42 works. `--purge-old`, at your word after a day, clears them.
- **The telegram service keeps the messages Telegram refuses for a wrong bot or chat** (401, 403, 404, "chat not found") in the queue for when they are set right. It dropped them, as it drops a message refused for itself.
- The telegram service and the scheduler now wait for PostgreSQL at their start, where their credentials are.

**Verification status:**
- 2,846 Python tests pass on Python 3.12 and 3.14, 72 of them new: sealing (each reader opens, no other key, any byte changed, a value moved under another name), the keys made once and never replaced, each credential's checks without its value in a refusal, the loader (its rows laid over the configuration and hidden in the logs, an absent row read at its old place, one that cannot be opened never read elsewhere, the database waited for, given up, and the stop heard), the web server's two tokens and the one before a rotation, the admin's list, sealing for the readers alone, rotation, the audit without a value, the webhook's address, the bot tried, the tables it writes, Claude's tokens in the table, the migration and the purge, the keys in the compose file and the install script.
- The new SQL run on a real PostgreSQL 16 (`pgserver`, the live tests of `tests/test_infrastructure_live.py`): a credential set by the admin, replaced, checked, opened by the feed through the admin's read-only pool, not by the trader, removed; Claude's tokens made, used, revoked.
- 1,105 interface tests pass, 9 of them new: what is said of each credential, a bot set and its readers' restart offered, a token rotated and its address shown, the bot tried, nothing set without the keys, a Claude token made and shown once.
- **Seen in the browser pane on the fake admin**, with keys made for it: the Credentials group, a token made and its address shown, the Telegram bot set with the restart of its seven readers offered; desktop dark, phone width light.
- **Not run on the server**: the keys made by the install script, the migration on the server's own files, the services reading their rows.

## v0.42.0 - Services restarted from the admin to apply a change

**Release date:** 2026-10-24, with v0.44.0

A service reads `config.json` when it starts. Until now a change saved from the Configuration page waited for someone to restart the services on the server, and the admin, which has no access to Docker, could only guess which ones still ran without it, from its own start.

- **A control service** (`service_control1`, started with the admin's profile) holds Docker's socket in place of the admin.
  - It makes two calls of Docker's API: what a container is doing, and its restart, at the version of the API the daemon says it serves.
  - It acts only on WATA's ten containers, each checked by its compose label and its image: never PostgreSQL, RabbitMQ, Traefik, the backups or itself.
  - The admin alone reaches it, on a network of their own with no way out, with a token both are given as a secret, made by the install script at the first install.
  - It restarts one container at a time, and a service of the trading path at most once in five minutes and three times an hour, whatever asks it.
- **The System page lists the containers**: running since when, how often restarted, stopped for lack of memory, and the saved changes each does not run with yet. Those are worked out from the journal of saves against each container's start: a change undone since is none, and a change made on the server by hand is said as such. The top bar's "Restart needed" names the services, and the provider pages and the Configuration page's card after a save offer the restart of those concerned.
- **A restart is held back while it could cost a trade**, unless asked anyway (recorded in the audit trail):
  - the trading path while a position is open, in the database or as Saxo lists it to the position monitor, or while the market is open by WATA's hours, as for a deploy;
  - the position monitor while it is still trying to sell a position;
  - the scheduler within two minutes of one of its jobs, which it schedules at its start (a restart just after its time skips the day's);
  - the TA engine while a live rule runs and the market is open;
  - the admin while a backtest or one of Claude's studies runs.

  Those held back can be left out and the others restarted at once.
- **Several services are restarted one after the other**, the admin last, each once the one before is at work again: a heartbeat of its new start, a consumer on its queue, an answer, a state row or a bar of its new start, its log's line. The guards are read again before each one, and the plan stops at the first that does not start again. Its progress is shown as it goes, said on the bell when it ends, and on Telegram when it stopped: whoever asked may have left the page.
- **Restarts are operator actions**, switched off with `admin.actions_enabled`, audited and announced on Telegram, and never within reach of Claude's endpoint. A change of `.env` or of `COMPOSE_PROFILES` still needs `watastop` and `watastart` on the server, which the pages say.
- **The market's hours were read three ways** by the downloads, the research export and the paper days. One function now decides it for them and for the restarts, as the deploy does.
- **The compose file's setup step rewrote `config.json` at each start**, even when the password it writes was already there. It leaves the file as it is then.

**Verification status:**
- 2,774 Python tests pass on Python 3.12 and 3.14, 59 of them new: the Docker client and the calls it refuses, against a fake Docker on a Unix socket too; the control service's token, its list of containers held to the compose file and the catalog, one restart at a time and the trading path's pace; who holds the socket, the network and the token in the compose file; the guards; the changes a service does not run with; a plan's order, readiness, guards read again, failures and their message; the routes, the audit, the top bar.
- 1,096 interface tests pass, 17 of them new: what the pages say of the containers and of a plan, the restart asked, asked anyway, the held ones left out, and the event of a plan's end.
- **Seen in the browser pane on the fake admin**, with a made-up control service: a save, its card's restart, the confirmation with the services held back by an open position, those left out, the others restarted one after the other; desktop dark, phone width light.
- **Not seen on a real Docker here** (none on this Mac): CI runs the control service on the runner's Docker, restarts a container named like WATA's through it, and checks that it then reads a file bind-mounted alone and replaced since, as the editor replaces `config.json`. Not run against the server.

## v0.41.0 - Every parameter of the configuration on its page, with what it changes

**Release date:** 2026-10-24, with v0.44.0

Until now the Configuration page had fields for about forty keys of `config.json`. The rest of `trade.config` (the trading timezone, streaming, polling, the watchlist manager, the TA engine) was reachable only as JSON, and the `admin`, credentials and infrastructure sections only as the whole file.

- **A catalog of every key** (`src/admin/config_catalog/`). For each of the file's parameters it holds:
  - what the parameter does and what else it changes;
  - which parameters it works with;
  - what to watch for: a bound only the code holds (60 turbos asked at most), a timezone that is not the one expected (the TA engine's restart is in UTC, the sizing periods follow the trading timezone);
  - which services read it at their start, so which a change restarts, and what else reads it (the dashboard's limits, new backtests, paper days, the research export);
  - its bounds and its default;
  - whether the page may change it, and if not, why and how it is changed on the server.

  A test holds the catalog to the code:
  - every key of the example file, every setting the sections check themselves and every path the code reads has an entry;
  - no entry describes a key nothing reads;
  - the bounds offered are accepted by the validators, and refused beyond them where the services check them;
  - what the page may change is what the editor takes.
- **The Configuration page is built from it.**
  - An overview leads to fourteen groups and searches every parameter.
  - Each group has a page of its own, with a field for each parameter, what it changes, the parameters it works with as links, and a reset to its default.
  - An hour of the market is shown as it is that day in New York, Paris and UTC, and the page says when the clocks are changed apart.
  - Optional rules (risk limits, US releases) are switched on and off from their group.
  - Read-only keys (credentials masked, infrastructure, the admin's switches and addresses) are shown with why.
  - A key of the file WATA does not know, a typo or a leftover, is listed with the key it resembles: nothing reads it.
  - A draft is kept from group to group, and leaving the page with changes unsaved is asked about.
- **Before a save, the review says** what each parameter becomes, which services apply it at their next start, what else reads it, and what works against what: a close of the day after the end of trading, a trailing stop that arms above the take-profit, the TA engine on with the Capital.com feed off, exits judged on stale quotes. The server checks the change as a save would, the admin's own section included (`AdminSettings`, and bounds for the limits the page now changes).
- **After a save:**
  - the keys changed are written down beside the file, values masked;
  - the Previous versions tab shows what each save changed;
  - the audit entry and Telegram name the keys and the services to restart;
  - the page gives the restart command of the services named. Restarting them from the page comes with the next version.
- **The admin's limits can be changed from the page**: session times, backtests, Claude's endpoint and its limits. Its switches (`actions_enabled`, `config_edit_enabled`), the proxies it believes, its address and its folders stay the server's.
- **Keys nothing reads no longer have to be in the file**: `general.position_check`, `general.websocket`, `api_limits.top_positions`, `retry_config.retry_sleep_seconds`. The page says so.
- **The admin takes the watchlist manager as on unless switched off**, as the trader does; it took it as off.
- **The Capital.com provider page said `docker restart capital_feed1` after a change of the login in `.env`.** A restart keeps the environment the container was created with: it now says `watastart`.

**Verification status:**
- 2,715 Python tests pass on Python 3.12 and 3.14, 143 of them new: the catalog against the code and the files (138), the preview, the change journal and history, the audit's detail, and the keys nothing reads taken out of the file.
- 1,079 interface tests pass, 31 of them new: the catalog's model, the timezones, and the page.
  - The overview and its search.
  - A group with who reads each parameter and what it changes.
  - An optional rule switched on and the draft kept through another group.
  - A value out of bounds refused before anything is sent.
  - A group that does not exist.
  - The review and the save with its restart command.
  - Leaving the page asked about, moving between its views not.
- **Seen in the browser pane on the fake admin:** desktop dark and light, phone width light.

## v0.40.0 - Services that stop cleanly, and secrets kept out of the logs

**Release date:** 2026-10-24, with v0.44.0

The first step of the configuration's rework (every parameter on the page, the credentials in PostgreSQL, services restarted from the admin): a restart from the admin is only safe once a service can be stopped without being cut off, and secrets must not be left in the logs the admin shows.

Until now no WATA service ever received Docker's stop. The image starts each role through a shell script, which never passes SIGTERM on to Python. Docker waited 10 seconds and killed the service, so no stopping code ever ran: not the trader's, not the monitor's, nor the handlers the recorder, the feed and the TA engine already had.

- **Each service now stops cleanly**, at a deploy as at any restart.
  - The start script hands its place to Python (`exec`), and the compose file runs tini as PID 1 (`init: true`), which hands it the signal.
  - **The trader** finishes the signal it is handling, then polls no more (`stop_grace_period` 60 s). An order cut off between Saxo taking it and WATA writing it down would leave a position with no row, which nothing manages or adopts.
  - **The position monitor** starts no new sale and waits for the one it has sent to Saxo (15 s at most), then stops its stream and its loops (`stop_grace_period` 45 s). What was still to be sold is decided again at its next start.
  - **The scheduler** leaves its loop between two jobs.
  - The others stop at once.
- **No secret in a log line.**
  - Every line a service writes is cleaned:
    - by shape: a token in an address, a Bearer header, Saxo's stream address and account keys, Telegram's bot address, a password in an address;
    - by value: the secrets of `config.json`, the webhook token, Saxo's tokens, the Capital.com login and the outside watcher's address.
  - uvicorn's access log is cleaned too; it wrote TradingView's webhook token with each request.
  - The HTTP and WebSocket libraries stay at `WARNING` whatever `logging.level` says. At `INFO`, httpx wrote:
    - the outside watcher's address every minute;
    - Telegram's address with the bot's token, each time a message was sent directly;
    - Saxo's account keys with every request.
  - The admin's Logs page shows and searches the older lines cleaned the same way.
- **The Telegram service no longer crash-loops on a message Telegram refuses.**
  - Its request has a time limit.
  - Its errors no longer name the address, which holds the token.
  - A message refused for what it is (400 to 499 but 429) is dropped with a log line instead of stopping the service again and again.
  - One Telegram could not take for now goes back to the queue after 5 s.
- **The deploy's own "Stop the application" step works.** It ran a `cd … &&` without a shell and always failed, leaving the install script's stop as the only one. It now stops the version running at the time, every container included.
- `python -m src.saxo_authen` no longer prints the access token.

**Verification status:**
- 2,572 Python tests pass on Python 3.12 and 3.14. The new ones cover:
  - the shapes and registered values masked;
  - a plain word not taken for a secret;
  - an exception's text cleaned;
  - uvicorn's access log keeping its five arguments;
  - a service's log file holding no secret, its libraries kept quiet;
  - the admin's Logs page;
  - the Telegram service's answers;
  - the trader's wait for signals cut off at once while the signal in hand is finished;
  - the monitor starting no sale once stopping and waiting for the one under way;
  - the compose file, the start script, CI's check and the deploy's stop;
  - the monitor's stop kept out of the code every backtest's digest holds, so no run is marked as made with other code.
- **Not yet seen:** a service stopped by real Docker. CI's image job does it (it stops the scheduler's container and reads its line).

## v0.39.0 - Real-time prices from Saxo, and New York's hours read as such everywhere

**Release date:** 2026-10-24

The deploy of v0.38.0 showed that Saxo serves WATA's session at `OrdersOnly`, the level at which Saxo gives an app delayed market data. Saxo flagged none of the quotes recorded since 13 October as delayed (0 of 1.79 million bars), but the turbos WATA trades were quoted about every 30 seconds while the index moved every second.

- **Real-time prices, when switched on** (`trade.config.saxo_session.full_trading_level`, off unless true; a switch under Market hours on the Configuration page). The trader asks Saxo for the full level of WATA's session (`FullTradingAndChat`) at its start, reads it back ten seconds later, then checks it every minute.
  - The services share one login, hence one session: the position monitor and the price recorder get the level the trader got.
  - One session of an account holds that level, the last to ask: while WATA holds it, SaxoTraderGO loses it and may be logged off.
  - When another session takes it, WATA says so on Telegram and asks for it again.
  - A refusal is said every quarter of an hour, and is a warning in health while WATA is below the level it asks for.
- **Hours written in New York's time are read in it everywhere**, as the trader, the monitor and the scheduler already read them: in the price recorder, which would have taken the nights without quotes for incidents and the US session's silences for none, in the admin's downloads, paper days and research export, and in the MCP's market. Days are still counted in the trading timezone.
  - In the weeks Europe and the US are five hours apart, 02:00 in New York is 07:00 in Paris, an hour before Saxo quotes the turbos: an entry then finds none.

**Verification status:**
- 2,545 Python tests pass, 13 of them new: the level asked for and confirmed, asked for again after another session took it, a refusal said every quarter of an hour and warned of in health, nothing asked without the setting, the setting's check, and New York's hours read in New York's time by the recorder, the downloads, paper days and the research export, with Paris days.
- 1,048 interface tests pass; lint and type checks are clean.
- Not seen: Saxo granting the level, and whether real-time prices change the turbos' 30-second quotes (to be read on Monday's bars).

## v0.38.0 - A position judged from Saxo's next quote, and backtests priced at it

**Release date:** 2026-10-24, with v0.34.0, v0.35.0, v0.36.0 and v0.37.0

From the record. Saxo sends the turbos WATA trades a new quote about every 30 seconds (40 at the 95th percentile on the turbos recorded from 13 to 20 October), while it fills an order at the live price. On 19 October a long was bought at 10:38:37 for 5.055 while Saxo still quoted the turbo at 4.627, its quote of 10:38:10, from before the index rose 25 points. The monitor set the one against the other, saw −8.47 % and sold; the sale filled at +0.51 %. From July to October, six daily profit targets were "met" 1 to 6 seconds after a purchase, on gains of +0.7 to +4.2 % that filled at −0.07 to −1.96 %. The backtests made the opposite mistake: they bought at the quote standing at the fill, on average 0.48 % under what WATA paid (8.3 % that day).

- **A position just bought is judged from Saxo's next quote** (`src/trade/fresh_quote.py`). Seen within two minutes of its opening, it is not judged on its bid until that bid changes: no stop, take-profit, trailing stop or daily target, and its best result is not raised. A quote that does not change says nothing new, so waiting for it costs no information. The day's close and the sale before a US release are not held back. On unless `position_management.wait_for_fresh_quote` is false: a switch on the Configuration page, shown on while the key is absent.
- **Backtests price an order at the turbo's next quote**: the first quote Saxo sent after the one standing at the fill, within two minutes, for a purchase and for a sale by a signal, by the day's close or before a release; an exit of the monitor still sells at the bid that decided it. On WATA's 31 purchases of 13 to 20 October, the next quote is 0.04 % from the price paid on average and the standing one 0.48 % (median error 0.21 % against 0.34 %, the largest 1.46 % against 8.3 %).
  - A new run is priced at the next quote and judged as the monitor judges; both are settings of the form.
  - A run made before keeps the standing quote, and is marked as made with other code.
  - With the next quote and the wait switched off, a run replays the monitor of before, its false exits included.
  - Measured fills keep pricing from the quote when the order left, which is what their measure compares.
  - A fill 1 % or more from the standing quote is said in the trade's notes.

After deploying: make a rule's reference run again before reading its days on paper beside it, so that both are priced alike.

**Verification status:**
- 2,532 Python tests pass, 38 of them new: the module, the monitor on the record's cases (the stop of 19 October not taken, a target not met on a quote from before a fall, a stop after the next quote taken at once, a position held since before a restart judged at once, the sale before a release still made), parity with the backtest with the wait on and off, the next quote read from a turbo's bars, the 19 October trade replayed on a test day (bought at the next quote 5.092 where WATA paid 5.055; without the wait, sold at −9.13 % as the monitor of before sold at −8.47 %), the settings of new and older runs, the configuration's check.
- 1,048 interface tests pass, 1 of them new (a switch shown on while its key is absent); lint and type checks are clean.
- Not seen: against Saxo, nor a backtest of the server's days (they run the deployed code).

## v0.37.0 - Going live held to its readiness, and sweeps of the signals' delay

**Release date:** 2026-10-24, with v0.38.0

The last of four releases on what WATA lacked to trade reliably (v0.34.0 to v0.37.0). Its changes to trading were to be measured first, and none was built. A replay of the journal's signals 0.5, 15, 30 and 60 s after WATA received them (experiment 439d40, the 9 recorded days of 13 to 23 October) ended at +4.67 %, −40.0 %, −44.2 % and −35.7 %. All of the difference is two days, and neither is a cost of seconds: on 21 October the day's first trade met the day's +0.5 % target in 24 s at 0.5 s and missed it at 15 s, after which the day lost −26.9 % over 21 trades; on 19 October the 0.5 s replay was saved by one trade bought at a bad recorded quote. Past 15 s, more delay costs nothing more. Inconclusive. Set beside WATA's real positions, the replay at 0.5 s with fixed fills makes +0.67 points a trade more than WATA did (the median), and with 15 or 30 s added it comes out like WATA's. The other measurements planned (a pause after losing days, exits in index points, fewer flips) wait for 20 recorded days: on a strategy without a measured edge, a rule that trades less looks better for that alone.

- **A signal rule goes live only once it is ready** (`src/admin/ta_readiness.py`): a week of weekdays in shadow, a signal journaled, no day on paper outside the range of its reference run, the engine running it without fault. Until now the confirmation said these check by check and left the switch to the operator. Short of one, the server now refuses the switch unless the operator ticks "Go live anyway", and the audit trail says what was missing. The script's latest version is still only said.
- **A sweep of the signals' delay measures it**: each combination's signals arrive its own delay after WATA received them, where every combination had the run's and the sweep gave one result five times. A combination that closes the day at another time gets its own closes.

**Verification status:**
- 2,494 Python tests pass (v0.34.0 to v0.37.0 together, the live PostgreSQL and RabbitMQ tests not run), 7 of them new (a rule short of its readiness refused, then taken live anyway and so audited; each check of the readiness; a sweep of the delay and one of the close time), with Node 24 for the Pine runner's own, its bundle built again first (the one kept here predated v0.30.0).
- 1,047 interface tests pass, 3 of them new (a rule not ready waits for "Go live anyway", which the server is told; a refusal the page did not foresee offers it; what the server holds back, check by check); lint and type checks are clean.
- Not seen: the confirmation in a browser, and a rule taken live on the server.

## v0.36.0 - Calendar and operations

**Release date:** 2026-10-24, with v0.38.0

- **The US market's holidays and early closes are a file** (`src/trade/data/us_market_calendar.csv`, from NYSE's announcement of 23 December 2025 for 2026 and 2027; `src/trade/market_calendar.py`). The trader takes no entry on a US holiday (WATA traded Labor Day 2026) and none late on a day that closes early, and the day's close comes that much earlier (scheduler and position monitor alike). The backtests and the dashboard's tile do the same, parity tested. From 30 days before its last day, the scheduler's morning message and health say it needs its next year. `market_closed_dates` still applies.
- **`market_hours.timezone`** (optional, `America/New_York` for instance): the trading hours, the risky minutes and the day's close are then New York's, which keeps them right in the weeks Europe and the US change clocks apart (25 October to 1 November 2026).
- **The risky minutes run from their hour and minute to the end of the day.** Counting the minute alone in each hour left holes in a window of more than an hour.
- **The database is dumped each night** (`pg_backup1`, `deploy/pg_backup.sh`, at 02:17 UTC, without the bars except on Sundays). 14 nights and 4 Sundays are kept and `lab/sync.sh` pulls them to the Mac. `pg_backup.sh check` restores the newest into a scratch database and counts the trading tables. Health shows the last dump.
- **A deploy is refused while WATA holds a position or the market is open by its hours** (`-e force=true` deploys anyway).
- **Out of memory, the kernel kills the admin and the backups before the trading path** (`oom_score_adj`).
- An optional number on the Configuration page may stay empty: it no longer holds the form back.

**Verification status:**
- `pg_backup.sh now`, then `check`, run against a PostgreSQL 16 (pgserver): dumped, restored, the trading tables counted. The compose file and the playbook are held by `tests/test_deploy_compose.py`.
- The Configuration page's optional numbers checked in a browser against the dev server.
- Not seen: a dump on the server, a deploy refused, an early close.

## v0.35.0 - Know when WATA is blind

**Release date:** 2026-10-24, with v0.38.0

- **The trader and the position monitor beat every 15 s** (`service_heartbeat`, `src/heartbeat.py`). The admin's health judges them by it, not by a log line or a queue consumer, and lists the sales the monitor is still trying to make.
- **The trader watches itself** (`src/trade/trader_watch.py`): a web server it cannot poll, no signal for `reporting.signal_silence_minutes` in trading hours (off unless set; on the Configuration page), Saxo refusing to renew the login, the level Saxo serves the session at. No new position while Saxo refuses the renewal, and the dashboard's tile says so.
- **Saxo's answer to a refused renewal is kept and said**: on 23 October the login lapsed at 20:05 and nothing said why. A 429, a 5xx or no answer is tried again twice.
- **No turbo is bought on a quote Saxo says is delayed.**
- **A silent position stream with positions open is replaced by REST checks every 5 s**, and the stream client takes its token in a thread: a renewal no longer freezes the monitor's loop.
- **Telegram is reached directly when RabbitMQ refuses a message**, and `WATA_HEARTBEAT_URL` (in `.env`, the position monitor's alone) pings an outside dead-man's switch each minute while it is healthy.

**Verification status:**
- The heartbeat's write run against a PostgreSQL 16 (pgserver); the stream client's tests against a local WebSocket server (`LocalSaxoStream`) pass with the token taken in a thread.
- Not seen against Saxo: a refused renewal's answer, the session's level, a delayed quote, a silent stream replaced by REST checks. The dead-man's switch and the Telegram fallback were not tried.

## v0.34.0 - Never hold what WATA cannot sell

**Release date:** 2026-10-24, with v0.38.0

From the record of 25 July to 24 October: a long held through the CPI of 14 October (its turbo unquoted for 250 s) sold at −30 %, two Friday positions held over the weekend, 43 of 245 closes labelled "SaxoAPI" though WATA sold them.

- **A sale is kept until Saxo no longer lists the position** (`src/trade/close_intents.py`): tried again with growing waits and said on Telegram less and less often. A sale already working at Saxo is waited for. The position monitor tries every second, whether the stream brings prices or not.
- **The trader hands what it could not sell to the position monitor** (`src/trade/ops_queue.py`, a `close_position` ops message with its reason). A close says what it could not sell and why, where it said "No open position to close".
- **With a cash reserve, an entry that failed still sells the other side**, as the classic mode does (the simulator too).
- **Nothing is held after the day's close**: the monitor sells what is left a minute after `close_position_time`. With the `macro_news` rule's new `flatten_minutes_before`, nothing is held into a US release either (mirrored, parity tested; on the Configuration page). The scheduler's close is tried three times, and its failure said on Telegram.
- **Every order request has its own `x-request-id`** (the id it is kept under): Saxo refuses an identical order request within 15 s.
- **A position WATA bought but lost (no row) is recorded again and managed**; one bought by hand is named once and left alone.
- **The reconciliation keeps WATA's own sale reason**: "SaxoAPI" only for what WATA did not sell.
- `src/trade/macro_calendar.py` is part of the backtests' code digest.

**Verification status:**
- The new reads of the order requests (WATA's sale reasons, its purchases) and the row of an adopted position run against a PostgreSQL 16 (pgserver).
- Not seen against Saxo: a sale kept until the position is gone, the `x-request-id`, a position adopted, a close handed over by the trader.

## v0.33.0 - Admin: a close followed to its sale, live lines, funnels, trend tiles, Claude's trace, an Undo, previews, a map of the services, clocks, a live pill

**Release date:** 2026-10-23, with v0.30.0, v0.31.0 and v0.32.0

Twelve more of EasyUI's components, three of them added to EasyUI that day (the funnel, the live line, the stat card). The admin interface only: no server route, query or trading service changes; the dev server's fake data follows (a close that takes a few seconds, Claude's calls).

- **A close is followed to its sale** (EasyUI's `payment-status`): once the slide is done, a card under the top bar says each step, from the close asked to the sell Saxo took, then "Sold" with the price, the result and the time it took; or Saxo's refusal as Saxo wrote it, the position still open; or, a minute and a quarter on, that no sell was seen (the monitor drops a request older than a minute). A signal sent by hand is followed the same way, to the trader's decision and the position it bought. The card reads what the pages read and acts on nothing; it outlives the row it was asked from.
- **An open position drawn live** (EasyUI's `live-line-chart`): its performance as the monitor publishes it, scrolling over fifteen minutes, on the dashboard and in an open position's row, its change over the window said in points; hovering or touching it stops it to read a moment. The server keeps only the latest value: the line starts when the tab first read it, and the tab keeps half an hour of it.
- **Where the signals go, as a funnel** (EasyUI's `funnel-chart`): a run's "Why" from its entry signals to its winning trades (passed the rules, had a recorded turbo, bought, won), the biggest drop named; the Signals page the same for the entry signals the trader decided, over the journal it read. The four tallies stay under the run's.
- **Tiles with a trend to scrub** (EasyUI's `stat-card`): the dashboard's day profit and loss with the days before it, and the Report's account value with its change since the first daily report, each a line read day by day by pointer, touch or the arrow keys. The other tiles are unchanged.
- **Claude's calls as a trace** (EasyUI's `ai-agent-activity`): System › Claude's last calls, each with its outcome in words and its time, opening on its arguments as the log keeps them and the token that made it.
- **Runs are removed with an Undo** (EasyUI's `undo-toast`): from the selection, the failed attempts or a run's page, they leave the list at once and are deleted when the bar runs out, eight seconds on; Undo keeps them. Nothing is deleted before: a tab closed meanwhile deletes nothing.
- **A run's actions in one button** (EasyUI's `split-button`): "Run again with changes", its menu holding Make a shadow rule, Set as the rule's reference, Rename and Remove. Stop stays a button of its own while a run is active. Links stay links.
- **Previews on hover, focus or a tap** (EasyUI's `peek-card`): a link to a run shows its total, trades, won and random runs beaten (Experiments, Compare, a stress or a model check, the bell); a link to a position what it was and made (Orders, an order's and a refusal's details, the Signals journal, where the position is now a link); a run's rule its mode, script and bars. A click still follows the link; on a phone the first tap opens the preview, whose own link leads on.
- **A map of the services on System** (EasyUI's `dependency-trace`): TradingView, Saxo and Capital.com outside, the ten services, PostgreSQL and RabbitMQ, each with its health as an icon and a word; hovering or focusing one traces what it calls and what calls it, each link named. From a laptop's width up; the table stays.
- **New York beside Paris on the dashboard** (EasyUI's `airport-matrix-clock`), with the US open in the session's time and the hours between the two: from 25 October to 1 November the open is at 14:30 in Paris, five hours apart.
- **.pine files dropped on Indicators** (EasyUI's `animated-file-upload`): several at once, imported one after the other, libraries first, each with its outcome and a link to its script; one opens in the editor, as the button's did.
- **A live pill in the top bar** (EasyUI's `dynamic-island`): on every page, the open positions' live result, or whether the next entry would be taken; it opens on the positions with their Close and what holds the next entry back. It replaces the "Entries paused" chip.

My calls: one followed request at a time, its card under the top bar (toasts and a table's selection are at the bottom); a close said dropped 75 s after its ask; an Undo of eight seconds, the former backtester's runs keeping their question; Stop never in the menu; a preview opening on a tap only where it is a link of a page (the bell's entries open on a pointer and the keyboard only, a tap following them); the funnel's stages in one blue ramp (`--chart-funnel-1..5`), its last step allowed to recede (2.5:1, its figure written beside it); no change pill on a tile of profit and loss (a percentage of a profit means nothing); the pill hidden on a phone when it has nothing to say. Fixed in the copies on the way: the undo toast's bar went back to full after a pause, and a re-render restarted its countdown; the live line gave a change against the first value ever seen and drew sixty frames a second for a fifteen-minute window; the preview card added a second tab stop and followed the link it was opened from; the trace's rows and the map's nodes took no keyboard; the map cut names to seven letters; the clock had no Paris; the uploader started every file at once. The components were copied from EasyUI's commit `7c106d4` of 23 October; `admin_ui/README.md` lists each change.

**Verification status:**
- 1,038 interface tests pass, 55 of them new (a close followed to its sale and to Saxo's refusal, a signal to its decision, the live samples and the dashboard's lines, both funnels, the trend tiles scrubbed with the keyboard, the market clock around the clock changes, Claude's trace, an Undo in time and an expired one, the run's menu and removal, previews by focus and by a tap, the services map's data and trace, two .pine files dropped, the pill, its Close behind a confirmation); lint, type checks and the build are clean.
- 2,367 Python tests pass (16 skipped: the live PostgreSQL and RabbitMQ tests and the lab's round trip, which need what this Mac does not run), with Node 24 for the Pine runner's own. No Python file changed but the dev server's fake data.
- In a browser against the dev server, light and dark, at about 890 px, 1,440 px and a phone's 375 px: a close from the pill refused by Saxo, then sold, the card saying each step; a long signal sent and refused by the cooldown; the dashboard's live line, clocks and trend tile; both funnels; Claude's trace opened; the services map traced from the trader and from PostgreSQL; a run's menu, a run removed and undone (kept on the server past the eight seconds) and one removed for good; a position's preview on the Orders page; the pill on a phone, opened across the screen.
- Fixed after that look: the opened pill grew over the menu (now from its left edge); the followed card sat under the toasts at the bottom right (now under the top bar); the undo toast's line was cut; a funnel stage losing nothing said "−0.0%".
- Not seen: a real tap (the pane's taps are clicks: the touch paths are in the tests), files dropped in a browser, a screen reader, the server's services and events.

## v0.32.0 - Admin: a bell for events, ⌘K, searchable lists, hints, versions as a ledger, runs side by side, heatmaps, rolling figures

**Release date:** 2026-10-23, with v0.33.0

Eight more of EasyUI's components, where the admin's pages had a use for them. One server change, for the heatmaps: the Exits page and a backtest's breakdowns count the trades by weekday and hour of opening.

- **A bell in the top bar keeps this tab's events** (EasyUI's `notification-bell`): what each toast said (a position opened or closed, a sell Saxo refused, a signal decided, a service down or back, Saxo's authorisation, a backtest finished, prices downloaded, entries paused or resumed), 50 at most, newest first, the unread counted. Each leads to where it happened: the position, its order, the run. A reload keeps them, another tab has its own. The switch for browser notifications moved into its footer.
- **⌘K (Ctrl+K), or the top bar's search button, goes anywhere by name** (EasyUI's `spotlight-search`): the menu's pages, New backtest, New script, the runs, the signal rules, the scripts, the assets (turbos that ended left out), a position or an order by its number. It only goes somewhere: nothing in it trades or changes anything.
- **Long lists can be searched** (EasyUI's `combobox`): the asset of the script editor's test (every turbo not ended: type a level, "24150", or a symbol), a backtest's asset and the setting of each sweep axis. Short lists keep their select.
- **Hints show on a tap and on keyboard focus** (EasyUI's `directional-tooltip`, through `Hint`), where a `title` showed only to a mouse: why a control is disabled or what a state means. The top bar's chips and Live/Polling, a live rule's Delete, a run made with other code, a rule's days of history, the editor's Save while its script has errors, an interval with too many bars, a sell Saxo refused, a flagged asset, a configuration field in error, the basket's disabled actions. Screen readers read each with its control.
- **The configuration's previous versions are a ledger** (EasyUI's `recovery-ledger`): the file in use at the top, then each version it replaced, newest first, with its size and file name. A version opens on what restoring it would change, and only then offers Restore, which still asks for the slide, now saying how many changes it makes.
- **Runs compared are a matrix** (EasyUI's `smart-comparison`): a column per run (its name a link, its colour on the chart, its source and total at the top), rows of what it ran, what differs between the runs and their figures, "Only what differs" and a search over the rows; on a phone, one run at a time. The chart of the days stays.
- **Heatmaps** (EasyUI's `activity-heatmap`), gains and losses each on a scale of its own, by size:
  - Performance: the period's days as a calendar, a column a week from Monday.
  - Exits: the trades by weekday and hour of opening, in the trading time zone; the same in a run's "Where the result comes from" ("Weekday and hour"). Each cell says its result, its trades and the share won, read cell by cell with the arrow keys; the figures are also in a table under it.
  - Teal for gains, red for losses, four steps each: a gain and a loss of one size stay apart for colour-blind readers, which the bars' emerald and red do not at their paler steps.
- **The live figures roll to each new value** (EasyUI's `animated-number`): an open position's performance and unrealised result (dashboard and Positions), the day's profit and loss on the dashboard. Still where the system asks for less motion; screen readers read the value, not the rolling digits.

Server: `/api/exits` adds `by_weekday_hour`, a run's breakdowns `weekday_hour` (`src/admin/weekday_hour.py`). It stays out of `src/admin/analysis.py`, which is part of every run's code digest: no run is marked as made with other code.

My calls: Restore offered only once a version is open and read; Monday to Friday always on the weekday heatmaps, a weekend day only with trades, the hours from the first traded to the last; the calendar from the start of the period (a year when it has none); 50 entries listed in ⌘K, the others found by typing. Fixed in the copies on the way: the heatmap found the cell a column and a row off the pointer, and its keyboard could start on a day not drawn; the ledger's line ran beside its pips; rolling digits stood higher than a sign beside them. The components were copied from EasyUI's commit `50effaf` of 23 October; `admin_ui/README.md` lists each change.

**Verification status:**
- 983 interface tests pass, 36 of them new (the bell and where each event leads, ⌘K, the searchable lists, the hints, the ledger and a restore, the matrix's "Only what differs", the heatmaps' cells, colours, keyboard, table and month labels, the Exits and Performance panels, a run's "Weekday and hour", the rolling figures with and without reduced motion); lint, type checks and the build are clean.
- 2,352 Python tests pass (16 skipped), the weekday and hour of the Exits query and of a run's breakdowns among them. The Exits query run on a throwaway PostgreSQL 16: weekdays and hours of Paris across the change of clocks, a trade opened at 23:10 UTC on Sunday 25 October counted on Monday at 0:00.
- In a browser against the fake admin, light and dark, at the pane's width (about 890 px) and a phone's 375 px: the Exits heatmap (the cell under the pointer, its tooltip and what a screen reader hears), the Performance calendar (the period's days only, read with the arrow keys), a run's "Weekday and hour"; the bell's events leading to their order and read once followed; ⌘K by its shortcut and its button (a turbo found by "24150", runs, rules and a script by "ema cross", each opened); the backtest form's asset list searched; a live rule's Delete hint on a phone; a version of the configuration saved, opened, restored after the slide, the ledger then listing the file the toast named; two runs compared, "Only what differs" leaving their one different input and the figures; the day's profit and loss and a position's live values settling on their digits.
- Fixed after that look: the rolling digits' columns were one digit tall, so a roll moved them a tenth of a digit and showed the wrong ones; the calendar's months, the heatmap's cells when a run traded in two hours, a value cut after its minus sign on a phone, a tooltip's arrow beside its button.
- Not seen: a real tap (the pane's taps are clicks: the tests cover the touch path), a screen reader, 1,440 px, the editor test's asset list in a browser (its test covers it), the events of the real services, the server.

## v0.31.0 - Admin: EasyUI's 404, a run's parts as a nav, a rule in steps, timelines, a selection basket

**Release date:** 2026-10-23, with v0.33.0

Five of EasyUI's components where the user asked for them. The admin interface only: nothing the trading services, the TA engine or the server's routes do changes.

- **Every page whose address names nothing shows EasyUI's new 404** (a frosted folder over an orange "404", redesigned since the copy of 11 October): the address that was asked, the way to the dashboard and back, and up to three pages it may have meant. Besides the router's catch-all (which suggests the page of the menu the address was under), a backtest, a day it did not cover, a script, an asset or a provider that does not exist now say so in it, named in the top bar's trail ("Backtests › No such backtest") and the tab, where they showed "Could not load" or a panel of their own. `/data/providers/constructor` no longer reads as a provider.
- **A run's parts are a nav that follows the scroll** (EasyUI's `scroll-progress-nav`): numbered, the part being read lit, a line of how far down the page is, a way back to the top. It stays at the top of the page, on a phone too as the part being read and a menu of the others. Each part is still a link (`#edge`), opened in another tab at its place; a click scrolls to it and puts it in the address without a step more to go back through. Trades, Signals and Days stay tabs.
- **A signal rule is made in four steps** (EasyUI's `stepper`, as a backtest is): the script, its market (asset, bars, indice, days of history), its inputs and alerts, then the review, unchanged. What is wrong is said under its step; the review lists what is left, each leading back to its step, and the rule is made only once nothing is. Changing a rule takes the same steps. "Run v3" opens on the inputs and alerts, what a new version may change; "Run Helpers v2" on the review.
- **An order's moments are a timeline** (EasyUI's `interactive-timeline`), on the Orders page: each step's moment and note, open; what went wrong in red, what did not end as it should in amber; the first of them, or else the last step, picked out. **A position's events are one timeline**: the moments of the order that opened it, the sells Saxo did not take, then those of the order that closed it, each marked Entry or Exit, under the two orders' lines and sentences.
- **What is selected in the backtests and the signal rules is in a basket** (EasyUI's `selection-basket`) that stays at the bottom of the screen while the list is on it: how many, all of them (every row the search and filters leave, on every page), none, and what can be done with them.
  - Backtests: Compare (a link, from two to four finished runs) and Remove, which leave the top of the page. A run that waits or runs has no box, as before.
  - Signal rules: Switch off, Switch to shadow, Delete (after a confirmation that lists them). One rule after the other, each with the revision the last answer gave; the first refusal stops it and says how far it went. A live rule has no box: going live, or leaving it, stays one rule at a time with its confirmation. The table's boxes did nothing until now; the header's is disabled while no rule of the page can be chosen.
  - The signal journal's rows lose their boxes: records, with nothing to do with several at once (they did nothing either).

My calls: the 404's way back uses the admin's own buttons; a live rule and a waiting run cannot be selected; a newer script version opens the rule on its inputs and alerts. The components were copied from EasyUI's commit `50effaf` of 23 October and given a light theme, links where they lead elsewhere and the admin's focus ring (`admin_ui/README.md` lists each change).

**Verification status:**
- 947 interface tests pass, 22 of them new (the not-found pages and their trail, the nav's parts and a click on one, the rule's steps and where each start opens, the bulk changes of rules with their revisions and a refusal, the basket of runs, the table's held selection, the timelines' steps); lint, type checks and the build are clean. No Python changed; the Pine runner and checker are untouched.
- In a browser against the fake admin, light and dark at 1,440 px and a phone's 375 px: the 404 of an unknown address, backtest, script, asset and provider (trail, tab, address, suggestions); a run's nav (all ten parts fit at 1,440 px, the part being read lit as the page scrolls, a click puts `#curves` in the address and lands the part just under the nav, the phone's pill and menu, nothing scrolling sideways); a rule made through the four steps, two rules switched off then deleted from the basket, a live rule without a box; two runs removed from the basket, Compare disabled with its reason; a position's timeline and an order's, one that gave no position in red.
- Not seen: the smooth scroll itself (the browser pane was hidden, which stops a page's animations: where a part lands was checked with an instant scroll), Compare as a link with two finished runs (the tests cover it), the basket in the dark theme, a position's refused sells in a browser (the tests cover them), the server.

## v0.30.0 - Technical Analysis: each new bar continues its rule's run

**Release date:** 2026-10-23, with v0.33.0

The TA engine ran a rule's script over all of its bars at each new one. On the server that was 2.7 s a run (3.8 s at 95 %) for the user's Kernel + Avg multi VWAP rule on R60, and more as the day went on: about 5,600 bars at 08:47 in Paris with a day of history, 9,500 by the evening. The kernel library was 4 % of it; the rest was PineTS running every bar again. Each new bar now continues the run where it stopped.

### Continued runs

- **A rule's new bars continue its run** (`continued` in the load the engine sends, `Runner.continueRun` in `admin_ui/src/features/ta/engine/runnerCore.ts`). The runner keeps the PineTS and the context of the rule's whole run, and runs each new bar on them, as a whole run runs its last bar: PineTS's own loop (`_executeIterations`) on the same context, the bar added as PineTS adds one (`_appendCandle`). These are PineTS's private members, checked at each load: a PineTS without them runs every rule whole, as before.
- **Measured on the user's rule** (script v5 with its KernelFunctions library, R60 on capital/US100, the bars of 21 and 22 October read through the MCP), with the built runner and the shadow runner's heap of 256 MB: loaded on the 4,263 bars before the restart, then 5,213 new bars one at a time, the day's every alert was the whole run's (5,238 of 5,238, the 13 that make signals among them). 0.34 ms a bar on the Mac (3 ms at most), where a whole run of the day's 9,476 bars took 2.0 s there and about 4.6 s on the server.
- **What still runs whole at each new bar**: a script that reads what a whole run gives otherwise at an earlier bar (`wholeBecause`, read in its code, comments and strings left out): where the bars end (`barstate` but `isfirst`, `last_bar_index`, `last_bar_time`, `session.islastbar`), the clock (`timenow`, `math.random`), another series (`request.*`), the chart's visible range, and a `strategy()`. Its rule says why: `whole` in its state, said in the Engine column of the Signal rules page.
- **Checked against a whole run**: at a rule's first new bar, then every ten minutes (`CHECK_SECONDS`), at the end of a tick that leaves the time it should take (its last whole run's and a quarter more), or anyway once ten minutes late; one check a tick, live rules first. The whole run's alerts and plots (keyed as PineTS keys them, two plots of one title apart) are compared with the continued run's over the bars since the last check; the same, the next bars continue the whole run's context. On the user's rule, a check every 60 bars over the day: 87 checks, all the same, 1.3 s each on the Mac.
- **A difference**, or a whole run that fails where the continued one went on, makes the rule run whole at each new bar until the engine starts again. It is said on Telegram once (once a day for a shadow rule an agent made).
- **Memory**: a held run keeps its memory between bars (56 MB of heap for the user's rule at 9,476 bars, 65 MB with one held, 175 MB with three). After a load or a check, a runner whose heap is past half of its old space (`HELD_HEAP_SHARE`, measured after a collection the runner makes itself, its `gc` in a context of its own that no script sees) puts its run of the most bars back to whole runs. A runner that ends while it holds continued runs (its memory, a timeout) runs its rules whole until the next `restart_time`.
- **Unchanged**: replays, backtests, studies and paper days load whole days, as before; the backtests' code digest is the same, so no run is marked stale. The Pine runner's answers kept per day for backtests (`_signal_cache`) are keyed by the runner and are made again once.

### The Engine monitor

- **Each rule's runs say how many continued its run**, and its checks against a whole run: how many, the longest, and the last difference (the Rules table).
- **A new check of the last 15 minutes, "Continued runs as whole runs"**, fails when a whole run gave otherwise than a live rule's continued run, and health says it; a shadow rule's difference is a note.
- **The ticks that checked a continued run are left out of "Ticks on time"**, as those that loaded a rule are: a whole run more, by design.
- **The charts of the runs say what a break in their lines is**: a time in which no rule had a new bar to run, so nothing was measured. On range bars, a quiet price: on 23 October between 10:52 and 11:55 in Paris, the only minutes without an R60 bar of US100 were 11:03 and 11:14, where the lines broke.
- The checks are kept in their tick's `figures.checks` (`ta_engine_tick`); a run's continuation in its row's `figures` (`ta_rule_run`, which the engine now writes).

**Deploying it:** nothing to set. `package.sh` builds the runner again.

**Verification status:** 2,366 Python tests pass, the built runner's among them (Node 24: a rule's continued appends against a whole runner's, bar by bar, then a check); the 16 skipped need a database and a queue of their own. On a real PostgreSQL 16 (pgserver), the TA engine's live tests, a continued run and a check that differed among them, written and read back by the monitor's queries. 924 admin interface tests, the type check and the lint pass; in the runner's, a script of many built-ins (averages, bands, an anchored VWAP, `var` state and arrays, a library's weights made on the first bar, times in Paris, labels, `alert()`) continued bar by bar answers what a whole run answers. The user's rule on the real bars of 21 and 22 October, as above. The Engine monitor's Rules table seen on the dev server.

**Not seen:** the engine on the server: a trading day of continued runs, a check's time there, the shadow runner's memory holding a run.

## v0.29.1 - A deploy no longer sets off the TA engine's feed warning, and the engine gets 2.5 GB

**Release date:** 2026-10-22

- **The feed check leaves out the engine's first tick after a start.** At the deploy of v0.29.0, the engine's first tick found the Capital.com feed 99 s behind, the feed having stopped with it, and health said a TA engine warning for the next 15 minutes; every tick after it was 1 to 2 s behind. The engine now marks that tick (`figures.first` of its `ta_engine_tick` row), and the feed's check, its tile and health leave it out. The charts still show it. The daily restart is not a start: the engine's process and the feed keep running.
- **The TA engine's container has 2.5 GB** (`2560M`, was `1024M`; held by `tests/test_deploy_compose.py`). Its first measures on the server: a shadow runner of 256 MB of heap held 729 MB, the native memory PineTS's compiles keep beside the heap, and the container 768 MB of its 1,024, where the memory check fails at 85 %. The runners' heaps are unchanged (`runner_memory_mb` 512, `shadow_runner_memory_mb` 256 by default).

**Deploying it:** nothing to set; the container takes its new memory when `watastart` creates it again.

**Verification status:** 2,357 Python tests pass; the 15 skipped need a database and a queue of their own. On a real PostgreSQL 16 (pgserver), the TA engine's live tests, a first tick 99 s behind among them, left out of how far the feed was.

**Not seen:** a deploy without the warning; the container's 2.5 GB on the server.

## v0.29.0 - Technical Analysis: the Engine monitor

**Release date:** 2026-10-22, with v0.27.0 and v0.28.0

How fast the TA engine runs each rule, how late its signals are, and what became of them, on a page of its own. The engine measures itself to that end and keeps it a week; the signals' delivery and results are read from the journals WATA already keeps, which nothing deletes.

- **The Engine monitor** (Technical Analysis › Engine monitor, `/ta/monitor`):
  - **The last 15 minutes**, checked against WATA's own limits, a check failing at half of its limit: the live signals sent; the live bars run in time (a signal is refused past `max_signal_age_seconds`); the runs on the live runner within their limit (`run_timeout_seconds`, or the rule's bar when shorter); the ticks within their ten seconds; the Capital.com feed up to date (`stale_feed_seconds`); the container's memory under 85 %. Each check leads to the part of the page that says more, five tiles set the figures against their limits, and the page notes what waits on no live signal (a shadow rule waiting its turn, a script that fails, the shadow runner's troubles, measures that could not be written).
  - **Health says the first check that failed**: the TA engine's OK becomes a warning with its sentence in the top bar, on the System page and in the Signal rules page's engine panel, only for what can cost a live signal. The 15 minutes keep it from coming and going: one notice when it starts, one when it ends.
  - **A period**, from an hour to the days kept (1 h, 6 h, 24 h, 3 days, 7 days as tabs that are links), for every rule or one (`?hours=`, `?rule=`):
    - each rule's runs, their time against its limit (median, 95 %, slowest), PineTS's share, its loads and failures, the ticks a shadow rule waited, its signals;
    - over time, the restarts marked: run time, bar close to signals done, tick time, how far the feed was behind, the memory of the container, the runners and the engine, the signals by what became of them;
    - the delivery of the live signals step by step, all on the server's clock: from the bar's close to the engine's tick, the run, the web server's answer, then the trader's order, Saxo's acceptance and the position; what the engine did with each signal (refusals by reason) and what the trader made of those sent;
    - the results: the positions of a live rule's signals, a shadow rule's days on paper.
  - The Signal rules page leads to it (its engine panel, each rule's last run time), and so does the TA engine's name on the System page.
- **The engine measures itself** (`src/ta_engine/monitoring.py`, tables `ta_engine_tick` and `ta_rule_run`):
  - each tick: its time, what it read and wrote, how far the feed had come, the shadow rules left for the next one, the memory of each runner, of the engine and of the container (read from Linux);
  - each run of a rule: the runner's time and PineTS's own, the bars given and the close of the newest, the series the script asked for, the signals it raised. A signal finds its run by its tick: its `raised_at` is the run's `tick_at`.
  - Written in the background once the tick's signals are sent: nothing waits for them, and a database too slow to take them makes the engine drop them, counted and said on the page, never a signal.
  - Kept `trade.config.ta_engine.monitoring_days` (7 by default, 1 to 30), the older ones removed at the engine's start and at each `restart_time`. The admin only reads them: no research export, no MCP tool.
- **A runner gone between two ticks no longer reads as a script that failed.** When a runner process ended while the engine waited (stopped by the kernel for memory, say), the next tick started it again but gave its new bars to the rules it no longer held: each failed with "The script failed on a new bar: No rule … is loaded", said on Telegram, before loading again. The rules now load again at once, with nothing said. The bars the ended runner never evaluated stay unsent, as before: a load's alerts are never signals.
- **Every backtest run shows "Made with other code" once.** The code a run rests on counted the whole of `src/ta_engine`, the live loop that no backtest runs included, so this release marks every run as made with other code (the verdict's code check goes to open; nothing is lost, and a run made again says whether it still holds). It now counts the files a replay runs (`replay`, `rules`, `runner`, `tickers`, `signals`, `settings`, `bars`, `source`): a later change to the live engine alone leaves runs as they are. A test fails on a file of `src/ta_engine` the backtest code imports that the list leaves out.
- The fake admin (`npm run dev:api`) has a live rule and one of Claude's in shadow on ten-second bars, a week of measures, and `FAKE_TA_TROUBLE=slow` for a slow live run.

**Deploying it:** nothing to set. The engine makes its two tables at its next start and keeps a week unless `monitoring_days` says otherwise; until it runs this version, the page says nothing was measured yet and shows the journals' delivery and results alone. `VERSION` goes from 0.27.0 to 0.29.0: v0.28.0, committed without a bump, comes with it.

**Verification status:**
- 2,355 Python tests pass, the TA engine's on the real Pine runner among them. 72 tests are new: the engine's measures and their writer (a store that refuses or hangs costs no signal), the tables and their SQL, the checks at their boundaries, the routes and health, the code digest, the fix (which fails without it). The 2 skipped need what this Mac's run lacks (the lab's real `asyncpg`, the TradingView checker's build).
- 912 interface tests pass, 27 of them new (the monitor's model and page, the menu, the Signal rules page's links); lint, type checks, the build and `build:runner` are clean.
- On a real PostgreSQL 16 (pgserver): the live tests of the TA engine's tables, a signal joined to its run to the microsecond among them, and the purge. With a week of measures of five rules, two on ten-second bars (60,481 ticks, 151,205 runs, 46 MB), the page reads a week in 0.55 s and the checks of the last 15 minutes take 2 ms; with a month (259,201 ticks, 648,005 runs, 195 MB), the 30 days take 2 to 2.5 s, which the page reads every 5 minutes (a day, every minute).
- In a browser against the fake admin, light and dark, at 1,440 px and on a phone's 375 px: every part of the page, the period tabs and the rule filter, the menu's entry and the links from Signal rules and System; with `FAKE_TA_TROUBLE=slow`, the warning of the System page and the failed check with the same sentence. On the phone, nothing scrolls sideways.

**Not seen:** the memory read on the server (`/proc` and cgroup v2, tested on files), the container's limit and the kernel's OOM kills, the real runners' memory; the real feed's lag; the trader's and Saxo's steps with real orders; the warning's notices with the real engine; the engine stopping in Docker. The thresholds may want tuning after a week on the server.

## v0.28.0 - Technical Analysis and Backtests: from a script to a live rule, and whether to believe a run

**Release date:** 2026-10-22, with v0.29.0

The first batch of a review of the Technical Analysis and Backtests pages, for the way a strategy goes: a script, its test, its backtests, a rule in shadow, its days on paper, live. The admin interface only, with one change to the pages' Pine worker: nothing the trading services or the TA engine run changes.

- **Whether a run can be believed, at the top of its page.** A run is checked against the bar Claude's research is held to (the MCP's instructions), each check saying what it found and leading to the part of the page that says more. The pages and Claude now judge a run alike.
  - For a run: at least 30 trades over 20 days, random entries beaten 95 % of the time, an edge in its entries (t of 2.6 at its strongest horizon), its result still above zero a step later and dearer (when it has been stressed), made-up turbos checked against recorded ones (for a run on them), today's code.
  - For a sweep: the choice held on the days held out, its probability of overfitting (0.5 at most), its deflated Sharpe ratio (95 %).
  - The checks say "Not to be believed yet", "Nothing against it so far" with what is still open, or that every check passes. The sentence on too few trades moves into the first check.
- **A run's page has an index of its parts** (Verdict, Trust, Edge, Stress, Day after day, Why, Where it comes from, the tables, What it ran), staying at its top from a tablet up. Each part has an address (`#edge`), which opens the page at it.
- **The steps of a strategy lead to each other.**
  - The script editor has "Backtest v5" (the form filled with that script and version) and "New signal rule" (the rule's dialog opened on it), beside "Open in Charts"; a row of the Indicators list has the backtest too.
  - A run of a Pine script has "Make a shadow rule": the rule's dialog filled with its script version, inputs, alerts, price and bars, made in shadow once reviewed. A run on Dukascopy's us100 becomes a rule on Capital.com's US100, its range counted in that tick: R6000 is R60.
  - The script a run traded is a link on the run's page.
  - The form takes `?script=<id>&version=<n>`, and the Signal rules page `?new=<script>` and `?from-run=<run>`: links like any other.
- **The editor's test draws what the script did**, under the editor across the page: the day's bars, its plots near the prices as lines (four at most, named in a legend; an oscillator off the prices' scale is listed apart), its alerts on their bars. A click on an alert in the list brings it into view. The pages' Pine worker now hands back the plots' numbers of the day it is asked for (`series` of a run); nothing else asks for them.
- **Going live says whether the rule is ready**, in the confirmation, and never stops the switch:
  - a week in shadow;
  - signals journaled;
  - its days on paper within the range of its reference run;
  - the engine running it without fault;
  - the latest version of its script.
- **The TradingView comparison goes from day to day** with ◀ and ▶, the weekends stepped over.
- **Every price chart follows a change of theme**: those of a backtest's day and of one of its trades, and the TradingView comparison's, are drawn again in the other theme, as an asset's chart already was. They kept the colours of the theme they were made in.
- **The list of runs narrows by state, by who made them, experiment, turbos and code**, in its address. Each experiment's runs count is a link to that list. The failed attempts of a request are folded under the run that came after them ("9 earlier failed attempts", each with what it said), and can be removed from there: on the server, 13 of the 32 runs were such attempts.

**Verification status:**
- 885 interface tests pass, 33 of them new, among them a PineTS run on the plots' numbers of a day and the comparison's first tests; each chart's test of another theme fails without its fix. Lint, type checks, the build, `build:runner` and `build:checker` are clean.
- The runner is built from code the change touches (`pineRun.ts`, whose summary it does not use): the TA engine's and the replay's 91 Python tests pass on it, none skipped.
- In a browser against the fake admin, in the light theme, at 1,440 px and on a phone's 375 px: a script tested (its two averages drawn over the day, an alert brought into view from the list), backtested from the editor's button, the run read from its checks down (three failed, the stress one open) and an index link followed to its part, below the index; the rule's dialog opened from that run (its script version, inputs, alerts and bars filled in; not saved), the live confirmation's checks, the comparison stepped back three weekdays, the list narrowed from its address. The list fits a 1,440 px screen. On the phone the index stays in the page's flow and nothing scrolls sideways.

**Not seen:** the dark theme of the new parts (their colours are the theme's tokens); failed attempts folded in a browser (the fake admin had none) and a stress check that passes; the server.

## v0.27.0 - The admin: links that open in another tab, charts in full screen, versions side by side

**Release date:** 2026-10-22, with v0.29.0

The admin interface only: nothing the trading services run changes.

- **What leads to another page is a link**, so that it can be opened in another tab (a right click, ⌘ or Ctrl and a click) as well as followed. Every entry of the menu was a button. So were New indicator, New strategy and New library, New backtest, Experiments and Compare, "Run again with changes", a backtest's day before and after, its trades and the purchases of its signals on a day (a plain click still opens a trade in place, and a second one closes it), Dukascopy's "Set up" in the provider catalog, and the way back to the dashboard from a page that does not exist. Tabs whose view has an address are links too: a run's Trades, Signals and Days (`?tab=`, new), the positions' Open, Closed and All (`?status=`, new), an asset's tabs. A click with a modifier is left to the browser and leaves the page as it was. The Configuration page's tabs stay buttons: they are the modes of one editor, whose unsaved changes another tab would not have.
- **The one-time code of the login page is six boxes** (EasyUI's `OTPInput`), drawn like the password field. Each digit moves on to the next box, Backspace goes back, a pasted code fills them all, and the sixth digit signs in once the password is there (Enter still does). A code filled in whole by a password manager or a phone fills every box: EasyUI's boxes kept one character, which would have cut such a code to its last digit.
- **Indicators**: the Libraries column lists one name a line, each a link to its script. A library's users made one long line there, which pushed the table past the page and the actions out of sight, behind a hidden scroll bar. The columns of short values take what they need, the scripts and their libraries share the rest, and a row's cells start at its top. The table fits without scrolling down to a 1,280 px screen with the sidebar open; a phone shows cards, as before.
- **A script's History is as wide as the screen**: the version chosen and the editor's text side by side, about 650 px each on a 1,440 px screen where they had 200, with line numbers, long lines wrapped, each side named above it. The dialog keeps its height from one version to the next.
- **Charts go full screen**: the chart and its controls over the whole window, and the window over the whole screen where the browser allows it. The page itself is made full screen, so Vela's menus and the admin's notices stay in sight. Escape leaves it, after closing an open menu of Vela's first. On an iPhone, which has no full screen for a page, the chart fills the window.

**Verification status:**
- 852 tests pass in the interface's suite (9 new: the menu's links and a click with Ctrl, the code boxes and the sign-in by the sixth digit, a whole code at once, the history dialog, full screen with and without the browser's, a run's tabs); lint, type checks and the build are clean.
- In a browser against the fake admin, light and dark, at 1,440 px and on a phone's 375 px, with four scripts shaped like the server's (their names, imports and description lengths, read from its list): the Indicators table, the history of a script saved twice, the chart in full screen and back with Vela's indicator menu opened over it, the sign-in with the code boxes (five digits arriving at once, then the sixth), the menu's links followed in place without reloading the page.

**Not seen:** a browser's own full screen (the browser used grants none to a page, so the chart filling the window is what was seen); "Open in new tab" from a right click (a ⌘-click was left to the browser, which opened the link's address); a phone's or a password manager's autofill of the code; the server.

## v0.26.3 - PineTS 0.12.0, Vela 0.8.5 and Vela-pinets 0.2.17

**Release date:** 2026-10-21, with v0.26.1 and v0.26.2

The three LuxAlgo packages of the Technical Analysis pages and the TA engine, released on 2026-10-19, pinned exactly as before (`admin_ui/package.json`). Nothing else changes in the lock file; their licences and Vela's NOTICE are the same.

- **PineTS 0.12.0** (from 0.11.1) mostly rebuilds how a `strategy()` fills its orders (TradingView's path inside a bar, margin, risk rules), which WATA does not use: only alerts make signals. Beside it come fixes that bring scripts closer to TradingView: `ta.cross*` inside a lazy `and` or `or`, `ta.*` inside local blocks and on sources that start with `na`, `request.security` in a function called from several places, `(expr)[n]` inside `and`, `or` and `?:`, `x := switch`, `math.round_to_mintick`, `varip`. They can change what another script raises; they did not change what the Kernel VWAP scripts raise (below).
- **Vela-pinets 0.2.17** (from 0.2.16) carries PineTS 0.12.0 in its worker, the one the Charts page runs scripts in, and now moves a `plot()` by its `offset`, which it drew unshifted.
- **Vela 0.8.5** (from 0.8.4): panes keep the height they were dragged to when an indicator is added, an overlay can be brought in front of the candles from its legend, built-in studies wait for the whole history before they compute instead of sliding while it loads, and a plot shifted forward draws past the last candle. Linear Regression becomes two studies, Least Squares Moving Average and Linear Regression Slope; a saved chart opens with the one it had.
- **WATA's three changes to the packages at build time still find their code**, unchanged: seconds on Vela's chart (`vite/velaSeconds.ts`), a formatter per time zone in each copy of PineTS (`vite/pinetsZoneFormat.ts`), Vela-pinets' worker as a file of its own (`vite/velaPineWorker.ts`). The runner's hello says `0.12.0+zone-format`.

**On the live path**: the TA engine's runner is built with PineTS 0.12.0 at the deploy, so every signal rule, live or shadow, runs on it from then on: on the scripts compared below its alerts are the same as 0.11.1's, and it is about 5 % slower. The trader, the web server and the position monitor are untouched, and TradingView's alerts never go through PineTS. Backtests made before are not marked stale (the code digest covers the Python code; each run names its PineTS in `engine.runner`), and the runner's day cache starts empty after the deploy: its keys hold the runner's build.

**Verification status:**
- The interface's 843 tests pass, the live strategy's among them (it reads `wata-tradingview-scripts`); lint, type checks, the build, `build:runner` and `build:checker` are clean, and `python -m src.ta_engine.runner` answers with PineTS 0.12.0. The Python suite passes with the new runner and checker built (2,285 tests; those that need a PostgreSQL, a RabbitMQ or `pgserver` skipped, as without them before).
- The same signals: `python -m src.ta_engine.replay` run with the runner built from 0.11.1 and from 0.12.0, on the three Dukascopy days of this Mac (2026-09-15, 09-17 and 09-22), for the lean and the live copies of the Kernel VWAP script (the live one's providers on the chart's own series) and `kernel-vwap.pine`, on R6000, 1-minute and 30-second bars: 21,157 alerts, every one and every signal the same. The same replay took 8.3 s with 0.12.0 and 7.9 s with 0.11.1.
- In a browser, against the fake admin built with them: Capital.com's US100 live on 10-second bars with the seconds on the crosshair, a Pine script and its alerts drawn through the new worker file, the editor's test, a built-in study of Vela drawn at once.

**Not seen:** the server; Capital.com's real prices and the recorded turbos with PineTS 0.12.0; Vela's new pane and layer controls.

## v0.26.2 - Long Pine backtests no longer run out of memory, and research gets more of the server

**Release date:** 2026-10-21, with v0.26.3

### The Pine runner

- **The Pine runner compiles a rule's script once while its source and inputs stay the same** (`load` in `admin_ui/src/features/ta/engine/runnerCore.ts`), where it compiled it at every load. Each PineTS compile leaves native memory behind that the process never gets back, about 60 MB for the Kernel VWAP script. That memory lies outside V8's heap, so `--max-old-space-size` does not bound it: with a heap of 512 MB instead of 1,024 the runner grew the same way, to 1.3 GB. A backtest loads its script again for each engine day. On the server the runner of the 90-day Kernel VWAP run was killed by the kernel every 10 to 20 engine days in the admin's 1,536 MB, and the run finished only on its tenth attempt, each one reading the days already done from the day cache. Each day also ran slower than the one before, 2.8 s on the first and 9.7 s on the thirtieth of the same size.
- Now, over 90 engine days of that script, the runner holds 405 to 450 MB and runs a day in about 1 s.
- **The TA engine's runner gains too**: the engine loads each rule again at its daily restart, with the same script and inputs.

### Memory limits for a server of 8 GB

WATA used about 1.25 GB of the server's 8 GB at rest, and the two limits that were reached were the admin's and PostgreSQL's (`deploy/docker-compose.yml`):

- **The admin container gets 3 GB** (1.5 GB before). A backtest, its Pine runner and one of Claude's Pine studies fit side by side. It keeps its one processor, so the services that trade keep the rest.
- **PostgreSQL gets 1.5 GB** (512 MB before) and settings of its own, where it ran on the image's defaults: `shared_buffers` 512 MB (128 MB), `effective_cache_size` 1 GB, `work_mem` 16 MB (4 MB), and a `/dev/shm` of 256 MB (64 MB) for the memory parallel queries share. More of the price tables that backtests and the Data pages read stays in memory.
- **A Pine study gets a heap of 768 MB** (`admin.mcp.study_memory_mb`, 384 before, still 128 to 1,024).
- **The free memory a study waits for leaves out the file cache the kernel takes back** (`inactive_file` of the container's `memory.stat`, `cgroup_memory` in `src/admin/studies.py`). The price files and the runner's day cache the admin reads filled its memory with cache, and a study could be refused with nothing really short. A run that dies says the admin's memory then on the same measure.
- The other containers keep their limits; the trader has none.

**On the live path**: the TA engine's runner keeps a rule's compiled script when the rule is loaded again unchanged; a rule with another version or other inputs is compiled again. The deploy recreates the PostgreSQL container with its new settings, so the database restarts: deploy while the market is closed. The trader, the web server and the position monitor are untouched. Backtests give the same signals and are not marked stale (the code digest covers the Python code), but the runner's day cache starts empty after the deploy: its keys hold the runner's build.

**Verification status:**
- A test of the runner core (`runnerCore.test.ts`): a rule loaded twice with the same script and inputs makes one indicator and answers what a fresh compile answers (alerts, plots, inputs); other inputs, or another rule, are compiled for themselves. It fails without the change. 843 tests pass in the interface's suite; lint, type checks, the build, `build:runner` and `build:checker` are clean.
- Measured on this Mac with the built runner and the Kernel VWAP scripts (the lean copy and the full one with `request.security`) on 30 to 90 made-up Capital.com days of 5,300 R60 bars: the same alerts on every day before and after the change, memory flat, a day in 0.9 to 1.7 s. Before it: 1.2 GB and 9.7 s by the thirtieth day.
- `tests/test_deploy_compose.py` holds both containers' limits and PostgreSQL's settings; a test reads the container's memory with and without its inactive file cache.

**Not seen:** the server. After the deploy:
- the limits: 3 GiB for `admin1` and 1.5 GiB for `postgres` (`docker stats`), `SHOW shared_buffers` 512MB in the database;
- a Pine backtest of more than three weeks finishing at its first attempt, the runner's peak (`runner_peak_mb` in its progress) under about 500 MB;
- `admin.mcp.study_memory_mb` in the server's `config.json`: where it says 384 (the example's value when the deploy of v0.23.0 added `admin.mcp`), it stays 384 until it is changed to 768 or removed. The MCP `status` tool shows the value in use (`limits`).

## v0.26.1 - certifi no longer trusts the compromised emSign root

**Release date:** 2026-10-21, deployed with v0.26.3

- **certifi 2026.10.19** (from 2024.7.4), for GitHub's critical advisory GHSA-6q48-6c7w-9gw2 (Dependabot alert 46 on `main`). The bundle `requests` and `httpx` verify every HTTPS connection with trusted "emSign ECC Root CA - G3", eight of whose intermediate certificates had their private keys compromised: whoever holds one, and sits on the network path, could pass for any site. WATA's connections that go through it are Saxo's REST API and login (the trader's balances and orders), Capital.com's API, Telegram and Dukascopy. The new bundle drops that root and keeps the three emSign roots not affected (120 certificates where there were 147).
- Nothing else changes: certifi needs no other package, and `requirements.txt` stays the whole environment (`tests/requirements_lock.py`).

**On the live path**: the image's library layer is rebuilt at the next deploy; no code changes.

**Verification status:**
- A fresh environment of `requirements.txt` is exactly what it lists, and 2,281 tests pass in it (1 skipped), on Python 3.12 with Node 24 on the PATH.
- With the new bundle, TLS verifies to every outside host WATA names, as with the old one: `gateway.saxobank.com`, `live.logonvalidation.net` and `live-streaming.saxobank.com` (DigiCert), `api-capital.backend-capital.com` (GlobalSign), `api-streaming-capital.backend-capital.com` (Amazon), `api.telegram.org` (GoDaddy), `datafeed.dukascopy.com` (ZeroSSL).

**Not seen:** the server. At the deploy:
- the image's certifi: 2026.10.19;
- the image's Debian store, which Saxo's and Capital.com's streams verify with (`websockets`, not certifi): whether `/etc/ssl/certs/ca-certificates.crt` still holds "emSign ECC Root CA - G3". The `python:3.14` base is pulled again at each build, so Debian's fix arrives with it;
- pip's own copy of certifi, used only while the image is built.

## v0.26.0 - Signal rules on seconds bars, model checks, and trials made elsewhere

**Release date:** 2026-10-21, with v0.24.0 and v0.25.0

The gaps marked "later" after the first research session through the MCP endpoint (2026-10-21).

- **Signal rules run on bars of any length**, live and shadow, from 10 seconds to a day: the Signal rules dialog offers 10, 20, 30 and 45 s and "Other length…", as the Backtests form does. One check for every rule, backtest and replay (`checked_bars`). The engine was already able to: it ticks every 10 s and builds bars of any length. A rule on 10-second bars runs its script over up to 8,300 bars a day at each new one, about what one on R60 does. A signal its run delays past `max_signal_age_seconds` (60 s) is not sent, journaled with why; Claude's shadow rules stay held to `admin.mcp.shadow_day_ms` an engine day. `rule_shadow_save` takes them (`bars="10S"`).
- **A model check**: a finished run on the recorded turbos made again on turbos made up from the index, without random entries, and its trades paired with the recorded run's by signal. It says how far apart their results are, the correlation, the same exit and both totals. "Check the turbo model" on the run's page (once the turbos are measured), MCP `backtest_derive` kind `model_check` (no trial counted) then `backtest_result` part `model_check`. The comparison is the lab's own (`compare_trades`); the check's folder keeps the recorded run's trades (`recorded_trades.json`) and writes `model_check.json`.
- **Trials made elsewhere count in the journal**: MCP `exp_trials` and `python -m lab exp trials <id> --count N --notes "…"` write down configurations tried outside the runs (a port screened on the Mac, by hand). They count in the family's trials, so in later sweeps' overfitting figures, and the Experiments page lists them with what they were. The 35 variants of the first session can now be counted. 39 tools.
- **The MCP's day budget counts trading days**: weekdays outside the live closed dates, where it counted every calendar day. 120 days with 100 random repetitions fit within `max_day_simulations` (about 86 × 101 = 8,686 of 10,000), where 81 repetitions did before.
- **Every backtest starts with 1,000 €** unless it says another (`DEFAULT_CAPITAL`, 10,000 € before, used when no balance was known): the live balance is no longer handed in, but offered beside it ("start from it" under the form's account; `backtest_options`). At 21.82 €, 34 entries of the session found no turbo to buy. Paper days start with it too; runs made before keep theirs.
- **Not done**, as decided: a second live price source for multi-provider scripts (`request.security` reads Capital.com only).

**On the live path**: the TA engine accepts rules on seconds bars, inert until one is made; the check of a rule's bars is shared by the admin and the engine. The trader, the web server and the position monitor are untouched. Every backtest made before shows as stale (the code digest); its results are unchanged at the same capital.

**Verification status:**
- 2,281 tests pass in Python's suite, 1 skipped, on Python 3.12 with Node 24 on the PATH. Not run on Python 3.14 here: CI runs both. 842 pass in the interface's suite; lint, type checks, the build, `build:runner` and `build:checker` are clean.
- **At the same capital, a run gives the same files as v0.25.0's code**: a run of the EMA cross on the fake admin's recorded days (10 trades, 10 random repetitions), replayed by both versions on the same files. Trades, signals, days, random entries and edge are identical; the summary differs only in `made_with` and the new `model_check` (empty).
- Through the MCP SDK's client, on the fake admin (`FAKE_MCP=1`):
  - `exp_trials` wrote down 35 trials made elsewhere, and the next sweep's `trials_before` was 36;
  - a run without a capital started with 1,000 €;
  - a model check derived from it ran and paired its 6 made-up trades with the recorded ones by signal (`backtest_result` part `model_check`), on a made-up measure;
  - 120 days of made-up turbos with 100 random repetitions were accepted;
  - a shadow rule on 10-second bars was saved after its first run, 8,250 bars in 83 ms.
- In the browser pane:
  - the recorded run's page shows the check with what its trades say, and the check's page its badge, its link and the same sentences;
  - the Experiments page shows "+35 tried elsewhere" and 39 in the family;
  - the Signal rules page lists the 10 s rule;
  - the form's options give 1,000 € with the live balance beside it (the "start from it" link is the interface tests'; the pane, hidden, held the form's steps).
- The engine's tests run a live rule on 10-second bars (sent at the tick after its bar, refused 75 s late) and refuse a rule edited by hand into a length WATA does not make.

**Not seen:** the server. After a deploy:
- a 10 s shadow rule's journal and paper days, and the engine's time per run with it;
- a model check through Claude Code on the server's recorded days, once the turbos are measured again on more days than the four the model rests on;
- `exp_trials` for the 35 variants of the first session, in an open experiment of the family `kernel-avg-vwap` (6a5787, where they were screened, is concluded and refuses them).

## v0.25.0 - No entry around US releases, backtests on WATA's own fills, and MCP calls that end in time

**Release date:** 2026-10-21, with v0.26.0

The gaps marked "soon" after the first research session through the MCP endpoint (2026-10-21).

- **No entry around US releases, once the rule is added** (`macro_news` in `trade.rules`, added and removed from the Configuration page's "US releases" section; absent, nothing changes). From 5 minutes before CPI, the jobs report (NFP), PCE or an FOMC statement to 15 minutes after, and to 45 after an FOMC statement, for its press conference: `{"events": ["FOMC", "CPI", "NFP", "PCE"], "minutes_before": 5, "minutes_after": 15, "minutes_after_fomc": 45}`, which `ConfigurationManager` checks (known releases, whole minutes from 0 to 120, 180 after FOMC).
  - The trader checks it right after the trading hours, before anything is sold or bought, and says why: "Breaking trading rule: no entry around CPI (14:30) from 14:25 to 14:45." A release is at New York's hour whichever side changed its clocks (CPI is at 13:30 in Paris on 11 March). Closes, the scheduler's close of the day and open positions are untouched.
  - The calendar moved to the trading side (`src/trade/macro_calendar.py`, `src/trade/data/macro_calendar.csv`; the backtests and the lab read it from there). The trader reads it once at its start, since it changes only with a deploy; one that cannot be read never stops it: it trades without a window and says so in its log.
  - Past the calendar's last day nothing is known, so the trader trades on. From 30 days before that day, while the rule is on, the scheduler sends a line to Telegram each morning at 09:00 and the admin's health has a "US releases calendar" warning: "The calendar of US releases ends on 2026-12-23, in 30 day(s): update it (python -m lab calendar check), then deploy". PCE is known to 23 December 2026, the others to December 2027.
  - The dashboard's Next entry tile says the window in force ("CPI at 14:30: no entry until 14:45") or the next one of the day (`news` in `/api/overview`), as the trader would (`entryState.ts`).
  - Backtests repeat it at the trader's place and with its words: `news_window` and the `news_*` settings, read from the rule as the services read it, so off by default and in every run made before. `tests/test_backtest_parity.py` holds the two to the same refusals: inside, both edges, FOMC's 45 minutes, outside, past the calendar's end.
- **A backtest may draw its orders from WATA's own** (`execution: measured`, "Order times and prices" in the Backtests form; `fixed`, the default, is unchanged). The service reads WATA's orders of the last three months with the execution measure's SQL and keeps them with the run (`execution.json`). Each order's time to its fill, and its price against the turbo's quote when it left, are drawn from them, seeded by seed, repetition and day as the random entries are: a run made again draws the same. The random entries draw the same way, and a stress step adds its delay and price on top. Fewer than 10 measures of a kind refuse the run, saying which. The summary says it (`made_with.execution`: the period, the orders), and so does the run page.
- **No MCP call lasts a minute.** Claude Code ends an HTTP call after 60 s when the server's entry sets no `timeout`, and the Mac's sets none.
  - The six tools that run a Pine study (`pine_check`, `pine_run`, `pine_signals`, `pine_compare`, `pine_save`, `rule_shadow_save`) answer within 45 s, or hand back a job while the study goes on: `{"job": ..., "state": "running", "next": "job_wait with this job, until it gives the tool's answer"}`. A new tool, `job_wait`, waits up to 45 s and gives that tool's own answer, or its refusal, once there is one (38 tools). A job is its token's, kept 15 minutes after it ends, 5 at most, and lost when the admin restarts. A study refused behind one still at work names it.
  - Every other tool answers within 50 s (100 before), and `backtest_wait` waits 45 s at most.
- **Answers that fit in Claude's context.** `pine_run` lists only the alerts of `alert_titles` when given, 100 at most by default (`max_alerts`, 0 for the counts alone, 500 at most), and fits what is still too long: its plots' points are thinned, then its alerts listed cut, as its `fitted` says (an every-bar script with two plots on two days of ten-second bars came to 34,649 characters with the defaults, now 31,943 with 258 points a plot); `pine_compare` lists 50 pairs by default (`rows`, 0 for the days and totals alone, 300 at most); `backtest_trades` leaves out the turbos each trade was chosen among unless asked (`candidates`).
- **A week of bars a call**: `data_bars` as CSV covers up to 7 days, 70,000 rows (a week of ten-second bars is about 60,000 rows and 6 MB, which Claude Code saves to a file). JSON keeps its 12,000 bars, Dukascopy its month per view.
- **Why a run or a study died is said.**
  - Before each request to the Pine runner, a backtest notes in its progress the engine day, its bars and the runner's peak memory.
  - A run that ends badly gets a `failure`, said first in its error (the run page, MCP `backtest_list` and `backtest_result`): what its exit code means (−9: stopped by the kernel, most likely for memory, the admin's children going first; −6: Node's heap was full; −15: stopped), the phase and the day it was on with that day's bars, the container's memory then, and whether the kernel's OOM killer acted during the run (`memory.events` read at its start and end).
  - The Pine runner keeps the last lines it wrote to stderr and says them when it ends, V8's "JavaScript heap out of memory" for one; a replay adds the engine day and its bars. A study that dies without an answer says the same.

- **The run page's list of changed settings wraps a long label** instead of pushing the page sideways ("Order times and prices: fixed, or drawn from WATA's own orders" did, by 38 pixels at 1280).
- **The fake admin has WATA's orders for the execution measure** (`execution_rows`, made up from its tracked orders): the form's measured values and a run on measured fills ended in an error 500 there.

**On the live path**: the trader's new check, inert until the rule is added; `ConfigurationManager`'s check of it; the scheduler's reminder, sent only while the rule is on. Every backtest made before shows as stale (the code digest); its results are unchanged with the new settings off.

**Verification status:**
- 2,264 tests pass in Python's suite, 1 skipped, on Python 3.12 with Node 24 on the PATH (the real-runner and checker tests ran). Not run on Python 3.14 here: CI runs both. 837 pass in the interface's suite; lint, type checks, the build, `build:runner` and `build:checker` are clean.
- **Fixed fills give the same files as v0.24.0's code.** A run of the EMA cross rule on the fake admin's five recorded days (5 trades, 100 random repetitions) and a sweep of it (four cells of 5 to 12 trades, stop-losses included), each replayed by both versions on the same files: trades, signals, days, random entries, edge and sweep identical; the summaries differ only in `made_with` (the code's digest, the runner's time, `execution: fixed`).
- The window: unit tests (both edges, FOMC's 45 minutes, 11 March when only New York had changed its clocks, past the calendar's end, a calendar that cannot be read) and the parity test hold the trader and the backtests to the same refusals; a backtest of 14 October (CPI) refuses an entry inside it with the trader's words.
- In the browser pane, on the fake admin (`npm run dev:api`): the "US releases" switch added the rule with its defaults (nine fields in the review, saved with a backup) and removed it. With the rule in the configuration and a one-row scratch calendar, the Next entry tile said "Blocked — CPI at 13:15: no entry until 13:30" inside the window and "Open … No entry around CPI (14:30) from 14:25 to 14:45" before it, and the Services card "US releases calendar" with its sentence. The Backtests form showed the rule's settings as live and "Order times and prices"; a run on measured fills drew from the fake's 101 orders, and its page says so.
- Through the MCP SDK's client, on the fake admin (`FAKE_MCP=1`): a Pine study of 57 s handed back as a job at 45.0 s and answered by `job_wait` 13 s later (the same answer when asked again, an unknown job refused with its sentence, both ends in the call log); `pine_run` of an every-bar script, 31,943 characters fitted, 21,560 with `alert_titles` and `max_alerts` 5; `data_bars` of seven days of Capital.com's ten-second bars, one CSV of 36,957 rows (2.8 MB) in 0.8 s, eight days refused.

**Not seen:** the server, its orders, Telegram. After a deploy:
- add the rule from the Configuration page when wanted, then restart the trader (and the admin, for the tile and the health): they read the configuration at their start;
- the journal's refusals inside the next windows, in Paris: FOMC on 28 October from 18:55 to 19:45, PCE on 29 October from 13:25 to 13:45, NFP on 6 November and CPI on 10 November from 14:25 to 14:45;
- the health's "US releases calendar" (known until 2026-12-23), then its warning and the scheduler's Telegram line from 23 November: the PCE releases after 23 December must be added from bea.gov (`python -m lab calendar check`) before then;
- a long `pine_signals` through Claude Code, answered as a job; a run on measured fills from the server's own orders (its `made_with.execution`).

## v0.24.0 - Range bars that say their size, faster time zones, and one trade a bar

**Release date:** 2026-10-21, with v0.26.0

The gaps marked "fix" after the first research session through the MCP endpoint (2026-10-21, the Kernel + Avg multi VWAP indicator).

- **A range is counted in the asset's own tick, and says so.** Dukascopy's files hold thousandths: R60 is 0.06 points there and 6 points are R6000, where Capital.com's US100 (a tick of 0.1) makes R60 6 points. Nothing said it, and the MCP's answers rounded 29143.543 to 29143.5, which hid it.
  - An engine day of more than 40,000 bars is refused before the Pine runner is given it, with what the range is on that asset: "This engine day has more than 40,000 bars of R600 on dukascopy/us100: a tick of this asset is 0.001, so R600 is 0.6 points; one point is R1000 here" (`too_large`, `built_bars` in `src/ta_engine/replay.py`, which builds the bars a few rows at a time so as to stop early). That was the "Dukascopy runs die" of the session: R600 made about 100,000 bars a day, and the runner holds 590 MB at 49,107. Studies answer the sentence, and backtests fail on their first day with it, instead of a runner killed after minutes.
  - Each asset says its `tick` (`src/admin/data.py`: Capital.com from its decimals, Saxo from its last quotes, Dukascopy from its last day), in MCP `data_assets` and under the range of the Backtests form ("R600 is 0.6 points on this asset, whose tick is 0.001 (a point is R1000).").
  - The MCP keeps six significant digits but three decimals at least (`compacted`).
  - A run on Capital.com's day files (`--data files:`) read the tick from the prices with Saxo's floor of two decimals, so R60 was 0.6 points of US100 there and 6 on the server: it now takes the decimals the feed's prices carry (`AssetRows._capital_decimals`), as the feed's table says them.
- **Scripts that read the time in a time zone run about 2.4 times faster.** PineTS 0.11.1 made a new `Intl.DateTimeFormat` at each `hour(time, "Europe/Paris")`, `minute()`... and `timestamp("Europe/Paris", ...)`: 58 % of a run of the Kernel script. `admin_ui/vite/pinetsZoneFormat.ts` keeps one per time zone, in the three copies of PineTS the admin ships (the TA engine's runner, the pages' Pine worker, Vela-pinets' worker), each change one exact piece of PineTS found once or the build stops. The runner says it: `"pinets": "0.11.1+zone-format"`, which a run's `made_with` keeps. Nothing a script computes changes.
- **A signal rule may have its own days of history** (0 to 30; empty, the engine's `history_days`): fewer for a script that needs little warm-up, which then costs less at each bar. The Kernel script gives the same signals with none, on 4,623 bars instead of 8,381 on 20 October. The engine keeps an epic's ten-second bars from the earliest any of its rules needs and starts each rule at its own; a change of it loads the rule again. The Signal rules page has the field; a run made from a rule takes it (the form's "Start from a signal rule", MCP `backtest_start` with `source.from_rule`), and so do `python -m src.ta_engine.replay --rule` and Claude's `pine_signals` and `rule_shadow_save` (`history_days`, -1 for the engine's again).
- **The time a day may cost one of Claude's shadow rules is a setting**: `admin.mcp.shadow_day_ms` (2,000 by default, 500 to 10,000), where it was 2 s in the code. Each rule is first run on its own history.
- **One bar, one trade: an entry wins over a close of the same bar.** The trader takes one signal after the other, and an entry sells the other side before it buys: a close after it sold the position just opened. With every exit of the Kernel indicator mapped, 31 of its 33 closes of 19 and 20 October fell on the bar of an entry, and E2-1 of the session had 38 instant losses. The TA engine sends the entry alone and journals the close as not sent, with why; backtests and studies list it as no signal (`settled` in `src/ta_engine/signals.py`, used by `Engine._signals` and `ReplaySession.window`). The web server does the same for TradingView's alerts: a `close-position` does not replace an entry of the same `signal_timestamp` (`SignalStore.upsert`), while an entry still replaces a close. The scheduler's close of the day is kept apart (indice `n/a`). An entry the trader refuses (one already open in its direction) leaves the position as it was.

**On the live path**, only the web server's signal store changes; the trader's and the position monitor's code is untouched. Every backtest made before shows as stale: the code of `src/ta_engine` is in their digest. Their results change only where a bar raised an entry and a close, or on Capital.com's day files.

**Verification status:**
- 2,212 tests pass in Python's suite, 2 skipped, on Python 3.12 with Node 24 on the PATH (the real-runner and checker tests ran). Not run on Python 3.14 here: this Mac has 3.12 only; CI runs both. 834 pass in the interface's suite (827 before); lint, type checks, the build, `build:runner` and `build:checker` are clean, and the dev server's prepared PineTS carries the change too.
- PineTS patched beside PineTS as it is (`vite/pinetsZoneFormat.test.ts`): every hour, minute, weekday and timestamp the same over half-hour bars around the four clock changes of 2026, 4 formatters made instead of 576 on 96 bars. Through the built runner, confined as the engine runs it: the day of 49,107 bars captured from the session in 8.1 s instead of 19.8 s, its answer identical; a real-runner test reads Paris's hours across 25 October.
- On a real Dukascopy day (17 September) with the Kernel v2 script: R600 refused in 0.8 s with the sentence above (it ran 43 s and reached 854 MB before); R6000 runs on 2,016 and 2,030 bars, its signals the same as before, 0.43 to 0.50 s of script a day instead of 0.88 to 0.92.
- On the Capital.com days of 19 and 20 October (the MCP's CSVs, as day files) with v1 and every exit mapped: 33 entries as with the exits ignored, 2 closes sent, none on the bar of an entry.
- In the browser pane, on the fake admin (`npm run dev:api`): the range hint for Capital.com's US100 and Dukascopy's history; the Signal rules dialog's history field (31 refused, 0 reviewed as "None: from the restart", the rule kept with 0) and its "One bar, one trade" line.

**Not seen:** the server. After a deploy: `pine_signals` of the Kernel script on Capital.com R60 for a day (its time per engine day); `rule_shadow_save` with `history_days` 0, refused at 2 s with its new time or accepted under a raised `shadow_day_ms`; `data_bars` of a Dukascopy day, with its three decimals. Backtests made before, to be run again where they matter.

## v0.23.0 - Claude does strategy research on the server

**Release date:** 2026-10-20, with v0.22.0

- **An MCP endpoint for Claude Code, in the admin** (`src/admin/mcp_server/`): `/mcp` on the admin's address, so over WireGuard only, off unless `admin.mcp_enabled` is true. It opens with a bearer token made on the server (`watamcptoken create <name>`, printed once, 90 days; the file keeps its sha256 only). It refuses any request that carries an `Origin`, has its own throttle, answers at most four calls of a token at once, and is paused from the System page without a restart. The official SDK (`mcp` 2.3.0) is loaded only when the endpoint is on, and speaks both the 2025-11-25 protocol and the stateless 2026-07-28 one, in JSON.
- **37 tools for the research loop**, with a `/wata:research` prompt and server instructions that carry the lab skill's rules (what not to believe, the lock box, the few recorded days):
  - the data: recorded days, bars of 10 s to a day (or CSV, which Claude Code saves to a file on the Mac), the signals WATA received, its closed trades without account keys, measured execution;
  - Pine: list, read, **check** (PineTS's compile with file and line, and TradingView's v6 rules through a confined checker, `src/ta_engine/checker/check.mjs`), **run** on recorded bars (every plot summarised and sampled, alerts, PineTS's runtime warnings), **signals** as a rule would raise them, **compare** with TradingView's, save (checked first, Claude's own scripts only) and delete (its own, unused);
  - backtests: options, start (the Backtests form's body, with an idempotency key), derive (stress, a sweep's cell, neighbours), wait, list, result by part, trades, days, signals, compare, remove (its own), the turbo model;
  - the experiment journal and the lock box, kept on the server: trials counted per family and given to sweeps, the lock box refused to every study and run but a candidate's final check, widened only;
  - rules: every rule with its paper days, a rule's signals beside TradingView's, and **Claude's own shadow rules** (make, change, switch off, remove, set a run made from one as its reference), behind `admin.mcp.shadow_rules`, off by default. A rule is first run as the engine would on the last finished day of its epic, and refused if it fails, takes over 2 s an engine day or has over 20,000 bars a day.
- **What Claude can never do, enforced and tested**: trade, pause entries, publish to RabbitMQ or reach the web server; edit the configuration or read a credential; take a rule live or change one that is live or the operator's; run free SQL. The tools reach the admin through `ResearchServices` alone (named queries, no trading service); a test calls every tool with tripwires in place of everything that trades, another holds the endpoint's imports to an allowlist, and the only change of mode in its code is between shadow and off.
- **Claude's share of a small server**: its runs wait behind the operator's and the paper runs (at most 3 waiting, 60 a day, 10,000 day-simulations a request, 5 GB of disk kept free); Pine studies are child processes, one at a time, nice 10, 384 MB of Node heap, 90 s, 20 minutes an hour, refused when the container's memory is short; every child process of the admin is the first the kernel stops when memory runs out (`oom_score_adj` 1000). The runner's answers are shared by studies and backtests (`admin.backtests_signal_cache_mb`, oldest pruned). The admin container gets 1536M of memory instead of 1024M (`deploy/docker-compose.yml`), so that a study fits beside a backtest more often.
- **The TA engine runs live and shadow rules on two runners.** Live rules go first in each tick; shadow rules get `shadow_seconds_per_tick` (5 s) of it, the one given its bars longest ago first, and keep their bars when they wait. A shadow rule that fails, hangs or ends its runner reloads the shadow rules alone, never a live one; the shadow runner (256 MB, nice 10) is the first process stopped when memory runs short, and is stopped while no shadow rule is on. A Claude-made shadow rule's trouble is said on Telegram once a day at most.
- **Watching it**: System › Claude (the endpoint's state, its tokens, revoked from there, Claude's share against its limits, its last calls and refusals, the pause); Backtests › Experiments (the journal, and the lock box, which the operator moves or clears); a "Claude" badge on its runs, scripts, rules and experiments. Every call is logged in `wata-admin/mcp.jsonl`; only a revocation and the pause are audited (each audit entry goes to Telegram).
- **Shared code**: the backtest form's request (`backtest_requests.py`) and the bars of an asset (`asset_bars.py`) serve the routes and the tools alike; the lab's journal and studies moved to `src/research/` (the lab's commands are unchanged). The Pine runner can answer every bar's plots and runtime warnings (`detail`), its default answer unchanged. The study child reads recorded day files with `--data files:<folder>`, as backtests do.
- **The lab skill** says the server path, and no longer lists `close-long`/`close-short`, which are not actions.

**Verification status:**
- 2,184 tests pass in Python's suite, 16 skipped (live infrastructure and the real-database tests), on Python 3.14 and 3.12, with Node 24 on the PATH (the tests that run the real Pine runner and the rules checker ran); 827 in the interface's suite (815 before); lint, type checks, the build, `build:runner` and `build:checker` are clean.
- The TA engine: 72 tests (62 before; the 62 unchanged), with stand-in runners that end, time out or fail a load: a shadow runner's end never reloads a live rule, whose signal is still sent; live rules go first; shadow rules take turns and lose no bar; a rule moved to live is loaded on the live runner; the shadow runner stops with the last shadow rule.
- End to end on the fake admin with the endpoint on (`FAKE_MCP=1 npm run dev:api`, which prints a development token), through the SDK's client, in both protocol revisions (31 calls each):
  - `status`, the coverage, `pine_save` of the lab's EMA cross, `pine_check` (and a broken draft's line and column), `pine_run`, `pine_signals`, `pine_compare`;
  - an experiment, a backtest sent twice with one idempotency key (one run), its result and edge, its trades as CSV, its days, a stress run, a day of bars as CSV (107 kB);
  - a shadow rule, run first as the engine would (2,431 bars, 17 ms a day), its switch to live refused, a run made from it set as its reference;
  - the conclusion (2 trials counted), the removals.
- A headless Claude Code session (`claude -p`, the endpoint given in a scratch `--mcp-config` with a headers helper) made five calls through it: `status`, `pine_list`, `exp_new`, `pine_check`, `exp_conclude`. Each was logged in `mcp.jsonl`; nothing was audited or sent to Telegram.
- In the browser pane, on the same fake admin: System › Claude in dark at 1440 and in light at 390; the Claude badge on the runs and on Signal rules (on the scripts' list in the tests only); Experiments, where a lock box set from the page was then refused to Claude's `pine_run` and to a narrower `lockbox_set`, and cleared; no horizontal scroll at 390, no console error.

**Not seen:** the server's data and the path over WireGuard; Claude Code against the real server (the first check is the operator's, after a deploy: `/mcp` shows `wata` connected, and `status` the server's days). The TA engine's two runners on the server's feed.

## v0.22.0 - Bars of seconds on the Charts page and in backtests

**Release date:** 2026-10-20, with v0.23.0

- **Bars of 10, 20, 30 and 45 seconds, and of any length typed.** WATA records ten-second bars, and now makes bars of any whole number of seconds from 10 to a day of them, named as Pine names a timeframe (`10S`, `45S`, `90S`; `1`, `60` for minutes):
  - Technical Analysis › Charts: Vela's timeframe menu offers 10, 20, 30 and 45 seconds, 1, 5 and 15 minutes and an hour; the **Length** field above the chart takes any other (`90s`, `2m`, `4h`; a plain number is minutes) and says why it refuses one (under ten seconds, over a day). The address carries the length (`tf=45S`), so a chart of seconds can be shared and reloaded. Capital.com moves live at these lengths, Saxo every ten seconds;
  - the editor's test offers the same lengths;
  - a backtest takes the menu's lengths, or "Other length…" and one typed; its review, its run and its days say the length, and a day's chart is drawn at it.
- **Vela's chart learns seconds.** Vela 0.8.4 lists seconds in its menus, but its chart read `10S` as an hour: the history it loads, the gaps it heals and the bar a quote moves are counted from that. Its time axis, crosshair and data window also stopped at the minute. `admin_ui/vite/velaSeconds.ts` patches the pinned package when the interface is built (and in the dev server). Each change replaces one exact piece of Vela's code, and the build stops if one is no longer there, so a new version of Vela is looked at before it ships (`vite/velaSeconds.test.ts` runs Vela's own functions, patched).
- **A length that is no multiple of ten seconds.** A bar of 45 seconds holds the ten-second bars that begin in it, 40 or 50 seconds of prices by turns, and closes when the last of them does: in a backtest the alert of the bar of 14:00:00 counts at 14:00:50, never before its prices are known. The Charts page and the backtest form say so when such a length is chosen. Multiples of ten seconds are exact.
- **What serves them:**
  - the admin's API serves bars of any whole number of seconds from 10 to a day (it took 10, 30, 60, 300, 900 and 3600 only: `interval_served` in `src/admin/prices.py`), from the recorder's and the feed's tables and from Dukascopy's days alike;
  - backtests and the TA replay (`--bars 45S`) take any length (`checked_bars(..., any_length=True)` in `src/admin/ta_rules.py`; `bucket_end` in `src/ta_engine/bars.py`);
  - a script's `request.security` of seconds is read as WATA makes it, on WATA's grid, rather than built by PineTS from shorter bars (`engine/provider.ts`).
- **Signal rules keep whole minutes** (1, 5, 15 or 60, or range bars). The TA engine runs a rule's script over all its bars at each new one, which bars of seconds would make several times a minute on the server. Nothing changes for the engine in production.

**Verification status:**
- 812 tests pass in the interface's suite (776 before), 1,921 in Python's with 16 skipped (live infrastructure and the two real-database tests); lint, type checks and both builds are clean. The tests that pinned the old lengths (45 seconds refused) were changed to the new ones.
- Through the real Pine runner, a script on bars of 45 seconds: `timeframe.in_seconds()` 45, `timeframe.isseconds` true, `time_close` 45 or 50 seconds after `time`, and `request.security(..., "90S", close)` asked of WATA as 90-second bars.
- In a browser, on the admin application over made-up data (`npm run dev:api`):
  - Capital.com's US100 opened at `tf=45S`: 45-second bars, the note, the crosshair at 14:07:30, an axis of 14:42:30, 14:43, 14:43:45; live, a new bar began at 14:44:15, 45 seconds after the one before;
  - `90s` typed in the Length field: the chart and the address moved to 90 seconds; `5s` refused with its reason, the chart left as it was;
  - 10 seconds, with the EMA cross script on it: its lines, its crosses and an alert of the 10-second chart;
  - a Saxo turbo at 20 seconds;
  - a backtest on 45-second bars typed in the form, run to its end: its request kept `45S`, each of its 338 signals of the script came from a bar closed 45 or 50 seconds after it opened, on a whole ten seconds, and reached the trader 3 seconds later; the chart of a day drawn at 45 seconds, its crosshair at 13:06:45;
  - the Charts page in dark at a phone's width.

**Not seen:** Capital.com's real stream and the server's recorded prices at these lengths; a Dukascopy chart (no history in the checkout tried). A length chosen in Vela's own menu: the browser used passes no click to Vela's menus (seen before, in v0.21.2's checks), so the menu was seen listing the lengths and the Length field was used instead.

## v0.21.2 - The Charts page moves live

**Release date:** 2026-10-20

- **The Vela chart of Technical Analysis › Charts stood still.** It drew the bars read when it opened, then nothing more, whatever the asset: Capital.com's US100 was frozen there while its chart on the Assets View moved. Vela draws a chart as history alone unless it is told the chart is live (`live`, off by default), and only a live chart asks its data provider for what moves its last bar. The workspace was built without it, and the tests' stand-in for Vela never looked. It is now built live (`TaChart.tsx`, tested):
  - a Capital.com chart moves at each quote of the feed's stream, as the Assets View does, and its range bars at each ten seconds closed;
  - a Saxo chart, of an index or a turbo, moves every ten seconds with the recorder's bars;
  - Dukascopy stays history.
- **The scripts on a chart are run in full again when its bars change.** On a live chart Vela would run them in PineTS's live mode, which in PineTS 0.11.1 raises none of the alerts of the bars it adds and leaves `request.security` behind; the TA engine does not use it either. The chart draws what the editor's test and the engine compute from the same bars (`chart/pineEngine.ts`, tested):
  - while quotes come, a script runs again a second apart at most, the last quote included;
  - an alert of the bar in progress, raised again by each run, is shown once;
  - an error that every run repeats is shown once, and again after a run that works or new inputs.
- **A Saxo chart opened before the day's first bar, or left open overnight, now reads today's bars as they are recorded.** It asked for bars up to the asset's last day as it was when the chart opened, and stayed on the day before. An asset the recorder still records is now read up to today, as Capital.com's already was (`data/wataBars.ts`, tested).
- **The range bars a live chart missed are all read back.** When a chart comes back (its tab shown again, its stream connected again), Vela asks for the bars since its last one, as many as its timeframe would hold. Range bars can come faster: only the newest that many were served, which left a hole. Since a time, a range ticker's bars are now all served (`chart/wataProvider.ts`, tested).

**Verification status:**
- 776 tests pass in the interface's suite; lint, type checks and build are clean. The new tests fail without the fix.
- In a browser, on the admin application over made-up data (`npm run dev:api`):
  - Capital.com's US100 at one minute, before the fix: no stream opened, the last price unchanged for half a minute;
  - after it: the last bar moves at each quote, and a new one begins on the minute;
  - with the EMA cross script on it: one whole run a second (501 bars each), its lines moving with the close;
  - the chart moved to five minutes in place: the stream of the one-minute chart closed, another opened;
  - its range bars (R60): the last one moves at each ten seconds closed, one read of range bars each time;
  - a Saxo turbo and the Saxo index, their charts opened at 07:31 and 07:46 before the made-up recorder's 08:00 open: each read today's bars every ten seconds, drew the 08:00 bar once recorded, then the 08:01 one, as the API served them.

**Not seen:** Capital.com's real stream, the server's recorded Saxo prices, a Dukascopy chart (no history in the checkout tried).

## v0.21.1 - The Capital.com feed's log no longer floods

**Release date:** 2026-10-20

- **The feed's live prices are no longer sent back by RabbitMQ.** While no chart follows them, no queue is bound to `wata.prices`, and aio-pika asks by default for such a message to come back. Nothing read them: the feed logged `aiormq.channel - Unhandled message ... Basic.Return` as an error several times a second, already so before v0.21.0, and its log rotated every 20 minutes, keeping about ten hours. A price no chart listens to is now dropped by RabbitMQ, as intended (`mandatory=False` in `RabbitExchange.publish`, `src/capital_feed/live.py`, tested).

## v0.21.0 - A research lab, and backtests that say how far to trust them

**Release date:** 2026-10-20

Finding a strategy means trying many, and the best of many tries looks good by chance. This release gives the backtests what tells a found edge from luck, a place on a Mac where Claude can try strategies by the hundred over a copy of the server's data, and long histories on turbos made up from the index.

- **A research lab** (`lab/`, on a Mac, never on the server):
  - **The server's days**: the admin can write each finished day as files while the market is closed (`src/admin/research_export.py`: the recorder's and the Capital.com feed's bars, the signals, positions, orders, a snapshot of the settings; never `config.json` itself, an order's bodies or a token). "Write them" on the Backtests page switches it on; the last 30 days are kept there.
  - **Each night**, `lab/sync.sh` pulls them over SSH (yours to run, or `lab/launchd/install.sh` to have the Mac run it) into a PostgreSQL of its own.
  - **The real admin app** over that copy, on 127.0.0.1:8083 (`python -m lab serve`), running four backtests at once, two years at most.
  - **A command line** for Claude, `python -m lab`: runs and sweeps from a spec, an experiment journal that counts every trial, a lock box of last days kept for a candidate's final check, reports as pages, SQL over the files, and every reading below. `.claude/skills/wata-lab/SKILL.md` is the method it follows.
  - **A script's signals are kept** per day (`_signal_cache`): running the same script again on the same days costs nothing.
- **How far to trust a run**:
  - **Risk figures** on its days: Sharpe, Sortino and Calmar ratios (from 20 days), the longest time under a former high, the worst 5 % of days, a win for a loss, and the share of its best a winning trade kept.
  - **The same days otherwise**: the worst drawdown when they are drawn again in another order, and the total without the best one, two, three days.
  - **Later and dearer fills**: "Stress this run" makes it again with each order up to 15 s later and up to 0.05 € a turbo dearer.
  - **The edge of the entries**: how the index moved 1 to 60 minutes after each entry signal, taken or not, against moments drawn at random in the same hours, and where it lives (hour, direction, signals taken or not, kind of day).
  - **Kinds of day**: each day's gap, range, volatility, trend, US open and macro news (FOMC, CPI, jobs report, PCE, from the Fed's, BLS's and BEA's own calendars); the trades broken down by them and by their place against the US open.
- **Sweeps say whether choosing worked**: a walk-forward (the best combination chosen again window after window on the days before, kept on the days after, beside the best one known only afterwards), the probability that choosing the best was fitting, and the deflated Sharpe ratio with every combination tried counted.
- **Long histories on made-up turbos**: the recorded turbos are measured against Dukascopy's Nasdaq (euros a point, the level beside the knock-out one, the spacing of the levels, the spread by hour), and a run can trade turbos made up from the index on any day it has, up to two years. "Measure them" on the Backtests page; every page says when a run's turbos were made up. `python -m lab model validate` checks the model on the recorded days.
- **Measured, not assumed**: what WATA's own orders took and cost (from a signal to the trader, from an order to Saxo, the price paid against the quote recorded, the refusals), with "Use the measured values" in the form.
- **Against real trades**: a replay of the signals WATA received is set beside WATA's real positions of the same signals, trade by trade.
- **Shadow rules on paper**: each finished day, a rule in shadow is traded on the signals it raised, and the Signal rules page sets those days beside the daily range of the run chosen as the rule's reference ("Set as the rule's reference" on a run made from it).

## v0.20.0 - Technical Analysis: Pine scripts, Vela charts, WATA's own signals, and backtests on the recorded turbos

**Release date:** 2026-10-20, deployed together with v0.21.0

WATA's signals came from TradingView alone: an indicator written in Pine Script on TradingView's charts, its alerts posted to the webhook. The admin gains a **Technical Analysis** section that does the same on WATA's own data, and lets WATA make its own signals from it, in shadow until a rule is switched to live.

- **Indicators** (`/ta/indicators`): Pine Script v5 and v6, written in the browser with the language highlighted and checked as it is typed (TradingView's own rules, then a compile by PineTS that marks the line of each error, then WATA's own checks: an unknown library, a ticker WATA does not have). Each save is a new version, kept as a plain `.pine` file under `var/lib/admin/ta/`, with its history, a diff, and a version put back. Libraries are kept like scripts, and `import user/Name/1 as alias` imports the WATA library of that name, inlined before the script runs. A `.pine` file can be imported, and a script downloaded.
- **A test beside the editor**: the script run on a day of one of WATA's assets (Capital.com, Dukascopy, Saxo), at 1 to 60 minutes or as range bars, with its plots and every alert of the day. Its bars, and the script as it ran (libraries inlined), can be downloaded for pinets-cli or an AI agent.
- **Charts** (`/ta/charts`): the Vela SuperChart on WATA's assets, Capital.com live, with WATA's scripts in Vela's own indicator list and their inputs in its settings. Range bars are a ticker of their own (`CAPITAL_US100.R60`). The layout is kept by the admin, shared between devices. An asset's page and the editor open their asset or script there.
- **Signal rules** (`/ta/signals`): a script run on each bar of a Capital.com asset as the bar closes. A rule pins the script's version and each library's, sets the inputs (read from the script by PineTS) and maps each alert to nothing, `long`, `short`, `close-position`, or what its message says (WATA's webhook JSON). A new rule is in shadow: its signals are journaled, never sent. Live is an operator action: allowed only when actions are, confirmed with a slide that says TradingView's alerts for the indice must be off, one live rule per indice, audited and announced on Telegram, as is any change to a live rule. The page shows the engine's state and each rule's, the journal of signals with what the trader made of each one sent, and a day of a rule's signals beside TradingView's, paired, listed and marked on the day's prices.
- **The TA engine** (`src/ta_engine/`, compose profile `ta`, `trade.config.ta_engine`, off by default): reads the Capital.com feed's bars from PostgreSQL, builds the rules' bars as the charts do, runs each new bar through PineTS, journals each signal in `ta_signal` before anything is sent, and sends a live rule's signals to the web server's `/internal/signal`. It never sends:
  - for a shadow rule;
  - for the history loaded at a start;
  - for a bar evaluated again;
  - for a bar that closed more than a minute ago;
  - while the feed is stale;
  - an action other than `long`, `short` or `close-position`.

  The scripts run in a Node process of their own, confined: no file but its own, no environment, no import once started, no network functions, its memory capped, and a time limit per bar. "TA engine" is on the System page once switched on, its log on the Logs page.
- **A replay command**, `python -m src.ta_engine.replay`: what a rule or a script would have raised on recorded days (Capital.com's from the database, Dukascopy's from the day files), through the same runner and the engine's daily restart, as JSON. Nothing is sent or written. `python -m src.ta_engine.runner` checks the runner where it is installed.
- **Licences**: PineTS and Vela-pinets are under the AGPL-3.0; the admin and the engine built with them are offered with their whole source, the public repository ("Licences and source" on the System page, and `third-party-notices.txt` served with the admin). WATA's own files stay under the MIT licence.

**Backtests, rebuilt from scratch.** The former backtester traded one strategy, written in Python, on a model of the turbo. The new one trades either a Pine script of the Technical Analysis section or the signals WATA received. It trades them on the turbos the price recorder kept, as WATA would have.

- **What is replayed**:
  - the trader's checks on an entry, in its order;
  - its choice of turbo, made by its own helpers among the turbos recorded and quoted at that moment;
  - its sizing;
  - the position monitor's exits, on the turbo's recorded bid every ten seconds;
  - the close of the day.

  An entry with no turbo recorded at that moment is shown, not traded. `tests/test_backtest_parity.py` holds the copies of those rules to the live code.
- **New backtest**, in five steps:
  1. the asset and its bars: Capital.com, Dukascopy or the index Saxo quotes, as time bars or range bars, or as a signal rule has them;
  2. the strategy: a script with its inputs and what its alerts become, or the journal;
  3. the period, with what was recorded each day;
  4. WATA's settings for that run only, each beside its live value, and what a backtest assumes: the account, the delays, how a stop fills, slippage and commissions;
  5. a review.
- **A run** shows:
  - its figures, and how far to trust them: random entries traded on the same turbos, the range of its total, room for a stop and a target;
  - its curve, in percent or in money;
  - why signals were refused and why trades were sold;
  - breakdowns, as the Exits page makes them;
  - every day, trade and signal, as tables with CSV export.
- **A day** shows the asset as the strategy read it, with every signal and trade marked.
- **A trade, clicked**, opens:
  - the chart of the turbo it bought: its bid every ten seconds, with the price paid, the stop, the day's target and the trailing stop as it moved;
  - the turbos the trader looked at;
  - its size, cost and result;
  - the signals that bought it and sold it.
- **Sweeps and Compare are rebuilt on it.** A sweep tries one or two settings or script inputs, holds the last days out, and can make a combination a run of its own. Compare sets up to four runs side by side: their figures, what they did not share, and their curves.
- **On the server**, a run is a child process of the admin:
  - one at a time, at the lowest priority;
  - it reads the recorded turbos through a read-only connection, a day at a time;
  - it writes files under `var/lib/backtests/runs/`;
  - 92 days, 10 runs waiting and 3 h per run at most.
- **Dukascopy's history moved to the Data section.** Its downloads, "Keep the prices up to date" and its coverage are on Dukascopy's provider page (`/api/data/providers/dukascopy/...`). The code is in `src/price_history/` and `src/admin/downloads.py`.
- **Removed**:
  - `src/strategy/`: the Python strategy, its turbo model and its calibration, the comparison with real trades;
  - its commands and its pages.

  The former runs can be deleted from the Backtests page ("Remove them").

**Verification status:**
- **Tests:**
  - 1,778 pass in the Python suite, in an environment built from `requirements.txt`; the 14 skipped are the live database and queue tests, which need their servers. One test runs the built runner in its confinement on Node 24.
  - Of those, 57 run the trader's and the position monitor's own code beside the backtest's copies of their rules (`tests/test_backtest_parity.py`), and one runs a backtest through a real child process.
  - 730 in the interface's suite; lint, type checks and build are clean.
- **Real PostgreSQL 16:**
  - the engine's tables, its writes and the admin's reads, joined to the trader's journal, before and after the engine first ran;
  - the backtest's reads of the recorded turbos (`DatabaseData`, on a read-only connection) and the coverage queries of the form.
- **In a browser** (the admin application over made-up data; Chromium dark at 1,440 pixels, WebKit light at a phone's width):
  - Indicators, editor, test, history, Charts, range bars, Vela's indicator list;
  - a rule made, switched off and back, the live confirmation cancelled, and the comparison.

  No policy violation in the console: PineTS compiles in the worker files only, in WebKit too.
- **Backtests, in a browser** (the same server, its made-up recorded turbos written as the files the command reads, the real Pine runner):
  - three runs asked for through the form: the EMA cross with the stop changed, a replay of the journal, and a sweep of the stop and the day's target;
  - their pages, a day, a trade opened on its turbo, the comparison, in Chromium dark and light at 1,440 pixels and WebKit light at a phone's width, with a clean console.

  These checks found three faults, now fixed and tested:
  - a replay of the journal failed: its timestamps, as the database gives them, could not be written;
  - the folder of that failed run broke the list of runs;
  - a page opened from a scrolled one kept its scroll, so a trade opened from a run showed the bottom of its day.
- **The user's Kernel multi-VWAP script** (with its two libraries, kept out of the repository) compiled and ran through the replay on the three Dukascopy days kept locally:
  - **2026-09-17:** neither the replay nor the Python port of the strategy (`src/strategy/kernel_vwap.py`, removed since with the former backtester) raised anything.
  - **2026-09-15 and 2026-09-22:** the afternoon entries and the exits at the end of the session agree within one to two minutes; the morning entries differ. The port builds its range bars from mid prices rounded to 0.1, weights its VWAP by each ten seconds and simplifies the script; the replay runs the script itself on bid bars.
- **pinets-cli 0.1.15** ran a downloaded script, its library inlined, on its downloaded bars.

**Not run against the server's data, Capital.com's real stream, a real signal reaching the trader, or Docker:** the image's Node and the runner inside it are checked by CI's image job. No backtest has run on the server's recorded turbos yet.

### Upgrade Notes

- Nothing changes until the `ta` profile is added and `trade.config.ta_engine.enabled` set: see the README, "Technical Analysis". The engine needs the Capital.com feed for its bars.
- `package.sh` now also builds the engine's runner (`npm run build:runner`), and the image carries Node 24's `node` binary.
- The admin keeps the scripts and rules under `var/lib/admin/ta/`, inside its existing writable folder; the engine mounts that folder read-only.
- **The admin container gets 1024M of memory instead of 512M** (`deploy/docker-compose.yml`): a backtest's child and its Pine runner run inside it.
- **The former backtester's runs stay on disk** until "Remove them" on the Backtests page. Dukascopy's downloaded prices are kept. The state of "Keep the prices up to date" carries over: it is copied once to `var/lib/price_history/dukascopy/_fetch/`.
- **`python -m src.strategy.*` no longer exists.** Dukascopy's history is fetched with `python -m src.price_history.dukascopy`. Backtests are asked for from the admin; `python -m src.backtest.run` is the command it runs.

### Known Limits

- **PineTS is not TradingView.** It runs most of Pine v5 and v6, not all of it, and not always identically:
  - a symbol has no exchange time zone (its days are UTC days);
  - `request.security` reads WATA's assets only, live only Capital.com's;
  - PineTS 0.11.1 passes the named arguments of `alertcondition()` in the wrong place, which WATA puts right.
- **Each new bar runs the script over all of a rule's bars**: PineTS's own live update raised none of the user's script's alerts. The user's script took 0.5 s per thousand one-minute bars here, and 1.2 s while reading two other series; `history_days` bounds it.
- A rule runs on Capital.com's assets only: Saxo and Dukascopy have no live bars in WATA.
- The comparison with TradingView takes every signal the trader received for the indice from elsewhere than the engine: a manual signal from the admin counts as TradingView's.
- Vela 0.8.4 warns in the console about an indicator added on range bars ("rendering unanchored"); it draws it.
- **Backtests only cover the days the price recorder ran** (on the server since about 2026-10-13). For a while, runs will say they rest on too few trades and days.
- **A backtest sees ten seconds at a time**, against a monitor that looks about every second. The order of prices inside ten seconds is assumed, and how a stop is filled there is a setting.
- **The turbos the trader looked at are worked out again** from the recorded ones: a new issue is seen up to five minutes late.
- **Not modelled in backtests**:
  - a knocked-out turbo's residual value;
  - Saxo's commissions (settings, 0 by default);
  - the web server keeping only the newest signal of each indice;
  - the protective stop.

---

## v0.19.0 - Orders: every request to Saxo, and why Saxo refused one

**Release date:** deployed in the package numbered 0.18.0

On 2026-10-14 Saxo refused a market sell during a volatile market: "À ce stade, seuls des ordres limites sont autorisés" (at this stage only limit orders are allowed). The admin showed nothing of it. An order Saxo refuses has no id, and only the orders Saxo accepted were kept. The only traces were a log line and a Telegram message, and there Saxo's message was read in the wrong place: "Bad Request", then Saxo's whole answer, twice.

- **Every request to Saxo's order endpoint is kept with Saxo's answer** (table `order_request`): orders placed (buys, sells, the opt-in protective stop) and cancellations, accepted or not. Each one keeps:
  - what was sent, without the account's keys;
  - why it was sent: the exit rule, the explicit close, or the signal behind a buy;
  - what came back: the HTTP status, Saxo's code and message, and its answer as received.

  A request that got no answer (a timeout) is kept as such: Saxo may have taken the order all the same. The trader and the position monitor write these rows in the background, as they do the orders' moments: nothing on the way to an order waits for them, and a failure to write changes nothing of a trade (tested). How WATA trades is unchanged.
- **Orders page: what Saxo did not take is a row among the orders.** All the attempts made with one intent (selling one position, buying for one signal) form one row, placed at the first attempt: "Refused by Saxo ×37", how long it lasted, and the position.
  - Opened, the row shows:
    - what happened, in a sentence;
    - Saxo's answers, each with how many times it was given;
    - the order that went through afterwards, or "The position is still open";
    - every attempt, with what was sent and what came back.
  - The Result filter shows these rows alone, and the search finds them by the position's id or by a word of Saxo's message. A fourth figure above the table counts them, and the CSV export carries Saxo's code, message and status.
  - The sale that finally went through shows the refusals as the first step of its timeline.
- **Positions page.** An open position whose sell Saxo does not take says so under its name ("Sell refused ×37 · 14:04:30"), with Saxo's message on hover. Its details list every request about it, preceded by a sentence while it is still open.
- **A live notice** when Saxo refuses to sell an open position: at most once a minute per position, with the count since the last notice, and a browser notification when the tab is hidden. A refused buy was already announced, as its signal failing.
- **Saxo's answer said once, where Saxo put it**, in the logs, on Telegram and in the signal journal. The line of 2026-10-14 now reads: `ERROR closing 7779123400: API error placing order (Status: 400) (Saxo: À ce stade, seuls des ordres limites sont autorisés [OtherError]) (Order: Sell 6.0 units of 61252187)`. The Telegram message of a refused buy gives Saxo's code and message (it said "N/A"), and no longer prints the account key inside the order it shows.

- **The server's ports for HTTP and HTTPS can be set in `.env`** (`HTTP_PORT`, `HTTPS_PORT`, 80 and 443 when not set: nothing changes for a server that does not set them). HTTP is redirected to `HTTPS_PORT`, and the install script opens both in the firewall. TradingView and Let's Encrypt still only use 80 and 443, so another port needs something in front that forwards those (see the README, "Other ports than 80 and 443"). The admin interface's second port was already `ADMIN_PORT`; the development compose file reads `DEV_WEB_SERVER_PORT` and `DEV_RABBITMQ_PORT`.

**Verification status:** covered by tests: 1,552 in the Python suite, in an environment built from `requirements.txt`, and 642 in the interface's. One of them sends the refusal of 2026-10-14 through the real client: the record says 400, OtherError and Saxo's message, the error's text gives that message once, and the position can still be sold. The new table and the admin's reads were run on a real PostgreSQL 16, through the live tests and a new one in which refused requests written by the real manager are read back as a run, as an order's requests and as an open position's refused sells. The pages were driven in a browser against the admin application over made-up data, in both themes, at phone width and at 1,280 pixels:
- the run of 37 refusals, opened, filtered, and found by a word of Saxo's message;
- the marker and the details of an open position;
- the live notice.

**Not run against Saxo, the server's data or Docker**: the first refusal recorded on the server will be the first real one. Run on Python 3.12 only: CI runs 3.12 and 3.14.

### Upgrade Notes

- Nothing to configure. The trader and the position monitor create `order_request` at their next start; until then the admin reads it as empty.
- The Orders page reads the period's requests at each refresh: at most the 20,000 most recent.

### Known Limits

- **Not changed, on purpose:**
  - A sell decided by an exit rule that Saxo refuses is sent again at each price update, about once a second, for as long as the rule holds, with a Telegram message each time.
  - On a stop-loss, the start of the cooldown moves forward with each attempt.
  - A protective stop cancelled before a refused sell is not placed again.
  - WATA sends market orders only: while Saxo accepts nothing but limit orders, every attempt is refused.
- Which exception a refusal raises is unchanged. The client still reads Saxo's code at the top level to decide it, so an `InsufficientFunds` that Saxo puts under `ErrorInfo` is not recognised as one (it was not before either), and the client's order-endpoint branch still never runs.
- A request is written once its answer is known: a service stopped in between leaves no row for it.
- What is shown is bounded:
  - a run of refusals ends after five minutes without an attempt;
  - a run shows its 50 most recent attempts, and a position's details its 500 most recent requests.
- The Open tab's marker counts every refused sell of the position, including any from before an accepted sell that did not close it.

---

## v0.18.0 - Data section: Providers and Assets View

**Release date:** deployed as 0.18.0, with v0.19.0's orders

The Prices page showed what the Saxo price recorder kept, one instrument at a time, and nothing else: the Dukascopy history the backtests read was fetched and counted on the Backtests page but never shown, and the recorder's settings could only be changed in the JSON of the Configuration page. The page gives way to a **Data** section in the sidebar, between Analysis and Operations, with two pages.

- **Assets View** (`/data/assets`) lists every asset WATA keeps prices of: the index and the turbos recorded from Saxo, and each Dukascopy history. It can be filtered by type, provider and status, searched, and narrowed to the assets seen in the last 30 days, 7 days or today. A click on a row opens it to its last day with data: what the list of instruments said of it, and the chart of that day. The turbos Saxo left without a quote today are marked, as on the Prices page. Addresses of the Prices page still work: they lead here, or to the asset they showed.
- **Each asset has a page** (`/data/assets/<provider>/<key>`), reached from its name. It opens on the asset's last day with data, not on today: a turbo knocked out last week has nothing today. Five tabs: the chart of the Prices page, with its intervals, range bars and export; statistics, day by day (open, high, low, close, change, range, spread, quote changes, share of the trading time covered, Saxo's volume when recorded) and the spread through the day by half hour; the quality of the data (what Saxo left without a quote, the recorder's gaps, the coverage of each day; for Dukascopy, the days fetched); WATA's trades on the turbo, or on the turbos of the index; and every detail kept, with how it is recorded or where its files are.
- **Providers** (`/data/providers`) lists Saxo's price recorder and Dukascopy: the status of each (for the recorder: switched on in the configuration, running, writing), its assets, the span of its data, and a page of its own. "Add provider" lists what WATA has code for, Capital.com being shown as to come: a provider is code, not a setting.
- **The price recorder's settings can be changed from its provider**: switched on or off, the volume, the number of instruments, the refresh, the rate, the retention, the alert, and the instruments recorded besides the turbos (an index, by its UIC). The change is shown before it is saved, with what it costs (months of bars dropped by a shorter retention, prices that can never be fetched again once it is switched off), and saved as the Configuration page saves: validated, the previous file kept, audited. The recorder applies it at its next start, which the admin cannot do: the page says so.
- **Every page says where it is, in the top bar**: Home, the section, the page, and on a deeper page what it shows (an asset, a provider, a backtest, a day of it), each step a link back. On a phone, the step before the page alone. It takes the place of the backtest pages' links back to the list and to their run.
- **Other Dukascopy indices can be fetched**: the US 500 (`USA500IDXUSD`) and the Germany 40 (`DEUIDXEUR`), each under a label and in a folder of its own, from the Dukascopy page, still one download at a time. Keeping the history up to date stays for the Nasdaq history, the one backtests read. The downloader is unchanged, so no backtest is marked stale.

**Verification status:** covered by tests (1,495 in the Python suite, in an environment built from `requirements.txt`; 610 in the interface's). The query that lists the assets was run on a real PostgreSQL 16: about 45 ms for 3,041 instruments over four monthly partitions and 894,000 bars, the partitions pruned at run time; an instrument whose months the retention had dropped is not listed. A live test of the list was added to `tests/test_infrastructure_live.py`; the live database tests pass against a PostgreSQL 16. The pages were driven in a browser against the admin application over made-up prices, in both themes, at phone width and at 1,280 pixels: the recorder's settings saved to the development server's own configuration, a Dukascopy instrument added and removed. Dukascopy's symbols were fetched to be checked: the US 500 on two weekdays, at 7,730 to 7,800, and the Germany 40 on one, at about 25,380, each written as a day of bars. The US 30 (`USA30IDXUSD`) decoded at its level, about 51,000, but Dukascopy answered some of its hours with "503 Service Unavailable" at every try, so that none of its days could be written: it is not offered. **Not run against Saxo or the server's data, nor in Docker.**

### Upgrade Notes

- Nothing to configure. The admin writes one more file, `dukascopy/instruments.json` in the price history folder, where it could already write: no new mount.
- A setting of the recorder saved from its page applies at the recorder's next start (`docker restart price_recorder1`); switching it on for the first time also needs `recorder` in `COMPOSE_PROFILES`, then `watastop` and `watastart`.
- The admin's `/api/prices/*` routes are now under `/api/data/`.

### Known Limits

- The share of trading time covered counts WATA's trading hours, those of the Nasdaq session, for every asset, the Germany 40 included.
- A trade on a turbo the recorder never saw is not attributed to its index on the Trades tab.
- Dukascopy's files are days of UTC: a Dukascopy asset's days are those of its files, and it opens on the last one, whose last two hours fall on the next day in Paris.
- The admin never asks Saxo whether it quotes an instrument added by its UIC, sharing Saxo's limits with the trader: `wataprices probe --uic <n>`, on the server, says so before it is added.
- A Dukascopy history is read a month at a time at most; range bars, statistics and the recorder's gaps 31 days at most, what Saxo left without a quote 7.

---

## v0.17.0 - Prices page: missing quotes, details of an instrument, signal marks, Saxo's volume

**Release date:** 2026-10-13

Some turbos have stretches without a bar although the recorder was running and other turbos were quoted: Saxo sent no quote for them. Nothing on the Prices page said so, and "Recording gaps" answered "Recorded without interruption" under a chart with holes.

- **Turbos with missing quotes are marked in the list of instruments.** Two things are looked for, in trading hours and outside the recorder's own gaps: a hole of 30 seconds or more between two bars of a day, and a turbo with no more bar 15 minutes or more before the other turbos of its indice stopped. A turbo whose bid had fallen under a quarter of its highest of the day is taken for knocked out and is not marked. The count is above the list, and "Recording gaps" lists the times of the instrument shown beside the recorder's own. Worked out for periods of up to 7 days.
- **An instrument opens in the list** (the arrow beside its name) to its last bid and ask, the volume Saxo counted, its quote changes, its first and last bar, the share of the time it had a quote, its holes, its stop or probable knock-out.
- **The signals can be left off the chart**: "Signal marks", beside the legend, kept in the browser. The trades stay.
- **Saxo's volume can be recorded** (`trade.config.price_recorder.record_volume`, off by default): the total of the day of each instrument, in a table of its own (`price_volume`), one row each time it changes. `wataprices probe --uic <a turbo>` says whether Saxo has one for an instrument: to be asked before switching it on. The bars, their table and the code that builds them are unchanged, so no backtest is marked stale.

**Verification status:** the rule, the queries' text, the routes, the recorder and the pages are covered by tests (Python suite and interface suite pass, in an environment built from `requirements.txt`). The new SQL was run on a real PostgreSQL 16 with bars placed by hand (a hole, a stop, a knock-out, a volume over two days, a retention) and on a made-up week of two million bars: 0.25 s for a day, 1.2 s for the week, on a development machine. The page was driven in a browser against the admin application over made-up prices, in both themes and at phone width. **Not run against Saxo or the server's data**: whether Saxo sends a volume for the turbos, and whether it takes a subscription that asks for one, is unknown until `wataprices probe` and then `record_volume` are tried there; the thresholds of the rule (30 seconds, 15 minutes, a quarter) have only seen made-up prices.

---

## v0.16.0 - Python 3.14

**Release date:** 2026-10-13

The second of the two releases that move WATA from Python 3.12 to 3.14, and the one that does it: the image is now built with Python 3.14. Everything this needed was done in v0.15.0, on Python 3.12, so that this release is one line of the `Dockerfile` and nothing else. It was written to be deployed after v0.15.0 had traded for some days, so that a fault would say which of the two it came from. **The operator chose to deploy v0.14.0, v0.15.0 and this one together**, on 2026-10-13: the server went from 0.13.0 to 0.16.0 in one step, and a fault seen from now on may come from any of the three.

**Verification status:** CI built this image, with Python 3.14 for the server's platform, on the commits of v0.15.0: it holds exactly the libraries of `requirements.txt`, every service loads inside it, the tests pass on 3.14 and so do the tests against a real PostgreSQL and a real RabbitMQ. On a development machine, with Python 3.14.8: the same backtest, with its random entries, gives the same files to the byte as on 3.12; the admin application was started and every page visited in a browser, with a backtest launched from the page. **Not run yet**: the new CI job that builds the image with the server's own command (it runs on GitHub at the next push).

**At its deployment** (2026-10-13, 20:39 to 20:41 Paris: no position open, and no entry possible that evening, the day's result being above its limit; about two minutes without the trading services): the image was first built on the server while the application ran, and checked there: Python 3.14.8, the libraries of `requirements.txt` and no other, the server's own configuration accepted, every service loaded. After the start, all eight services ran on Python 3.14.8 with no error in their logs; the position monitor, the watchlist manager and the price recorder connected to Saxo's stream through the new WebSocket client and got their subscriptions; the trader took up its polling; the start messages of the trader and the monitor went through RabbitMQ and reached Telegram; `order_execution` was created. In the hour and a half that followed: Saxo closed the stream five times, at each renewal of the token, and each of the three clients came back within about a second with its subscriptions, as before the upgrade; the 21:55 closing signal went from the scheduler through the web server to the trader, which journaled that nothing was open; the 22:00 daily report went from the scheduler through RabbitMQ to the position monitor, reached Telegram and recorded the account's balance. **Not seen yet**: an order (none could be placed that evening: the first trade of the next session is the first on all of this), and a signal from TradingView (none arrived between the start and 22:04; the longest gap between two that day had been about three hours).

---

### What Changed

- **The image is built with Python 3.14** (`ARG PYTHON_VERSION=3.14`): the 3.14 current on the day the server builds it, 3.14.8 as this is written. Python 3.12 only receives security fixes and stops in 2028; 3.14 gets bug fixes until October 2027 and security fixes until October 2030.
- **The system under it does not change.** Looked up on the server at the deploy: the image in use already stood on Debian 13, the server asking the registry for the base image at each build, and the new one does too, with the same OpenSSL (3.5.7), which every connection to Saxo and to Telegram goes through, and the same compression library (zlib 1.3.1).
- **CI keeps testing Python 3.12** beside 3.14, and building the image with it, until 3.14 has run in production: going back stays something that is tested. A new job builds the image with the server's own command and checks that the Python it gets is the one the `Dockerfile` names.

Nothing changes in WATA's code, in its libraries or in the database.

### Upgrade Notes

- **This deploy stops the trading services longer than usual, unless it is prepared.** The install script stops the application and then builds the image, and this build has a new base image to download and every library to install again for Python 3.14. To keep the stop as short as any other, build the image once on the server while the application still runs, from a copy of this version's files and under a tag of its own (`docker build --platform=linux/amd64 -t wata-base:next .`): the build that follows the stop then finds the base image and the libraries already there. Done so on 2026-10-13: 46 seconds for that first build, and a stop of about two minutes.
- **Deploy it with no position open**, at a time when none can be opened.
- **To go back**: stop, put the previous version back in `/app/wata/VERSION`, give the previous image the tag `wata-base:latest` again, start. The previous image holds its own Python 3.12, so both come back together. Tag it before the deploy (`docker tag wata-base:latest wata-base:rollback-<version>`): the build replaces `latest`.
- **Watch after the start**: each service's start line, Saxo's authorisation without a manual login, the position monitor's first snapshot of the stream, the token renewal and the stream's reconnection about twenty minutes later, then the first signal from the webhook to its position and the first Telegram message.
- Nothing to configure.

### Known Limits

- **The price recorder writes one warning at its start**: `'asyncio.iscoroutinefunction' is deprecated and slated for removal in Python 3.16`. It comes from uvloop, when the recorder asks to be told of a stop signal, and changes nothing today. It is the one thing Python 3.14 said in the services' output.
- A day of prices fetched again is expected to give the same file as before: a backtest keeps a digest of the price files it read, the library that compresses them is the same in both images, and on a development machine the two Pythons gave the same bytes. Not compared on the server itself.
- A development environment on Python 3.12 still runs the tests, for as long as CI does.

## v0.15.0 - The libraries brought forward, ahead of Python 3.14

**Release date:** 2026-10-13, deployed together with v0.16.0: it never ran on a server on Python 3.12

WATA runs on Python 3.12, which only receives security fixes and stops in 2028. Moving to Python 3.14 is not held back by WATA's code but by its libraries: ten of the versions it was pinned to cannot be installed on 3.14 at all, and several others that every signal and every position go through were released long before 3.14 existed. This release brings those libraries to versions that run on both, **still on Python 3.12**, so that the change of interpreter that follows is that and nothing else. Nothing changes in what WATA does.

**Verification status:** every test passes on Python 3.12 and on Python 3.14.8 with the new libraries (1,279 tests), on a development machine. The stream client's new tests were written and passed on the library of before, then showed what its upgrade breaks, then passed again once the client was adapted. The database tests ran against a real PostgreSQL 16.2 with asyncpg 0.30 and 0.31, on both interpreters. The same backtest, with its two hundred runs of random entries, gives the same files to the byte on both. The admin application was started on Python 3.14 and every page visited in a browser, a backtest asked for from the page included. All fifty-four libraries have a ready-made build for the server's platform on both interpreters. CI then ran its new jobs: the image builds with Python 3.12 and 3.14 and every service loads in it, and the tests against a real PostgreSQL and a real RabbitMQ pass on both. One job, the tests on 3.12, failed once and passed on the commits before and after it; which test it was is not known, and a failed test is now named beside its job. **Against Saxo**, the stream's new client was first used at the deployment of v0.16.0: see there.

---

### What Changed

#### Libraries
- **Upgraded to the first release that supports Python 3.14** (each also runs on 3.12): pydantic 2.7 to 2.12, asyncpg 0.30 to 0.31, uvloop 0.19 to 0.22, uvicorn 0.29 to 0.38, httptools 0.6 to 0.7, websockets 12 to 16, pika 1.3 to 1.4, aio-pika 9.5 to 9.6, jsonschema 4.22 to 4.26 with referencing and rpds-py, duckdb 1.1 to 1.4, PyYAML 6.0.1 to 6.0.3, typing_extensions 4.12 to 4.14. The defaults of every call WATA makes into them were compared before and after: none changed, but for the WebSocket client below.
- **Removed, because nothing uses them**: twenty-five pins (selenium, trio, psycopg, typer, rich, orjson, ujson, Jinja2, python-multipart, watchfiles and others). Read from the installed packages' own requirements, not guessed: nothing WATA imports needs them.
- **`requirements.txt` is now the whole environment.** Sixteen libraries were installed without being named (aiormq, yarl, h2, cffi…), so their version was chosen by pip on the server at each deploy. They are pinned, and CI fails when anything is installed that the file does not name, or the other way round.

#### The link to Saxo's stream
- The WebSocket library's default client was replaced upstream by a new one. `SaxoStreamClient` is adapted to it: same keepalive (a ping every 20 seconds), same limits, same reconnection, and still a direct connection (the new client would have looked for a proxy in the environment).
- **Its connection had no test.** It now has thirteen, ten of them against a WebSocket server on the machine: opening with the token and the context, reading Saxo's frames, Saxo dropping the connection without a word (the case seen every twenty minutes in production), coming back from the last message read without subscribing again, a `_disconnect` message, leaving. Without the adaptation, the upgrade would have broken the stop of the position monitor and every change of price subscription, and no test of before would have said so.

#### How the services start
- The trader, the position monitor and the price recorder run on uvloop as before, without making it the default of the whole process: the mechanism that did so is deprecated in Python 3.14 and removed in 3.16.

#### The image
- **Its Python is one line at the top of the `Dockerfile`** (`ARG PYTHON_VERSION=3.12`). CI builds the image with 3.12 and with 3.14.
- **Libraries are installed before the code is copied**, and only from ready-made builds. Until now every deploy downloaded all of them again while the trading services were stopped, because the code was copied first. A deploy that only changes the code now reuses them. The first build after this release still downloads everything.

#### CI
- The tests run on Python 3.12 and 3.14.
- **The image is built** for each, as the server builds it, and every service is loaded inside it.
- **PostgreSQL and RabbitMQ for real**, through the services' own code, on each Python: what the other tests replace with fakes.

### Upgrade Notes

- Nothing to configure, no change to the database.
- The first deploy of this release takes longer than usual: a few minutes for the libraries, once.
- A development environment needs `pip install -r requirements.txt` again: with the libraries of before, the stream client's new tests fail.

### Known Limits

- The web servers still load the WebSocket library's old server code, through uvicorn, though none of them serves a WebSocket. It is deprecated upstream, not removed.

## v0.14.0 - Each order followed to its position

**Release date:** 2026-10-13, deployed together with v0.16.0

An order and the position it gave were linked in the database and hardly on the pages, and nothing said how long Saxo took to turn one into the other: an order's time was written once its position had been confirmed, an order that gave no position was cancelled and written nowhere, and the sell order that closes a position was never recorded at all. This release makes the trader and the position monitor keep the moments of every order, and the admin interface show them, so that a slow entry or an order given up can be explained from the Orders page.

**Verification status:** covered by unit tests, six deliberate faults in the new trading code were each caught by them, and the pages were driven in a browser on a development machine, in both themes and at a phone's width, on made-up orders. The new SQL (the table, the two writes of an order in either order, the admin's joined reads through a read-only connection and their fallback) was run against a real PostgreSQL 16.2 on that machine. **On the server** since 2026-10-13: the table was created at the start, and no order could be placed that evening, the day's result being above its limit. **No real order has been followed yet**: the first trade of the next session will be the first. No new request is made to Saxo; what is read is the answer to requests WATA already made.

---

### What's New

#### Orders page: what became of each order
- **Sell orders and orders that gave no position are listed**, like the others. Until now the page only held the buy orders that had given a position.
- **Result**: opened a position, closed a position, no position (cancelled, or cancel refused), not seen closed, stopped by an error. The position's id is a link to it.
- **Took**: from the order leaving to WATA seeing its position open (or closed), or to the giving up. Sort on it to find the slow ones.
- **Three figures for the period**: the typical time from order to position, the slowest entry, and the number of orders Saxo accepted that gave no position.
- **A row opens onto each moment**: signal received, order sent, accepted by Saxo, filled at Saxo, seen by WATA, each with the time since the step before. For an order given up: how long and how many times the trader looked, then what Saxo answered to the cancellation, in Saxo's own words when it refused.
- Two clocks are involved and the page says which is which: the server's for what WATA did and saw, Saxo's for the fill. "Order sent" to "filled at Saxo" is the time that speaks about Saxo; "seen by WATA" also holds WATA's own waits between two looks.

#### Positions page: the order that opened it, the order that closed it
- A position's row opens onto **"Opened by order"** and **"Closed by order"**, each with its moments and a link to the order.
- A position Saxo closed by itself (a knock-out, a stop resting at Saxo, a sale made there by hand) says so, instead of showing no sell order without a word.
- A link from an order lands on its position among all of them, found and opened; a link from a position does the same on the Orders page, whenever the order was placed.

#### What the trading services now keep
- A table of their own, `order_execution`: for each order Saxo accepted, when it left, when Saxo answered, when its position was seen open or closed and at which look, or when the service gave up, with Saxo's answer to the cancellation.
- Kept in memory while the order is placed and **written in the background**, once Saxo has the order: nothing on the way to a buy or a sell waits for it, and a failure to write it is logged and changes nothing of the trade.
- The journal of signals keeps the order's id for a signal whose order gave no position, so that the signal behind such an order is found.

### What Changed

- **An order's recorded time is when it left**, no longer the moment after its position was confirmed (up to some ten seconds later). Orders already recorded keep the time they have: for them the page shows Saxo's fill time and the second WATA wrote the order down, and says the rest was not kept.
- The Orders page hides the side, the type and the cost until they are picked in the column list: the result says whether it was a buy or a sale.
- The message of an order that gave no position (Telegram, logs, journal) carries Saxo's answer when it refused the cancellation.

### Upgrade Notes

- Nothing to configure. The table is created by the trader and the position monitor when they start with this version; until then the admin reads the orders alone, as before.
- **Past orders are not filled in**: an order placed before this version has no moments, and its sell order was never recorded.

### Known Limits

- A cancellation Saxo refuses can mean that the order was filled after the trader stopped looking: such a position is at Saxo and not in WATA's database. The page says so and asks for a look at the account; WATA does nothing about it by itself.
- The stop order resting at Saxo (opt-in) is still not listed among the orders.

## v0.13.0 - Backtests that say how far to trust them, and what to change

**Release date:** 2026-10-13

A backtest gave a total, and nothing to tell a good one from luck. With WATA's rules a position is sold at its stop or as soon as the day has reached its target, so much of a result comes from the exits whatever the entry was. This release makes every backtest say what its total is worth, lets the model be checked against what WATA really did, and fetches the prices without anyone watching. It then gives the means to look for what to change: several values tried at once with days held out, the trades broken down, one trade followed on the turbo, and the result in money. Nothing changes for the trading services.

**Verification status:** covered by unit tests, and the pages were driven in a browser against the admin application on a development machine: a backtest with its random entries, the measure of the turbo, a replay of signals and its comparison, a sweep and the backtest made of one of its combinations, the breakdowns, a trade followed, renaming and removal, in both themes and at a phone's width. All of it on three days of prices, with "real trades" made up from them. At its deployment (2026-10-13, market open, no position open, about two minutes without the trading services) the admin's new code was run read-only on the server: it read the live rules, the folders of prices and runs, and both database reads ran against the real PostgreSQL (442 closed positions, 2 journal rows). **Not yet run on a server**: a backtest, a sweep, the measure of the turbo and the comparison with real trades, and the unattended download against Dukascopy.

---

### What's New

#### Every backtest is set against entries taken at random
- The same days are traded again **with a coin and a clock**: on each day as many entries as the strategy asked for, each at a moment drawn in the hours it may enter in, long or short by a coin, and only WATA's rules to end them. Two hundred times over, with the same draws from one run to the next.
- A run now says **the share of those random runs it did better than**. Near 50 %, the entries have shown nothing the exit rules do not explain; the page says so in words, and shows where the run stands among them.
- In the list of runs, in the comparison of runs and for each leverage of a run: "Beats random".

#### Figures that say what they rest on
- **Per trade**: what a trade brings on average, what was won for 1 lost, the most trades lost in a row.
- **The range of the total** when the same number of days is drawn again from the days tested (not given for fewer than five days).
- **Room for a stop and a target**: each trade is kept with the worst level it went through, beside its best. A run says how far winning trades fell before they won, and how high losing trades had been.
- **"Too few to conclude"**, in words, for a run of fewer than 30 trades or 20 days.

#### The turbo measured on WATA's closed trades
- A backtest prices a turbo from the index with three numbers that were guesses: what is paid for it, how many index points move it by 1.00, and its spread. **"Measure on real trades"** (Backtests page) reads WATA's closed positions and the index at the open and the close of each, and finds the turbo they describe, with the range the leverage could be in and how far the result is from the real trades.
- Backtests are then made with it: once for the leverage found, once for each end of its range.
- From a checkout: `python -m src.strategy.calibration --trades trades.json`.

#### The signals WATA really received, replayed
- "New backtest" can replay **the signals of WATA's own journal** instead of a strategy, through the same rules and the same turbo.
- The run is then set **against what WATA really did**: each real trade beside the model's, how far apart their results are, whether they ended the same way, the trades only one of the two made, and the days of both. The gaps found are the margin every backtest is to be read with.
- A signal is replayed as the trader receives it: an entry the rules refuse closes nothing. The minimum confidence asked of a signal, when that check is on, is now one of the rules a backtest applies.

#### Prices without babysitting
- **"Keep the prices up to date"** (Backtests page, off until switched on): the service fetches what is missing of the last 30 to 500 days by itself, the newest days first, a few at a time.
- **Only while the market is closed** by the live rules, and it waits longer each time the source stops answering: half an hour, then twice as long each time, up to twelve hours.
- A day the source has no more of is not asked for again.

#### Several values at once, with days held out
- "New backtest" has a section **"Try several values"**: one setting or two (a parameter of the strategy, a rule of WATA), each with the values to try. Every combination is replayed **in one pass over the prices**, of a strategy or of the signals WATA received.
- **The last days of the period are held out** (30 %, or 10 to 50): the page shows every combination on the days a value may be chosen on and, beside it, on the days that had no say in the choice. It says in words what became of the best one there: "it held up", or "it was fitted to the first ones".
- A combination is made **a backtest of its own** with one button, to be read with all a backtest says. From a checkout: `python -m src.strategy.sweep --axis rule:day_profit_target=1,1.7,3`.

#### Where a result comes from, and one trade followed
- **Breakdowns** on a run: its trades by hour of entry, weekday, direction, what they were entered and left on, confidence and holding time, with the same figures as the Exits page has for real trades, and how much of the best level was given back.
- **A trade leads to its day**, brought into view around it, with **the turbo's result every ten seconds** from the entry to the exit against the stop, the day's target and the trailing stop.

#### Less kind fills, and the result in money
- A backtest filled every decision at the first price of the next ten seconds. It can now **wait longer** before a fill and **lose index points** on each: what a result owes to perfect fills shows at once.
- With a starting capital (10,000 unless said otherwise), a run gives its result **in money at the size WATA would have given each trade**: the sizing by time of day and by confidence of the configuration, in whole turbos. Per trade, per day, and the account after each day.

#### Runs that can be found again, and trusted to be what they were
- A run keeps **what it was made with**: the version of the code and a fingerprint of the prices it read. One whose code or prices have changed since is marked **stale**, in the list and on its page.
- A run can be **named again and tagged** after it was made; the list is searched by tags.
- **Several runs are removed at once**: those ticked, the failed or stopped ones, or those older than 30 days. The list says what the runs and the prices take on disk.

---

### Things to Know

- **A total proves nothing by itself.** Read it with the random runs it beat and with the number of trades and days it rests on.
- **A sweep finds the value that did best, which is not the value that will.** The held-out days are the guard, and on a short period they are few. A sweep runs on one turbo and without the random entries.
- **Nothing is removed by itself.** There is no automatic retention: runs are removed when someone asks, a tick or a button at a time.
- **The money leaves out fees**: the broker's commission on each order is not counted.
- **Files of prices fetched from now on are the same to the byte whenever they are written.** The ones fetched before keep the time they were written in their header: a run made on them is marked stale if they are fetched again, even with the same prices.
- **Runs made before this release** show their figures as before, and a note where the new ones would be: run them again to have them.
- **Once the turbo is measured, new runs use it**, and can no longer be compared side by side with runs made on the assumed leverages (80, 110, 140): they have no leverage in common.
- **The measure of the turbo is rough.** The index of the history is another broker's and in dollars; the turbo is quoted in euros. A line through fewer than thirty trades is a first idea, and the page says so.
- **Both need the prices of the days WATA traded.** A trade whose day has no prices is left out of the measure; a signal that came at a moment without prices is not replayed.
- **Disk space:** about 5 MB for each day of prices, some 400 MB for the 120 days the unattended download goes back by default.
- **A backtest takes longer**: the random entries are the larger part of it, the more so as the rules hold a position longer. Three days took one second on a laptop with the example rules, eight with rules that sell nothing before the end of the day: count minutes for a year, more on a small server, where it runs at the lowest priority. A run is stopped after three hours. `--baseline 0` leaves the random entries out from the command line.

---

## v0.12.0 - Price Recorder

**Release date:** not yet released

This release adds an optional service that records the prices of the turbos WATA could buy, and of their index, every ten seconds, and a page of the admin interface to look at them. Saxo's history goes no finer than one minute, so this is what a later backtest on real prices needs, and it can only be collected from the day it is switched on. Nothing changes for the trading services, and nothing is recorded unless enabled.

**Verification status:** covered by unit tests, including the recorder fed by the real streaming client with made-up messages. It has not been run against Saxo, PostgreSQL or in Docker when this entry was written. Two things in particular are unconfirmed: that Saxo accepts a third streaming connection on the same token beside the Position Monitor and the Watchlist Manager, and how many instruments it allows in one price subscription (the recorder asks for at most 100 at a time). Run it in Saxo's simulation environment first. The Prices page was driven in a browser against the admin application running over made-up prices; its queries, like the recorder's, have not been run against a real PostgreSQL.

---

### New Features

#### Price Recorder (opt-in)
- New `price_recorder` service (`src/price_recorder/`), started with the Compose profile `recorder` and `trade.config.price_recorder.enabled`.
- **What is recorded:** the candidates of the Trader's own turbo selection (the same search, 20 per indice and direction), each kept until the end of the day once seen, and the index of each allowed indice.
- **Ten-second bars** of the bid and of the ask (open, high, low, close), built from Saxo's one-second stream and written to PostgreSQL (`price_bar_10s`, one partition per month), with each instrument's direction, knock-out level and issuer in `price_instrument`.
- **Gaps are explicit:** no bar is written for a time when no quote was arriving, and `price_recorder_coverage` says for each ten seconds whether the recorder was running and receiving.
- **It says when it stops:** a Telegram message after five minutes without a bar during trading hours, another when it resumes, and a "Price recorder" line among the services of the admin interface.
- **A database outage does not lose bars at once:** up to an hour of them waits in memory and is written when the database answers again.
- `wataprices --from ... --to ...` exports a period to a compressed CSV file; `wataprices probe ...` says whether Saxo prices an instrument for the account, to choose the one recorded for an index.
- New optional section `trade.config.price_recorder` (see the README). `retention_months` is 0 by default: nothing is ever deleted unless it is set.

#### Prices page in the admin interface
- New **Prices** page (Analysis): the recorded bars of one instrument as a candlestick chart, for today, yesterday, the last seven days or any range.
- **Bars of 10 s, 30 s, 1 min, 5 min, 15 min or 1 h**, of the bid or of the ask. Longer bars are computed by PostgreSQL from the ten-second ones; a chart holds at most 12,000 bars, and the lengths that would exceed it for the period are not offered.
- **Under a turbo, the index it follows**, on the same time axis.
- **What WATA did, on the prices:** entries and exits at the price paid and received (the exit with its result), and the signals received with what the Trader did with them. On the chart of an index, the trades of all its turbos.
- **What is missing is shown as missing:** a short stretch without bars is left empty on the chart rather than closed up, and the times of trading hours for which nothing was recorded are listed with their duration and whether the recorder was not running or no quote was arriving (for periods up to 31 days).
- The figures of the bar under the pointer are written above the chart; the bars are also in a table, with CSV export. The view (instrument, period, bar length, side) is in the address and can be bookmarked.
- When the period includes today, the page reads the data again every 30 seconds.
- **Range bars** ("Range", beside the bar lengths): a bar ends when the price has left a range of a set size, as in TradingView's range charts. The size is typed in ticks (60R) or as a price move, the two fields following each other, stepped with "−" and "+", or left to the page ("Auto", decided once per view so that a day still going is not redrawn with other bars). Built from the ten-second bars of the side shown, for periods up to 31 days; under a turbo, the index at the end of each bar. Each bar is given with when it began, when it ended and how long it lasted. No bar is made up across a night or a recording gap: the bar in progress ends there and the chart leaves an empty slot. The last size used is remembered in the browser, one for the index and one for turbos.
- Charts are drawn with TradingView's Lightweight Charts (Apache License 2.0), whose notice is on the page. It is only loaded with this page.
- Four read-only routes for it: `/api/prices/instruments`, `/api/prices/bars`, `/api/prices/range-bars`, `/api/prices/context`.

#### Strategy backtests, from the command line and in the admin interface
- WATA can **replay a strategy on prices of the past** and say what it would have done with it: which entries the Trader would have taken or refused, and where the Position Monitor would have sold. This is the first part of computing the signals inside WATA. **Nothing live uses it**: TradingView still sends the signals and no service runs the strategy.
- **The strategy** (`kernel_vwap`) is the one of the TradingView script, on one feed: on range bars of the index, a kernel regression crossing the VWAP of the session is an entry. `entry_mode=cross_catchup` adds an entry the script does not have, for a move that began before entries were allowed.
- **WATA's own rules are applied**, read from the configuration: market hours, trade limit, cooldown, day profit cap and loss limit, then stop, take-profit, trailing stop, daily target and end-of-day close, on a turbo modelled from the index. Index points alone say little: with the example configuration a position is sold at −15 %, or as soon as the day reaches +1.7 %.
- **Prices** come from Dukascopy's public tick files (US Tech 100, since 2013), fetched and kept as the ten-second bars the Price Recorder writes: `python -m src.strategy.history.dukascopy`. Files exported by `wataprices` are read the same way.
- **In the admin interface**, a new **Backtests** page (under Analysis): ask for a run with its period, the strategy's parameters and, for that run only, other values of WATA's rules; follow it; read its figures per leverage assumed, its curve, its days, its trades and the entries refused, with CSV export; open **one day as a chart** (range bars, kernel, VWAP and band, entries, exits and refusals); set **up to four runs side by side**; see which days have prices and **fetch more from the page**.
- From a checkout: `python -m src.strategy.backtest --from … --to …`.

#### Light theme for the admin interface
- The interface was dark only. It is now light or dark: it **follows the system setting**, and a button in the top bar and on the login page sets it to always light, to always dark, or back to following the system. The choice is kept in the browser.
- The theme is set before the page is painted, so a load does not flash in the other theme.
- Every page, dialog, menu, toast and chart has both themes. In light, the profit, loss, warning and information colours and the secondary text were given darker steps than their dark counterparts, so that each is readable (4.5:1 at least) on every light surface.
- Dark is unchanged: its pages were compared pixel for pixel before and after.

#### Admin interface without a domain of its own, and from a phone
- The interface can be served on a **second HTTPS port of the API domain** (`https://<API_DOMAIN>:8443/`), with the same certificate and behind the same allowlist: `ADMIN_DOMAIN` set to the API domain, `ADMIN_ENTRYPOINT=adminsecure` and `ADMIN_PORT=0.0.0.0:8443` in `.env`.
- Given the API domain without the other two lines, the interface is not served and the webhook keeps its route: the admin route now has the lowest priority.
- The README describes how to reach it **from an address that changes**, such as a phone on cellular data: a WireGuard tunnel to the server, and the tunnel's range as allowlist.
- Both were run on one server: the second port answers 403 outside the allowlist and serves the interface inside it, and an iPhone signed in through the tunnel, recorded under its VPN address. The device configuration first written in the README never connected; the one given now did. No other device was tried.

---

### Bug Fixes

- **Admin interface, development only:** signing in through the Vite dev server (`npm run dev`) was refused as a cross-origin request, because the proxy rewrote the `Host` header. It is now passed on unchanged. The deployed interface was not affected.

---

### Security

- **Eleven dependencies with known vulnerabilities were upgraded** in `requirements.txt`: the 27 alerts raised by GitHub's Dependabot, and four more recent advisories on the same packages. `anyio` 4.14.2, `cryptography` 50.0.1, `duckdb` 1.1.3, `idna` 3.15, `orjson` 3.11.9, `Pygments` 2.20.0, `python-dotenv` 1.2.2, `python-multipart` 0.0.32, `requests` 2.33.1, `ujson` 5.13.0, `urllib3` 2.8.0. No other installed package changes version.
- WATA's own code uses three of them: `cryptography` (the encrypted Saxo and webhook tokens), `requests` (Saxo token requests, Telegram) and `duckdb` (the old migration tool). **The stored tokens stay readable:** a token file written with the previous versions is read with the new ones, and the reverse, so neither this upgrade nor a return to the previous image invalidates them. A DuckDB file written by 0.10.2 is read by 1.1.3.
- **FastAPI, Starlette and pytest now have a version in `requirements.txt`**, like every other line. Dependabot does not check a line without one, and the versions that were installed, held back by an old `typing_extensions` pin, had six advisories of their own, five of them on Starlette 0.50.0. Now `fastapi` 0.135.1, `starlette` 1.3.1, `typing_extensions` 4.12.2, `pytest` 9.0.3, `pytest-asyncio` 1.4.0 and `pytest-cov` 7.1.0. The public advisory database (OSV) reports nothing on any of the 81 packages installed from the file.
- **Webhook server: the IP allowlist could be skipped with a malformed `Host` header.** This is one of the Starlette advisories, as it applied to WATA: a request to `/webhook` whose `Host` was, for instance, `x/latest-signals?` was taken for one of the internal paths, which are exempt from the IP check. It was still stopped by the token, and Traefik does not forward such a `Host` from the internet, so it concerned a caller reaching the container directly. Closed twice: by Starlette 1.3.1, and by the check now reading the path the router uses.
- The new versions are installed when the image is rebuilt, that is at the next deployment.

---

### Things to Know

- **Backtests run in the admin container**, as a child process at the lowest priority, one at a time, and the container is now limited to **one processor** (`cpus: '1.0'`). They are files under two new folders, `var/lib/backtests` and `var/lib/price_history`, which the installer creates and the admin mounts. `admin.backtests_enabled: false` switches the page off. None of this had been run in Docker or on a server when this entry was written: the interface was driven in a browser against the admin application on a development machine, running real backtests on three days of prices.
- **A backtest's turbo is a model.** Its leverage and its spread are assumptions until they are calibrated on real trades, so a run is made for three leverages and a conclusion should hold for all of them.
- **Dukascopy's prices are another broker's**, from an address it does not document, and its server refuses many requests and stops answering for a while when asked too much: a month takes hours and several downloads. One download at a time.
- **Traefik listens on one more port, 8443, whether the admin interface is used or not.** Only on the server itself (`127.0.0.1`) unless `ADMIN_PORT` says otherwise, so nothing new is reachable from outside. If something on the server already uses that port, Traefik does not start and the webhook is down with it: check with `ss -lnt | grep 8443` before upgrading, and give `ADMIN_PORT` another one if so (`ADMIN_PORT=127.0.0.1:9443`).
- **The recording starts when it is switched on.** Earlier prices cannot be fetched at this resolution.
- **Disk space:** roughly 8 to 14 GB a year for one indice, more on days when the index moves a lot. `max_instruments` bounds it.
- **The index may need naming.** If Saxo does not price the underlying of an indice for the account, the log says so and the instrument to record goes in `price_recorder.instruments`.
- **A delayed feed is recorded as such** (`delayed_minutes`), not corrected.
- **A range bar here is not bar for bar TradingView's.** "1R" is one step of the recorded Saxo prices, which may not be the tick of the symbol you look at in TradingView; what happens inside ten seconds is assumed (low before high when the price rose); and a bar opens where the previous one closed, where TradingView does not say what it does. Close enough to read the same moves, not to count the same bars.

---

## v0.11.0 - Admin Web Interface

**Release date:** not yet released

This release adds an optional web interface for the operator, and the hooks it needs in the Trader and the Position Monitor: a pause of new entries, a journal of what was done with each signal, the live value of open positions, the close of a single position, and a history of the account balance. The interface is a new service that is not started unless enabled. No configuration change is required to upgrade; three new tables are created automatically.

**Verification status:** covered by unit tests of the trading-path changes, of the admin API and of the interface, and by driving the built interface in a browser against the real admin application running over fake data. Nothing in this release had been run in Docker, behind Traefik, or against the real PostgreSQL, RabbitMQ and Saxo when this entry was written. The changes to the Trader and the Position Monitor should be exercised in Saxo's simulation environment before a live deployment.

---

### Behaviour Changes

- **The Trader reads one more value before opening a position:** whether new entries are paused. Like the other rule checks that read the database, a failure of that read means the signal is not traded.
- **The Trader records what it did with each signal** (`signal_journal`): executed, positions closed, refused by which rule, failed with which error, or ignored. It is written in the background, after the decision, and a failure to write it is only logged.
- **The Position Monitor publishes the latest price and performance of open positions** (`position_live_value`) every `streaming.live_value_interval_seconds` (5 s by default, `0` to switch it off). It is a copy made on a timer beside the position checks, never inside them.
- **The Position Monitor accepts a request to close one position** on the `trading-ops` queue (`close_position`). A request older than 60 seconds is ignored and reported on Telegram, so one that waited in the queue while the monitor was down cannot sell anything later. Such a close is recorded with the reason `Explicit Close (position <id>)`.
- **The daily report records the account balance** (`account_balance_history`, one value per day, the latest wins).

---

### New Features

#### Admin Interface (opt-in)
- New `admin` service (`src/admin/`, FastAPI on port 8082) serving a React interface built from `admin_ui/`.
- **Dashboard:** day profit and loss, trades against the daily limit, whether the next signal would be traded and what holds it back (pause, trading hours, closed date, daily limits, cooldown), open positions with their live value and unrealised profit or loss, latest signals, state of each service and of the Saxo connection. Changes are pushed to the page as they happen, with optional browser notifications.
- **On every page:** the top bar says when new entries are paused, when Saxo needs a new authorisation and when the services run an older configuration, each with a link to where it is dealt with.
- **Positions, orders, performance:** history with filters and CSV export; cumulative and daily profit and loss, win rate, long/short and per-instrument figures, read from PostgreSQL and grouped by day in `trade.config.general.timezone`. Unlike the Observable dashboard, it includes the trades recorded since the migration to PostgreSQL.
- **Report:** the figures of the daily Telegram report (profit factor, drawdown, streaks, weeks, months, years, milestone projections), computed by the same code, with the account balance over time.
- **Exits:** results by what closed the trade, by hour of entry and by holding time, and how much of the best level reached was given back.
- **Signals:** latest signal per indice, the journal of what the Trader did with each signal, and a form to send a manual `long` / `short` / `close-long` / `close-short` / `close-position` signal (through the Web Server's `/internal/signal`, so the Trader's rules apply).
- **Watchlist and execution timing:** the turbo that would be bought now per indice and direction; the time the Trader spent on each step of its recent trades.
- **Operator actions:** pause and resume new entries, close one position, hand over the Saxo authorization code from the browser, request the daily report. Each asks for a confirmation, is kept in an audit trail and announced on Telegram. Pausing, which only holds things back, is confirmed with one click; everything that acts on money or re-enables trading is confirmed with a slide.
- **Configuration editor:** a field that does not hold a usable value says so and blocks saving, and leaving the page with unsaved changes asks first. `config.json` shown with secrets masked. Only `trade.rules`, `trade.config`, `reporting` and `logging.level` can be changed, with forms for the common settings (including sizing periods, confidence bands, allowed indices and closed dates) and a JSON view for the rest. A change is validated with `ConfigurationManager`, the previous file is kept, and previous versions can be compared and their trading parameters restored. It takes effect the next time each service starts.
- **System and logs:** RabbitMQ queues, Watchlist Manager snapshot, Saxo token expiry, and the end of each service's log.

#### Pausing new entries
- While paused, the Trader refuses every `long` and `short` signal before closing or opening anything. Closing signals, the end-of-day close and the Position Monitor's stop-loss, take-profit and trailing stop keep working.
- The pause survives restarts (it is stored in `trade_risk_state`) until it is lifted from the interface.

#### Enabling and securing it
- Started only with the Compose profile `admin`: set `COMPOSE_PROFILES=admin`, `ADMIN_DOMAIN` and `ADMIN_ALLOWED_IPS` in `.env`.
- Served by Traefik on its own domain with its own IP allowlist, then a password login (`wataadminpasswd`, at least 12 characters, stored as a scrypt hash). Until a password is set, logins are refused.
- Optional second factor: `wataadmintotp` prints a key for an authenticator app, after which a one-time code is required at login (`wataadmintotp --disable` to remove it).
- The container reads PostgreSQL through connections set to read-only (a safeguard against a query that writes, not a separate database account); the pause of new entries is the one thing it writes, through a separate connection. It mounts `var/lib/saxo_auth`, `var/lib/web_server` and `var/lib/admin` rather than all of `var/lib`, the logs of the other services read-only, and has no Docker socket.
- The configuration editor never writes credentials, infrastructure settings or the `admin` section, when saving or when restoring. The addresses the services connect to and listen on (`trade.config.signal_polling.service_url`, `trade.config.watchlist_manager.service_url`, `api_host`, `api_port`) sit inside the editable sections and are refused as well: they are changed on the server.
- The login lockout and the audit trail use the address reported by the reverse proxy named in `admin.trusted_proxy_hosts` (`["traefik"]` by default). A request reaching the admin port any other way is known by its own address.
- Optional `admin` section in `config.json`; `actions_enabled` and `config_edit_enabled` switch the operator actions and the editor off.

---

### Things to Know

- **Requesting the daily report early changes what is recorded for the day.** The report writes today's row of `trade_performance`, and that row is written once: requested before the last trade, it keeps the figures of that moment. The interface says so before sending.
- **A saved or restored configuration applies at each service's next start,** including when a service restarts by itself after a crash. Until then the running services keep the configuration they started with.
- **Restoring a previous version restores its trading parameters only.** Credentials, infrastructure settings and the `admin` section stay as they are on the server, whatever that version held for them.
- **A manual `long` or `short` signal closes the positions already open,** like a TradingView alert does. The interface says so before sending.
- **The signal journal starts with this version** and lists the signals the Trader received. A signal replaced by a newer one for the same indice before the Trader read it is not listed.
- **The account balance curve starts with the first daily report after the upgrade,** one point per day.
- **Building the package now needs Node.js** (version in `admin_ui/.nvmrc`): `./package.sh` builds the interface before creating the zip. Nothing is built on the server.

---

### Technical Changes

- New tables `position_live_value`, `signal_journal` and `account_balance_history`, created by `init_schema` when the Trader or the Position Monitor starts.
- `TradingRule.check_entries_paused()`; `AsyncDbRiskStateManager` gains `pause_entries`, `resume_entries` and `get_entries_paused_since`.
- `SignalJournal` (`src/trade/signal_journal.py`); `AsyncPerformanceMonitor.live_values()` and the `only_position_id` argument of `close_managed_positions_by_criteria`.
- `PostgresConnectionManager` accepts optional `server_settings`; `SaxoAuth.get_token_status()` describes the stored token without exposing it.
- `deploy/install_package.sh` creates `var/lib/admin` and `var/log/wata-admin` and installs `wataadminpasswd` and `wataadmintotp`.
- CI runs the interface's lint, type-check, tests and build.

---

## v0.10.0 - Exactly-Once Signals, Faster Execution & Resilient Monitoring

**Release date:** 2026-10-11

This release fixes how signals travel from the webhook to the Trader, removes fixed waits from the trade path, keeps the Saxo session ready between signals, and makes the Position Monitor independent of slow callbacks and of the database. No configuration change or database migration is required to upgrade.

**Verification status:** covered by unit tests, a local run of the real Web Server with the Trader's polling loop, and a simulation of the Position Monitor against fake Saxo latencies. The changes had not yet been exercised against Saxo's API when this release was cut. The broker-side protective stop in particular must be verified in Saxo's simulation environment before it is enabled on a live account.

---

### Behaviour Changes

- **Each signal is executed once.** The Web Server keeps the latest signal per `indice` until a newer one replaces it, and the Trader used to process every stored signal again on every poll. It now skips any `signal_uuid` it has already handled. Before this, a stored `long`/`short` stayed executable for `max_signal_age_seconds`, a stored `close-position` would have closed every later position, and the Trader log was flooded (two lines per stored signal every 500 ms).
- **The end-of-day close now works.** In v0.9.0 the Scheduler container did not mount `var/lib`, so it could not read the Web Server token: every `close-position` it sent at `close_position_time` was rejected with `401 Unauthorized`, and positions stayed open overnight and over weekends. After this upgrade, open positions are closed at `close_position_time` every day.
- **A restarted Trader does not replay old signals.** Signals the Web Server received more than `startup_replay_max_age_seconds` (10 s) before the first poll are ignored.
- **The Position Monitor reconciles the database with Saxo less often.** It used to call Saxo's REST API on every price update. It now reconciles when a position leaves the stream and every `reconcile_interval_seconds` (30 s).
- **The loss cooldown also applies to positions closed outside WATA** (for example in the Saxo platform, or by the protective stop) when they closed at a loss.

---

### New Features

#### Long-Polling Signal Delivery
- `/latest-signals` accepts `after=<seq>` and `wait_ms`: the request is held until a newer signal is stored. The Trader receives a signal as soon as the webhook stores it instead of on the next 500 ms poll.
- The Trader falls back to interval polling by itself if the Web Server does not support long-polling.

#### Saxo Session Kept Ready
- The Trader calls Saxo every `keep_warm_interval_seconds` (30 s) between signals. This keeps the HTTP connection open and renews the access token away from the trade path.
- Optional spending-power cache for order sizing (`balance_cache_max_age_seconds`, off by default).

#### Broker-Side Protective Stop (opt-in)
- With `position_management.protective_stop.enabled`, each new position gets a resting sell stop at Saxo, so that a Position Monitor outage is survivable.
- `percent` must be wider than `stoploss_percent`: the Position Monitor's own stop acts first in normal operation.
- The stop is placed after the entry and rounded down to a valid tick. Nothing is sent if the instrument does not list the order type as supported; the trade notification says whether the stop was placed.
- Any order resting on a position is cancelled before WATA closes that position.

---

### Changed

#### Trade Path
- On a reversal, the sell is sent and its bookkeeping (closed-position lookup, database update, notification) runs in the background. In close-then-open mode the Trader waits only until Saxo shows the old position closed, capped at the previous 1.5 s.
- Position confirmation after an order checks immediately instead of sleeping 300 ms first, then backs off within the same overall patience.
- The balance request starts alongside the turbo selection, and the watchlist lookup reuses one HTTP connection.

#### Saxo Authentication
- A renewed access token is swapped into the existing HTTP client instead of rebuilding the client.
- Token handling no longer runs on the event loop, and token requests have a 10 s timeout.

#### Position Monitor
- Reading the stream and checking positions are separate tasks. A slow check or a closure in progress no longer delays reading price updates, and updates that arrive meanwhile are merged so the next check works on current prices.
- Stop-loss, take-profit and trailing-stop sells are sent first; the closure is recorded in the background.
- Position checks keep working when PostgreSQL is slow or unreachable, using the last state read.
- The trailing-stop peak is kept in memory and saved when it rises.

---

### Fixed

- The Scheduler's end-of-day `close-position` never reached the Trader (missing `var/lib` volume on `scheduler1` in `deploy/docker-compose.yml`).
- Trader, Position Monitor and Watchlist Manager could renew the Saxo token at the same time with the same single-use refresh token. Renewal now takes a lock shared by the services, and the token file is written atomically.
- A position with a sell order in flight could be sold a second time.
- A closed position not yet listed by Saxo after 1.5 s was left open in the database; the lookup now retries.
- The database was not reconciled when the last open position left the stream.

---

### Configuration and Deployment

All new settings are optional; `etc/config_example.json` lists them with their defaults.

| Setting | Default | Purpose |
|---------|---------|---------|
| `trade.config.signal_polling.long_poll_wait_ms` | 1000 | Long-poll wait; `0` restores polling every `interval_ms` |
| `trade.config.signal_polling.startup_replay_max_age_seconds` | 10 | Replay window after a Trader restart |
| `trade.config.general.keep_warm_interval_seconds` | 30 | Saxo keep-warm call; `0` disables it |
| `trade.config.general.streaming.reconcile_interval_seconds` | 30 | Period of the safety-net reconciliation |
| `trade.config.buying_power.balance_cache_max_age_seconds` | 0 | Spending-power cache for sizing; `0` asks Saxo on every trade |
| `trade.config.position_management.protective_stop` | disabled | `enabled`, `percent`, `order_type` (default `StopIfTraded`) |

- Deploy the Web Server and the Trader together to get long-polling.
- Use the `deploy/docker-compose.yml` of this release: it adds the `var/lib` volume to `scheduler1`. Do not apply that volume to v0.9.0 on its own, where a delivered `close-position` would be executed again on every poll.
- The Saxo token directory gains a `.token_refresh.lock` file.

---

## v0.9.0 - Async Architecture, PostgreSQL & Streaming

**Release date:** 2026-10-11

This is a cumulative release covering all changes since the last published tag, v0.6.1. It includes the v0.7.0 transition to async services, PostgreSQL, and Saxo WebSocket streaming, along with the subsequent trading, reporting, watchlist, signal-handling, and deployment changes.

---

### v0.7.0 Foundation: Async Architecture, PostgreSQL & Streaming

#### Breaking and Migration Changes

- Replaced embedded DuckDB with PostgreSQL 16 and an async `asyncpg` connection pool. The DuckDB config is no longer used at runtime; `src/database/migration.py` migrates existing data.
- Added the `position_monitor` service. Position checks no longer depend on the scheduler's 7-second REST polling job.
- Split RabbitMQ routing into `trading-signals` for trade signals and `trading-ops` for operational commands.
- Added required `postgresql` and `trade.config.general.streaming` configuration and the PostgreSQL and Position Monitor deployment services. The migration guide below contains the v0.6.x upgrade steps.

#### Async Trading Services

- Moved service-critical paths to `async`/`await`. The Saxo HTTP client uses `httpx.AsyncClient` with HTTP/2, async rate limiting, and token refresh.
- Added async instrument search, order placement, position queries, trading orchestration, and performance monitoring, including parallel searches and bounded-concurrency position checks.
- Reworked the Trader to consume signals with `aio-pika` and added an async Telegram sender.
- Added PostgreSQL managers for orders, positions, and trade performance, with connection pooling and automatic schema creation.

#### Real-Time Saxo WebSocket Streaming

- Added a persistent Saxo streaming client for position subscriptions. It decodes binary and delta-compressed updates, maintains a position snapshot, and handles heartbeats, subscription resets, and disconnects.
- Added automatic reconnect with exponential backoff and message-ID resume, plus periodic WebSocket reauthorization.
- The Position Monitor evaluates streamed positions for stop-loss, take-profit, and trailing-stop rules; scheduled operational events, including daily statistics, use `trading-ops`.

#### v0.7.0 Performance Impact

| Metric | Before (v0.6.x) | After (v0.7.0) |
|--------|-----------------|----------------|
| Position-check latency | Up to 7s (poll interval) | Sub-second (stream push) |
| API calls per check cycle | 3+ REST calls | 0 (data pushed by WebSocket) |
| HTTP protocol | HTTP/1.1 (`requests`) | HTTP/2 (`httpx`) |
| Database | Embedded DuckDB | Pooled PostgreSQL |
| I/O model | Synchronous/blocking | Async (`asyncio`/`uvloop`) |

---

### Additional Changes Since v0.6.1

- Expanded configurable risk-management and trading rules, improved instrument ranking by Bid price and InfoPrices diagnostics, and optimized async turbo-candidate validation.
- Improved PostgreSQL and streaming reliability, including consistent date/datetime normalization.
- Enhanced simulation and reporting, expanded CI and unit-test coverage, and added a trading-dashboard build script.

---

### v0.9.0 Updates

#### Breaking Changes

- **Signal delivery no longer uses the `trading-signals` RabbitMQ queue.** The web server keeps the newest signal per `indice` in memory, and the async Trader polls `/latest-signals` (500 ms by default). Older signals for an `indice` are ignored; only the latest is retained.
- **Legacy synchronous Saxo trading services have been removed.** Integrations must use the async services in `src/trade/async_services.py`.

---

#### New Features

##### Background Turbo Watchlists
- Added a dedicated `watchlist_manager1` service that periodically selects the best turbo candidates for configured indices and directions.
- Candidate prices are refreshed from Saxo's streaming API and cached for the Trader. The manager exposes health and best-candidate endpoints and reports whether cached prices are stale.

##### Secure Webhook Deployment
- Added Traefik as the public webhook ingress, with HTTP-to-HTTPS redirection and automatic Let's Encrypt certificates.
- Added an IP allowlist for TradingView webhook traffic.

##### Trading Reports and Monitoring
- Daily reports now include account balance, milestone projections, closed-trade history, and daily profit history.
- Added signal timing details and an optional early trigger for daily statistics.

---

#### Changed

- Improved async turbo candidate discovery and validation to reduce unnecessary work during instrument selection.
- Improved Saxo streaming and PostgreSQL handling, including consistent normalization of date and datetime values.
- Updated trading simulation and risk-rule logic, and expanded reporting calculations.
- Improved deployment and package-install scripts, HTTP/2 support for the async API client, and configuration handling.

---

#### Configuration and Deployment

- Add the `trade.config.watchlist_manager` and `trade.config.signal_polling` settings from `etc/config_example.json` to the deployment configuration.
- Set `ACME_EMAIL` and `API_DOMAIN` in `deploy/.env` to enable HTTPS certificate issuance for the webhook endpoint.
- Deploy the new `watchlist_manager1` service with the updated Compose configuration.

---

## v0.7.0 - Async Architecture & Real-Time Streaming

**Release date:** 2026-03-29

This is a major architectural release that migrates WATA from a synchronous, polling-based system to a fully asynchronous, real-time streaming architecture. Every service-critical path is now `async/await`, the database backend moves from DuckDB to PostgreSQL, and position monitoring switches from 7-second REST API polling to Saxo's WebSocket Streaming API.

---

### Breaking Changes

- **Database: DuckDB → PostgreSQL.** The embedded DuckDB database is replaced by a PostgreSQL 16 instance. A migration tool is provided (see Migration Guide below). The `duckdb` config section is no longer used at runtime.
- **New service: `position_monitor`.** Position monitoring is now a dedicated container (`WATA_APP_ROLE=position_monitor`) that must be deployed alongside the existing services.
- **Scheduler no longer polls positions.** The `job_check_positions_on_saxo_api` job (every 7 seconds) has been removed. Position checks are now driven by real-time WebSocket streaming in the Position Monitor.
- **RabbitMQ queue split.** Trading signals now go to `trading-signals` (consumed by Trader); operational commands go to `trading-ops` (consumed by Position Monitor). Previously everything went to a single queue.
- **New config sections required.** `postgresql` and `trade.config.general.streaming` must be added to `config.json` (see Migration Guide).

---

### New Features

#### Real-Time WebSocket Streaming (Phase 2)
- **`src/saxo_streaming/client.py`** - New persistent async WebSocket client for Saxo Bank's streaming API.
  - Subscribes to position updates via `POST port/v1/positions/subscriptions`.
  - Parses binary frames using the existing `decode_ws_msg()` utility.
  - Applies delta-compressed updates to an in-memory position snapshot.
  - Handles all Saxo control messages: `_heartbeat`, `_resetsubscriptions`, `_disconnect`.
  - Auto-reconnects with exponential backoff and `messageid` resume.
  - Periodically re-authorises the WebSocket connection (default: every 15 minutes).

#### Async Architecture (Phase 1)
- **`src/saxo_openapi/async_client.py`** - Async HTTP client using `httpx.AsyncClient` with HTTP/2, async rate limiting, and hot-swappable tokens.
- **`src/trade/async_services.py`** - Async reimplementation of all trade services:
  - `AsyncSaxoApiClient` - token-refreshing facade.
  - `AsyncInstrumentService` - parallel turbo search.
  - `AsyncOrderService` - non-blocking order placement.
  - `AsyncPositionService` - concurrent position queries.
  - `AsyncTradingOrchestrator` - parallel instrument search + spending-power fetch.
  - `AsyncPerformanceMonitor` - SL/TP/trailing-stop checks with bounded-concurrency closures.
- **`src/database/postgres.py`** - Full async PostgreSQL layer with connection pooling (`asyncpg`), auto-schema creation, and equivalent managers for orders, positions, and trade performance.
- **`src/mq_telegram/async_tools.py`** - Async Telegram message sender using `aio-pika`.
- **`src/trader/__init__.py`** - Fully async Trader service consuming from `trading-signals` queue via `aio-pika`.
- **`src/position_monitor/__init__.py`** - New dedicated service that combines WebSocket streaming for real-time position monitoring with queue consumption for time-triggered events (`daily_stats`).
- **`src/database/migration.py`** - One-time DuckDB→PostgreSQL migration tool.

---

### Changed

- **`deploy/docker-compose.yml`**
  - Added `postgres1` service (PostgreSQL 16 Alpine) with health checks and volume mapping.
  - Added `position_monitor1` service as a new container.
  - Trader and web server now depend on `postgres1` health check.

- **`src/start_python_script.sh`**
  - Added `position_monitor` and `trader_legacy` cases.
  - The new `trader` role runs the async Trader; `trader_legacy` runs the old sync `main.py`.

- **`src/scheduler/__init__.py`**
  - Removed `job_check_positions_on_saxo_api` (7-second polling loop).
  - Added smart queue routing: `daily_stats` and `check_positions_on_saxo_api` → `trading-ops`; trade signals → `trading-signals`.
  - `job_daily_stats` and `job_close_position` are unchanged.

- **`src/web_server/__init__.py`**
  - Webhook now publishes to `trading-signals` queue instead of the generic queue.

- **`src/trade/async_services.py`**
  - `AsyncPerformanceMonitor` gains `check_positions_from_stream(streamed_positions)` - accepts pre-fetched position data from the WebSocket stream instead of polling the REST API.
  - Internal logic refactored into shared `_evaluate_positions()` used by both stream-fed and REST-polled paths.

- **`etc/config_example.json`**
  - Added `postgresql` section with DSN and pool sizing.
  - Added `trade.config.general.streaming` section with `refresh_rate_ms`, `reconnect_delay_seconds`, `max_reconnect_delay_seconds`, `reauth_interval_seconds`.
  - Existing `websocket` and `position_check` sections kept for backward compatibility.

- **`requirements.txt`**
  - Added: `asyncpg==0.30.0`, `aio-pika==9.5.4`.
  - Already present: `websockets==12.0`, `httpx==0.27.0`, `uvloop==0.19.0`.

---

### Architecture Diagram (Before → After)

**Before (v0.6.x):**
```
TradingView → Webhook → RabbitMQ (single queue) → Trader (sync, requests)
                                                       ↕
Scheduler (every 7s) → RabbitMQ → Trader → Saxo REST API (3+ calls per check)
                                                       ↕
                                                    DuckDB
```

**After (v0.7.0):**
```
TradingView → Webhook → RabbitMQ [trading-signals] → Async Trader (httpx/HTTP2)
                                                           ↕
                                                      PostgreSQL
                                                           ↕
             Saxo WebSocket Stream ←→ Position Monitor (real-time)
                                                           ↕
             Scheduler → RabbitMQ [trading-ops] → Position Monitor (daily_stats)
```

---

### Performance Impact

| Metric | Before (v0.6.x) | After (v0.7.0) |
|--------|-----------------|-----------------|
| Position check latency | Up to 7s (poll interval) | Sub-second (stream push) |
| API calls per check cycle | 3+ REST calls | 0 (data pushed via WebSocket) |
| HTTP protocol | HTTP/1.1 (requests) | HTTP/2 (httpx) |
| Database | DuckDB (embedded, single-writer) | PostgreSQL (pooled, concurrent) |
| Message broker pattern | Single queue | Split queues (signals vs ops) |
| I/O model | Synchronous (blocking) | Fully async (asyncio + uvloop) |

---

# Migration Guide - v0.6.x → v0.7.0

## Prerequisites

- Docker and Docker Compose
- Access to your current `config.json` and DuckDB database file
- A brief maintenance window (services will be restarted)

## Step 1: Set PostgreSQL Password

In `/app/wata/.env` in your server, set a secure postgres password:

```bash
POSTGRES_PASSWORD="your_secure_password_here"
```

## Step 2: Update Configuration

Add the following sections to your `etc/config.json`:

### 2a. PostgreSQL connection

Add at the top level (next to `duckdb`):

```json
"postgresql": {
  "dsn": "postgresql://wata:YOUR_PASSWORD@postgres1:5432/wata",
  "pool_min_size": 2,
  "pool_max_size": 10
}
```

> **Important:** Replace `YOUR_PASSWORD` with a strong password. Set the same password as the `POSTGRES_PASSWORD` environment variable in `/app/wata/.env`.

### 2b. Streaming configuration

Add inside `trade.config.general`:

```json
"streaming": {
  "refresh_rate_ms": 1000,
  "reconnect_delay_seconds": 1.0,
  "max_reconnect_delay_seconds": 30.0,
  "reauth_interval_seconds": 900
}
```

| Key | Description | Default |
|-----|-------------|---------|
| `refresh_rate_ms` | How often Saxo pushes position updates (milliseconds) | `1000` |
| `reconnect_delay_seconds` | Initial delay before reconnecting after a WS drop | `1.0` |
| `max_reconnect_delay_seconds` | Cap for exponential-backoff reconnection | `30.0` |
| `reauth_interval_seconds` | How often to re-authorise the WS connection | `900` (15 min) |

### 2c. Keep existing sections

The `duckdb`, `websocket`, and `position_check` config sections can remain - they are not used by the new services but won't cause errors.

## Step 3: Rebuild the Docker Image

```bash
./docker_build.sh
```

This rebuilds `wata-base:latest` with the new code and dependencies.

## Step 4: Start PostgreSQL First

```bash
cd deploy
docker compose up -d postgres1
```

Wait for it to be healthy:

```bash
docker compose ps  # should show postgres1 as "healthy"
```

## Step 5: Migrate Data from DuckDB

Run the migration tool from inside a container:

```bash
docker compose run --rm \
  -e WATA_APP_ROLE=trader \
  -e WATA_CONFIG_PATH=/app/etc/config.json \
  trader1 \
  python -m src.database.migration
```

This reads all data from your existing DuckDB file and inserts it into PostgreSQL. The tool is idempotent - running it twice won't duplicate data.

Verify the migration:

```bash
docker compose exec postgres1 psql -U wata -c "SELECT count(*) FROM turbo_data_order;"
docker compose exec postgres1 psql -U wata -c "SELECT count(*) FROM turbo_data_position;"
```

## Step 6: Deploy All Services

```bash
docker compose up -d
```

This starts all services including the new `position_monitor1` container.

## Step 7: Verify

1. **Check logs** for the Position Monitor:
   ```bash
   docker compose logs -f position_monitor1
   ```
   You should see:
   ```
   WebSocket connected.
   Position subscription created (refId=pos-xxxx). Snapshot: N positions.
   ```

2. **Check Telegram** - you should receive:
   ```
   WATA Position Monitor vX.X.X is running (WebSocket streaming + trading-ops queue).
   ```

3. **Verify the scheduler** no longer polls:
   ```bash
   docker compose logs scheduler1 | grep check_positions
   ```
   Should show no new `check_positions_on_saxo_api` messages.

4. **Test a webhook** to verify the full signal flow still works end-to-end.

## Rollback

If you need to roll back:

1. Revert to the previous Docker image (tag your images before upgrading).
2. The DuckDB database file is untouched - the migration tool only reads from it.
3. Remove the `postgresql` and `streaming` config sections from `config.json`.
4. Bring down the new containers: `docker compose down`.
5. Restart with the old image.

## New Service Map

| Container | Role | Queue | Purpose |
|-----------|------|-------|---------|
| `web_server1` | web_server | publishes to `trading-signals` | Webhook endpoint |
| `trader1` | trader | consumes `trading-signals` | Executes trades |
| `position_monitor1` | position_monitor | WebSocket + consumes `trading-ops` | Real-time SL/TP/trailing-stop + daily stats |
| `scheduler1` | scheduler | publishes to `trading-ops` / `trading-signals` | Timed events (daily_stats, close-position) |
| `telegram1` | telegram | consumes `telegram` queue | Notifications |
| `rabbitmq1` | - | - | Message broker |
| `postgres1` | - | - | Database |

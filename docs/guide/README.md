# WATA's guide

How to install WATA, trade with it, and find out why it did what it did.

The same text is on GitHub, in WATA's console (Documentation, at the foot of the menu) and on the website.
WATA's AI agent and Claude read it too, and answer with a link to the part that matters.

## Start

- [What WATA is, and its risks](start/what-it-is.md): An assistant that buys and sells Saxo's turbos by your rules, and what can go wrong when it does.
- [How it works](start/how-it-works.md): The services that make WATA, the way of a signal through them, and what happens when one of them stops.
- [What you need](start/what-you-need.md): The server, the accounts and the budget to plan before you install WATA.
- [Install and start](start/install.md): Put WATA on a server of yours, from an empty Ubuntu machine to a console you can sign in to.
- [Connect Saxo](start/connect-saxo.md): Make Saxo's app, give it to WATA, sign in, and know what to do the day Saxo asks you to sign in again.
- [Your first strategy, step by step](start/first-strategy.md): One simple strategy, from its script to the question of trading it live, and what to decide at each step.
- [Frequent questions (FAQ)](start/faq.md): Short answers to what people ask before they install WATA, and in their first weeks, each with the page that says more.

## Trading

- [The dashboard](trading/dashboard.md): What WATA made today, what it holds, and whether it would take the next signal.
- [From a signal to an order](trading/from-signal-to-order.md): What happens to a signal, second by second, what makes WATA refuse one, and how to find out why.
- [Turbo and size](trading/turbo-and-size.md): Which turbo WATA buys among those Saxo offers, how many of them, and how to risk less.
- [Exits](trading/exits.md): Why WATA sells a position, which reason comes first, and how to set each of them.
- [Positions and orders](trading/positions-and-orders.md): What WATA bought and sold, what it cost, and what Saxo answered to each order.
- [Market hours and calendar](trading/market-hours.md): When WATA buys, when it sells everything, and the days it stays out of the market.
- [The watchlist](trading/watchlist.md): The turbo WATA would buy at this very second, for each index and each direction, kept ready before a signal comes.
- [Pause and protections](trading/protections.md): How to stop WATA from buying, and what stops it by itself when a day or an account goes wrong.

## Signals

- [Recorded prices](signals/recorded-prices.md): Where charts, signal rules and backtests take their prices, how to record them, and how to see what is missing.
- [Indicators and charts](signals/indicators-and-charts.md): Write or import a Pine script, see it on WATA's prices, and give it the alerts a signal rule needs.
- [LuxAlgo's Library](signals/luxalgo-library.md): LuxAlgo's indicators and their Pine source: look through them, try one on your own prices, and take it.
- [Signal rules](signals/signal-rules.md): Make your own signals from a Pine script, try them without a risk, then let them trade.
- [Engine monitor](signals/engine-monitor.md): Whether your signal rules run on time, how late their signals are, and what became of them.

## Research

- [Start a backtest](research/start-a-backtest.md): Trade a strategy on past days, under WATA's own rules, with money that does not exist.
- [Read a result](research/read-a-result.md): What a backtest's figures mean, which to read first, and when not to believe them.
- [Sweeps and robustness](research/sweeps-and-robustness.md): Try several values of a setting without fooling yourself, and find out whether a good result would survive real life.
- [Configurations, and a run applied to WATA](research/configurations.md): Follow a strategy day after day, and give WATA the settings of a run you believe.
- [Paper trading and live checks](research/paper-trading.md): See what a strategy makes of days that no test has seen, and whether your real trades still look like it.
- [Market days](research/market-days.md): What kind of day each session of the index was, and how each of your strategies did on it.
- [Recurring failures](research/recurring-failures.md): Why the sessions of a strategy failed, and which causes come back often enough to be worth correcting.
- [Portfolios](research/portfolios.md): Put two to four strategies on one account, and see whether together they fall less deep than the best of them alone.
- [Experiments](research/experiments.md): Write down what you are looking for before you look, count your tries, and let later days judge what you kept.
- [Your real trades](research/your-trades.md): What WATA made with your money: the results, the daily report, the exits, and how fast it bought.

## AI

- [The AI agent](ai/the-ai-agent.md): Ask Claude, from inside WATA, why a trade ended as it did, whether a backtest can be believed, or what to try next.
- [What it may propose](ai/what-it-may-propose.md): Which changes the AI agent can prepare for you, what each one becomes once you apply it, and what it can never do.
- [Memory, tasks and routines](ai/memory-and-routines.md): What the AI agent remembers, the work you can leave it alone with, and what it can write for you each day.
- [Claude through MCP](ai/claude-mcp.md): Let Claude Code or Claude Desktop, on your own computer, research strategies on your server with the prices it recorded.

## Operating

- [Day to day](operating/day-to-day.md): See that WATA is well, start a service again, change a setting, and read the logs and the audit trail.
- [Releases](operating/releases.md): Give WATA a new release without stopping it, say when each service takes it, and go back if it goes wrong.
- [Access to the console](operating/access.md): Choose who can open the console, reach it from your phone, and get back in when it refuses you.
- [Security and credentials](operating/security.md): What protects WATA, where each password and key is kept, and how to change one.
- [Backups and disk](operating/backups-and-disk.md): Keep copies of what WATA holds, away from the server too, bring one back when it counts, and keep room on the disk.
- [Several servers](operating/several-servers.md): Keep a second server in step with the first, so that WATA goes on trading when one of them fails.
- [Telegram](operating/telegram.md): What WATA tells you on Telegram, what it leaves out, and the questions its bot answers.
- [When something goes wrong](operating/when-something-goes-wrong.md): Look after an open position first, then find what is wrong, and put WATA right.

## Reference

- [Settings: trading](reference/settings-trading.md): What WATA buys, when, how much, and when it sells: each setting, its key, and the value it comes with.
- [Settings: prices, signal rules, backtests](reference/settings-prices.md): How WATA talks to Saxo, records prices, runs your signal rules and makes its backtests and reports: each setting.
- [Settings: AI and Claude](reference/settings-ai.md): What the AI agent and Claude may do, and what they may spend: each setting, its key, and the value it comes with.
- [Settings: console and server](reference/settings-server.md): What the console may do, and where the services connect, listen and write: each setting, its key, its value.
- [Server commands](reference/server-commands.md): Every command that WATA adds to your server, what it does, and what to know before you run it.
- [The webhook](reference/webhook.md): How TradingView's alerts reach WATA: the address, the message, and what to look at when nothing comes.
- [Claude's tools](reference/claude-tools.md): What Claude can read and make through WATA's endpoint: each tool in a line or two, and which ones write.
- [Glossary](reference/glossary.md): The words of this guide and of the console, each in a line or two.

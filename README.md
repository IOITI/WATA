<div align="center">
  <a href="https://ioiti.github.io/wata-docs/">
    <img src="docs/brand/wata-kit/logo/wata-logo-1200.png" alt="WATA" width="360">
  </a>
  <h1>Warrants Automated Trading Assistant</h1>
  <p>
    WATA buys and sells Saxo Bank's turbos by your rules, from a server of yours,<br>
    and helps you find out whether those rules are worth anything.
  </p>
  <p>
    <a href="https://ioiti.github.io/wata-docs/"><b>Website</b></a> ·
    <a href="docs/guide/README.md"><b>Guide</b></a> ·
    <a href="docs/guide/start/install.md"><b>Install</b></a> ·
    <a href="CHANGELOG.md"><b>Changelog</b></a>
  </p>
  <p>
    <a href="https://github.com/IOITI/wata/actions/workflows/ci.yml"><img src="https://github.com/IOITI/wata/actions/workflows/ci.yml/badge.svg?branch=main" alt="CI"></a>
    <a href="go.mod"><img src="https://img.shields.io/github/go-mod/go-version/IOITI/wata" alt="Go version"></a>
    <a href="LICENSE"><img src="https://img.shields.io/github/license/IOITI/wata" alt="Licence"></a>
  </p>
</div>

> [!CAUTION]
> **WATA can lose all the money of the account you connect.** It trades with leverage, a price can jump over your stop-loss,
> and while your server is down nothing sells for you. It is a personal project, given as it is, without any warranty: nobody
> but you answers for what it trades.
>
> Begin on paper, then with money that you can afford to lose.
> [What WATA is, and its risks](docs/guide/start/what-it-is.md) says how the money can be lost, and how to begin.

<p><picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/guide/pictures/dashboard-dark.webp">
  <img src="docs/guide/pictures/dashboard.webp" alt="The dashboard during a session: the day's result, its performance against the target, the trades made, whether the next signal would be bought, and the open position with its result, the levels at which WATA sells it and its chart.">
</picture></p>

<p align="center"><sub>Every picture here comes from a made-up WATA: no figure is that of a real account.</sub></p>

## What it does

### It trades by your rules

A **turbo** is a security that follows an index, such as the Nasdaq 100, with leverage. WATA holds one direction at a time,
and nothing overnight.

- **It takes signals** from your own Pine scripts, run on live prices as each bar closes, or from TradingView's alerts.
- **It checks each signal** against your hours, your limits for the day, the holidays of the US market and, if you ask for it,
  the US releases.
- **It chooses the turbo, sizes the order and sends it**, usually about a second after the end of the bar.
- **It sells** at your stop-loss, your take-profit, your trailing stop or your target for the day, on a signal, and at the
  close of the day.
- **It says why.** Every signal has a page that follows it to its position, or gives the reason of its refusal.

<table>
  <tr>
    <td width="50%" valign="top">
      <p><a href="docs/guide/trading/from-signal-to-order.md"><picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/guide/pictures/signal-path-dark.webp">
        <img src="docs/guide/pictures/signal-path.webp" alt="A signal's page: received 80 ms after its bar closed, its order sent 450 ms later and accepted by Saxo in 218 ms, its position seen 1.1 s after the bar.">
      </picture></a></p>
      <p><b>A signal, from its bar to its position.</b> <a href="docs/guide/trading/from-signal-to-order.md">From a signal to an order</a></p>
    </td>
    <td width="50%" valign="top">
      <p><a href="docs/guide/signals/signal-rules.md"><picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/guide/pictures/signal-rules-dark.webp">
        <img src="docs/guide/pictures/signal-rules.webp" alt="The page Signal rules: the engine is up, with one rule live and two in shadow.">
      </picture></a></p>
      <p><b>The rules that raise them</b>, live or on paper. <a href="docs/guide/signals/signal-rules.md">Signal rules</a></p>
    </td>
  </tr>
</table>

### It says what a strategy is worth

- **Backtests trade past days under WATA's own rules**, on the prices of the turbos that it recorded.
- **Each result is checked before you believe it**: enough trades, better than entries at random, an edge in its entries, and
  still a gain once the orders come later and cost more.
- **A rule begins in shadow.** Each night, the signals of its day are traded on paper, and no order leaves until you take it
  live.
- **Market days** gives each session a kind, and shows where a strategy earns and where it gives it back.

<table>
  <tr>
    <td width="50%" valign="top">
      <p><a href="docs/guide/signals/indicators-and-charts.md"><picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/guide/pictures/indicator-dark.webp">
        <img src="docs/guide/pictures/indicator.webp" alt="An indicator's Chart tab: two averages over one-minute candles of the Nasdaq 100, with an arrow at each cross.">
      </picture></a></p>
      <p><b>Your scripts, on your prices.</b> <a href="docs/guide/signals/indicators-and-charts.md">Indicators and charts</a></p>
    </td>
    <td width="50%" valign="top">
      <p><a href="docs/guide/research/read-a-result.md"><picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/guide/pictures/backtest-dark.webp">
        <img src="docs/guide/pictures/backtest.webp" alt="A run's page: the panel Can it be believed? answers not yet. Under it, +0.78% in 70 trades, better than 88% of the random runs, with a worst drawdown of −28.95%.">
      </picture></a></p>
      <p><b>A run that made money, and is not to be believed.</b> <a href="docs/guide/research/read-a-result.md">Read a result</a></p>
    </td>
  </tr>
</table>

### You can ask Claude

- **The AI agent**, in the console, reads what WATA recorded, runs backtests of its own, and says what its answer rests on.
  It uses your key of Anthropic's API, within a budget you set.
- **Claude Code and Claude Desktop** research strategies on your server, from your computer, through MCP.
- **Nothing trades on their word.** What the agent would change, or do, waits for your click. From your computer, Claude can
  neither trade nor change a setting.

<table>
  <tr>
    <td width="50%" valign="top">
      <p><a href="docs/guide/research/market-days.md"><picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/guide/pictures/market-days-dark.webp">
        <img src="docs/guide/pictures/market-days.webp" alt="December 2026 as a calendar, each day in the colour of its shape. Under it, the average result of each strategy on each kind of day: no cell stands apart from what chance gives.">
      </picture></a></p>
      <p><b>How each strategy did on each kind of day</b>, which Claude reads as you do. <a href="docs/guide/research/market-days.md">Market days</a></p>
    </td>
    <td width="50%" valign="top">
      <p><a href="docs/guide/ai/the-ai-agent.md"><picture>
        <source media="(prefers-color-scheme: dark)" srcset="docs/guide/pictures/ai-agent-dark.webp">
        <img src="docs/guide/pictures/ai-agent.webp" alt="The agent is asked whether a run can be believed. Not yet, it answers: one day takes most of the gains back. It tries a limit for such days in a second run, and warns that the same days cannot prove it.">
      </picture></a></p>
      <p><b>The agent, asked about the run above.</b> <a href="docs/guide/ai/the-ai-agent.md">The AI agent</a></p>
    </td>
  </tr>
</table>

### You look after it from anywhere

- **The console** opens on a phone as on a computer. Only the addresses you name reach it, and it asks for a password, then
  for a one-time code.
- **Telegram** tells you what was bought and sold, and when something needs you.
- **A release** replaces one service at a time, waits for the market to close where it must, and can be taken back.
- **The database is copied every night**, and away from the server if you wish. A second server can take over from the first.

<div align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/guide/pictures/phones-dark.webp">
    <img src="docs/guide/pictures/phones.webp" width="760" alt="The console on a phone: the dashboard, the menu that opens from the bar at the foot of the screen, and a signal's page.">
  </picture>
</div>

## How it works

<p><picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/guide/pictures/how-it-works-dark.svg">
  <img src="docs/guide/pictures/how-it-works.svg" alt="A signal goes from a signal rule or from TradingView to the web server, then to the trader, which buys at Saxo. The position monitor reads Saxo's prices and sells.">
</picture></p>

WATA is eleven small programs written in Go, each in a Docker container of its own, with PostgreSQL, RabbitMQ and Traefik
around them. Six are always there. The other five are yours to add: the console and the service that restarts the others for
it, the recorders of Saxo's and of Capital.com's prices, and the engine that runs your scripts.

When one of them stops, the others go on. [How it works](docs/guide/start/how-it-works.md) says what each one does, and what
no longer happens without it.

## Get started

You should know what a turbo is and how you lose with one, and be at ease with the command line of a Linux server.

1. **Read [what you need](docs/guide/start/what-you-need.md)**: an Ubuntu server with 8 GB of memory, a domain name, an
   account at Saxo, and a Telegram bot.
2. **Write the server's two files** from their examples, before anything else: `.env` holds its passwords and its domain
   names, `config.json` how WATA trades.
3. **Build a release** on your computer, and send it to the server:

   ```bash
   ./package.sh
   cd deploy/tools && ./deploy_app_to_your_server.sh
   ```

4. **Start it** on the server with `watastart`. Open the console, pause the new entries, then connect Saxo.

[Install and start](docs/guide/start/install.md) goes through each of these steps, in the order that keeps your account safe.

## Find your way

| You want to | Read |
| --- | --- |
| Know what you risk | [What WATA is, and its risks](docs/guide/start/what-it-is.md) |
| Know whether it suits you | [Frequent questions](docs/guide/start/faq.md) · [What you need](docs/guide/start/what-you-need.md) |
| Install it | [Install and start](docs/guide/start/install.md) · [Connect Saxo](docs/guide/start/connect-saxo.md) · [Access to the console](docs/guide/operating/access.md) |
| Follow one strategy from its script to its verdict | [Your first strategy, step by step](docs/guide/start/first-strategy.md) |
| Understand a trade | [From a signal to an order](docs/guide/trading/from-signal-to-order.md) · [Turbo and size](docs/guide/trading/turbo-and-size.md) · [Exits](docs/guide/trading/exits.md) |
| Limit what a day can lose | [Pause and protections](docs/guide/trading/protections.md) · [Market hours and calendar](docs/guide/trading/market-hours.md) |
| Make your own signals | [Recorded prices](docs/guide/signals/recorded-prices.md) · [Indicators and charts](docs/guide/signals/indicators-and-charts.md) · [Signal rules](docs/guide/signals/signal-rules.md) |
| Trade TradingView's alerts | [The webhook](docs/guide/reference/webhook.md) |
| Test a strategy | [Start a backtest](docs/guide/research/start-a-backtest.md) · [Read a result](docs/guide/research/read-a-result.md) · [Paper trading](docs/guide/research/paper-trading.md) |
| Work with Claude | [The AI agent](docs/guide/ai/the-ai-agent.md) · [Claude through MCP](docs/guide/ai/claude-mcp.md) |
| Look after it | [Day to day](docs/guide/operating/day-to-day.md) · [Releases](docs/guide/operating/releases.md) · [Backups and disk](docs/guide/operating/backups-and-disk.md) · [Several servers](docs/guide/operating/several-servers.md) |
| Put it right | [When something goes wrong](docs/guide/operating/when-something-goes-wrong.md) |
| Look something up | [Settings](docs/guide/reference/settings-trading.md) · [Server commands](docs/guide/reference/server-commands.md) · [Glossary](docs/guide/reference/glossary.md) |

[The guide's contents](docs/guide/README.md) list all its pages. The same text is in the console, under **Documentation**, and
on the [website](https://ioiti.github.io/wata-docs/). The AI agent and Claude read it too, and answer with a link to the part
that matters.

## Development

| Folder | What is in it |
| --- | --- |
| [`cmd/`](cmd), [`internal/`](internal) | The services and the server's tools, in Go |
| [`admin_ui/`](admin_ui/README.md) | The console's pages, in TypeScript |
| [`conformance/`](conformance/README.md) | The programs tested from outside, among stand-ins for Saxo, Telegram and the rest |
| [`deploy/`](deploy) | Docker Compose, the images, Ansible, the server's commands |
| [`docs/guide/`](docs/guide/README.md) | What WATA does, for who uses it |
| [`docs/notes/`](docs/notes) | Why it does it so, a note a topic, for who changes it |
| [`skills/`](skills/README.md) | The backtest optimizer, a skill for Claude Desktop |
| [`src/`](src) | The Python of before the move to Go: none of it runs on the server any more |
| [`lab/`](lab/README.md), [`reporting/`](reporting) | Two tools whose work the console does now: research on a Mac, and a dashboard of the trades |

```bash
go vet ./... && go test -race ./...            # Go, in the version of go.mod
cd admin_ui && npm ci && npm test              # Node.js, in the version of admin_ui/.nvmrc
```

`npm run dev:api`, in `admin_ui/`, opens the console over a made-up WATA on your computer, with no account and no server:
[its README](admin_ui/README.md) says what that needs.

Questions, issues and pull requests are welcome: [`CONTRIBUTING.md`](CONTRIBUTING.md) says where each goes, and
[`AGENTS.md`](AGENTS.md) what each kind of change brings with it, for a person as for an AI. A way past what protects WATA is
reported in private, as [`SECURITY.md`](SECURITY.md) says. This repository is public: no price, trade or setting of a real
account goes in it.

## Licence

WATA is under the [MIT licence](LICENSE). Two libraries that the console and the engine run your scripts with, PineTS and
Vela-pinets, are under the AGPL: [the console's README](admin_ui/README.md#the-libraries-it-ships) lists what it ships.

WATA is not affiliated with Saxo Bank, TradingView, Capital.com, LuxAlgo or Anthropic. Their names and marks are their own.

## Thanks

- To [@hootnot](https://github.com/hootnot), whose [Saxo OpenAPI library](https://github.com/hootnot/saxo_openapi) WATA began
  with.
- To LuxAlgo for [PineTS](https://github.com/LuxAlgo/PineTS) and [Vela](https://github.com/LuxAlgo/Vela), and to TradingView
  for [Lightweight Charts](https://github.com/tradingview/lightweight-charts).
- To those who make [Go](https://go.dev), [pgx](https://github.com/jackc/pgx),
  [amqp091-go](https://github.com/rabbitmq/amqp091-go), [coder/websocket](https://github.com/coder/websocket) and
  [Anthropic's Go SDK](https://github.com/anthropics/anthropic-sdk-go).
- To those who make [PostgreSQL](https://www.postgresql.org), [RabbitMQ](https://www.rabbitmq.com),
  [Traefik](https://traefik.io) and [Ansible](https://www.ansible.com).

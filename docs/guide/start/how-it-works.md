# How it works

The services that make WATA, the way of a signal through them, and what happens when one of them stops.

WATA is a set of small programs, its **services**, that run side by side on your server, in Docker. Each does one thing.
When one stops, the others go on, and Docker starts it again.

## The way of a signal

![A signal goes from a signal rule or from TradingView to the web server, then to the trader, which buys at Saxo. The position monitor reads Saxo's prices and sells.](../pictures/how-it-works.svg)

1. A **signal** says *go long*, *go short* or *close*. One of your [signal rules](../signals/signal-rules.md) raises it, or
   an alert of TradingView.
2. The **web server** receives it and keeps the newest one of each index. An older one that arrives late is passed over.
3. The **trader** takes it at once, and asks your rules whether it may trade: the hours, the limits of the day, the pause.
4. It asks for the best **turbo** in that direction, works out how many to buy, and sends the order to **Saxo**.
5. The **position monitor** follows Saxo's price of the turbo, and sells as soon as one of your [exits](../trading/exits.md)
   says so.

From the end of the bar that raised the signal to the purchase, this takes about a second.

## The services

These are always there:

| Service | What it does |
| --- | --- |
| Web server | Receives the signals, and keeps the newest of each index |
| Trader | Checks a signal, chooses the turbo and buys it. Sells on a signal, and at the close of the day |
| Position monitor | Watches the price of what is held, and sells when an exit says so |
| Watchlist manager | Keeps the best turbos of each direction ready, so that a signal waits for no search |
| Scheduler | Sends the close of the day and the day's report at their hour |
| Telegram | Sends you WATA's messages |

These are yours to add. [Install and start](install.md#add-the-optional-services) says how:

| Service | What it does |
| --- | --- |
| Admin | The console, the backtests, the AI agent and the tools Claude uses |
| Service control | Starts WATA's services again when the console asks for it. It comes with the console |
| Price recorder | Records Saxo's prices of the turbos, for the backtests |
| Capital.com feed | Records the index's prices, for the charts and your signal rules |
| TA engine | Runs the scripts of your signal rules on each new bar |

Three programs made by others stand around them. **Traefik** is the door to the internet: it holds the certificates, lets in
TradingView alone for the signals, and only the addresses you allow for the console. **PostgreSQL** is the database.
**RabbitMQ** carries the messages from one service to another. A small service copies the database each night.

## Where things are kept

Everything of yours is on your server, under `/app/wata`:

| Place | What it holds |
| --- | --- |
| The database | Signals, orders, trades, recorded prices, and your credentials, sealed |
| `etc/config.json` | How WATA trades. The console's **Configuration** changes it for you |
| `.env` | The domain names, the passwords of the database and of RabbitMQ, the services to start |
| `keys/` | What opens the sealed credentials. Keep a copy of it somewhere else |
| `var/lib/` | Your scripts, your backtests, the files of prices, the backups |
| `var/log/` | The logs of each service |

Little leaves it: orders and questions to Saxo, messages to Telegram, and what you ask of the optional services, such as the
AI agent. If you set them up, a sign of life goes to an outside watcher, and encrypted copies of the database to a storage
of yours.

## When a service stops

| Stopped | What no longer happens | What still does |
| --- | --- | --- |
| Web server | No signal is received | Open positions are watched and sold |
| Trader | Nothing is bought, and no signal sells | The position monitor sells at every level, and at the close of the day |
| Position monitor | **No stop-loss, no take-profit, no target** | The trader sells on a signal, and at the close of the day |
| Watchlist manager | No turbo is kept ready before a signal | The trader searches for the turbo itself, a little more slowly |
| Scheduler | The close of the day is not sent | The position monitor sells what is left one minute later |
| TA engine, or Capital.com feed | Your signal rules send nothing, not even a close | What is held is watched and sold |
| Console | No page opens, no backtest runs, and the AI agent and Claude are away. [Edge Watch](../research/paper-trading.md#edge-watch-broken-or-just-unlucky) judges nothing, so it pauses nothing | Trading goes on, with the settings, the limits and the pause it had |
| Telegram | No message reaches you, and the bot no longer answers | Trading goes on. The messages wait, and arrive once it is back |
| RabbitMQ | The console's **Close** and the day's report do not pass. The trader and the position monitor cannot start again | Signals are traded, and every exit sells. The services write to Telegram themselves |
| Database | Nothing is bought, and no signal sells | The position monitor sells from what it last knew, as long as it is not started again |

The position monitor is the one to look after. While it is down, only a signal or the close of the day sells, and the
console's **Close** is refused: [Sell a position yourself](../trading/exits.md#sell-a-position-yourself) says what to do.

The console's top bar says when a service is down, and
[When something goes wrong](../operating/when-something-goes-wrong.md) says what to do then. Do not count on Telegram for
it: a service that is down writes nothing. Give WATA an [outside watcher](what-you-need.md#accounts-you-may-add): it writes
to you once the position monitor no longer hears Saxo, whether the monitor, the network or the whole server has stopped.

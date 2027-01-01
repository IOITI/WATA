# Glossary

The words of this guide and of the console, each in a line or two.

## Turbos and orders

| Word | What it means |
| --- | --- |
| Ask, bid | The price you buy at, and the lower one you sell at |
| Barrier, knock-out level | The level of the index at which a turbo ends. It is then worth nothing, or almost |
| Drawdown | A fall from a former high, of an account or of a position |
| Leverage | How many times more than the index a turbo moves, in proportion |
| Long, short | A bet that the index rises, and one that it falls |
| Market order | An order filled at the price of the moment, whatever it is. WATA sends no other, unless you switch on [the stop placed at Saxo](../trading/exits.md#what-no-exit-protects-you-from) |
| Position | Turbos bought, and not sold yet |
| Spread | The difference between the ask and the bid. Each trade pays it |
| Stop-loss | The loss at which [WATA sells](../trading/exits.md) |
| Take-profit | The gain at which it sells |
| Trailing stop | A level that follows the best gain seen, and sells once too much of it is given back |
| Turbo | [A security that follows an index](../start/what-it-is.md#what-a-turbo-is) with leverage, until it is sold or knocked out |
| Uic | Saxo's number for an instrument |
| Underlying | What a turbo follows: here, an index |
| Watchlist | The turbos WATA [keeps ready](../trading/watchlist.md), so that a signal doesn't wait for a search |

## Signals

| Word | What it means |
| --- | --- |
| Alert | What a script raises when its condition is met. A rule, or TradingView, makes a signal of it |
| Bar | The prices of a length of time in four figures: the first, the highest, the lowest, the last |
| Confidence | A number that a signal may carry. It can [change the size](../trading/turbo-and-size.md#size-by-the-hour-or-by-confidence) of the order |
| Indicator | A script that computes something from the prices, and may draw it |
| Live | Of a rule: its signals go to the trader, with real money |
| Pine | The language of TradingView's scripts, which [WATA runs too](../signals/indicators-and-charts.md) |
| Range bar | A bar that ends [once the price has moved by a set amount](../signals/recorded-prices.md#bars-of-time-or-of-range), however long it took |
| Repaint | To show on past bars something else than what was there live. A script that repaints cannot be trusted |
| Shadow | Of a rule: its signals are written down, and trade nothing |
| Signal | A request to buy or to sell, which the trader [checks](../trading/from-signal-to-order.md) |
| Signal rule | [A script, its bars and its inputs](../signals/signal-rules.md), and the signal that each of its alerts becomes |
| Tick | The smallest step a price is counted in. A bar of 60R spans 60 of them |
| Webhook | The address [where TradingView sends its alerts](webhook.md) |

## Research

| Word | What it means |
| --- | --- |
| Backtest, run | [Past days traded again](../research/start-a-backtest.md) by WATA's rules, with no money |
| Configuration | In the menu, the page of WATA's settings. In research, [a strategy with its settings](../research/configurations.md), whatever the days it was run on |
| Edge | What the entries are worth by themselves: how the index moves after them, beside moments drawn at random |
| Edge Watch | Tells whether the trades still [look like their reference](../research/paper-trading.md#edge-watch-broken-or-just-unlucky) |
| Experiment | [One idea written down](../research/experiments.md), with every run that tried it and what came of it |
| Family | All the variants of one idea. Their tries are counted together |
| Forward check | What was kept, run again each evening [on days it had not seen](../research/experiments.md#later-days-the-only-fair-test) |
| Held-out days | The days that had no say in a choice, and that judge it |
| Lock box | Days that [Claude and the AI agent may not use](../research/experiments.md#the-lock-box), kept for a last check |
| Made-up turbos | Turbos worked out from the index, for the days when none was recorded |
| Overfitting | Learning the past by heart. Its probability says how often the best on half of the days does worse than the middle one on the other half. Luck alone gives about 0.5 |
| Paper trading | [The signals of each new day](../research/paper-trading.md), traded with no money |
| Random entries | As many entries as the strategy asked for, at moments and in directions drawn at random, a hundred times over: [what it must beat](../research/read-a-result.md#does-it-beat-chance) |
| Reference | The backtest that real or paper trades are compared with |
| Sharpe ratio | The average gain of a day beside how much the days differ. Deflated, it is the chance that this ratio is truly above zero, given how many were tried |
| Stress | The same run with its orders [later and dearer](../research/sweeps-and-robustness.md#stress-it) |
| Sweep | The same days with [several values of a setting](../research/sweeps-and-robustness.md#sweep-a-setting) |
| Walk-forward | Choosing on some days, trading the next ones, then choosing again: the closest a sweep comes to real life |

## WATA itself

| Word | What it means |
| --- | --- |
| Apply | To put a release [in service](../operating/releases.md), container by container. **Apply to WATA**, on a backtest, copies [its settings](../research/configurations.md#apply-a-run-to-wata) instead |
| Cluster | [Two or three servers](../operating/several-servers.md), of which one trades and another is ready to take over |
| Console | WATA's own pages in your browser, served by `admin1` |
| Container | The box that Docker runs a service in. It can be replaced without touching the others |
| Feed | The service that receives Capital.com's prices |
| Leader | The one server of a cluster that trades |
| MCP | The way Claude [reads WATA and asks it for backtests](../ai/claude-mcp.md) |
| Release | A version of WATA, as it is installed on the server |
| Service | One program of WATA, with [one job](../start/how-it-works.md) |
| TA engine | The service that runs the scripts of the signal rules |
| Token | A long secret that stands for a password between two programs |
| Vote | What says which server leads, so that two do not at once |

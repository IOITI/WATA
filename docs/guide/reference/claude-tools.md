# Claude's tools

What Claude can read and make through WATA's endpoint: each tool in a line or two, and which ones write.

Claude gets these tools through [the door you open for it](../ai/claude-mcp.md#open-the-door). You never call one yourself: ask
in your own words, and Claude chooses. The list tells you what you can ask for.

Most of them only read. A line that begins with **Writes** is a tool that keeps something on your server: a script, a backtest,
a note, a signal rule in shadow. None buys or sells, pauses trading, changes a setting, or takes a rule live.

## The server and this guide

| Tool | What it does |
| --- | --- |
| `status` | Says how the server is: the releases that run, whether the market is open, what was recorded, what runs and waits, and what Claude may still use |
| `docs_search` | Finds the parts of this guide that answer a question |
| `docs_read` | Reads a page of this guide, or one part of it |
| `job_wait` | Waits for a script that takes longer than 45 seconds, and gives its answer |

## Prices, signals and trades

| Tool | What it does |
| --- | --- |
| `data_assets` | Lists the indexes and the turbos that WATA has prices of |
| `data_coverage` | Says for each day what a backtest would find: turbos, bars, signals |
| `data_bars` | Gives bars of ten seconds to a day long. Claude Code can save up to a week of them on your computer |
| `data_signals` | Gives the signals received and what became of each, or those your rules raised |
| `data_trades` | Gives your real trades: when, which turbo, at what prices, the result, why each was sold |
| `data_position` | Follows one trade from its signal to Saxo's last answer |
| `data_orders` | Counts the orders that Saxo accepted and refused, and says why |
| `data_execution` | Measures how long your orders take, and what each loses between its signal and its price |

## Scripts

| Tool | What it does |
| --- | --- |
| `pine_list` | Lists the scripts, and the rules that run each |
| `pine_get` | Reads a script, its versions, and its **How it works** |
| `pine_check` | Compiles a script, and says where it fails |
| `pine_rule_check` | Says whether a script [can be a rule](../signals/indicators-and-charts.md#can-it-be-a-rule), and what to change if it can't |
| `pine_run` | Runs a script on recorded bars: what it draws, and the alerts it raises |
| `pine_signals` | Gives the signals that a rule made of the script would have raised, day by day |
| `pine_compare` | Sets those signals beside the ones received from TradingView |
| `chart_view` | Shows one day as a backtest ran it: the prices, the script, the trades, and a picture |
| `pine_save` | **Writes**: saves a script of Claude's, or a new version of it. Yours are never changed |
| `pine_delete` | **Writes**: puts a script of Claude's in the trash, unless a rule runs it |

## Signal rules

| Tool | What it does |
| --- | --- |
| `rule_list` | Lists the rules: live, in shadow or off, how each does, and what still keeps it from going live |
| `rule_compare` | Sets a rule's signals of one day beside TradingView's |
| `rule_live_check` | Sets a rule's real trades, its paper trades and its backtest [side by side](../research/paper-trading.md#live-paper-and-backtest-side-by-side) |
| `edge_watch` | Says whether your trades, or a rule's, still go [as their backtest led to expect](../research/paper-trading.md#edge-watch-broken-or-just-unlucky) |
| `rule_shadow_save` | **Writes**: makes a rule of Claude's own in shadow, or changes it. Its signals are written down, never sent |
| `rule_shadow_remove` | **Writes**: deletes a rule of Claude's own, never a live one |
| `rule_set_reference` | **Writes**: says which backtest a rule of Claude's own is judged against |

The last three do nothing until you switch on **Claude's shadow rules**, in **Configuration**, **Claude (MCP)**.

## Backtests

| Tool | What it does |
| --- | --- |
| `backtest_options` | Lists the settings a backtest can change, each with its value today and its limits |
| `backtest_list` | Lists the backtests: what was asked, where each one is, its main figures |
| `backtest_result` | Reads a result: its verdict, its figures, whether its entries beat chance, its sweep, its comparisons |
| `backtest_trades` | Gives the trades of a backtest, the best or the worst first if asked |
| `backtest_days` | Gives the days of a backtest, and what kind of day each was |
| `backtest_signals` | Gives the signals of a backtest, and which of WATA's rules refused the others |
| `backtest_compare` | Sets two to four backtests side by side, day by day |
| `backtest_wait` | Waits until backtests are over |
| `turbo_model` | Says how far the [made-up turbos](../research/start-a-backtest.md#recorded-turbos-or-made-up-ones) can be trusted |
| `backtest_start` | **Writes**: starts a backtest, or a sweep |
| `backtest_derive` | **Writes**: starts one from another: with worse prices, with settings close to its own, on other bar sizes, without the day's limits |
| `backtest_remove` | **Writes**: stops or removes a backtest of Claude's own |
| `turbo_model_measure` | **Writes**: measures the recorded turbos anew, for the backtests on made-up ones |

## Days and portfolios

| Tool | What it does |
| --- | --- |
| `market_days` | Says [what kind of day](../research/market-days.md) each session was, and how each strategy did on it |
| `day_map` | Gives the strategies that did best and worst on a day or a kind of day, the notes kept, and what makes one fail again and again |
| `day_map_note` | **Writes**: keeps a note on a day: why it failed, or worked |
| `portfolio` | Reads a [portfolio](../research/portfolios.md), tries a combination, or looks for the strategy that completes another |
| `portfolio_save` | **Writes**: keeps a portfolio of Claude's own, or removes it. It trades nothing |

## Experiments

| Tool | What it does |
| --- | --- |
| `exp_get` | Reads the journal of [experiments](../research/experiments.md), and how the kept ones did on later days |
| `exp_new` | **Writes**: opens an experiment: an idea that the prices can prove wrong |
| `exp_trials` | **Writes**: counts the tries made outside WATA, so that luck is judged on all of them |
| `exp_conclude` | **Writes**: closes an experiment: kept, rejected or inconclusive |
| `lockbox_set` | **Writes**: adds days to the [lock box](../research/experiments.md#the-lock-box). Only you can take days out |

## Research tasks and memory

| Tool | What it does |
| --- | --- |
| `task_get` | Reads the [research tasks](../ai/memory-and-routines.md#give-it-a-task), and who works on each |
| `task_new` | **Writes**: makes a task that Claude works on |
| `task_take` | **Writes**: takes over a task from the AI agent |
| `task_note` | **Writes**: notes on a task what was tried, and what comes next |
| `task_done` | **Writes**: concludes a task of Claude's |
| `memory_list` | Lists what the AI agent, you and Claude kept in [memory](../ai/memory-and-routines.md#its-memory) |
| `memory_read` | Reads those entries whole |
| `memory_write` | **Writes**: keeps an entry, or changes one that you have not locked |

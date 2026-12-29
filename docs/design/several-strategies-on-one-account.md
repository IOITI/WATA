# One account traded by several strategies

A design, not built. It waits for a decision. It follows release v1.9.0, where a portfolio is read from runs made apart, each on an account of its own: this would first trade them together in a backtest, then for real.

## What a portfolio read from its runs cannot say

- **Sizes**: each run sized its orders on its own account. Half of a small account buys fewer whole turbos, sometimes none.
- **One trader**: WATA sends one order a second and handles one signal at a time. Two strategies that signal together wait for one another.
- **One day**: a loss limit, a target or a pause after losses reached by one strategy changes what the others may still do. The page's day limit leaves trades out, and cannot say which would have followed.

## A backtest with members

A run would hold several strategies, each with its signals, its settings of entry and of exit, and its share, over one account and one trader.

| Of each strategy | Of the whole account |
|---|---|
| its signals, or its script | the money, and what each share may use of it |
| its settings of entry, turbo choice included | the day's loss limit and target |
| its exits | the size held to the day's loss, the breakers, the account guard |
| its share | a cap on what is held in all |

It uses the rules as they are (`internal/rules`, `internal/turbo`): the simulator calls them once per strategy, with one account behind.

**Opposite ways**: when one is long and another signals short, the second would be refused unless told otherwise. Holding both pays two spreads to stand still, and "the newer closes the other" makes one strategy trade the other's exits. Holding both would stay a setting, to measure it.

**The runs made until now**: a run of one strategy would leave the same files, proven as for v1.8.0 on made-up runs compared one by one. The simulator changes, so the runs' fingerprint does, and that proof is what keeps them up to date.

## What trading it for real would need

It is a change of the live path about as large as the four releases before it.

- **Whose is it**: a signal, an order and a position would say which strategy they belong to. The tables that exist are never altered, so in tables beside them.
- **Several live rules on one index**: refused today when a rule is taken live, and again before the engine sends a signal.
- **The newest signal, by strategy**: the web server keeps the newest one of each index, whoever raised it. It would keep one of each strategy.
- **Closing only one's own**: an entry sells what is held the other way, and a close sells everything of the index. Both would look at the strategy's own positions.
- **What judges them**: Edge Watch, the guards, the live check and the paper days, strategy by strategy, then the whole.
- **The way back**: a server returned to the version before would see positions it cannot attribute. It should be done with nothing open.

## In which order

1. The backtest with members, alone. It says whether the portfolios read from their runs hold once the account is shared.
2. Several rules in shadow, on paper, on one made-up account.
3. The live path, if the first two still say yes.

## To be decided by the operator

1. When one strategy reaches the day's target, is the day over for all of them, or for itself alone?
2. Is a strategy's share its own for good, or may another use what it leaves idle?
3. How many turbos must a share buy at least to be worth trading, on an account of this size?

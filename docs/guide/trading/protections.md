# Pause and protections

How to stop WATA from buying, and what stops it by itself when a day or an account goes wrong.

<!-- pages: /config/day -->

A protection never sells: it refuses the next purchase. What is held keeps its [exits](exits.md), and a signal the other way
still closes it.

> [!WARNING]
> WATA is installed with wide limits: the whole account on each trade, and a day that may lose 25 % before it stops buying.
> Set your own before you let it trade.

## Pause new entries

1. On the **Dashboard**, choose **Pause new entries**, then confirm.
2. Every signal to buy is refused from then on. The page says since when.
3. To start again, choose **Resume entries** and slide.

The pause survives a restart and lasts until you end it. It does not touch what is held: to sell as well, choose **Close**
on the position.

## Limits of the day

They are in **Configuration**, under **Day targets and limits**. They count the trades of one day, which ends at midnight
UTC.

| Setting | WATA stops buying when | As installed |
| --- | --- | --- |
| **No entry above this day's result** | The day has won this much | 1.25 % |
| **No entry below this day's loss** | The day has lost this much | −25 % |
| **Trades a day at most** | This many positions were opened | 8 |
| **Pause after a loss** | A position just ended at a loss, whatever sold it, for this many minutes | 10 min |
| **Stop the day after losses in a row** | This many trades lost one after the other | Off (0) |
| **Stop the day this far under its best** | The day fell this many points from its best result | Off (0) |

They look at the trades already closed. A day at −24 % still lets a whole order through, whose stop can take the day to
−35 %. The next setting is there for that.

### Keep the day within its loss

**Size orders to the day's loss** makes each order small enough that, sold at its stop-loss, it leaves the day within
**No entry below this day's loss**. The first orders are whole, unless the loss you allow is smaller than what one stop-loss
costs. After a loss they shrink, and once not one turbo fits, nothing is bought.

An example with a limit of −25 % and a stop-loss at −15 %:

| The account today | Without the setting, the next stop leaves it at | With it, the next order uses | And its stop leaves it at |
| --- | --- | --- | --- |
| 0 % | −15 % | the whole account | −15 % |
| −15 % | −28 % | 69 % of the account | −24 % |

WATA counts a little more than the stop, two points unless you change **Allowance past the stop**, because a sale often ends
past its level. A turbo knocked out loses more than that, and takes the day past its limit all the same.

It is off when WATA is installed. When it makes the next order smaller, the dashboard says so under **Next entry**.

## Protect the account

These two watch what your whole account is worth at Saxo, cash and positions together, over days and weeks:

- **Pause entries under**: an amount in euros.
- **Pause entries this far under the account's highest**: a percentage, from the highest value since you last resumed
  entries.

Once one of them is met, WATA pauses new entries as you would do yourself, and tells you on Telegram.
**It never resumes by itself**: that is for you to do on the dashboard, once you have looked.

Resuming starts the highest value afresh. If the account is still under the amount in euros, the pause comes back at once:
lower the amount first, and restart the trader. A withdrawal reads as a fall, a deposit raises the highest.

Both are off when WATA is installed.

## Stop when a strategy no longer works

**Pause entries when Edge Watch says the live trades are broken** compares your real trades to the backtest you chose as
their reference. When they look like random purchases instead, it pauses new entries and tells you why. It needs twenty real
trades and a solid reference before it acts, and it judges nothing while the console is stopped or the setting **Backtests**
is off. See [Edge Watch](../research/paper-trading.md#edge-watch-broken-or-just-unlucky).

## What is watched without a setting

WATA also refuses to buy, whatever your settings, when:

- Saxo refuses to renew its login
- Saxo's prices are delayed: switch on [the prices in real time](../start/connect-saxo.md#prices-in-real-time)
- a position is already open the same way
- it cannot tell what is open, because the database does not answer

## Where to begin

For a first live week, with money you can afford to lose:

1. Lower **Share of the account used** to 25 % or less, under **Size and turbo**.
2. Bring **No entry below this day's loss** to what you accept to lose in a day, and switch on
   **Size orders to the day's loss**.
3. Set **Pause entries this far under the account's highest**, 20 % for example.
4. Save, then restart the services the page names, with the market closed and nothing held. Until then, WATA trades with the
   old values.

> [!NOTE]
> **No entry below this day's loss** counts each trade as if it had used the whole account, and
> **Size orders to the day's loss** counts what the account really lost. At a quarter of the account per trade, the first is
> reached four times sooner.

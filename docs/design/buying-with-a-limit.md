# The trader sending a limit order

A design, not built. It waits for a decision, and for measures only the operator can make. It follows release v1.8.0, where a backtest can buy with a limit and WATA cannot: how Saxo fills one there is a model.

## What it would do

The trader sizes an entry on the ask it reads, as today, and sends it with a limit counted from that ask. If Saxo cannot fill it in the time given, nothing is bought, or a market order follows. Off unless set.

## What Saxo takes, asked without an order

On the server, in market hours:

```bash
wataprices tradable --minutes 10
```

It asks which kinds of order Saxo takes on the turbos, and watches their tradable price beside the one WATA reads. It orders nothing. Run on 18 November 2026, it named no order "filled at once or not at all", and the tradable price moved as the other did, about every 30 seconds. To be run again on two turbos of each direction before anything is built.

## What follows from it

- **"At once or not at all" does not exist there.** WATA would place an order for the day, wait, then cancel it. That is two requests, at one a second for all its services, and a fill may cross the cancellation.
- **The trader reads the order until Saxo says how it ended**: filled, partly filled, cancelled. Nothing that happens after Saxo took the order may read as a failure of it: an outcome that is not known is a position to look for, as today, and never a reason to buy again.
- **What was held the other way is sold before**, as for any entry. A limit that is not filled leaves the account without a position. The signal page and Telegram say so.
- **A new signal ends the wait**: the trader has one order at work at most, and cancels it before it does anything else. So do the day's close, a release's window and a pause.
- **A restart or a takeover while it waits**: the order's id is written before the wait, in a table of its own. Whoever starts next cancels that order first, then looks for a position. The monitor already takes back a purchase that WATA lost.

## What only a real order says

The price a limit is filled at, the price the cash is checked against, what a partial fill looks like. To be tried on Saxo's simulation environment, each answer kept: a limit over the ask, one at the ask, one under it, each cancelled after 5 seconds.

What those trials measure would replace the backtests' model, and the note "a model" would go.

## A sale while Saxo takes nothing but limit orders

At times Saxo refuses market orders on a turbo and says that only limit orders are allowed. Today the sale is refused and tried again until it goes through. It could be sent as a limit well under the bid, once a refusal has said so: a floor a few percent lower, so that it is filled at whatever is bid. It may sell badly. Not selling may be worse.

This part stands on its own, and needs none of the rest.

## To be decided by the operator

1. Do the backtests make it worth it? The question to read first is what the entries it leaves out were worth.
2. Is a limit on a turbo filled in Saxo's simulation as it is on the real market? If nobody can say, a first real order would have to be a very small one, sent with you watching.
3. How far under the bid may a forced sale go?
4. An entry filled in part: keep it, or sell it at once?

# The position monitor selling in two parts

A design, not built. It waits for a decision, and for a check on Saxo's simulation environment that only the operator can run. It follows release v1.8.0, where a backtest can sell a position in two parts and WATA cannot.

## What it would do

Once a position has gained the first target, the monitor sells a share of its turbos, and moves the stop of the rest. The settings would be the backtests' own: the first target, the share sold then, and where the stop of the rest goes. Off unless set.

The exits keep their order at each look: whatever sells the whole position first, the first target only when nothing else does.

## The two sales

- **The first is an intent like any other** (`internal/monitor/intents.go`): decided on a quote, sent at once, tried again with growing waits, followed to its end. It differs by its amount.
- **It is written down before it leaves**, with that amount, in a table of its own (`position_part`): the table of what is to be sold has no amount, and a table that exists is never altered.
- **After a restart, or on the server that takes over**, the monitor looks for a sale at work at Saxo, as it does today, then compares what Saxo still holds with what was bought. Less than bought means that the first part is sold: it is never sent again.
- **Whatever must sell everything goes first**: a stop, a signal, the day's close or a release takes the place of a first sale that has not gone through.
- **Orders go one a second**, for all of WATA's services together. The rest is not judged until the first sale is answered.

## What is written down

`position_part`: the position, which part, its amount, its price, when, and why. The position's own row (`turbo_data_position`) is written once, when the rest is sold, with the result of the two parts weighted by their turbos: every page and every figure reads it as today. The day's result, the breakers, the count of losses and the cooldown move at that moment, as in the backtests.

## The stop kept at Saxo

With `position_management.protective_stop`, Saxo holds a stop for the whole position, cancelled before each sale. After the first part it would be placed again for what is left, at the new level. Between the two, a second or so, the position has none at Saxo.

## What could not be verified

1. Whether a position keeps its id on the stream after a partial sale, or is replaced by another.
2. Whether its amount changes in place, and how soon.
3. How the part that was sold appears among Saxo's closed positions, whose rows WATA reads to record a sale.
4. Whether a stop left for the whole amount blocks the first sale.

Each decides how the monitor recognises its own sale. A wrong guess would sell the rest twice, or take it for a new position.

## The check, on Saxo's simulation environment

To be run by the operator, never on the live account. With the stream's messages kept throughout:

1. Buy 4 turbos of one instrument. Keep the position as the stream and as the REST answer give it.
2. Sell 2. Keep every message until the amounts settle, then the open positions, the closed ones and the orders.
3. Start the monitor's reading again, as after a restart. Keep what Saxo lists.
4. Sell the other 2. Keep the same answers.
5. The same again with a stop at Saxo for the 4, left in place at step 2.

I would prepare the exact requests.

## To be decided by the operator

1. Do the backtests make it worth it? "With and without" says so trade by trade, and its best answer is one that holds on later days.
2. Does Saxo net a partial sale into the same position with your account's settings?
3. Two orders in place of one: what does your account pay on each?
4. Between two sales, do you accept a rest without a stop at Saxo for about a second?

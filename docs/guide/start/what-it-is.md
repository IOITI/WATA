# What WATA is, and its risks

An assistant that buys and sells Saxo's turbos by your rules, and what can go wrong when it does.

WATA, for *Warrants Automated Trading Assistant*, trades one product, on one account: the **turbos** of Saxo Bank, on an
index such as the Nasdaq 100. It receives signals, checks each one against the rules you set, buys the turbo that fits, and
watches it until it is sold. You follow it, and stop its purchases, from a console in your browser.

> [!CAUTION]
> **WATA can lose all the money of the account you connect.** It is a personal project, given as it is, without any
> warranty. Nobody but you answers for what it trades. Do not risk money that you are afraid to lose.

## What a turbo is

A turbo, or knock-out warrant, is a security that follows an index with leverage. A **long** gains when the index rises, a
**short** when it falls. It costs a small part of the index's price, so it moves far more in proportion: when the index
moves by 0.5 %, a turbo with a leverage of 20 moves by about 10 %.

Each turbo has a **barrier**. When the index touches it, the turbo is knocked out: it ends at once, and is worth nothing or
almost. You cannot lose more than you paid for it, but you can lose all of it within minutes.

## What WATA does for you

- **It takes signals**, from [rules of your own](../signals/signal-rules.md) that run a Pine script on live prices, or from
  TradingView's alerts.
- **It refuses the ones your rules forbid**: outside your hours, after too many trades or too large a loss in the day, and
  around US releases if you ask for it.
- **It chooses the turbo**, works out how many your money buys, and sends the order.
- **It sells** at your stop-loss, your take-profit, your target for the day, on a signal, and at the close of the day. See
  [Exits](../trading/exits.md).
- **It keeps everything**: each signal and what became of it, each order and Saxo's answer, each trade and why it ended.
- **It lets you try first**: [backtests](../research/start-a-backtest.md) on prices it recorded, and rules that trade
  [on paper](../research/paper-trading.md) only.

## What it does not do

- **It does not know what will make money.** It trades your strategy, good or bad, faster and more often than you would.
- **It does not spread your risk.** One position at a time takes the share of the account you allow. As installed, that is
  all of it in the morning, and never less than half.
- **It does not manage your other positions.** What you bought at Saxo yourself is left alone.
- **It keeps nothing overnight.** What is still open is sold at the close of the day.
- **It is made for the Nasdaq 100.** Another index, such as the DAX, can be added to **Indices traded**, in
  **Configuration**. But the hours, the holidays and the US releases are one set for all, and they are the Nasdaq's.

## How the money can be lost

- **Leverage.** A small move against you is a large loss, and several can follow one another in a day.
- **A level is not a guarantee.** WATA sells at the market price after a level is crossed. In a fast market, the price it
  gets can be far below your stop-loss.
- **No price, no sale.** Saxo can stop quoting a turbo for minutes, just when the market moves most.
- **WATA can stop.** The exits live in WATA, not at Saxo. While your server, its network or the position monitor is down, no
  stop-loss sells for you.
- **Saxo can ask you to sign in again**, or change its service. Nothing is bought or sold until you, or a new release, have
  answered that.
- **A setting can be wrong.** WATA refuses one that makes no sense, not one that is unwise: a size or an hour acts on real
  money as soon as it is saved and read.
- **WATA has faults** that nobody has found yet.

## Begin without risking much

Go through these in order, and stay on each one until nothing surprises you any more:

1. **Trade nothing.** Install WATA with its new entries paused, and get to know the console.
2. **Trade on paper.** Start the optional services, and put a
   [signal rule](../signals/signal-rules.md#before-the-first-rule) in shadow: WATA says each day what it would have traded,
   and no order leaves.
3. **Trade a little.** Use an account that holds only what you accept to lose, and a small **Share of the account used**.
   Set the losses at which WATA stops for the day.
4. **Trade more** only once your real trades look like what your backtests led you to expect.

WATA can also run on Saxo's simulation account. That is chosen
[before the first start](connect-saxo.md#the-simulation-account), and going from there to your real account means installing
WATA anew.

> [!IMPORTANT]
> WATA trades the first account that Saxo lists for your login, and no setting chooses another. If you have several, ask
> Saxo for a login that holds only the one WATA may lose.

## Who it is for

You should know what a turbo is and how you lose with one. You should also be at ease with a Linux server and its command
line: you install WATA, watch over it, and are the one it calls when something is wrong. Nothing asks you to read or write
its code, which is in Go, unless you want to change it.

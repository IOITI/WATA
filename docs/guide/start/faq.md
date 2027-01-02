# Frequent questions (FAQ)

Short answers to what people ask before they install WATA, and in their first weeks, each with the page that says more.

## Before you install

### Can WATA trade with another broker than Saxo?

No. Saxo Bank is where it finds the turbos, reads their prices and sends its orders, and no setting changes that. Capital.com
and Dukascopy only give it [prices of the index](../signals/recorded-prices.md).

### Can it trade something else than the Nasdaq 100?

Turbos only: no share, no future, no option. Another index, such as the DAX, can be added, but every index then shares one set
of hours, the US holidays and releases, and **one position**: a signal to buy on the DAX first sells the turbo held on the
Nasdaq. See [What it does not do](what-it-is.md#what-it-does-not-do).

### Do I have to write code?

Not WATA's. You do need to be at ease with the command line of a Linux server. Your strategy is a script in TradingView's
language, Pine: you can write it, [import it](../signals/indicators-and-charts.md#bring-in-a-script), take it from
[LuxAlgo's Library](../signals/luxalgo-library.md), or ask [the AI agent](../ai/the-ai-agent.md) or
[Claude](../ai/claude-mcp.md) for it.

### Do I need TradingView?

No. WATA runs Pine scripts itself, as [signal rules](../signals/signal-rules.md), on prices from Capital.com, where a demo
account is enough. TradingView's alerts are the other way, and take one of its paid plans. Each index listens to one of the
two, never to both.

### Does it run on a Raspberry Pi, an ARM server or Windows?

No. The server is an Ubuntu on an x86-64 processor, and its programs are made for nothing else. The computer that builds the
releases is a Mac or a Linux machine. [What you need](what-you-need.md#a-server) has the sizes.

### Is there an app for my phone?

The console is a web page, made for a phone as for a computer, and can stand on your home screen. A phone changes its
address all the time, so it goes [through a VPN](../operating/access.md#from-a-phone-or-an-address-that-changes) first. What
WATA buys and sells also reaches you [on Telegram](../operating/telegram.md).

### Can it trade several accounts?

No. One WATA trades one account, the first that Saxo lists for your login, and no setting chooses another. Give it a login that
holds only the account it may lose. [Several servers](../operating/several-servers.md) keep that same account traded when one
of them fails.

To try without money, choose [the simulation account](connect-saxo.md#the-simulation-account) before the first start: going
from one to the other later means installing WATA anew.

## Money and risk

### Does it make money?

WATA doesn't know. It trades your strategy, good or bad, and most ideas are worth nothing once they are tested.
[Your first strategy](first-strategy.md) shows one that looks good and isn't. This guide gives no result of a real account:
every figure in it is made up.

### How much money should I start with?

Only what you accept to lose, all of it. There is a floor too: an order buys one turbo less than it can pay for, so it needs
the price of two. With a quarter of the account on each trade, and half of that around the US opening, an €8 turbo takes
€128 at Saxo. Well above that floor, [Turbo and size](../trading/turbo-and-size.md) says how to risk less.

### How long before it can trade?

With alerts from TradingView, once it is installed, signed in to Saxo, and you have set your limits and resumed new entries. It
also needs Saxo's prices [in real time](connect-saxo.md#prices-in-real-time). With a rule of your own, count
[about six weeks](first-strategy.md#before-you-begin-what-takes-time) before it can pass WATA's checks. The recorder needs
days to record, and the rule needs days that no test has seen.

### Can I lose more than I put in?

A turbo never costs you more than you paid for it. But it can lose all of that within minutes, and as installed WATA puts up
to the whole account on one trade. [How the money can be lost](what-it-is.md#how-the-money-can-be-lost) goes through each
way.

### What about taxes?

WATA declares nothing and works out nothing. On the page **Positions**, under **Closed**, **Export CSV** saves WATA's trades for a
spreadsheet. For what you declare, rely on Saxo's own statements, not on WATA's figures.

## Day to day

### What happens if my server goes down?

Nothing sells for you: the stop-loss lives in WATA, not at Saxo. Sell from Saxo's own site or app, then look at
[When something goes wrong](../operating/when-something-goes-wrong.md#if-a-position-is-open). Two things make it less
likely to hurt: an [outside watcher](what-you-need.md#accounts-you-may-add) that warns you, and
[a second server](../operating/several-servers.md) that takes over. Your own computer and its connection play no part.

### Does it keep anything overnight?

It means not to. It sells what it bought [before the market closes](../trading/exits.md#nothing-is-kept-overnight), at 21:55 in
Paris as installed, and earlier on the days when the US market closes early. But a sale can fail: Saxo gives no price, refuses
the order or wants you to sign in again, or WATA is stopped. The turbo then stays open until you sell it or WATA can.

### Can I trade by hand on the same account?

Yes, on another turbo than the one WATA holds. It neither lists nor sells what you bought, not even at the close of the day, but
your purchase takes cash that its next order would have used. Leave the turbo that WATA holds to WATA: its sale names a turbo
and a number, not a position, so Saxo cannot tell yours from its own.

You can also [send WATA a signal](../trading/from-signal-to-order.md#send-a-signal-yourself). It then sells what it holds the
other way, and buys with its usual share of the account: you choose the direction, not the turbo nor the amount.

### What data leaves my server, and for whom?

Nothing comes to the people who make WATA. What leaves goes to the services you connect:

| To | What |
| --- | --- |
| Saxo | Your orders |
| Telegram | Each purchase and sale, the alerts, and every evening the day's result with your account's balance |
| Anthropic | Your trades, your account's value, your settings and your scripts, if you switch on [the AI agent](../ai/the-ai-agent.md#what-it-sees) or [Claude](../ai/claude-mcp.md#what-it-can-do). Both are off as installed |
| A storage of your own | The database, encrypted, if you have set up [copies off the server](../operating/backups-and-disk.md#send-them-off-the-server) |

Capital.com, Dukascopy and LuxAlgo are only asked for their prices and their scripts, if you use them.

### Where do I ask a question, or report a bug?

Look at [When something goes wrong](../operating/when-something-goes-wrong.md) first. Then open an issue on
[WATA's GitHub page](https://github.com/IOITI/wata/issues). It is public: no password, no token, and no figure of your
account. A fault that could let somebody in goes in private, as the repository's
[security page](https://github.com/IOITI/wata/security/policy) says. WATA is a personal project: nobody promises an answer.

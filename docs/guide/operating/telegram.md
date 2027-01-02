# Telegram

What WATA tells you on Telegram, what it leaves out, and the questions its bot answers.

<!-- pages: /config/report -->

WATA writes to you through a bot of your own. [Make it](../start/what-you-need.md#a-telegram-bot), then enter its token and
the chat's id in **Configuration**, **Credentials**, under **Telegram bot**. **Send a test message** tries it at once. The
services that write to you take it when they next start: the card names them, with the button that restarts them.

## What it tells you

| About | When |
| --- | --- |
| **A purchase** | Each one: the turbo, its price, how many, and how long it took from the signal. One that failed is said too, with the reason |
| **A sale** | Each one, as [below](#read-the-message-of-a-sale) |
| **A sale that fails** | At once, then after 5, 10 and 15 minutes, then less often until it goes through. WATA tries again much more often than it says |
| **Saxo's login** | When Saxo refuses to renew it, when it has lapsed, then every half hour, and once you have signed in |
| **A live rule** | When its script fails, or when one of its signals could not be sent |
| **A pause** | When the account guard or the edge guard stops new entries |
| **What you cannot see** | The trader no longer reaches the web server, Saxo's stream is silent while a position is open, a recorder writes nothing for five minutes while the market is open |
| **The day** | Its report, at 22:00. It comes right away too, once the day's closed trades reach **No entry above this day's result** |
| **Each morning, at 9:00** | Only if something runs out: the disk, or a calendar that soon ends |
| **The server** | What a release replaced, what still waits, what a cleanup gave back, which server leads when you have several |
| **The console** | Each sign-in, and each action on trading, the configuration, the credentials or the server, with the address it came from |
| **Your research** | [Edge Watch](../research/paper-trading.md) turns to **Worth watching** or **Broken**, or back. A nightly run or an answer of the AI agent, if you ask for it |

Hours are those of WATA's time zone, Paris as installed. The message of a purchase always gives Paris's.

### Read the message of a sale

```
--- CLOSED POSITION ---
Instrument: Turbo Long NASDAQ 100
Open: 8.4 → Close: 8.54
Amount: 118 | P/L: 16.52
Perf: 1.67% | Max during trade: 1.79%
Reason: Performance (Daily profit target (1.7%) potentially met (1.79%))
Today realized: 1.67%
```

118 turbos were bought at €8.40 and sold at €8.54: 1.67 % more, €16.52 in all. Two lines deserve a word:

- **Reason** is what decided the sale, with the figures of that moment. Here the turbo was worth 1.79 % more than its price,
  which met the day's target. Saxo bought it back a little lower, hence "potentially". A sale that a signal asked for reads
  `Explicit Close`, then `(All)`, `(long)` or `(short)`: what was to be sold.
- **Today realized** is what the day's closed trades make together, this one included.

## What it does not tell you

- **A signal that was refused**, unless WATA sold the other side for it. A day can have many. **Signals received**, in the
  console, shows each with its reason.
- **That a service is down.** A service that is down writes nothing. The console's top bar shows it, and an
  [outside watcher](../start/what-you-need.md#accounts-you-may-add) tells you when it matters most: the position monitor no
  longer hears Saxo, or the whole server is gone.
- **That no signal comes.** Unless you ask: in **Configuration**, **Signals**, give **Say when no signal came for** a number
  of minutes. It speaks in trading hours only, but the minutes run through nights and weekends. With 1200, you are told at
  13:00 that nothing came since 17:00 the day before, and each Monday as trading opens.

## Ask the bot

In **Configuration**, **Reporting**, switch **Answer the bot's commands** on, then restart the **Telegram** service. In its
chat, you can now write:

| You write | It answers |
| --- | --- |
| `/status` | Whether the services are at work, whether entries are paused, until when Saxo's login holds, what is open, the day's result, the next US release |
| `/positions` | Each open position: when it was bought and at what price, what it is worth now, its best and its worst |
| `/day` | Today's trades one by one, and how many positions were opened of those allowed |
| `/signals` | The last five signals, and what became of each |
| `/help` | This list |

**It only reads.** Nothing you write there buys, sells, pauses or changes anything, and no one but your chat gets an answer.
To act from your phone, [open the console on it](access.md#from-a-phone-or-an-address-that-changes).

It takes six questions a minute at most, and leaves out those it finds older than two minutes when it starts again.

## The daily report

It comes every evening, and when you ask for it in **System**, with **Send the daily report now**. It sums up the day, the
weeks and the months before it: [Your real trades](../research/your-trades.md) explains its figures, which are those of the
**Report** page.

Its last lines say when your account would reach 100,000 €, 500,000 € and more, if it went on as on average so far. Choose
other amounts in **Configuration**, **Reporting**, under **Milestones**. Don't plan anything on them: a few good weeks make
any date look near.

## When no message comes

| What you see | What to do |
| --- | --- |
| No message at all | **Send a test message**, on the bot's card in **Credentials**. If it arrives, restart the **Telegram** service |
| The test message is refused | The console shows Telegram's answer. `Unauthorized` or `Not Found`: the token is wrong. `chat not found`: the id is wrong, or you have not written to the bot yet |
| Messages come late, several at once | The **Telegram** service was stopped, or Telegram could not be reached, and they waited. Those that still wait when RabbitMQ or the server starts again are lost |
| The bot does not answer | **Answer the bot's commands** is off, or the service was not restarted since. If its log says that another program reads the bot's updates, give WATA a bot of its own |
| "Saxo serves WATA's session at …" each time the trader starts | It is how Saxo serves an app that did not ask for [prices in real time](../start/connect-saxo.md#prices-in-real-time) |

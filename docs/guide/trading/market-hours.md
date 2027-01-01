# Market hours and calendar

When WATA buys, when it sells everything, and the days it stays out of the market.

<!-- pages: /market-calendar, /config/hours -->

WATA is made for days that begin and end with nothing held. You choose the hours when it may buy, and the time at which it
sells what is left. Holidays and the days of US releases come with it.

## The hours of a day

| Setting | As installed | What happens |
| --- | --- | --- |
| **Trading starts at** | 8 h | From this hour, WATA may buy |
| **Last minutes from (hour)** and **(minute)** | 21:54 | It stops buying: a position would barely be held |
| **Close of the day** | 21:55 | It sells everything that is open |
| **Trading ends at** | 22 h | The end of the day, from which early closes are counted |

They are in **Configuration**, under **Market hours and calendar**. Keep them in this order: with the last minutes after the
close of the day, a position could be bought and sold at once.

### Whose clock?

The hours are read in Paris, unless you say otherwise: **Trading timezone** is the clock of WATA's hours and of its pages.
Only the day that its limits count does not follow it: that one ends at midnight UTC.

The United States and Europe change their clocks on different Sundays. For two or three weeks in March and one in the
autumn, New York is five hours from Paris instead of six, and the US session begins an hour earlier than you are used to. To
follow the session rather than the clock on your wall, set **Market's timezone** to `America/New_York`, and write the hours
of this page in New York's time.

> [!NOTE]
> **Periods of the day**, which change the [size of your orders](turbo-and-size.md#size-by-the-hour-or-by-confidence), stay
> on the trading timezone.

## Weekends and holidays

WATA knows the days when the US stock market is closed, and those when it closes early. The list ships with it, and a
release brings the next years. On a holiday, it buys nothing all day.

On an early close, the end of the day moves with the market. With the hours above, on the day after Thanksgiving, when New
York closes at 13:00 (19:00 in Paris):

- WATA stops buying at 18:54, six minutes before, as it does on other days
- it sells everything at 18:55

At the weekend, Saxo does not quote its turbos: nothing can be bought. WATA has no rule of its own for it, so the
dashboard's **Next entry** still reads **Open** during the trading hours.

### Add a day of your own

Under **Market closed on**, add the days you want to stay out, written as day/month/year. Leave out the US holidays, which
WATA has already.

## Stay out of US releases

An interest rate or an inflation figure can move the index by a percent within seconds, just when Saxo may stop quoting a
turbo. WATA can stop buying around them. It is off when WATA is installed:

1. In **Configuration**, under **Market hours and calendar**, switch on **No entry around US releases**.
2. Under **Releases**, choose which ones count. Four are chosen for you.
3. Change the minutes if you like, then save and restart the services named.

| Release | What it is | No purchase, unless you change it |
| --- | --- | --- |
| **FOMC** | The Federal Reserve's decision on its interest rate | From 5 minutes before to 45 after |
| **CPI** | Consumer prices | From 5 minutes before to 15 after |
| **NFP** | The monthly jobs report | From 5 minutes before to 15 after |
| **PCE** | The prices the Federal Reserve follows | From 5 minutes before to 15 after |
| PPI, RETAIL, GDP, JOLTS | Producer prices, retail sales, growth, job openings | Only if you choose them |

It stops purchases alone. To sell what you hold as well, see [Sell before a US release](exits.md#sell-before-a-us-release).

## See the days ahead

**Market calendar**, in the menu under Trading, shows the year: each day on which WATA buys nothing, or less, in the colour
of what stops it. Below, each day says what WATA will do, and at what time.

Until the rule is on, releases block nothing and are not shown. **US releases not applied** shows them all the same, greyed,
to see what the rule would change.

The dashboard names the next day off under **Next entry**.

## When it doesn't work

- **"Outside trading hours" while the market is open.** Look at **Market's timezone**: the hours are read on that clock.
- **Telegram says that a calendar ends soon.** Install a newer release: it brings the next dates. If there is none, add them
  to the file that the message names, then build and install WATA again. Past the last day of the market's calendar, WATA
  knows no holiday, and buys on them if Saxo quotes. Past the last of the US releases, it buys through them, the rule on or
  not.
- **Nothing was sold at the close of the day.** The scheduler sends the close, and the position monitor sells what is left a
  minute later. If neither ran, sell at Saxo, then look at **System**.

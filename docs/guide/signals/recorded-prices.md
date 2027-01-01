# Recorded prices

Where charts, signal rules and backtests take their prices, how to record them, and how to see what is missing.

<!-- pages: /data/providers, /data/assets, /config/recorder, /config/capital -->

To trade, WATA reads the price Saxo sends at that very moment, and needs nothing recorded. What it records serves the rest:
the charts, the signal rules and the backtests. Three **providers** give these prices:

| Provider | What it gives | What needs it |
| --- | --- | --- |
| **Saxo Bank** | The turbos the trader could buy, and their index | Backtests and paper trading, at the prices the turbos really had |
| **Capital.com** | The Nasdaq 100, live | Signal rules, their backtests, and charts that move |
| **Dukascopy** | Past months of the Nasdaq 100, downloaded | Backtests over days that WATA did not record |

Everything is kept as bars of ten seconds, with the price to sell at (bid) and the price to buy at (ask). Saxo's index alone
has a single price.

> [!IMPORTANT]
> What Saxo and Capital.com send is recorded as it comes, or lost: WATA cannot fetch it afterwards. Start both on the day
> you install WATA, even if your first backtest is months away.

## Record Saxo's turbos

Every five minutes, the price recorder asks Saxo which turbos the trader could choose among. It follows each of them until
the day ends, 150 at most at a time.

1. Under **Providers**, choose **Add provider**, then **Set up** beside **Saxo Bank**. The switch **Record Saxo's prices**
   is already on: choose **Review the changes**, then **Slide to save**.
2. On the server, add `recorder` to `COMPOSE_PROFILES`, in `/app/wata/.env`, then run `watastart`.

Saxo does not give every account a price of the index itself. Once the next trading day has begun, look for it in the
**Assets View**. If it is not there, ask Saxo on the server:

```bash
wataprices probe --keywords "US Tech 100"
```

It lists the instruments found, says which ones your account gets a price for, and ends with the one to record. Enter it in
the recorder's settings, under **Instruments recorded besides the turbos**, then restart the recorder.

A trading day takes about 35 MB of disk. In the same window, **Keep** says for how many months; at 0, every day stays.
[The disk](../operating/backups-and-disk.md#the-disk) says how long yours will do.

## Record Capital.com

1. At Capital.com, under **Settings › API integrations**, make a key and choose its password. Two-factor authentication must
   be on. A demo account is enough: its prices are the same.
2. In **Configuration**, under **Credentials**, fill in **Capital.com login**: the key, the account's email, the key's
   password.
3. Under **Providers**, choose **Add provider**, then **Set up** beside **Capital.com**. The switch
   **Record Capital.com's prices** is already on. If the key is a real account's, choose **Live** under **Account**. Then
   **Review the changes**, and **Slide to save**.
4. On the server, add `capital` to `COMPOSE_PROFILES`, then run `watastart`.

Its page then shows **The stream now**: how many quotes came in the last minute, and how late they are.

> [!NOTE]
> Capital.com makes no key that can only read. WATA asks it for prices and nothing else: any other request is refused before
> it leaves your server. With a demo account, no money is behind the key.

## Download the past

Dukascopy publishes the history of many markets, years of it. WATA downloads the Nasdaq 100's. The first time, under
**Providers**, choose **Add provider**, then **Set up** beside **Dukascopy**. There is no service to start and no login.

- **A period, once**: choose the days, 92 at most, then **Fetch these days**.
- **From now on**: switch **Keep the prices up to date** on, and choose **How far back**. WATA then fetches the missing days
  by itself, the newest first, while the market is closed.

The **US 500** (the S&P 500) and the **Germany 40** (the DAX) can be downloaded too: add them on Dukascopy's page, under
**Edit configuration**, then **Instruments**. Only the Nasdaq 100 is kept up to date by itself.

Its server refuses many requests. A month takes hours, and often several downloads of the same period: run it again until no
day is missing. A day takes about 5 MB.

These are another broker's prices of the index, and there is no turbo in them: a backtest on them
[works out what turbos would have cost](../research/start-a-backtest.md#recorded-turbos-or-made-up-ones). That is enough to
discard an idea, not to know what it would earn.

## Look at what is there

**Assets View** lists every asset kept. The buttons at the top narrow it to what was recorded lately. A click on a row shows
its last day, and its name opens its page:

| Tab | What it holds |
| --- | --- |
| **Chart** | Its bars, with the signals and your trades on them |
| **Statistics** | The change, the range and the spread of each day |
| **Data quality** | How much of each day was recorded |
| **Trades** | The positions WATA took on it |
| **Details** | What it is, and how it is recorded |

### Bars of time, or of range

A bar of time lasts ten seconds, a minute, an hour. A **range bar** ends when the price has moved by a set amount, however
long that took: there are many in a fast hour, few in a quiet one.

Its size is counted in ticks, and written **R**. A tick is not the same everywhere:

| Where | One tick | A bar of 6 points |
| --- | --- | --- |
| Capital.com's Nasdaq 100, in a signal rule, a backtest or **Charts** | 0.1 | 60R |
| The same, on its own page under **Assets View** | 0.01 | 600R |
| Dukascopy's Nasdaq 100 | 0.001 | 6000R |

TradingView has ticks of its own too. Compare the points, never the R. Even then, the bars differ a little: WATA makes its
range bars from its ten-second prices.

## When prices are missing

In the **Assets View**, a mark beside one of Saxo's assets says what happened to it today. For another day, open the asset:
**Recording gaps**, under its chart, gives the hours.

| What it says | What it means |
| --- | --- |
| **Recorder not running** | The service was stopped. Those prices are lost |
| **No quote arriving** | The service was listening, and nothing came |
| **No quote for this instrument** | Saxo left this turbo without a price, and gave the others theirs. WATA could not have sold it then |
| **No more quote for this instrument** | Saxo gave it no price for the rest of the day |
| **Its quote frozen** | Nothing new for two minutes or more: the last price was written again |

Telegram tells you when a recorder has written nothing for five minutes while the market is open, and again when it resumes.
**Say silence after**, in **Configuration**, changes the delay. The recorder sends this message itself: if its service is
stopped, Telegram says nothing, and **System** shows it.

If a provider says that it is switched on and not recording:

1. Check that its name is in `COMPOSE_PROFILES`, then run `watastart`, which creates the service if it is missing.
2. If you have just changed its settings or its login, restart it from **System**: it reads them when it starts, and
   `watastart` leaves a running service as it is.
3. Read its log, under **Logs**.

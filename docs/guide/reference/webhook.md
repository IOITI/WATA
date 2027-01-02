# The webhook

How TradingView's alerts reach WATA: the address, the message, and what to look at when nothing comes.

A webhook is an address that TradingView calls when one of your alerts fires. WATA reads the message, and treats it as
[any other signal](../trading/from-signal-to-order.md). You don't need it if your signals come from
[your own rules](../signals/signal-rules.md).

## Set up an alert

1. In **Configuration**, under **Signals**, look at **Where each index's signals come from**. Your index must be set to
   `tradingview`, as it is when WATA is installed.
2. Under **Credentials**, find **TradingView webhook token**. If there is none yet, choose **Make it here**, then restart
   the web server.
3. Choose **Show the address**, and copy it.
4. In TradingView, make an alert on your script, *once per bar close*. Give it that address as its webhook, and this
   message:

   ```json
   {
     "action": "long",
     "indice": "us100",
     "signal_timestamp": "{{time}}",
     "alert_timestamp": "{{timenow}}"
   }
   ```

5. Make one alert for each thing your script asks for: one for `long`, one for `short`, one for `close-position`.

TradingView fills in the two moments by itself as it sends. The address is the same for all your alerts.

> [!TIP]
> Try it with nothing held: an alert that asks for `close-position`, on a condition that is already true. **Signals
> received** shows it on arrival, and the journal says **Nothing to do**. Then delete that alert: each time it fires, it
> sells all you hold.

## The message

| Field | What it holds |
| --- | --- |
| `action` | What to do, from the list below |
| `indice` | The index, by its name in **Indices traded**: `us100` |
| `signal_timestamp` | The moment the signal is about. Of two signals on an index, WATA keeps the later one |
| `alert_timestamp` | The moment the alert left. The signal's age counts from there |
| `confidence` | If you wish: a number from 0 to 2, which can [change the size](../trading/turbo-and-size.md#size-by-the-hour-or-by-confidence), or refuse the entry |

Moments are in UTC, to the second: `2027-01-05T14:30:00Z`. Any other field is left aside.

| Action | What WATA does |
| --- | --- |
| `long`, `short` | Sells what is held the other way, then buys, if [nothing refuses it](../trading/from-signal-to-order.md#what-refuses-an-entry) |
| `close-long`, `close-short` | Sells what is held that way, whatever the index |
| `close-position` | Sells everything, whatever the index |
| `daily_stats` | Sends the [daily report](../operating/telegram.md#the-daily-report) now |

You don't need a close beside an entry: the entry already sells the other side, and often does
[even when it is refused](../trading/exits.md#when-a-signal-closes-a-position). If one bar raises a `close-position` and an
entry, the entry wins, since both carry the moment of that bar.

## Keep the address to yourself

TradingView sends everybody's alerts from the same servers. What says that a signal is yours is the token, at the end of the
address: with it, a stranger could send WATA signals from an alert of their own. Keep it out of screenshots, and out of the
scripts you publish.

If someone saw it, [change it](../operating/security.md#the-two-tokens-wata-makes-itself). It opens nothing else of WATA:
neither the console, nor your account.

## When it doesn't work

Look at **Signals received** first. If the signal is there, under **Latest signal per indice**, the webhook did its work: the
journal, below, says what the trader made of it.

If it isn't, open **Logs**, choose the web server, and look at the moment of the alert:

| What the log says | What to do |
| --- | --- |
| `No token provided` | The address was copied without its end |
| `Token verification failed` | The address is an old one: copy it again. If you have just made the token, restart the web server |
| `Invalid data received` | The end of the line says what is wrong: a field that is missing, or an action misspelt |
| `that index takes the TA engine's signals` | Set the index to `tradingview`, or switch the alert off. **Signals received** counts them too |
| `Ignoring older signal` | A later signal on this index came first. TradingView dates a signal by the start of its bar: of two scripts on one index, the one with long bars loses. Write `{{timenow}}` in both moments, and see below |
| `ahead of the server's clock` | The signal is dated more than five minutes ahead: `signal_timestamp` is written by hand, or the server's clock is wrong |
| Nothing at that moment | The call did not arrive, or its message could not be read at all |

> [!WARNING]
> With `{{timenow}}` in both moments, a close sent a second after an entry is the later signal, and sells what was just
> bought. Then let no `close-position` alert fire on the bar of an entry.

When the log says nothing, check in this order:

- In TradingView, that the alert is still active and did fire, that your plan sends webhooks, and that your account asks for
  a second factor at sign-in: without it, TradingView sends none.
- The message: one quote or one comma too many, and it is not JSON any more.
- The address: TradingView calls ports 80 and 443 only, so leave `HTTPS_PORT` at 443.
- The server: its name must lead to it, and both ports must be open. [Install and start](../start/install.md) says how.
- TradingView's own servers: WATA lets in the four addresses that it publishes, and no other. If they have changed since,
  [report it](https://github.com/IOITI/wata/issues).

# Configurations, and a run applied to WATA

Follow a strategy day after day, and give WATA the settings of a run you believe.

<!-- pages: /backtests/configurations -->

A **configuration** is a strategy with its settings, whatever the days it was tried on. WATA makes them for you: every run
of the same script, inputs, bars and settings goes to the same configuration. The account at the start counts too, so the
same strategy with 1,000 € and with 5,000 € makes two.

The page **Backtests** opens on them. Each line shows the newest finished run, its verdict and its figures. Open one to see
its runs, its name, and the other configurations of the same strategy, with what differs.

## Make it again each evening

A strategy chosen on past days has yet to prove itself on the days after. Let WATA add them one by one:

1. Open the configuration, or a run of it.
2. Under **Each evening**, choose **Switch on**. On a run's page, it is **Make it again each evening…** in the menu.
3. Tick **Make it again after each trading day**, and choose its first day under **From**.
4. Tick **Tell me on Telegram once each nightly run ends** if you want the figures to come to you.
5. **Save**.

Once the market is closed, WATA asks for the newest run again with the same settings, its days stretched to the one just
over. What you change in WATA afterwards does not reach it. It waits for the runs you asked for yourself. The window is 365
days at most; past that, its first day moves on.

**What each evening found** keeps the result of every night. A strategy that fades shows there first.

> [!NOTE]
> The nightly run of the day before is removed once the new one is done. WATA keeps it if something rests on it: a
> favourite, a reference, a run that was stressed or checked, or one the AI agent gave its verdict on. The runs you asked
> for yourself are never removed this way, except one made with **Bring it up to date**.

**Bring it up to date** asks for the missing days at once, without switching anything on.

## Apply a run to WATA

When a run with other settings than yours has convinced you, you need not copy them by hand.

1. On the run's page, choose **Apply to WATA**. WATA says whether the run can be believed, then lists what differs between
   the run and its own configuration of today.
2. Keep ticked what you want. All of them are at first.
3. **Review the changes** shows each key of the configuration, before and after.
4. **Slide to save**. The previous configuration is kept as a backup.
5. Restart the services it names, from the card that follows. Each of them reads the new settings as it starts.

Each difference says where it comes from:

| What it says | What it means |
| --- | --- |
| **Changed by this run** | You changed it in the form, and the run was made with it |
| **WATA’s then, changed since** | The run took your live setting, and you have changed WATA since. Untick it if you want to keep what you have |
| **Different, but not applied from here** | The reason is beside it: change it on the **Configuration** page if you still want it |
| **Only a backtest has these** | The account at the start, the time and the price of an order: WATA has no such setting |

> [!WARNING]
> This changes how WATA trades your money. A service that restarts for any reason, a crash included, takes what was saved.
> Apply a run with the market closed, and only once [it can be believed](read-a-result.md#can-it-be-believed).

**The settings are applied, never the strategy.** To let the script itself trade, choose **Make a shadow rule** in the run's
menu and follow [Signal rules](../signals/signal-rules.md).

WATA offers this on any finished run, even one that fails its checks. Look for the lines that take a protection away, such
as the window around US releases: they are ticked like the others.

Two kinds of runs have no such button: a sweep, whose best combination must first be made a run of its own, and a day on
paper. A run with one of the [two rules that WATA does not have](sweeps-and-robustness.md#with-and-without-a-rule) keeps the
button, and WATA warns you that it will not trade as the run did.

## Go back

On the page **Configuration**, **Previous versions** keeps the twenty last ones. Open the one from just before you applied
the run: it shows what restoring it would change. Restore it, then restart the same services.

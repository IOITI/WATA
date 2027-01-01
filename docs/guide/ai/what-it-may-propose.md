# What it may propose

Which changes the AI agent can prepare for you, what each one becomes once you apply it, and what it can never do.

The agent changes no setting, no rule and no line of your scripts' code by itself. When it finds something worth changing,
it leaves a **proposal** under its answer: a card that shows the change, its reasons, and two ways out. You apply it, or you
choose **Dismiss**.

## What it can prepare

| What it proposes | The button | Once applied |
|---|---|---|
| A new version of a script of yours | **Save as version 4** | Your script has a new version. The rules that run it keep the version they have |
| A new script | **Create the script** | The script is yours. Nothing runs it until you ask |
| A change to a rule that is not live | **Change the rule** | Its week in shadow starts again |
| A new signal rule | **Create the rule (in shadow)** | WATA writes down its signals, and never trades them |
| A change of settings | **Preview and save** | Saved as if you had made the change in **Configuration** |
| A portfolio | **Keep the portfolio** | It joins your [portfolios](../research/portfolios.md), which trade nothing |
| An action on live trading | The action itself | See [below](#actions-on-live-trading) |

Of the settings, it may only propose those a backtest can try: what makes an entry, the day's limits, the exits, the choice
of the turbo, the size. It can't propose an access, a password, or a higher budget for itself.

## Before you apply a proposal

1. Read what differs. For a script, **Show the change** sets both versions side by side.
2. Open the backtests it rests on. For settings and for a new rule, the card lists them. WATA checks that they are finished,
   not that they tried these very values. For a script or a change to a rule, look for them in its reasons, and ask for a
   backtest if there is none. Do they pass [the checks](../research/read-a-result.md#can-it-be-believed)? On how many
   trades?
3. For settings, **Preview and save** opens the same window as a save of yours: each value before and after, what to watch
   for, and the services to restart. Slide to save.
4. Restart the services it names. Until then, WATA trades with the settings of before.

> [!WARNING]
> New settings trade your money from the next start of these services, even if it is a crash that restarts them. Save only
> what you are ready to trade with, and change one thing at a time, or you won't know what made the difference.

## Actions on live trading

The agent may also propose to act at once: pause new entries or resume them, close a position, restart services, take a
signal rule live or out of live.

The button opens the same window as the page where you would do it yourself, with the same warnings and the same checks.
Your click is what acts, and the audit trail says that the agent proposed it. After 30 minutes, the card no longer offers
the action, because the market has moved on. It leads you to the page instead.

To be offered none of these, switch off **Action proposals** in **Configuration**, **AI agent**.

## Have it read your own change first

The agent can also look at a change of yours before you save it:

- **A setting**: in the window of **Save the configuration**, choose **Ask the AI agent first**. It tests what a backtest
  can test against your settings of today.
- **A signal rule**: the same button stands in the rule's window. It tests the change against the rule as it runs.
- **A script**: **Ask about this draft**, in its menu **Actions**, while you have unsaved changes. If it proposes a correction,
  **Put in the editor, unsaved** places it there for you to read.

Asking saves nothing, and your change stays where it is.

## What it never does

- It doesn't buy, sell, or send a signal.
- It doesn't change a live rule, and no rule goes live without your confirmation.
- It doesn't change the code of your scripts, nor delete what you made. It works on scripts and backtests of its own, marked
  **Claude**. It may fill in a script's family and its **How it works** by itself: its earlier versions are kept, and you
  can put one back.
- It doesn't open your server: it only has the tools WATA gives it.

## When it doesn't work

| What you see | What to do |
|---|---|
| "Ask the agent to make its change on the version saved since." | You saved the script after the agent read it. Ask again in the same conversation |
| "The configuration was saved by someone else since this preview" | Close the window, then choose **Preview and save** again |
| "Configuration editing is switched off" | **Editing the configuration** is off. It is set on the server only, in `config.json` |
| "Operator actions are disabled in the configuration" | **Operator actions** is off. It is set on the server only, too |

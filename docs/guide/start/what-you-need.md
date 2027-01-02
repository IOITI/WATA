# What you need

The server, the accounts and the budget to plan before you install WATA.

Three things are required: a server of yours, an account at Saxo, and a Telegram account. The rest depends on where your
signals come from, and on what you want to add.

## A server

- **Ubuntu**, on an x86-64 processor (not ARM), with access as `root` over SSH. A small virtual server is enough.
- **8 GB of memory.** WATA takes little more than 1 GB while it only trades, and the rest serves the backtests. With less,
  lower the limits of the console and of the database in `deploy/docker-compose.yml` before you build a release.
- **50 GB of disk** or more. The recorded prices grow by a little under 1 GB a month, and the copies of the database come on
  top.
- **Always on**, and somewhere reliable: nothing sells for you while it is down.

You also need **a domain name**, with two names under it that lead to the server: one that receives the signals, another for
the console. The certificates are free and renewed by themselves.

## An account at Saxo

1. **Open an account** at Saxo Bank, and take the knowledge test it asks for before you may trade turbos.
2. **Put money on it.** Only what you accept to lose: WATA trades the first account that Saxo lists for your login.
3. **Create a developer account** on [Saxo's developer portal](https://www.developer.saxo), with which WATA's app is made.
   [Connect Saxo](connect-saxo.md) goes on from there.

## A Telegram bot

WATA tells you there what it buys and sells, which purchases failed, and when Saxo asks you to sign in. A signal that your
rules refuse is not said there: the console's page **Signals received** shows them all.

1. In Telegram, write to **@BotFather**: `/newbot`, a name, then a username that ends in `bot`. It answers with the bot's
   token.
2. Start a chat with your bot, or add it to a group, and send it a message.
3. Open `https://api.telegram.org/bot<token>/getUpdates` in a browser, with your token in place of `<token>`. The number
   after `"chat":{"id":` is the chat's id, negative for a group.

Keep the token and the id: you enter both in the console, under **Credentials**.

## Something that raises signals

WATA trades the signals it is given. Choose one of these for each index:

| Where they come from | What it takes |
| --- | --- |
| **Your own signal rules** | A Pine script, and an account at Capital.com for the live prices of the index. A demo account gives the same prices |
| **TradingView's alerts** | A plan of TradingView that can send webhooks, which the free one can't, with two-factor sign-in switched on there |

For Capital.com, switch on two-factor authentication, then make a key under **Settings**, **API integrations**. It asks for
a password of the key's own, which is not the account's, and shows the key once.

## On your computer

A Mac or a Linux machine, to build each release and send it: Git, Go in the version that `go.mod` names, Node.js in the
version of `admin_ui/.nvmrc`, Ansible and `zip`. The server compiles nothing.

## Accounts you may add

| Account | What it gives |
| --- | --- |
| An outside watcher, such as [healthchecks.io](https://healthchecks.io) | An alert when the position monitor or the whole server is down, which WATA itself could not send. WATA calls it every minute: have it warn you after two or three without a call |
| Claude's API, on [Anthropic's platform](https://platform.claude.com) | The console's [AI agent](../ai/the-ai-agent.md). You pay for what it uses, within a budget you set |
| Claude Code or Claude Desktop | [Claude](../ai/claude-mcp.md) reads WATA's research and runs backtests for you |
| LuxAlgo, for free | The source of its indicators, to use as scripts of yours |
| A storage bucket (S3) | Copies of the database [outside your server](../operating/backups-and-disk.md#send-them-off-the-server), and the vote between [two servers](../operating/several-servers.md) |

## What it costs

WATA is free. What surrounds it is not:

- **The server**: a few euros to a few tens of euros a month, by its size and its provider.
- **The domain name**: some ten to twenty euros a year.
- **TradingView**, if your signals come from it: a paid plan.
- **Claude's API**, if you use the AI agent: by use.
- **Each trade**: the spread, which is the difference between the price a turbo is bought at and the one it is sold at. Look
  at your Saxo account's own price list for the rest.

> [!TIP]
> The spread is the cost to watch. At 1 % of the price and five trades a day, a strategy has to win about 5 % a day before
> it earns anything.

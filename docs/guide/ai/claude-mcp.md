# Claude through MCP

Let Claude Code or Claude Desktop, on your own computer, research strategies on your server with the prices it recorded.

<!-- pages: /config/claude -->

WATA can open a door to Claude: an **MCP** endpoint, the standard way to give Claude tools. Claude then works from your
computer, with your Claude subscription, on what your server recorded: it writes Pine scripts, runs them, asks for backtests
and reads their results.

It is the same work as the [AI agent](the-ai-agent.md)'s. Which one to use?

| | The AI agent | Claude through MCP |
|---|---|---|
| Where you ask | In the console | In Claude Code or Claude Desktop |
| What you pay | Anthropic's API, by use | Your Claude subscription |
| When it works | Any time, page closed | While your computer is on |
| What it can propose | Changes to apply with a click | It tells you, and you make the change |
| Large data | Stays on the server | Comes to your computer as files |

## What it can do

Claude reads the recorded prices, your trades, your signals, your backtests and this documentation. It writes its own
scripts, runs its own backtests, keeps the journal of [experiments](../research/experiments.md), and adds to the agent's
[memory](memory-and-routines.md#its-memory). [Claude's tools](../reference/claude-tools.md) has a line on each thing it can
ask of WATA.

It can't trade, change a setting, take a rule live, or touch a live rule or one of yours. It never receives a password, a
key or a token. But it does see **your trades, your account's value, your settings and the code of your scripts**, which go
to Anthropic with your conversation.

It may also add days to the [lock box](../research/experiments.md#the-lock-box), which keeps them out of its backtests. Only
you can take days out.

## Open the door

1. In the console, open **Configuration**, **Claude (MCP)**, switch on **Claude's endpoint (MCP)**, save, and restart the
   admin.
2. Open **System**. Under **Claude**, choose **Make a token**. Give it the name of the computer, such as `laptop`, and how
   long it lasts: 90 days unless you say otherwise, a year at most.
3. Copy the token before you close the window. It is shown once.

The door is at the address of your console, followed by `/mcp`. If you reach the console through
[a VPN](../operating/access.md#from-a-phone-or-an-address-that-changes), Claude needs the same VPN.

> [!CAUTION]
> Whoever holds the token can read your trades. Keep it as you would a password: never in a shared folder, a repository or a
> chat. Make one token for each computer, so that you can revoke one alone.

## Connect Claude Code

Replace the address by your console's, and the token by yours:

```bash
claude mcp add --transport http --scope user wata https://console.example.com/mcp --header "Authorization: Bearer YOUR_TOKEN"
```

In Claude Code, `/mcp` then shows `wata` as connected. Ask it: "Read WATA's status, then tell me what was recorded."

Claude asks before it uses a tool for the first time. To let it work alone, allow all of them in `~/.claude/settings.json`:

```json
{ "permissions": { "allow": ["mcp__wata"] } }
```

### On a Mac, keep the token in the Keychain

The command above writes the token in a file of Claude Code's, and in your terminal's history. To avoid both:

1. Put the token in the Keychain. The command asks for it, so that it is not in your history:

   ```bash
   security add-generic-password -a "$USER" -s wata-mcp -w
   ```

2. Write this script in `~/.claude/wata-mcp-headers.sh`, then run `chmod 700` on it:

   ```sh
   #!/bin/sh
   token=$(security find-generic-password -a "$USER" -s wata-mcp -w) || exit 1
   printf '{"Authorization": "Bearer %s"}\n' "$token"
   ```

3. Give the script to Claude Code in place of the token:

   ```bash
   claude mcp add-json --scope user wata '{"type":"http","url":"https://console.example.com/mcp","headersHelper":"'"$HOME"'/.claude/wata-mcp-headers.sh"}'
   ```

## Connect Claude Desktop

Claude Desktop reaches WATA through a small program, `mcp-remote`, which needs Node.js on your computer. In Claude Desktop's
settings, open the developer part and edit its configuration, `claude_desktop_config.json`:

```json
{
  "mcpServers": {
    "wata": {
      "command": "npx",
      "args": ["mcp-remote", "https://console.example.com/mcp", "--header", "Authorization:${WATA_AUTH}"],
      "env": { "WATA_AUTH": "Bearer YOUR_TOKEN" }
    }
  }
}
```

Quit Claude Desktop and open it again: `wata` is among its tools.

### The backtest optimizer

WATA comes with a skill for Claude Desktop, which teaches it to take one of your backtests and work on it until it reaches
your goal, or to say honestly that it can't. It tries one idea at a time within your budget, checks each against the same
[tests](../research/read-a-result.md#can-it-be-believed) as WATA's pages, and applies nothing.

It is in WATA's repository, in `skills/`. The file `README.md` there says how to make its zip and add it to Claude.

## Share the work with the agent

With the AI agent switched on, Claude can take over a [research task](memory-and-routines.md#give-it-a-task) from it, or
make one of its own. It shows with the agent's tasks, with Claude's notes and backtests, and spends none of its dollars. To
give it back to the agent, choose **Let the AI agent go on** on the task's page, and say how much it may spend.

Claude may also keep signal rules of its own in shadow, if you switch on **Claude's shadow rules**. WATA writes down their
signals, and never sends them.

## Keep an eye on it

**System**, **Claude** shows whether the door is open, its tokens, what Claude used of its limits, and its last calls.

- **Pause Claude** refuses every call until you resume. It acts at once.
- **Revoke** ends one token, within seconds. What Claude made stays.

Your own backtests go before Claude's in the queue: only the one already running is finished first. Its limits are in
**Configuration**, **Claude (MCP)**. As installed: 60 backtests a day, counted in UTC, 3 waiting, 20 minutes of scripts an
hour, 100 scripts kept. The AI agent's backtests and scripts count in the same limits.

## When it doesn't work

| What you see | What to do |
|---|---|
| Claude can't reach `wata` | Is the VPN on? Does the console open in a browser on the same computer? |
| "A valid token is needed" | The token is wrong, expired or revoked: make another one |
| "Too many refused tokens from this address" | Correct the token, then wait 15 minutes |
| "The operator has switched the MCP endpoint off" | Claude is paused: **Resume**, in **System**, **Claude** |
| A tool is missing after an update of WATA | Reconnect `wata` from `/mcp` in Claude Code, or quit Claude Desktop and open it again |

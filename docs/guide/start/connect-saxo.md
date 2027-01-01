# Connect Saxo

Make Saxo's app, give it to WATA, sign in, and know what to do the day Saxo asks you to sign in again.

<!-- pages: /config/saxo -->

WATA never sees your password at Saxo. You make an **app** at Saxo, which stands for WATA, then sign in on Saxo's own page
and allow that app to trade for you. WATA renews that login by itself afterwards.

## 1. Make the app at Saxo

On [Saxo's developer portal](https://www.developer.saxo), sign in, then open the management of your applications. Create one
for the **live** account, or for the **simulation** account if WATA is to trade there.

| Field | What to write |
| --- | --- |
| Name | What you like, *WATA* for example |
| Redirect URLs | The console's address, then `/api/saxo/callback`: `https://admin.example.com/api/saxo/callback` |
| Grant type | **Code** |
| Access control | Tick the box that allows the app to trade |

Once it is made, copy its **app object**: the portal has a button for it. It holds the App Key and the App Secret.

> [!IMPORTANT]
> The redirect address must be written the same way at Saxo and in `SAXO_REDIRECT_URL`, in the server's `.env` file. Saxo
> refuses the login otherwise. The console shows the one it uses while a sign-in is needed, in **System**, under
> **Saxo connection**.

## 2. Give the app to WATA

1. In the console, open **Configuration**, then **Credentials**.
2. On the card **Saxo live app**, choose **Set**. The simulation account has a card of its own.
3. Paste the app object. Its key and its secret fill the fields below by themselves, and you are told when something in it
   would not work. You can also type them.
4. Choose **Seal and save**. They are encrypted for the four services that sign in to Saxo: neither this page nor the
   console can show them again.

Those services read them as they start, so they have to start again: the card names them, with the button that restarts
them. During a first installation, follow [Install and start](install.md#7-connect-saxo-with-new-entries-paused) instead.

## 3. Sign in

1. In **System**, under **Saxo connection**, choose **Open Saxo's login**. The link serves once, within ten minutes.
2. Sign in on Saxo's page, with its second factor, and accept what it asks.
3. Saxo sends your browser back to the console, which hands the login to WATA's services. Within seconds, the panel reads
   **Authorised**, and Telegram says so.

If your browser ends anywhere else, even on an error page, the login is in its address bar. Copy that whole address, paste
it under **Redirect address or code**, and choose **Hand the code over**. Do it at once: Saxo accepts it for a few minutes
only.

## When Saxo asks you to sign in again

The services renew the login by themselves, one at a time, as long as they run. It ends when they have all been stopped for
longer than it lasts, or when Saxo refuses to renew it. The panel says until when it lasts, under **Refresh token expires**.

> [!WARNING]
> Until you have signed in, nothing can be bought **or sold**. If a position is open, sell it on Saxo's own site or app.

You are told in three places: Telegram says it once, then every half hour, the console's top bar reads **Saxo: authorise**,
and **System** asks for it. Open the top bar's line: it leads to the panel. Sign in again as in step 3.

Without the console, a command on the server does the same. It prints the link to open, then asks for the address where Saxo
sent your browser:

```bash
watasaxoauth
```

## Prices in real time

Saxo serves its prices at two levels. An app that does not ask for the full level can be given delayed ones, and WATA buys
no turbo on a price that Saxo says is delayed.

**Real-time prices**, in **Configuration** under **Saxo session and streaming**, makes WATA ask for that level and ask again
whenever it is lost. It is off when WATA is installed.

> [!NOTE]
> A single session of an account can hold the full level: the last one that asked. While WATA holds it, SaxoTraderGO loses
> it and may sign you out. When SaxoTraderGO takes it back, WATA says so on Telegram and asks for it again.

## The simulation account

Saxo's simulation account trades with money that does not exist. WATA trades it once `config.json` says so, on the server:

```json
"saxo_auth": {"env": "simulation"}
```

Choose it before WATA's first start. Later, the positions of the two accounts would be mixed in one database, and WATA would
take those of the other for closed. To go from one to the other, install WATA anew.

## When it doesn't work

| What you see | What to do |
| --- | --- |
| Saxo refuses before you can sign in | The redirect address is not among the app's own. Add it in the portal, as the panel writes it |
| *This login's link is unknown, used or older than ten minutes* | Choose **Open Saxo's login** again: each link serves once |
| *Its grant type is…* | Make an app whose grant type is **Code** |
| **Not in PostgreSQL yet** | No service that signs in to Saxo has started since the installation. Run `watastatus` on the server |
| Signed in, but still **Authorisation required** | The panel shows Saxo's last answer. After a change of the app's secret, restart the services, then sign in again |
| Nothing is bought, and the reason speaks of delayed prices | Switch on **Real-time prices**, above |

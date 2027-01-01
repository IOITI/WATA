# Access to the console

Choose who can open the console, reach it from your phone, and get back in when it refuses you.

<!-- pages: /config/admin -->

Whoever opens the console can sell your positions and change every limit. Three things stand in the way:

1. **The list of addresses.** Only the addresses you name reach it. Every other one is answered `Forbidden`.
2. **Your password**, 12 characters or more.
3. **A one-time code** from an authenticator app, if you switch it on. Do.

## Which way suits you

| You open it from | Do this |
| --- | --- |
| A place whose address on the internet never changes | [Add that address to the list](#let-an-address-in) |
| A phone, a hotel, or a home whose address changes | [Put your devices on a VPN](#from-a-phone-or-an-address-that-changes) that ends on the server |

The console usually has a domain name of its own. Without a second name, it can
[share the signals' one](#without-a-domain-of-its-own).

## Let an address in

In `/app/wata/.env`, on the server, write your addresses after `ADMIN_ALLOWED_IPS`, separated by commas. A single address
ends with `/32`:

```
ADMIN_ALLOWED_IPS=203.0.113.10/32,198.51.100.7/32
```

List yours alone. TradingView never opens the console: its alerts go to the other name. With
[several servers](several-servers.md), do it on each.

The list is read when the console's container is made, so have it made again:

```bash
docker stop admin1 && docker rm admin1 && watastart
```

Only the console stops, for a minute at most. Everything that trades goes on, and nothing of yours is lost: your scripts,
your runs and your password are kept outside the container. You sign in again, and a backtest under way stops.

## From a phone, or an address that changes

A list cannot follow a phone. Give your devices a private network that ends on the server, a **VPN**, and let in that
network instead of an address. [WireGuard](https://www.wireguard.com/) does it, for free, on a phone as on a computer.

### 1. Make the network, once

On the server, as `root`:

```bash
apt-get install -y wireguard-tools qrencode
umask 077 && cd /etc/wireguard
wg genkey | tee server.key | wg pubkey > server.pub
cat > wg0.conf <<EOF
[Interface]
Address = 10.77.0.1/24
ListenPort = 51820
PrivateKey = $(cat server.key)
EOF
ufw allow 51820/udp
systemctl enable --now wg-quick@wg0
```

If your provider has a firewall of its own in front of the server, open UDP port 51820 there too.

### 2. Add a device

Install the WireGuard app on it. Then, on the server, change two things in what follows before you run it: the server's IPv4
address in place of `203.0.113.5`, and its IPv6 address in place of `2001:db8::5`. For each further device, put another
number in place of `10.77.0.2`, such as `10.77.0.3`, and another name in place of `phone`.

```bash
umask 077 && cd /etc/wireguard
wg genkey | tee phone.key | wg pubkey > phone.pub
cat >> wg0.conf <<EOF

[Peer]
# phone
PublicKey = $(cat phone.pub)
AllowedIPs = 10.77.0.2/32
EOF
cat > phone.conf <<EOF
[Interface]
PrivateKey = $(cat phone.key)
Address = 10.77.0.2/32

[Peer]
PublicKey = $(cat server.pub)
Endpoint = [2001:db8::5]:51820
AllowedIPs = 203.0.113.5/32
PersistentKeepalive = 25
EOF
wg syncconf wg0 <(wg-quick strip wg0)
qrencode -t ansiutf8 < phone.conf
```

Read the code it draws with the app of the phone. For a computer, copy what `phone.conf` holds into its app. Then remove
both files, which hold the device's key:

```bash
rm /etc/wireguard/phone.key /etc/wireguard/phone.conf
```

The tunnel itself goes over IPv6, so the server and the network your device is on both need it. Where there is none, connect
your computer through your phone.

### 3. Let the network in

```
ADMIN_ALLOWED_IPS=10.77.0.0/24
```

Have the console's container made again, as [above](#let-an-address-in).

### 4. Check it

- With the tunnel on, the console opens, and the **Audit trail** shows your sign-in from an address in `10.77.0`.
- With the tunnel off, it answers `Forbidden`, or nothing.

The tunnel can stay on. It carries what your device sends to this server, and nothing else of what you do.

> [!NOTE]
> The app shows a tunnel as active even when the server does not answer. `wg show`, on the server, tells the truth: a device
> that got through has a *latest handshake*.

> [!TIP]
> SSH to the server goes through the tunnel too. If WireGuard ever stops there, switch the tunnel off on your computer to
> get in.

### Take a device off

Lost, sold or stolen: on the server, remove its `[Peer]` lines from `/etc/wireguard/wg0.conf`, then:

```bash
wg syncconf wg0 <(wg-quick strip wg0)
```

## Put it on your phone's home screen

With the tunnel on, open the console in the phone's browser and choose *Add to Home Screen* in its menu. It then opens like
an app, without the browser around it.

![The console on a phone: the dashboard, the menu that opens from the bar at the foot of the screen, and a signal's page.](../pictures/phones.webp)

## Without a domain of its own

The console can share the name that receives the signals, on another port. In `/app/wata/.env`, write these three lines,
with that name in the first:

```
ADMIN_DOMAIN=api.example.com
ADMIN_ENTRYPOINT=adminsecure
ADMIN_PORT=0.0.0.0:8443
```

The console is then at `https://api.example.com:8443/`, behind the same list, and `SAXO_REDIRECT_URL` becomes
`https://api.example.com:8443/api/saxo/callback`. Add that address first to those of your app, in Saxo's portal. All three
lines are needed: with the name alone, the console is not served at all, since the signals keep it.

Check first that no other program of the server uses that port: `ss -lnt | grep 8443` may print WATA's own line, on
`127.0.0.1:8443`, and no other. Then run `watastop` and `watastart`, with no position open.

## Your password and your code

Both are set on the server. Each of these commands signs out whoever is signed in.

| Command | What it does |
| --- | --- |
| `wataadminpasswd` | Asks for a new password, twice |
| `wataadmintotp` | Asks for a code at each sign-in from now on, and shows the key to type in your authenticator app. Run again, it makes another key, and the one before no longer serves |
| `wataadmintotp --disable` | No longer asks for a code |

You are signed out after an hour without use, and after 12 hours in any case. A page left open on your screen counts as use.
Both are in **Configuration**, under **Admin interface**: **Signed out after idle** and **Signed out after at most**.

Telegram says each sign-in, with the address it came from.

## When it refuses you

| What you see | What to do |
| --- | --- |
| `Forbidden` | Your address is not in the list, often because it changed. [Let the new one in](#let-an-address-in), or switch the tunnel on |
| Nothing, or a page that never loads | The tunnel is off, or does not get through: `wg show` on the server says so. Or the server is down |
| `404 page not found`, `Bad Gateway` | [The console does not run](when-something-goes-wrong.md#the-console-does-not-open) |
| *No admin password is set* | Run `wataadminpasswd` on the server |
| *Invalid password or code* | It never says which of the two. A code lasts 30 seconds: check that your phone's clock is right |
| *Too many failed attempts* | Five failures lock your address for 15 minutes. Wait, or run `docker restart admin1` on the server |
| You forgot the password | `wataadminpasswd` sets another |
| You lost the phone that gives the codes | `wataadmintotp --disable`, sign in, then `wataadmintotp` for the new phone |

With a position open and no way in, you can still sell it on Saxo's own site or app:
[WATA notices](../trading/positions-and-orders.md#trades-made-outside-wata).

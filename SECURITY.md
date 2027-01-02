# Security

WATA holds the login of an account at Saxo, and can buy and sell with it. If you find a way to get past what protects it,
say so in private, before anyone else knows.

## Report a fault

On the repository's page, open the tab **Security**, then choose
[**Report a vulnerability**](https://github.com/IOITI/wata/security/advisories/new). Only the maintainer reads what you write
there. Do not open an issue: issues are public.

Say:

- what somebody could do with it, and what they need first (nothing, an address that is let in, a password, a container)
- how to see it, step by step, on an installation of your own
- the version, which stands beside the logo in the console's menu
- what would correct it, if you know

Leave out every password, token and key, yours included, and every figure of a real account. Never try anything on an
installation that is not yours.

## What counts

- Signing in, or sending a signal or an order, without being allowed to
- Reading a credential, somebody's trades, or the files of the server
- Getting out of what confines a part of WATA: a Pine script out of its runner, a container onto its host, Claude's endpoint or
  the AI agent into what trades

A strategy that loses money, or a level sold below its price, is no security fault:
[what WATA is, and its risks](docs/guide/start/what-it-is.md) says what can go wrong without one. A fault of a library counts
when WATA can be reached through it.

## What to expect

WATA is a personal project, looked after by one person. There is no promise on delays and no reward. Only
[the latest release](https://github.com/IOITI/wata/releases/latest) is corrected: what is found is corrected in the next one,
and its [changelog](CHANGELOG.md) says what it was.

## Your own server

[Security and credentials](docs/guide/operating/security.md) says what protects an installation, where each password and key is
kept, and what to do [if something was seen or stolen](docs/guide/operating/security.md#if-something-was-seen-or-stolen).

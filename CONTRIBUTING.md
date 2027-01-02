# Contributing

Questions, faults and changes are welcome. WATA is a personal project, looked after by one person: an answer can take time, and
a change can be refused because nobody would look after it.

> [!IMPORTANT]
> This repository is public. Put no password, token or key in it, and **no price, trade, account or setting of a real
> installation**: not in an issue, a test, a document or a commit. Make them up.

## Where to go

| You have | Do this |
| --- | --- |
| A question | Look at the [frequent questions](docs/guide/start/faq.md) and the [guide](docs/guide/README.md), then [open an issue](https://github.com/IOITI/wata/issues/new/choose) |
| Something that does not work | Look at [When something goes wrong](docs/guide/operating/when-something-goes-wrong.md), then open an issue |
| A way past what protects WATA | Report it in private: [`SECURITY.md`](SECURITY.md) |
| A mistake in the guide | Open an issue, or correct the page: `docs/guide/` is plain Markdown |
| An idea, or a large change | Open an issue before you write it, and say what it is for |
| A small correction | Open a pull request |

## Before you write code

- [`AGENTS.md`](AGENTS.md) says how the repository is laid out, what holds whatever the work, and what each kind of change
  brings with it. It is written for a person as for an AI.
- [`docs/notes/`](docs/notes) holds why things are as they are, a note a topic. Read the one of what you change first.
- New work on the services is in Go, in `cmd/` and `internal/`. Nothing is added to `src/`, the Python of before.
- The console is in `admin_ui/`. [Its README](admin_ui/README.md) opens it over a made-up WATA on your computer, with no
  account and no server.

## Before you open a pull request

Run what your change touches. Every check runs again on GitHub.

```bash
go vet ./... && go test -race ./...            # the services, in the version of go.mod
pytest tests/                                  # the files of a deploy, the workflows and the issue forms
cd admin_ui && npm ci && npm run lint && npm run typecheck && npm test && npm run build
```

- A fault corrected comes with a test that fails without the correction.
- What a user sees or types changes with its page of the guide, in the same pull request.
- Say what changes for who uses WATA, and why. One subject for each pull request.

What you contribute is under the [MIT licence](LICENSE), as the rest is.

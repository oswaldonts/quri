# Quri

Personal income and expense manager. Everything is organised by month: you register what you earn
and what you spend in each currency, set budgets, exchange money between currencies, move it
between accounts, and close the month so what is left over rolls into the next one as an extra
income.

The interface is in Spanish.

## Features

- **Incomes and expenses per month and currency**, planned or confirmed, with recurring expenses.
- **Categories and budgets**, with per-category totals and monthly trends.
- **Currency exchanges** with a monthly rate per pair (it carries over until you change it) and an
  "extra de cambio" income for what a better rate gave you.
- **Accounts** (cash, bank) with balances and transfers between them.
- **Close month / reopen**: the leftover becomes an "Extra" income of the next month.
- **Backups**: export the whole database as a single file and restore it anywhere.
- **Desktop app** (Wails) that runs the same code without a login, next to a **web** deployment.

## Stack

- Go REST API: [chi](https://github.com/go-chi/chi) + [huma](https://huma.rocks) (OpenAPI), hexagonal
  layout (`internal/core`, `internal/adapter`).
- SQLite with [sqlc](https://sqlc.dev) and [goose](https://github.com/pressly/goose) migrations.
- Svelte 5 + Vite + TypeScript SPA in `web/`, embedded in the Go binary. Styled with the Runner
  design system.
- Desktop app in `cmd/desktop` ([Wails](https://wails.io), its own Go module).

## Development

Everything runs in containers, so you only need Docker and `make`.

```sh
make run        # API on http://127.0.0.1:8081 (login password "dev")
make web-dev    # frontend with hot reload on http://127.0.0.1:5173
make check      # go vet + tests + frontend type-check + gofmt
make help       # every target
```

The frontend's API types are generated from the OpenAPI spec (`make web-types`, with the API
running) and the Go queries from `internal/adapter/sqlite/queries` (`make sqlc`).
`docs/api-examples.sh` has a `curl` example for every endpoint.

## Configuration

| Variable | Meaning |
| --- | --- |
| `PORT` | Port to listen on (default `8080`). |
| `DATABASE_PATH` | SQLite file (default `data/income.db`). |
| `AUTH_PASSWORD_HASH`, `AUTH_SESSION_SECRET` | Credentials for a deployed instance. Both are required. Generate the hash with `printf '%s' 'password' \| go run ./cmd/hashpw`. |
| `AUTH_LOCAL_CREDENTIALS=1` | Instead of the two above: keep the credentials in a local file and set the password from the UI on first run. |

There is no insecure default: the server refuses to start without one of the two credential setups.

## Desktop app

```sh
make desktop    # Linux build into bin/quri (needs libwebkit2gtk-4.1 on the host)
```

The macOS app is built by the `desktop` GitHub Actions workflow (run it manually or push a `v*`
tag) and is not signed: open it with right-click > Open, or run
`xattr -dr com.apple.quarantine Quri.app`. In the desktop app your data lives only on your machine,
so use Settings > Copia de seguridad to keep copies elsewhere.

## Deployment

`make deploy` checks, builds an image tagged with the current commit and deploys it to Nomad
(`deploy/nomad`). `make plan` shows what would change first.

## AI assistance

Parts of this project were written with the help of an AI assistant (Claude Code). All of it was
reviewed and is maintained by the author.

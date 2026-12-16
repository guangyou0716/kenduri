# kenduri

[![CI](https://github.com/guangyou0716/kenduri/actions/workflows/ci.yml/badge.svg)](https://github.com/guangyou0716/kenduri/actions/workflows/ci.yml)

RSVP and guest-flow planner for Malaysian **kenduri kahwin** (weddings) and **open houses**. Big kenduri invite
hundreds of households over WhatsApp and split the day into sessions so the hall and the caterer are not
swamped at lunch. kenduri gives each household a pax limit, lets it pick a session, and **never lets a session
go over its capacity**, even when many guests reply at the same moment. The host sees live headcounts per
session and per side (pihak lelaki / perempuan) for the caterer.

No payments, no cash gifts, no tracking. All names in the demo data are made up.

![Host dashboard with sessions, places left, attendance by side and households that have not replied](docs/dashboard.png)

## Status (honest)

Early MVP, increment 1 of 4. Working now:

- Domain rules (`internal/rsvp`): sessions with capacity, households with a pax limit and side, reply checks
  (deadline in Malaysia time, pax range, session belongs to the event, places left), headcount summary,
  unambiguous random invite codes (no 0/O/1/I/L).
- SQLite store (`internal/store`, pure-Go `modernc.org/sqlite`, schema versioned with `user_version`):
  a reply is checked and saved in **one transaction** on a single connection, so concurrent replies cannot
  overbook. A test fires 60 replies at once at a 25-place session and checks exactly 12 households get in.
- Read-only host dashboard (server-rendered `html/template`, strict CSP, no inline scripts or styles).

Not built yet (planned): guest RSVP page `/i/{code}` with HTMX, host sign-in and household editing, CSV
import/export for the caterer, door check-in, EN/BM/中文, Playwright e2e. **The dashboard has no sign-in yet**,
so the server listens on `127.0.0.1` only by default. Do not expose it to the internet yet.

There is no live demo: kenduri needs a server and a database, and it is not hosted anywhere.

## Run it

Needs Go (version in `go.mod`). No C compiler needed.

```sh
go run ./cmd/kenduri -seed          # http://127.0.0.1:8080, data in ./kenduri.db
go run ./cmd/kenduri -db other.db   # another database file
```

`-seed` loads a made-up wedding (dates relative to today) only if the database is empty.

## Develop

```sh
gofmt -l .                     # must print nothing
go vet ./...
go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...
go test -race ./...
```

CI runs all of the above, checks `go mod tidy`, builds a static binary and smoke-tests it.

## Stack

Go standard library (`net/http` routing, `html/template`, `embed`, `log/slog`), SQLite via
`modernc.org/sqlite`. HTMX will be added (vendored, no CDN) with the guest page.

## Licence

MIT

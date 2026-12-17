# kenduri

[![CI](https://github.com/guangyou0716/kenduri/actions/workflows/ci.yml/badge.svg)](https://github.com/guangyou0716/kenduri/actions/workflows/ci.yml)

RSVP and guest-flow planner for Malaysian **kenduri kahwin** (weddings) and **open houses**. Big kenduri invite
hundreds of households over WhatsApp and split the day into sessions so the hall and the caterer are not
swamped at lunch. kenduri gives each household a pax limit, lets it pick a session, and **never lets a session
go over its capacity**, even when many guests reply at the same moment. The host sees live headcounts per
session and per side (pihak lelaki / perempuan) for the caterer.

No payments, no cash gifts, no tracking. All names in the demo data are made up.

![Host dashboard: headcount with people arrived at the door, sessions with places left, attendance by side and households that have not replied](docs/dashboard.png)

| Guest RSVP page (phone) | After replying |
| :---: | :---: |
| ![Guest page: attend yes/no, sessions with places left, number of people, note](docs/guest-mobile.png) | ![Thank-you notice and the current reply, which can still be changed](docs/guest-saved-mobile.png) |

## Status (honest)

A working MVP for **one event per database** with **one host password**: guest RSVP with session capacity,
the host's guest list and CSV import, door check-in, dietary summary, tables with seat counts, a live dashboard,
all in English, Bahasa Melayu and 中文. Not built: several events or host accounts, reminders, a hosted demo.
Working now:

- Domain rules (`internal/rsvp`): sessions with capacity, households with a pax limit and side, reply checks
  (deadline in Malaysia time, pax range, session belongs to the event, places left), headcount summary,
  unambiguous random invite codes (no 0/O/1/I/L).
- SQLite store (`internal/store`, pure-Go `modernc.org/sqlite`, schema versioned with `user_version`):
  a reply is checked and saved in **one transaction** on a single connection, so concurrent replies cannot
  overbook. A test fires 60 replies at once at a 25-place session and checks exactly 12 households get in.
- Read-only host dashboard (server-rendered `html/template`, strict CSP, no inline scripts or styles): people
  attending, replies, people arrived at the door, places booked and left per session, attending by side, and the
  households that have not replied.
- Guest RSVP page `/i/{code}` (no login, works without JavaScript): yes/no, session with places left (full
  sessions disabled; a household's own booking counts as available to it), number of people up to the
  invitation's limit, optional dietary needs, a note. Guests can change their answer until the deadline; after it the form is replaced by
  a closed notice and late posts are refused. Errors keep what was typed (HTTP 422); success redirects (303) so a
  refresh does not resubmit. A guest page never shows other households' names. Unknown codes get a plain 404.
- `-links BASE_URL` prints each household's guest link for the host to send by WhatsApp.
- Host sign-in for the dashboard (one host password from `KENDURI_HOST_PASSWORD`, at least 12 characters;
  the server refuses to start without it). The session cookie is signed with HMAC-SHA256 using a key that only
  lives in memory, is `HttpOnly` and `SameSite=Lax`, and lasts 12 hours. Sign-out needs a CSRF token and replaces
  the key, so every host session ends (restarting the server does the same). Form posts that a browser marks as
  cross-site are refused. After 5 wrong passwords in a minute, sign-in waits a minute. Guests never need it.
- Guest list for the host (`/households`): every invitation with its side, limit, reply status and note, counts of
  coming / not coming / not replied, an "Add an invitation" form (name, side, up to 30 people; needs the CSRF token),
  a **Share on WhatsApp** link per household that opens WhatsApp with the invitation text and its guest link, and a
  **CSV download** for the caterer (UTF-8 with BOM so Excel shows it right; cells that start with `= + - @` are
  prefixed with `'` so a spreadsheet does not run them as formulas).
- Edit or remove an invitation (`/households/{id}/edit`). Editing keeps the invite code, so links already sent still
  work. The limit cannot go below the number of people in a "coming" reply (checked in the same transaction as the
  update). Removing needs a tick box, deletes the reply too, frees its places and makes the guest link a 404.
- Import invitations from a spreadsheet (`/households/import`): upload a CSV (UTF-8, columns `household`, `side`,
  `invited_pax`; the guest list download is accepted as is), check a preview that marks every row **Ready** or
  **Skipped** with the reason (missing name, unknown side, people not 1-30, a name starting with `= + - @`, a name
  already on the guest list or repeated in the file), then confirm. Nothing is saved before the confirm; the confirm
  checks the rows again and stores them in one transaction (all or none), each with a new invite code. Limits: 64 KB
  and 500 households per file. Needs sign-in and the CSRF token like every host form.
- Door check-in for the host on the day (`/checkin`, made for a phone at the hall entrance): search a household
  by any part of its name, its table label or the start of its invite code (4+ characters, dashes optional), type how many people
  arrived (pre-filled with their reply) and press **Check in**; **Undo** clears it. The count is set, not added, so a
  double tap does not count twice. Up to the invitation's limit is accepted; more people than they replied is allowed
  but flagged ("1 more than replied"); households that said no or never replied can still be checked in and are
  counted on a "No booking" line. A running total shows arrived vs expected people overall and per session. The
  household is read, the limit checked and the count saved in one transaction; editing an invitation cannot lower
  its limit below the people already checked in, and removing it removes its check-in. Codes are not printed on
  the door page. Host-only with the CSRF token, like every host form.
- With JavaScript on, the door page uses [htmx](https://htmx.org) (vendored, see Stack) so the line at the door
  keeps moving: the list filters as the host types (no Search press), and **Check in**, **Update** and **Undo**
  replace just that household's card plus the running totals, with no page reload. Focus stays on the button
  that was pressed (after an undo it moves to **Check in**), and the totals and notice sit in a polite live region
  so screen readers announce them. An out-of-range count comes back as the card with its error. The posts carry
  the same CSRF token; if the host was signed out meanwhile, the page reloads to the sign-in page. Without
  JavaScript every form works exactly as before (plain GET search and POST-redirect-GET); htmx only adds to it.
- With JavaScript on, the open host dashboard keeps itself up to date: every 15 seconds (and when the tab is
  shown again) htmx asks for the totals with the `ETag` of what is on screen. If nothing changed the answer is
  `304` with no body, so nothing is swapped and screen readers hear nothing; when a guest replies or someone is
  checked in at the door, only the totals part is replaced and a short polite announcement says what the
  numbers are now ("Headcount updated. Attending: 39 pax. Arrived: 5 pax. Not replied yet: 2."). If the host
  was signed out meanwhile, the tab goes to the sign-in page instead of showing it inside the totals. The
  interval can be changed with `-live-every` (1s to 1h, default 15s). Browsers slow timers in background tabs, so
  a hidden tab polls less often; it catches up as soon as it is shown. Without JavaScript the dashboard is the
  same page and shows the latest numbers on reload.
- Dietary needs for the caterer. On the guest page a coming household can say how many of its people are
  **vegetarian**, eat **no beef**, have a **seafood or shellfish allergy** or a **nut allergy** (empty means
  nobody; one person can count under more than one), plus a short "other" line (100 characters, one line). Each
  number must be between 0 and the people coming (checked in `internal/rsvp` and again by `CHECK` constraints in
  the database); saying "not coming" clears them. Halal is not a tag: kenduri food is normally halal for every guest; anything else goes in the "other" line. The
  host's **Dietary** page (`/dietary`, sign-in needed) shows people coming and each need per session and in
  total, how many households wrote something under "other", and every coming household with dietary needs or a
  note (by session, then name; replies saved before this existed kept such needs in the note, so notes are
  listed too). **Download for the caterer (CSV)** (`/dietary.csv`) has one row per listed household
  (`household,side,session,session_time,attending_pax,vegetarian,no_beef,no_seafood,nut_allergy,other_dietary,note`);
  its number columns add up to the page's totals, and it is formula-safe and UTF-8 with BOM like the guest list
  CSV. The guest changes them on their page until the deadline; the host can correct them at any time (say the
  guest phoned) in the **Dietary needs** section of the invitation's edit page (each household on the dietary
  page links there). Same rules as the guest form (each count 0 to the people coming, "other" at most 100
  characters), CSRF-protected, checked and saved in one transaction; only a coming household has the form
  (declining clears the needs), and the reply's time stays the guest's. Schema version 3 adds the columns; an existing database is upgraded when the server
  starts (old replies get no dietary needs; a test upgrades a copy of a version-2 database).
- Tables (seating, first part). In the **Table** section of an invitation's edit page the host can give a
  household a table label such as `T5` or `VIP 1` (optional, at most 20 characters; white space is tidied, control
  characters are refused; an empty box clears it), CSRF-protected and saved in one transaction. Once the household's
  reply says they are coming, their guest page shows **Your table: T5**; the door check-in page shows the table on
  each household's card (also for households that said no or did not reply, in case they turn up) so door staff
  can point guests to their seats. Guests cannot set or change it. Schema version 4 adds the column; an existing
  database is upgraded when the server starts (old households get no table; a test upgrades a copy of a version-3
  database).
- Table list (`/tables`, host only): each table in natural order (`T2` before `T10`; `t5` and `T5` are
  the same table) with its households, how many of them are coming, the people expected there (the pax of "coming"
  replies) and the people already checked in at the door, plus a **Coming without a table** group so no coming
  household is left without a seat. Each household links to its table form. Typing a table label in the door
  search (say `T5`) lists that table's households; the whole label must match, so `T5` does not find `T50`. The
  guest list CSV has a `table` column (formula-safe like every cell).
- Seats per table: on `/tables` each table has a **Seats at this table** field (1 to 50, empty for no count;
  signed-in host, same-origin, CSRF). A table with a count shows how full it is from the people expected there:
  `10 seats · 2 free`, `10 seats · full` or `10 seats · 2 more people than seats`, and the page sums the seats and
  counts the tables with too many people. The count belongs to the table label in any spelling (`t5` and `T5`);
  saving a count for a table no household has any more is refused (409), and a refused number is shown again at
  that table with the error (422). Schema 5 adds a `table_seats` table (CHECK 1..50); a test upgrades a copy of a
  version-4 database. When a table loses its last household (it is moved or cleared, or the household is
  removed), its seat count is deleted in the same transaction, so a table made again later with the same label
  starts without a count; counts left behind by earlier builds are removed when the database is opened.
- Every page, for guests and for the host, is in English, Bahasa Melayu and Simplified Chinese: the guest page
  (`/i/{code}`, its errors and the not-found page) and the host's sign-in, dashboard, guest list (add, edit,
  remove), CSV import (upload, preview, confirm), door check-in and dietary summary, including every error and notice. A small switcher at the top sets `?lang=en|ms|zh`, which is remembered in a cookie for a year;
  without a choice the browser's `Accept-Language` decides, falling back to English. The page's `html lang` is
  `en`, `ms` or `zh-Hans`, dates are written the local way (`Sabtu, 13 Mac 2027`, `2027年3月13日 星期六`), and the
  form carries the language so the reply and its errors stay in it even without cookies. Messages live in a small
  Go catalog (`internal/i18n`); a test fails if any language misses a key or a `{placeholder}`, or if a template
  uses a key the catalog does not have. On host pages the switcher keeps the current page and search (a door search
  for "pak long" stays on screen), and the language is remembered in the same cookie, so form errors come back in
  it. The WhatsApp invite text follows the host's language; the guest page itself follows the guest's own browser
  or choice. Event, venue, session and household names are shown as the host typed them.
- Kept in English on purpose: the CSV exports' column headers and values (`household,side,invited_pax,status,...`,
  `bride` / `groom` / `family`, `attending` / `declined`), so spreadsheets, caterers' templates and re-imports keep
  working whatever language the host uses (the importer also accepts `nama`, `pihak` and `perempuan` / `lelaki` /
  `keluarga`); plain-text technical answers such as `Forbidden` (a failed CSRF check) and the 500 message.

The server listens on `127.0.0.1` by default. To let other machines
reach it, serve it over HTTPS (for example behind a reverse proxy) and pass `-secure-cookie`.

| Host sign-in (phone) | Guest list (phone) | Edit invitation (phone) | Import preview (phone) |
| :---: | :---: | :---: | :---: |
| ![Host sign-in page with a wrong-password message](docs/login-mobile.png) | ![Guest list with counts, the add form and household cards](docs/guests-mobile.png) | ![Edit form with a separate remove section that needs a tick box](docs/edit-mobile.png) | ![Import preview with ready and skipped rows and the reason for each skipped row](docs/import-mobile.png) |

| Guest page in Bahasa Melayu (phone) | Guest page in 中文 (phone) |
| :---: | :---: |
| ![Guest RSVP page in Bahasa Melayu with the language switcher](docs/guest-ms-mobile.png) | ![Guest RSVP page in Simplified Chinese with the language switcher](docs/guest-zh-mobile.png) |

| Host dashboard in Bahasa Melayu (phone) | Door check-in in 中文 (phone) |
| :---: | :---: |
| ![Host dashboard in Bahasa Melayu: headcount, sessions with places left, attending by side](docs/dashboard-ms-mobile.png) | ![Door check-in page in Simplified Chinese after checking in a household found by search](docs/checkin-zh-mobile.png) |

| Door check-in, searched by table (phone) | After a check-in |
| :---: | :---: |
| ![Door page with arrived vs expected per session and a search for table T1 that lists its two households](docs/checkin-mobile.png) | ![A household checked in: arrived count and notice in its card, its table, an update box and an undo link](docs/checkin-done-mobile.png) |

| Tables with seat counts (phone) | Dietary summary for the caterer (phone) |
| :---: | :---: |
| ![Tables page: each table with its seat count and how full it is (1 free, full, 1 more people than seats) and its households](docs/tables-mobile.png) | ![Dietary summary: people coming and each dietary need per session and in total, a CSV download and households with needs](docs/dietary-mobile.png) |

There is no live demo: kenduri needs a server and a database, and it is not hosted anywhere.

## Run it

Needs Go (version in `go.mod`). No C compiler needed.

```sh
export KENDURI_HOST_PASSWORD='pick-a-long-password'   # host sign-in, at least 12 characters
go run ./cmd/kenduri -seed          # http://127.0.0.1:8080, data in ./kenduri.db
go run ./cmd/kenduri -db other.db   # another database file
```

`-seed` loads a made-up wedding (dates relative to today) only if the database is empty.

Guest links and WhatsApp texts use the address the browser asked for. Behind a proxy, set it with
`-base-url https://your.domain`.

```sh
go run ./cmd/kenduri -links http://127.0.0.1:8080   # name<TAB>guest link for every household
```

Each link contains the household's secret invite code, so send it only to that household.

## Run with Docker

The `Dockerfile` builds a static binary (`CGO_ENABLED=0`, `-trimpath`) with a pinned Go image and copies it into
`gcr.io/distroless/static-debian13:nonroot` (no shell, no package manager). The server runs as the non-root user
`65532`, listens on port 8080 inside the container and keeps its SQLite database in the `/data` volume. The host
password is passed in at run time; nothing secret is in the image.

```sh
export KENDURI_HOST_PASSWORD='pick-a-long-password'   # at least 12 characters
docker compose up --build    # http://127.0.0.1:8080 with the made-up demo, data in the volume kenduri-data
docker compose down          # stop; add -v to delete the data too
```

Or without Compose:

```sh
docker build -t kenduri .
docker run --rm -p 127.0.0.1:8080:8080 -v kenduri-data:/data -e KENDURI_HOST_PASSWORD kenduri -seed
docker run --rm -v kenduri-data:/data kenduri -links http://127.0.0.1:8080   # print guest links
```

Arguments after the image name are added to `-addr 0.0.0.0:8080 -db /data/kenduri.db`, and a repeated flag wins,
so `-base-url https://your.domain` and `-secure-cookie` work the same way as above. The examples publish the port
on `127.0.0.1` only; to let other machines reach it, put an HTTPS reverse proxy in front and pass `-secure-cookie`.
The image has a `HEALTHCHECK`: the distroless image has no curl or shell, so the kenduri binary checks itself.
`/kenduri -healthcheck` sends `GET /healthz` to the server on `-addr` (a wildcard host such as `0.0.0.0` is reached
on `127.0.0.1`), exits 0 only when it answers `200 ok` within 3 seconds, and needs neither the database nor the
host password. `docker ps` then shows `(healthy)` or `(unhealthy)`. The check uses the default port 8080; if you
change the port with a repeated `-addr`, override the check as well. You can also run it by hand, for example
`docker exec <container> /kenduri -healthcheck`.
CI builds the image (it is not pushed anywhere) and smoke-tests it read-only with all capabilities dropped.

## Develop

```sh
gofmt -l .                     # must print nothing
go vet ./...
go run honnef.co/go/tools/cmd/staticcheck@v0.8.2 ./...
go test -race ./...
```

CI runs all of the above, checks `go mod tidy`, builds a static binary and smoke-tests it (refuses to start without a host password, sign-in, dashboard, guest list and CSV, dietary page and CSV, door page and an htmx door search, a dashboard poll (totals part, then `304` for the same `ETag`), the vendored htmx file, a guest
link from `-links`, a reply posted with curl). A `docker` job builds the image and checks that it refuses to start without a password, serves
`/healthz`, the sign-in page, the dashboard and a guest link, runs as uid 65532, and keeps a reply in the volume
across a new container.

### Browser tests (Playwright + axe)

`e2e/` drives the real server in Chromium at 390 px (phone) and 1280 px (desktop): guest reply (including a
full session), dietary needs (a guest enters them, the host's dietary page shows the new totals and the caterer
CSV has the row; a count above the people coming is refused in Bahasa Melayu; the same flow without JavaScript;
the host corrects a household's numbers from the dietary page, with and without JavaScript), tables (the host
assigns one, a too-long label is refused, the coming guest and the door card show it, also after an htmx check-in;
in 中文 without JavaScript, and a guest who said no does not see it), the table list (households and totals per
table, the unassigned group, a door search by table with htmx and without JavaScript in Bahasa Melayu, the table
column in the CSV, seat counts: full, over, a refused count kept at its table, in 中文 and saved without
JavaScript in Bahasa Melayu), host sign-in and sign-out, add / edit / remove an invitation, CSV import (errors, preview,
confirm, re-import), door check-in both with htmx (search as you type, the card and totals swap in place with no
page load, focus kept, the htmx post carries the CSRF token, a stale post after sign-out lands on sign-in) and
with JavaScript turned off (the same flow through plain forms and redirects), the live dashboard (a guest reply
and a door check-in made in other browser contexts show up without a page load, unchanged polls are `304`s that
swap and announce nothing, signing out in another tab sends the dashboard to sign-in; the server runs with
`-live-every 1s` there), and the host flows in Bahasa Melayu and 中文 (sign-in error, add error,
remove without the tick box, import preview, check-in and its out-of-range error). Every page checked must have 0 axe violations, no horizontal scrolling,
touch targets at least 44 px tall, and the test fails on any console error (the deliberate 409/422 answers are
the only exceptions).

`global-setup.ts` builds the Go binary once; then every test starts its own
server on a free port with a fresh made-up demo database, so tests do not depend on each other or on today's
date.

```sh
cd e2e
npm ci
npx playwright install chromium     # once
npx playwright test                 # needs Go and Node 22+
```

The host password for the tests comes from `KENDURI_HOST_PASSWORD`, or a made-up local default when it is not
set; it only protects the throwaway test database. CI runs the same suite in its own job and uploads the
Playwright report when it fails.

The README screenshots in `docs/` come from the same server and made-up data. `tests/readme-shots.spec.ts` sets
up tables, seat counts and a few check-ins, runs the same page checks and then saves the images; it is skipped
unless asked for:

```sh
cd e2e
KENDURI_SHOTS=1 npx playwright test readme-shots
```

It refreshes `dashboard.png`, `tables-mobile.png`, `dietary-mobile.png`, `checkin-mobile.png` and
`checkin-done-mobile.png`; the other images were taken earlier by hand. Dates in them follow the day they were taken
(the demo event is always 40 days ahead).

## Stack

Go standard library (`net/http` routing, `html/template`, `embed`, `log/slog`), SQLite via
`modernc.org/sqlite`. [htmx](https://htmx.org) 2.0.11 is vendored as
`internal/web/static/vendor/htmx-2.0.11.min.js` (the npm `htmx.org@2.0.11` `dist/htmx.min.js`, sha256
`d6fdc75f204e6bdefa99b69bf1e6d4ac69b8a364f77929f45c13476b4000f717`; Zero-Clause BSD licence alongside in
`htmx-LICENSE.txt`) and served from the app itself, never a CDN. Only the door page and the host dashboard load it. Its config
(`<meta name="htmx-config">`) keeps it inside the strict CSP: no inline indicator styles, no `eval`, no scripts
from swapped HTML, no history snapshots in `localStorage`, and a `304` (dashboard poll, nothing changed) swaps
nothing. Partial answers are chosen by the `HX-Request` header,
and those responses send `Vary: HX-Request`. To upgrade, replace the file (new version in the name), update the
`<script>` tag in `templates/layout.html` and the tests that pin the version.

## Licence

MIT

# Saree & Lehenga Rental Manager

Part of **[Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/)** — free, open-source
tools for micro and small businesses in India and the Philippines.

A single-binary tool for outfit-rental boutiques. It keeps your rental fleet, your bookings and the
security deposits held against them in one append-only register; it refuses a double-booking before it
happens; and it keeps a piece out of the calendar while it is still being cleaned. It runs on your own
machine and makes no network connection of any kind.

## What it does

- **Availability per piece per date** — check any piece for any date range. The days it is out and the
  cleaning days after it comes back both count, and the answer names any booking that clashes.
- **Refuses double-bookings** — the clash check runs before a booking is recorded; a clash is refused,
  not flagged after two customers have been promised the same piece.
- **Overdue never reads free** — a piece out past its return-due date with no return recorded blocks the
  calendar until it is actually returned. A failure (a piece not back) never looks like a success (free).
- **Security deposits held straight** — every amount is in integer paise/centavos, never a binary float.
  The total held is summed from the register each time, never stored as a running total that can drift.
- **Return and settlement** — record a piece's condition and anything you keep (late fee, damage, extra
  cleaning). The refund is the deposit less deductions, never negative; any shortfall to collect is stated.
- **Append-only and hash-chained** — no edit, no delete, no back-dating. Corrections are new entries.
  Every entry is chained with SHA-256 and a verify step names the first entry that has been altered.

## Who it's for

Saree and lehenga rental boutiques, gown and barong rental shops, and costume rentals in **India** and
the **Philippines** — the owner who runs the whole thing from a diary and a cash box.

## The rules it implements

This tool runs rental logic, not tax. It asserts **no tax rate of its own**. The rules below are the few
facts that affect what a rental boutique prints and keeps. Every figure was checked against the sources
cited; rent-specific tax points that could not be confirmed are left as a note you write, not a figure
the tool invents.

| Rule | What the tool does | Source | Date checked |
|---|---|---|---|
| **RA 11976 (Ease of Paying Taxes Act)** — the Invoice, not an Official Receipt, is the sales document for goods and services | Calls a customer printout an "Invoice" for a PH shop and never an "Official Receipt"; stamps it as the shop's own record | https://lawphil.net/statutes/repacts/ra2024/ra_11976_2024.html | 2026-12-22 (law check) |
| **RA 11976** — the ₱500 annual BIR registration fee is abolished | Carries no annual registration-fee task or reminder | https://www.aureadalaw.com/post/2026-sec-bir-bsp-compliance-calendar-philippines-deadlines-requirements-and-penalties | 2026-12-22 (law check) |
| **BIR e-invoicing (RMC 123-2026)** — compulsory for covered taxpayers from 1 May 2027 | States in-app that a printout is **not** a BIR-registered electronic invoice | https://www.reyestacandong.com/revenue-memorandum-circular-rmc-no-123-2026/ | 2026-12-22 (law check) |
| **Keeping books and records: 5 years (RA 11976)** | The register is append-only and exportable so records are retained; the retention period is yours to observe | https://lawphil.net/statutes/repacts/ra2024/ra_11976_2024.html | 2026-12-22 (law check) |
| **VAT/GST on rental income, VAT on security deposits, withholding on rent** — *not settled* | Not computed. The deposit is treated as refundable custody, not income; tax is a free-text note labelled "confirm with your authority" | *(no confident source; see below)* | unverified |

**Why no tax rate is shipped.** The law check this tool was built against confirmed the invoice and
e-invoicing position for the Philippines but explicitly did **not** settle the rent-specific tax rules
(VAT on security deposits, the rent VAT-exemption limit, the withholding rate on rent) or the India GST
position on renting goods. In keeping with Open MSME's content rules, the tool asserts none of these:
it computes no tax, and leaves the figure for you to confirm with the BIR (Philippines) or the GST
authorities (India), or a qualified adviser.

## Install & run

One binary, nothing outside the Go standard library. With **Go 1.25 or later**:

```sh
# build once, run anywhere
go build -o saree-lehenga-rental-manager .
./saree-lehenga-rental-manager

# or run from source
go run .

# choose a port or data file
./saree-lehenga-rental-manager -addr 127.0.0.1:8137 -data ~/rentals.json

# tests
go test ./...
```

Then open `http://127.0.0.1:8080/`. It binds to loopback only unless you change `-addr`.

Data lives in one JSON file (`-data`, default `./saree-lehenga-rental-manager-data.json`), written
owner-readable only and atomically. Back it up by copying that file. An empty or unreadable file is
refused on start rather than opened as a blank register. The file holds customers' names and the
deposits held for them, and only its owner can read it.

## Scope and accuracy — what it does NOT do

- It does **not** compute, withhold, or file any tax, and asserts no tax rate. The tax note is yours to write.
- It does **not** produce a statutory invoice, BIR electronic invoice, or any prescribed form. The CSV
  export and any printout use **this tool's own working layout** — check it against the current prescribed
  form before using it to file anything.
- It does **not** take payments or contact GCash, Maya, UPI or any bank. An e-wallet deposit is only a note.
- It does **not** sync across devices or machines. Everything is one file on one machine; copy the file to
  move or back up the register.
- It does **not** know anything you did not type in. A booking you did not record cannot appear; a date
  typed wrongly stays wrong.
- It is not legal, tax or accounting advice. Confirm your obligations with the relevant authority.

## Licence

MIT. See [LICENSE](LICENSE).

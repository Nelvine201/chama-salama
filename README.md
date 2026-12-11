# Chama Salama

**A digital, multi-Chama savings group (ROSCA) management platform built for how chamas operate.**

- **Live Application:** https://chama-salama.onrender.com
- **Landing Page:** https://nelvine201.github.io/chama-salama/

---

## The Problem

Traditional chamas often rely on manual notebooks, spreadsheets, and messaging threads to coordinate contributions and payouts. That leads to:

- Difficulty tracking individual member contributions across cycles
- Poor visibility into group financial balances and payout schedules
- Friction when managing multiple savings groups at once
- Delays in confirming M-Pesa payments
- Lack of enforced dual-approval controls before funds are withdrawn

## The Solution

Chama Salama brings group savings into a centralized platform where a single account can create, join, and manage multiple independent Chamas. Each Chama maintains its own members, contribution rules, savings cycles, fixed payout rotation, audit history, and lifecycle status (`forming`, `active`, `closed`).

Key design principles:

- **Multi-Chama architecture:** One account accesses multiple Chamas independently without mixing records.
- **Fixed payout rotation:** Payout order is predetermined in active member join order, and cycles only advance once every active member has fully funded the current round.
- **M-Pesa STK Push integration (Daraja sandbox):** Contributions are initiated via STK push and confirmed asynchronously via a durable callback queue (`daraja_callback_queue`) with receipt/amount/phone verification.
- **Dual-role withdrawal approvals:** Withdrawals require individual approval from both an **Admin** and a **Treasurer** (excluding the requester) before being marked `DISBURSED`.
- **Non-custodial record-keeping:** Chama Salama tracks contributions, rotations, and authorizations without holding member funds.

## What's Built

- **Authentication & Profiles:** Registration with bcrypt password hashing and versioned T&Cs, session cookie login, profile completion (national ID, location, next of kin, notification preferences).
- **Multi-Chama Management:** Create Chamas with configurable rules, discover public Chamas (`Open`, `Full`, `Closed`), submit/review join requests, invite members/treasurers, activate forming Chamas, edit Chama settings, and close Chamas.
- **M-Pesa Contributions & Callbacks:** STK push initiation (`/stk-push`), durable callback intake (`/callback`), retry worker, and M-Pesa receipt tracking.
- **Cycles, Rotation & Ledger:** Automatic cycle creation, rotation schedule (`/rotation`) with full-funding enforcement on `/rotation/complete`, audit history (`/history`), searchable master ledger (`/ledger`), and PDF statement export (`/ledger/pdf`).
- **Multi-Sig Withdrawals:** Request (`/withdraw/request-page`), approve (`/withdraw/approve-page` via `internal/multisig`), and reject (`/withdraw/reject`) workflows.
- **Dashboard & Real-Time Notifications:** Multi-Chama switcher, cycle progress, live toast polling (`/api/notifications`), and notification inbox (`/notifications`).

## Tech Stack

- **Backend:** Go (`net/http`, `html/template`)
- **Frontend:** Server-rendered HTML with Tailwind CSS
- **Local Database:** SQLite (`modernc.org/sqlite`)
- **Production Database:** Turso (`libsql-client-go`)
- **Authentication:** Session-based cookies + `bcrypt`
- **Payments:** Safaricom M-Pesa Daraja API (sandbox)
- **Hosting:** Render (backend) & GitHub Pages (`docs/` landing page)

## Running Locally

```bash
git clone https://github.com/Nelvine201/chama-salama.git
cd chama-salama

# Optional: configure Daraja sandbox credentials & callback URL for STK Push testing
export DARAJA_CONSUMER_KEY="your_key"
export DARAJA_CONSUMER_SECRET="your_secret"
export DARAJA_CALLBACK_URL="https://your-callback-host/callback"

# Optional: connect to Turso instead of local chama.db
export TURSO_DATABASE_URL="libsql://your-db.turso.io"
export TURSO_AUTH_TOKEN="your_token"

go run .
```

The app automatically applies `schema.sql` and incremental migrations on startup and starts on `http://localhost:8080`.

To run the test suite:

```bash
go test ./...
```

## Project Status

Chama Salama runs in **Daraja sandbox mode** for training and demonstration purposes and is not a production custodial financial system.

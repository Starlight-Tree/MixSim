# MixSim

[![CI](https://github.com/Starlight-Tree/MixSim/actions/workflows/ci.yml/badge.svg)](https://github.com/Starlight-Tree/MixSim/actions/workflows/ci.yml)

English | [日本語](README.ja.md)

A web app (UI in Japanese) for browsing material mixes and their properties, built with Next.js, a Go REST API, and PostgreSQL. The sample subject is insulating concrete (perlite concrete).

**[Live demo](https://mixsim-475891118498.asia-northeast1.run.app)** (the first request after a quiet period can take a few seconds)

You can try the app without signing in, up to and including the free-text chat (signed-out visitors share a daily limit).

**Demo account** (email / password)

```text
admin@example.com
```

```text
StarlightDemo2026
```

**All values are fictional (not test results, recommended mix designs, standard values, or product data). Do not use them for design or construction.**

| Guide mode: how much of the selected mix to make |
|---|
| <a href="docs/images/guide.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/guide-dark.png"><img alt="A guide mode result: how much of the selected mix to make, with a table of material quantities and packages" src="docs/images/guide.png"></picture></a> |

| Simulation report | Property data |
|---|---|
| <a href="docs/images/report.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/report-dark.png"><img alt="The simulation report shown as an A3 landscape sheet: the mix, the quantity to make and the materials with the purchase cost" src="docs/images/report.png"></picture></a> | <a href="docs/images/properties.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/properties-dark.png"><img alt="Property data: specific gravity against compressive strength of each mix, with a fitted line" src="docs/images/properties.png"></picture></a> |

## Features

- **Chat:** ask about materials and mixes in plain language, without signing in. The AI (Claude API) only turns the question into a fixed operation; the Go API computes every number and table. Daily limits apply.
- **Guide mode:** pick the performance you need to get candidate mixes and material amounts (concrete only), ending with an A3 landscape report you can save as a PDF. The Go API does the calculation, with no AI and no sign-in.
- **Mix and material masters:** lists and details.
- **Property data:** compare concrete and thermal insulation in tables and charts.
- **Property prediction and mix suggestions:** in the chat, give an insulating concrete mix to get predicted oven-dry specific gravity, thermal conductivity and compressive strength with a 95% range, or give targets (a thermal conductivity ceiling, a compressive strength floor) to get up to three mixes that are not registered. A model trained in the prediction service (Python) computes the predicted values. The training data is fictional, so the errors say nothing about real concrete.
- **Measurement registration and retraining:** permitted users register a batch and its measurements on the screen, and retrain the prediction model with the registered values (earlier versions can be restored).

Measurement registration and retraining are turned off in the public deployment (reasons: [docs/development.md](docs/development.md#公開中の構成), in Japanese).

## Development approach

**AI-assisted development, with decisions recorded as ADRs and the chat measured by evaluation.**

- **Design decisions:** ADRs for the cloud setup, sign-in and infrastructure as code ([0001](docs/adr-0001-gcp-alloydb-express.md), [0002](docs/adr-0002-identity-platform.md), [0003](docs/adr-0003-terraform.md), [0004](docs/adr-0004-prediction-service.md)).
- **What the AI may do:** in the chat, the AI only translates the question into an operation. Numbers, tables and the fixed reply text come from Go ([docs/chat-eval.md](docs/chat-eval.md)).
- **Verification:** `scripts/verify.sh` in the dev container (the stages that need Docker, such as the predictor tests, run on the host), and CI on every push ([docs/development.md](docs/development.md)).

## Quick start

Docker is required. On a new machine, create the database first:

```bash
docker compose up -d db
docker compose run --rm --build migrate
docker compose run --rm --build seed
docker compose up -d --build
```

Open <http://localhost:3610/> (API health: <http://localhost:8610/health>). The database is for development only and has no published port. After the first time, `docker compose up -d` is enough.

To change the code, run `scripts/dev.sh` in the dev container and open <http://localhost:3600/> ([docs/development.md](docs/development.md#開発コンテナ), in Japanese).

## How it works

```mermaid
flowchart LR
    Q["Question<br/>(free text)"] --> L["AI (Claude API)<br/>picks a fixed operation"]
    L --> A["Go API<br/>computes numbers<br/>and tables"]
    G["Guide mode<br/>(no AI)"] --> A
    A --> D[("PostgreSQL<br/>mixes, materials,<br/>properties")]
    A --> R["Answer, tables,<br/>A3 report (PDF)"]
```

Guide mode calls the same API without the AI. How the chat is measured: [docs/chat-eval.md](docs/chat-eval.md) (in Japanese).

## Architecture

### Local

```mermaid
flowchart LR
    B[Browser] --> F["Next.js server<br/>:3610"]
    F -->|reads over REST| A["Go API<br/>:8610"]
    A --> D[("PostgreSQL 17<br/>no published port")]
    A -->|prediction| P["Prediction service<br/>(Python)<br/>no published port"]
    M["migrate / seed<br/>(one-off containers)"] -->|tables and sample data| D
```

Docker Compose runs the database, the prediction service, the API and the screen (see Quick start). During development, the API and the screen run as processes in the dev container instead (screen 3600, API 8600).

The prediction service ([predictor/](predictor/README.md), in Japanese) is a Python HTTP service that only trains and runs the property prediction model (routes: [docs/api.md](docs/api.md), in Japanese).

### Production (Google Cloud: Cloud Run and AlloyDB Express)

```mermaid
flowchart LR
    B[Browser] --> W
    subgraph CW["Cloud Run: web"]
        W["Next.js server<br/>(session cookie)"]
    end
    subgraph CA["Cloud Run: api"]
        A["Go API"] --> PA["AlloyDB Auth Proxy<br/>(sidecar)"]
    end
    W -->|reads over REST| A
    A -->|"prediction<br/>(ID token)"| P["Cloud Run: prediction service<br/>(Python, callable only by the API)"]
    B -->|"Google sign-in<br/>(ID token)"| IP["Identity Platform<br/>(Google)"]
    W -->|"verifies ID token,<br/>creates session cookie"| IP
    A -.->|"fetches<br/>public keys"| IP
    PA -->|"reads, saved prediction model<br/>and chat usage counts"| D[("AlloyDB Express<br/>PostgreSQL 18")]
    T["api bootstrap / migrate / seed<br/>GitHub Actions (manual)<br/>via Workload Identity Federation"] -->|"roles, tables and<br/>sample data"| D
```

Only the API talks to the database. Its Cloud Run service reaches it as plain PostgreSQL on `127.0.0.1` through an AlloyDB Auth Proxy sidecar, which authorizes with IAM and connects over mTLS to the public DNS name (no VPC, no private endpoint). GitHub Actions signs in to Google Cloud with OIDC (no key files), and the infrastructure is described in Terraform (`ops/terraform/`). AlloyDB Express is in preview and has no backups, so the database holds only the fictional sample data.

The Next.js server reads the data from the API each time the page is opened. In the public deployment, the API writes only two things: the prediction model (trained and saved once, on the first prediction) and chat usage counts.

The public deployment supports sign-in with the demo account or Google, but nobody can register materials or measurements there.

## Documentation

The documents are in Japanese.

### Start here

| Document | Contents |
|---|---|
| [docs/development.md](docs/development.md) | Dev container, sign-in, checks, deployment, and data changes |

### Design

| Document | Contents |
|---|---|
| [docs/api.md](docs/api.md) | REST API |
| [backend/migrations/0001_schema.sql](backend/migrations/0001_schema.sql) | Tables and views (sample data: [backend/seed/seed.sql](backend/seed/seed.sql)) |
| [docs/er-diagram.md](docs/er-diagram.md) | ER diagrams |
| [predictor/README.md](predictor/README.md) | Property prediction: training data, model and cross-validation |
| [ops/terraform/](ops/terraform/README.md) | Infrastructure as code (Terraform) |
| [design-note.md](design-note.md) | API design note |
| [docs/adr-0001](docs/adr-0001-gcp-alloydb-express.md), [0002](docs/adr-0002-identity-platform.md), [0003](docs/adr-0003-terraform.md), [0004](docs/adr-0004-prediction-service.md) | Architecture decision records: Google Cloud with AlloyDB Express, Identity Platform, Terraform, the prediction service |

### Verification and records

| Document | Contents |
|---|---|
| [docs/chat-eval.md](docs/chat-eval.md) | How the chat replies are measured, and why |

## About this repository

A personal project published as a portfolio, built to explore: combining a Go REST API and a UI into one web app, handling connection secrets, limiting writes to allowed users, and publishing to the cloud. It contains no secrets and no production credentials (`.env` is outside Git; only `.env.example` is committed). Configuration files, including values that are safe to publish such as URLs, are included to show how deployment works. Pattern-based secret checks are not a complete guarantee.

## License

[MIT](LICENSE)

The Japanese font embedded in the report PDF, BIZ UDPGothic, is under the [SIL Open Font License 1.1](backend/internal/reportpdf/fonts/OFL.txt).

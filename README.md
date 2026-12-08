# MixSim

[![CI](https://github.com/Starlight-Tree/MixSim/actions/workflows/ci.yml/badge.svg)](https://github.com/Starlight-Tree/MixSim/actions/workflows/ci.yml)

English | [日本語](README.ja.md)

A web app (UI in Japanese) for browsing material mixes and their properties, built with Next.js, a Go REST API, and PostgreSQL. The sample subject is insulating concrete (perlite concrete).

**[Live demo](https://mixsim-927523822591.asia-northeast1.run.app)** (the screen and the Go API run on Cloud Run, and the data is in AlloyDB Express on Google Cloud; the first request after a quiet period can take a few seconds). You can try everything without signing in, including the free-text chat (signed-out visitors share a daily limit).

**Demo account** (email / password)

```text
demo@example.com
```

```text
StarlightDemo2026
```

**All values are fictional (not test results, recommended mix designs, standard values, or product data). Do not use them for design or construction.**

| Guide mode | Simulation report |
|---|---|
| <a href="docs/images/guide.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/guide-dark.png"><img alt="A guide mode result: how much of the selected mix to make, with a table of material quantities and packages" src="docs/images/guide.png"></picture></a> | <a href="docs/images/report.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/report-dark.png"><img alt="The simulation report shown as an A3 landscape sheet: the mix, the quantity to make and the materials with the purchase cost" src="docs/images/report.png"></picture></a> |

| Mix master | Property data |
|---|---|
| <a href="docs/images/mixes.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/mixes-dark.png"><img alt="The mix master: mixes grouped by type, with the quantity of each material per cubic meter" src="docs/images/mixes.png"></picture></a> | <a href="docs/images/properties.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/properties-dark.png"><img alt="Property data: specific gravity against compressive strength of each mix, with a fitted line" src="docs/images/properties.png"></picture></a> |

## Features

- **Chat:** ask about materials and mixes in plain language (no sign-in needed; signed-out visitors share a daily limit). The AI (Claude API) only turns the question into a fixed operation; the API (Go) computes every number and table. Daily limits apply.
- **Guide mode:** pick the performance you need to get candidate mixes and material amounts (concrete only). It ends with an A3 landscape simulation report (cost, mix per m³, thermal conductivity and strength charts) that you can save as a PDF or reopen from the Report tab (kept in your browser only). The Go API does the calculation, with no AI and no sign-in.
- **Mix and material masters:** lists and details.
- **Property data:** compare concrete and thermal insulation in tables and charts.

## Quick start

Docker is required. On a new machine, create the database first:

```bash
docker compose up -d db
docker compose run --rm --build migrate
docker compose run --rm --build seed
docker compose up -d --build
```

Open <http://localhost:3600/> (API health: <http://localhost:8600/health>). The database is for development only and has no published port. After the first time, `docker compose up -d` is enough.

Tests run in the dev container (`.devcontainer/`): `scripts/verify.sh` (see [docs/development.md](docs/development.md)).

## Architecture

### Local

```mermaid
flowchart LR
    B[Browser] --> F["Next.js server<br/>:3600"]
    F -->|reads over REST| A["Go API<br/>:8600"]
    A --> D[("PostgreSQL 17<br/>no published port")]
    M["migrate / seed<br/>(one-off containers)"] -->|tables and sample data| D
```

Docker Compose runs the database, the API and the screen (see Quick start).

### Production (Google Cloud: Cloud Run and AlloyDB Express)

```mermaid
flowchart LR
    B[Browser] --> W
    subgraph CW["Cloud Run: web"]
        W["Next.js server<br/>(session cookie)"] --> PW["AlloyDB Auth Proxy<br/>(sidecar)"]
    end
    subgraph CA["Cloud Run: api"]
        A["Go API"] --> PA["AlloyDB Auth Proxy<br/>(sidecar)"]
    end
    W -->|reads over REST| A
    B -->|"Google sign-in<br/>(ID token)"| IP["Identity Platform<br/>(Google)"]
    W -->|"verifies ID token,<br/>creates session cookie"| IP
    A -.->|"fetches<br/>public keys"| IP
    PA -->|reads and material registration| D[("AlloyDB Express<br/>PostgreSQL 18")]
    T["api bootstrap / migrate / seed<br/>GitHub Actions (manual)<br/>via Workload Identity Federation"] -->|"roles, tables and<br/>sample data"| D
```

Each Cloud Run service reaches the database as plain PostgreSQL on `127.0.0.1` through its own AlloyDB Auth Proxy sidecar, which authorizes with IAM and connects over mTLS to the public DNS name (no VPC, no private endpoint). GitHub Actions signs in to Google Cloud with OIDC (no key files), and the infrastructure is described in Terraform (`ops/terraform/`). AlloyDB Express is in preview and has no backups, so the database holds only the fictional sample data.

The Next.js server reads the data from the API each time the page is opened. The API's only write is material registration, where an allowed user calls the API directly with a JWT (the UI has no form for it).

The public deployment supports sign-in with the demo account or Google, but no user is allowed to register materials there yet.

## Documentation

The documents are in Japanese.

| Document | Contents |
|---|---|
| [docs/development.md](docs/development.md) | Dev container, sign-in, checks, deployment, and data changes |
| [docs/api.md](docs/api.md) | REST API |
| [backend/migrations/0001_schema.sql](backend/migrations/0001_schema.sql) | Tables and views (sample data: [backend/seed/seed.sql](backend/seed/seed.sql)) |
| [docs/er-diagram.md](docs/er-diagram.md) | ER diagrams |
| [ops/terraform/](ops/terraform/README.md) | Infrastructure as code (Terraform) |
| [design-note.md](design-note.md) | API design note |

## About this repository

A personal project published as a portfolio, built to explore: combining a Go REST API and a UI into one web app, handling connection secrets, limiting writes to allowed users, and publishing to the cloud. It contains no secrets and no production credentials (`.env` is outside Git; only `.env.example` is committed). Configuration files, including values that are safe to publish such as URLs, are included to show how deployment works. Pattern-based secret checks are not a complete guarantee.

## License

[MIT](LICENSE)

The Japanese font embedded in the report PDF, BIZ UDPGothic, is under the [SIL Open Font License 1.1](backend/internal/reportpdf/fonts/OFL.txt).

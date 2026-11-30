# MixSim

English | [日本語](README.ja.md)

A web app (UI in Japanese) for browsing material mixes and their properties, built with Next.js, a Go REST API, and PostgreSQL. The sample subject is insulating concrete (perlite concrete).

**All values are fictional (not test results, recommended mix designs, standard values, or product data). Do not use them for design or construction.**

| Guide mode | Mix master |
|---|---|
| <a href="docs/images/guide.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/guide-dark.png"><img alt="A guide mode result: how much of the selected mix to make, with a table of material quantities and packages" src="docs/images/guide.png"></picture></a> | <a href="docs/images/mixes.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/mixes-dark.png"><img alt="The mix master: mixes grouped by type, with the quantity of each material per cubic meter" src="docs/images/mixes.png"></picture></a> |

## Features

- **Chat (mock):** ask questions using set phrasings. No AI or SQL runs.
- **Guide mode (mock):** pick the performance you need to get candidate mixes and material amounts (concrete only).
- **Mix and material masters:** lists and details.
- **Property data:** compare concrete and thermal insulation in tables and charts.

## Architecture

```mermaid
flowchart LR
    B[Browser] --> W[Next.js server]
    W -->|REST API| A[Go API]
    A -->|read only| D[(PostgreSQL)]
    T[api migrate / api seed] -->|tables and sample data| D
```

The Next.js server reads the data from the API each time the page is opened.

## Quick start

Docker is required. On a new machine, create the database first:

```bash
docker compose up -d db
docker compose run --rm --build migrate
docker compose run --rm --build seed
docker compose up -d --build
```

Open <http://localhost:3600/> (API health: <http://localhost:8600/health>). The database is for development only and has no published port. After the first time, `docker compose up -d` is enough.

## Documentation

The documents are in Japanese.

| Document | Contents |
|---|---|
| [docs/development.md](docs/development.md) | Dev container, checks, and data changes |
| [docs/api.md](docs/api.md) | REST API |
| [backend/migrations/0001_schema.sql](backend/migrations/0001_schema.sql) | Tables and views (sample data: [backend/seed/seed.sql](backend/seed/seed.sql)) |
| [docs/er-diagram.md](docs/er-diagram.md) | ER diagrams |
| [design-note.md](design-note.md) | Database design note |

## License

[MIT](LICENSE)

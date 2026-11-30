# MixSim

English | [日本語](README.ja.md)

A PostgreSQL database for material mixes and their properties, with a sample web UI in Japanese. The sample subject is insulating concrete (perlite concrete).

**All values are fictional (not test results, recommended mix designs, standard values, or product data). Do not use them for design or construction.** The UI does not connect to the database.

| Guide mode | Mix master |
|---|---|
| <a href="docs/images/guide.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/guide-dark.png"><img alt="A guide mode result: how much of the selected mix to make, with a table of material quantities and packages" src="docs/images/guide.png"></picture></a> | <a href="docs/images/mixes.png"><picture><source media="(prefers-color-scheme: dark)" srcset="docs/images/mixes-dark.png"><img alt="The mix master: mixes grouped by type, with the quantity of each material per cubic meter" src="docs/images/mixes.png"></picture></a> |

## Features

- **Chat (mock):** ask questions using set phrasings. No AI or SQL runs.
- **Guide mode (mock):** pick the performance you need to get candidate mixes and material amounts (concrete only).
- **Mix and material masters:** lists and details.
- **Property data:** compare concrete and thermal insulation in tables and charts (insulation is not in the database).

## Architecture

```mermaid
flowchart LR
    S[schema.sql] -->|run with psql| D[(PostgreSQL)]
    D -.->|copy, not synced automatically| J[js/data.js]
    J --> B[UI in the browser]
    M[js/mock-data.js] -->|UI-only placeholder data| B
```

There is no server or API.

## Quick start

Create the database in the dev container (`.devcontainer/`):

```bash
psql -U postgres -c 'CREATE DATABASE mix_simulator;'
psql -d mix_simulator -U postgres -v ON_ERROR_STOP=1 -f schema.sql
```

Run it on an empty database (PostgreSQL 15 or later). The dev container database is for development only (no password, no published ports).

The UI alone does not need the database:

```bash
python3 -m http.server 8000 --bind 127.0.0.1
```

Open <http://localhost:8000/>.

## Documentation

The documents are in Japanese.

| Document | Contents |
|---|---|
| [schema.sql](schema.sql) | Tables, views, sample data, and queries |
| [docs/er-diagram.md](docs/er-diagram.md) | ER diagrams |
| [design-note.md](design-note.md) | Database design note |

## License

[MIT](LICENSE)

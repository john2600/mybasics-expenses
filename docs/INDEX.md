# Documentation — MyBasics-Expenses

| Document | Contents |
|---|---|
| [../README.md](../README.md) | Getting started, endpoints and curl examples |
| [../CLAUDE.md](../CLAUDE.md) | Guide for working on the repo (commands, modules, conventions) |
| [ARCHITECTURE.md](ARCHITECTURE.md) | Layered pattern, data model and conventions |
| [API_MOVEMENTS_MULTI_CATEGORY.md](API_MOVEMENTS_MULTI_CATEGORY.md) | `GET /movements` with several categories — request, response and the breaking change for clients |
| [EMAIL_SENDER.md](EMAIL_SENDER.md) | Sending email over SMTP (Mailtrap sandbox), configuration and Docker |
| [API_INGESTION.md](API_INGESTION.md) | Reading transaction notification emails into movements: endpoint, deduplication, configuration |
| [../DOCKER.md](../DOCKER.md) | Using Docker Compose (services, ports, variables) |
| [../ROADMAP.md](../ROADMAP.md) | Current state and future ideas |

## Generated documentation

The project includes skills for generating more extensive documentation:

- `generate-docs` — full technical documentation (APIs, architecture, installation).
- `generate-user-manual` — end-user manual (flows, glossary, FAQ).

# Capataz docs

Capataz is a desktop container for web services (Gmail, WhatsApp, Slack, Asana, Harvest) built with MyGo.

## Layout

- `adr/`: architecture decision records. One file per decision, numbered, never edited after acceptance except for status.
- `plans/`: implementation plans and spike checklists. Start at [plans/0000-roadmap.md](plans/0000-roadmap.md).
- `designs/`: design notes for features that need more than an ADR.
- [configuration.md](configuration.md): per-service `services.json` options.
- [recipes.md](recipes.md): per-service recipes (userscripts, CSS, and the isolated `capataz` Go bridge).

## Conventions

- One paragraph per line. Do not wrap prose.
- Record decisions as ADRs when they close a choice. Record open work as a plan.
- Link sources and upstream docs instead of copying them.

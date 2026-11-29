# Colmena

**A deterministic orchestration framework for AI agents that do go-to-market work.** Code and rules decide what happens, to whom, and when. Language models only fill bounded slots: score with a rubric, extract a fact, classify a reply, draft a message. Humans approve everything that leaves the building.

> **Status: phase 2 (qualify) working.** Built so far: SQL Server store, leased job queue with parallel workers, account state machine, hash-chained audit log, budget governor; discovery from INEGI's business directory (DENUE) and SEP's school catalog (SIGED); enrichment from Google Places and a polite website crawler; a Claude extraction step whose output is checked word for word against the crawled text; a deterministic, versioned scoring rubric; and meeting briefs passed through a claims lint. Outreach (policy engine, approvals, sending) is not built yet. Follow along in [docs/ROADMAP.md](docs/ROADMAP.md).

## Why

Small software companies rarely fail for lack of product. They fail because nobody has time to find the person who can buy it. Colmena was built for a two-founder SaaS company in Guadalajara, Mexico, that sells restaurant ordering and school management software. The people met on site are staff, not owners, and there is no budget for a sales team.

The obvious approach, an "org chart" of agents that delegate to each other in natural language, is hard to debug, impossible to audit and expensive to run. Colmena takes the opposite approach:

- **Deterministic core, probabilistic leaves.** Control flow is code and rules-as-data. Every model call is a typed step with a JSON schema, a validator, a cost record and a deterministic fallback.
- **One state machine per account.** An account moves from discovered to qualified to contacted to meeting only through guarded transitions. No agent can skip a step.
- **Policy before every outbound action.** Suppression lists, touch caps, send windows, volume ramps, bounce kill switches and capacity limits are versioned YAML rules with ids and reason codes, evaluated identically every time.
- **Claims as citations.** Drafts may only state product facts by referencing entries in a claims registry. A deterministic check rejects any draft that cites an unknown claim.
- **Humans decide.** Every message, post or spend becomes an approval item. A template graduates to auto-send only when a rule says its measured reply and complaint rates earned it.
- **Everything is replayable.** Transitions, policy decisions and model calls (model id, prompt hash, input, output, cost) go to an append-only log, so any run can be replayed with recorded outputs and every decision explained.

```mermaid
flowchart LR
    S[Sources<br/>public registries, maps, websites] --> P[Prospecting<br/>discover, enrich, score]
    P --> D[Drafting<br/>brief, message, demo asset]
    D --> G{Policy engine}
    G -->|allow| A[Approval inbox<br/>founders]
    G -->|deny or defer| L[(Audit log)]
    A -->|approved| M[Mailbox<br/>Microsoft Graph]
    M --> X[Prospects]
    X -->|replies| R[Reply handling<br/>classify, book meeting]
    P & D & R --> DB[(State store<br/>SQL Server)]
    A --> DB
```

## Documentation

- [Architecture](docs/ARCHITECTURE.md): state machine, job model, step contracts, policy engine, approvals, budget governor, audit and replay
- [Plan](docs/PLAN.md): the first deployment (segments, scoring rubric, data sources, outreach policy, metrics and research questions)
- [Roadmap](docs/ROADMAP.md): phases and the result that closes each one
- [Outreach policy](policy/outreach.yaml): the deterministic rules, as data

## Building

Requires Go 1.26 or newer.

```sh
go build ./cmd/colmena
./colmena migrate               # create the database and apply migrations
./colmena discover schools      # enqueue discovery jobs (DENUE + SIGED)
./colmena work                  # run the queue, then merge records of the same campus
./colmena report sizing         # accounts by size band and contact coverage
./colmena audit verify          # check the audit hash chain
```

Settings come from the environment or `private/.env`: `COLMENA_DB_SERVER` (default `localhost`, Windows authentication), `COLMENA_DB_NAME` (default `Colmena`) and `DENUE_TOKEN` (free from INEGI).

## License

[Apache-2.0](LICENSE)

## About this repository

Colmena is developed in the open as a reference implementation and as the basis for a write-up on agent-run go-to-market for very small companies. Business-specific data (prospect lists, pricing, credentials, contact details) is never committed.

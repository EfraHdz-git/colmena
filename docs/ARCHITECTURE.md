# Architecture

Colmena is a set of pipelines around one state store. Each pipeline stage is a worker that leases a job, performs one step, records what happened and enqueues the next job. Agents never talk to each other. They are functions called by the engine, and the engine decides what happens next.

## 1. Design rules

1. **Control flow is never generated.** Which account is processed, which step runs next, who is contacted, when and how often: all of it is code or versioned rules. A model can change the content of a step, never the path.
2. **Every model call has a contract.** Typed input, JSON schema output, a validator, a bounded retry, a deterministic fallback, and a recorded cost.
3. **Every outbound action passes the policy engine, then a human.** Policy can deny or defer on its own. Only a person (or a rule that a person approved, with evidence) can allow an action to reach the outside world.
4. **The state store is the memory.** Workers are stateless. A crash loses at most one leased job, which is retried.
5. **Everything is explainable after the fact.** Each decision carries a rule id or a model-call id that can be looked up in the audit log.

## 2. Components

| Component | Package | Responsibility |
| --- | --- | --- |
| Store | `internal/store` | SQL Server schema and queries: accounts, contacts, signals, touches, approvals, meetings, jobs, audit |
| Account state machine | `internal/state` | Allowed transitions and their guards |
| Job queue | `internal/jobs` | Leased jobs with idempotency keys, retries, backoff and a dead-letter state |
| Scheduler | `internal/schedule` | Enqueues periodic work (discovery refresh, follow-up due checks, daily digest) |
| Step runtime | `internal/steps` | Runs model steps under their contracts; records every call |
| Policy engine | `internal/policy` | Evaluates rules-as-data before outbound actions |
| Claims registry | `internal/claims` | Approved product facts; validates citations in drafts |
| Approvals | `internal/approval` | Approval items, decisions, template graduation |
| Budget governor | `internal/budget` | Per-pipeline monthly caps; pre-call estimates and post-call reconciliation |
| Audit | `internal/audit` | Append-only, hash-chained event log; replay |
| Connectors | `internal/connectors/...` | Public registries, maps data, web crawler, mailbox, model provider; each behind an interface with a fake for tests |
| Inbox UI | `internal/ui` | Phone-friendly approval inbox and daily digest |

## 3. Account state machine

An account (a school, a restaurant, a partner) is the unit of work. It changes state only through the engine, and each transition has guards.

```mermaid
stateDiagram-v2
    [*] --> Discovered
    Discovered --> Enriched: enrichment step
    Enriched --> Disqualified: hard rule or score below threshold
    Enriched --> Qualified: score at or above threshold
    Qualified --> ContactFound: decision-maker found and channel verified
    Qualified --> ChampionPath: no decision-maker found
    ContactFound --> BriefReady
    ChampionPath --> BriefReady
    BriefReady --> AwaitingApproval: draft passes policy
    AwaitingApproval --> BriefReady: rejected with edits requested
    AwaitingApproval --> Contacted: approved and sent
    Contacted --> AwaitingApproval: follow-up due and touch cap not reached
    Contacted --> Replied: reply received
    Contacted --> Dormant: touch cap reached, no reply
    Replied --> MeetingBooked: interested
    Replied --> Nurture: not now
    MeetingBooked --> Won
    MeetingBooked --> Lost
    Disqualified --> [*]
    Dormant --> [*]: purged after retention window
```

Any state can move to **Suppressed** (opt-out, hard bounce, wrong person, legal request). Suppressed is terminal and is checked by the policy engine before every outbound action, including for other accounts that share the same address or domain.

## 4. Job model

Jobs live in the same database as the state they change, so a step and its state transition commit in one transaction.

- **Leasing.** A worker claims a job with `UPDATE TOP (1) ... WITH (UPDLOCK, READPAST)`, setting a lease that expires. An expired lease returns the job to the queue.
- **Idempotency.** Every job has a key derived from its account, stage and attempt context. Re-running a job never sends a second email or charges a second model call for the same input; results are looked up by key first.
- **Retries.** Exponential backoff with jitter up to a per-stage maximum, then `dead`. Dead jobs appear in the digest.
- **Ordering.** Stages are independent workers, so a slow stage never blocks the others.

## 5. Step contracts

A step is the only place a model is called. Its definition is code:

```go
type Step[In any, Out any] struct {
    Name       string        // e.g. "score.school.v3"
    Model      ModelTier     // Small (classification, scoring) or Large (briefs, drafts)
    Prompt     PromptRef     // versioned template; its hash is recorded on every call
    Schema     *jsonschema.Schema
    Validate   func(In, Out) error  // business checks beyond the schema
    Fallback   func(In) (Out, bool) // deterministic answer when the model fails
    MaxRetries int
}
```

The runtime does, in order:

1. Ask the budget governor for an estimate and a reservation. No reservation, no call.
2. Render the prompt; compute input and prompt hashes; look up a cached result for the same hashes.
3. Call the model with structured output; validate against the schema, then `Validate`.
4. On failure, retry up to `MaxRetries` with the validation error fed back; then use `Fallback` or fail the job.
5. Record model id, hashes, tokens, cost, latency, output and outcome in the audit log; reconcile the budget.

Examples of steps: `extract.school_payment_method`, `score.restaurant`, `find.decision_maker`, `brief.account`, `draft.intro_email`, `classify.reply`.

## 6. Policy engine

Rules are YAML, versioned with the code, and evaluated in a fixed order before any outbound action. Each rule has an id, a tier and a reason code, so every block is explainable.

Outcomes:

| Outcome | Meaning |
| --- | --- |
| `deny` | The action never happens (suppressed address, touch cap reached) |
| `defer` | Not now; retry at a computed time (outside send window, daily cap reached) |
| `require_approval` | Goes to a human (the default for all outbound actions) |
| `allow` | Proceeds without a human; only reachable through graduation rules |

The most severe outcome wins. Critical rules cannot be disabled by configuration, and if the policy file fails to load, the engine keeps the last valid version and denies new outbound actions until it is fixed. See [policy/outreach.yaml](../policy/outreach.yaml).

Kill switches are rules too: when bounce rate, complaint signals or provider throttling cross a threshold, a rule flips the whole outbound pipeline to `deny` and the digest says why.

## 7. Claims as citations

Hallucinated product promises are the most damaging failure in sales outreach. Colmena removes free-form product claims from drafts:

- The claims registry is a versioned list of facts, each with an id, wording variants, a status (`available`, `adapt_with_customer`, `not_offered`) and the segments it applies to.
- The drafting step outputs structured content: greeting, observation about the business, claim ids, call to action. A renderer turns it into text.
- A deterministic check rejects drafts that cite unknown or `not_offered` claims, or that mention product capabilities outside the cited claims (a keyword lint over a curated capability vocabulary).
- `adapt_with_customer` claims render with honest wording ("we would build this with you") and can never be rendered as available.

## 8. Approvals and graduation

Every outbound action becomes an approval item with the draft, the brief, the score and its reason, the policy trace and the projected cost. A founder approves, edits or rejects; edits are stored as training and evaluation data.

A template (segment + step version + prompt hash) can **graduate** to `allow` only through a rule such as: at least 50 approved sends, edit rate under 10%, complaint rate zero, reply rate at or above the segment median. Graduation is itself an approval item, and any change to the prompt or model resets it.

## 9. Budget governor

Each pipeline has a monthly cap. Every external call (model, maps data, scraping actor, email verification) is priced before it runs from a price table, reserved, and reconciled afterwards with the real cost. When a cap is reached, jobs in that pipeline are deferred to the next period and the digest reports it. A global hard cap stops all paid calls.

## 10. Audit and replay

The audit log is append-only and hash-chained (each entry includes the hash of the previous one), so tampering is detectable. It records state transitions, policy decisions with rule ids, approval decisions, and every model call.

Replay runs a past job against the recorded model outputs instead of the live model. It answers "why did this account get this email" exactly, and it lets a new prompt or rule version be compared against history before it ships.

## 11. Evaluation

Each model step has a golden set taken from founder decisions: accounts they qualified or rejected, replies they classified, drafts they approved unchanged. A new prompt or model must match or beat the current version on its golden set before it is promoted. Results are stored with the step version, so the write-up can report how each step improved over time.

## 12. Deployment

A single Go binary runs the workers, scheduler and inbox UI as one service on an existing Linux host, with SQL Server as the store. Connectors read credentials from the environment. Nothing in this repository contains credentials, prospect data or business pricing.

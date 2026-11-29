# Roadmap

Each phase ends with a concrete result that can be shown, not a list of merged code.

| Phase | Scope | Closes when |
| --- | --- | --- |
| 0. Design | Architecture, plan, policy format, repository scaffold | This repository builds in CI |
| 1. Discover and size | Store schema, job queue, DENUE and education-statistics connectors, account state machine up to `Enriched` | A sizing report: private preschool and primary schools in the Guadalajara area, grouped by enrollment band |
| 2. Qualify | Step runtime with contracts, budget governor, website crawler, scoring and decision-maker steps, briefs, golden sets | 200 qualified school accounts with briefs, scored and reviewed by the founders |
| 3. Gate and send | Policy engine, claims registry, approval inbox, Microsoft Graph connector (dry-run, then live), suppression | First approved emails sent under every rule in `policy/outreach.yaml` |
| 4. Close the loop | Reply classification, booking, meeting briefs, demand log, daily digest, metrics | First meetings booked; metrics table populated |
| 5. Second segment | Maps reviews and pain mining for restaurants and bars; personalized menu demos; exploration tracks | Restaurant outreach live; demo-asset experiment running |
| 6. Partners, investors, write-up | Partner track, monthly investor update generated from metrics, replay and evaluation reports | Paper draft with real results |

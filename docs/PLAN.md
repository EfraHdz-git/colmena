# First deployment plan

Colmena's first deployment serves a two-founder software company in Guadalajara, Mexico, with two products: QR ordering and payments for restaurants and bars, and a management system for private schools (tuition collection, prepaid cafeteria wallet, parent portal, communication, academics). This document describes what the system does for that company. Business specifics such as pricing, prospect lists and contact details are kept out of this repository.

## The problem

Sales happen by walking into the business. The people met on site (waiters, managers, school staff) like the product but cannot approve it, and owners and directors are rarely present. The company cannot hire sales or marketing staff.

The offer is consultative: the company installs the system, studies how the business works today and adapts the product to it. So the critical step is the first meeting with the owner, and that is what Colmena exists to produce.

## Tracks

All tracks share the same store, policy engine and approval inbox, and differ in volume and goal.

| Track | Segments | Volume | Goal of contact |
| --- | --- | --- | --- |
| Core | Private schools with preschool and primary levels; table-service restaurants and bars | Hundreds of accounts | Diagnostic visit, then installation |
| Exploration | Language schools; food courts and hospital or university cafeterias; airport food concessions (research only at first) | Dozens, deep research per account | Design partner: build the missing piece together |
| Partners | Accountants serving schools and restaurants, school and restaurant associations, uniform suppliers, POS installers, payment providers | Dozens | Referral agreement |
| Investors | Pre-seed and seed funds and angels in Mexico and Latin America | 30 to 50 names | Relationship first; a monthly update generated from Colmena's own metrics |

Partner and investor messages are always written or approved personally by a founder, never sequenced.

## Territory

Guadalajara metropolitan area: Guadalajara, Zapopan, San Pedro Tlaquepaque, Tonalá, Tlajomulco de Zúñiga and El Salto.

## Scoring rubric

Because the product is adapted to each customer, fit means pain, ability to pay and a reachable owner, not feature completeness.

| Dimension | Weight | What raises it |
| --- | --- | --- |
| Pain | 30 | Visible signs of the problem the product solves |
| Ability to pay | 25 | Enrollment or employee band, review volume, price level |
| Reachable decision-maker | 20 | Owner or director named in a public source, with a verified business channel |
| Build gap | 15 | Ready (15), configuration only (11), small build (6), new product (2) |
| Reusability | 10 | How many other prospects would want the same adaptation |

Core accounts need 70 or more to enter outreach; exploration accounts are reviewed by hand from 55. Every score carries a one-line reason shown in the approval inbox.

### Pain signals by segment

| Segment | Strong signals | Skipped or routed elsewhere |
| --- | --- | --- |
| Private schools | Tuition paid by bank deposit plus a photo of the receipt, or cash; spreadsheets; no parent app; on-site cafeteria or uniform sales | Public schools; levels the product does not serve yet; networks where a head office decides (handled separately) |
| Restaurants and bars | Table service with groups; many reviews; reviews mentioning slow bills, absent waiters or splitting the bill | Counter service (routed to a simpler product); chains; operations that depend on features not offered |
| Language schools | Recurring monthly or by-level cycles; payments by deposit | Online-only academies |
| Food courts and cafeterias | Lines at peak hours; cash-heavy service | Single stands |

## Prospecting stages

1. **Discover.** Every business in the target activity codes and municipalities from the national business directory.
2. **Enrich.** School enrollment by level from public education statistics; ratings, reviews, hours and website from maps data; a polite crawl of the business website for menus, admissions and payment pages and software in use.
3. **Qualify.** Hard rules drop closed, too small and chain locations; a small model scores the rest with the rubric.
4. **Find the decision-maker.** In order: the website, the public school registry, a web search for the owner or director. If none is found, the account takes the champion path: outreach goes to the reachable contact, with a demo built to be forwarded to the owner.
5. **Verify the channel** right before the first send.
6. **Write the brief:** the business, its likely pain, the hook, the build gap, the demo asset to prepare and the suggested channel.

### Data sources

| Source | Access | Used for |
| --- | --- | --- |
| DENUE, INEGI's national business directory | Free API with a registered token | The universe of businesses by activity code and municipality; employee band; sometimes phone, email, website |
| Public education statistics (school catalog and enrollment by school) | Free open data | Enrollment per level; levels offered |
| Business websites | Own crawler, respecting robots.txt and a low request rate | Menus, admissions and payment pages, staff pages |
| Google Places API | Paid per call | Rating, review count, hours, website, phone |
| Apify maps scraping actors | Paid per result | Review text for pain mining; bulk listing for food courts and airports |
| Email verification service | Paid per address | Bounce prevention |

Not used, by decision: scraping of Facebook, Instagram or LinkedIn.

## Outreach

Outreach is personal email from a named founder's own Microsoft 365 mailbox on the company domain, sent through Microsoft Graph at human volume. The domain already signs mail with DKIM under a strict DMARC policy. Bulk email services are not used: their terms require opted-in recipients, and the company's transactional email must stay protected.

Each outreach package contains a short plain-text email in Spanish built from the claims registry, a personalized demo asset (the restaurant's own menu loaded in the product, or a school-branded console sized from its public enrollment), and the offer of a diagnostic visit.

The rules below are enforced by the policy engine ([policy/outreach.yaml](../policy/outreach.yaml)):

1. Only accounts at the score threshold, and only addresses the business published itself.
2. Every message approved by a founder; templates graduate to auto-send only with evidence.
3. At most three touches per account, 5 to 7 days apart; any reply stops the sequence; one contact per account at a time.
4. A permanent suppression list for opt-outs, bounces and "wrong person" replies.
5. Plain text, a real signature and postal address, an explicit "reply no and I will not write again", no tracking pixels, no fake reply subjects.
6. A ramp from 10 to a ceiling of 40 messages per day, weekdays 9:00 to 18:00 local time, randomly spaced.
7. Automatic pause on bounce rate above 3%, any spam signal, or provider throttling.
8. Outreach slows when the founders' weekly meeting capacity is full.
9. A privacy notice explains the public sources used and how to request removal, as required by Mexico's personal data protection law (LFPDPPP); prospects who never reply are deleted after six months.

Replies are classified (interested, not now, wrong person, question, opt-out). Interested replies get a drafted answer with a booking link for approval; opt-outs go straight to suppression. Meeting notes are logged with the features requested, which builds a demand log for the product roadmap.

## Metrics and research questions

Every run is logged from day one so the results can be published.

1. Can agents find the real decision-maker of small Mexican businesses from public data, and how often?
2. Does a personalized demo asset raise reply and meeting rates over a plain personal email? (Randomized within each segment.)
3. What does one qualified meeting cost in money and founder minutes, compared with walk-in visits?
4. Do pain signals mined from reviews and websites predict who replies and who buys?
5. Can a high-respect outreach policy keep complaints near zero while still producing meetings?

| Metric | Definition | First target (to calibrate) |
| --- | --- | --- |
| Decision-maker found rate | Qualified accounts with a named owner or director | 50% schools, 25% restaurants |
| Reply rate | Replies of any kind per account contacted | 8 to 15% |
| Meeting rate | Meetings booked per account contacted | 3 to 5% |
| Meeting to installation | Installations per meeting held | 20 to 30% |
| Cost per meeting | Data, model and tool spend per meeting booked | Under 15 USD |
| Founder minutes per meeting | Approval and editing time per meeting booked | Under 30 |
| Complaint rate | Spam reports or hostile replies per message | Under 0.1% |
| Claims accuracy | Messages later found to overstate the product | Zero |

## Cost envelope

The system runs on infrastructure the company already has. Estimated variable spend is 35 to 115 USD per month (models, maps data, scraping, email verification), with a hard cap of 150 USD enforced by the budget governor.

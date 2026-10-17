# Clickpe internship assignment: project context and decision record

Last updated: 2026-10-17 (Asia/Kolkata)

## How to use this file

Read this file before architecture or implementation work. It preserves the assignment, confirmed decisions, reasoning, and unresolved questions across conversations.

Update it as the user resolves doubts or makes decisions. Keep confirmed decisions separate from recommendations and open questions. Do not silently turn a suggestion into a requirement. When a decision changes, update the affected sections and append a dated change-log entry.

Current phase: complete local pipeline verified; optional AWS deployment and candidate submission deliverables remain.

UI update (2026-10-17): minimal upload form, compact progress, expandable rule details; removed repeated explanatory copy. Explicit assumptions and conditional-match labels retained. Browser checked at 320/768/1024/1440 widths; upload API regression passed.

Latest microtask (2026-10-17): AWS adapters/configuration and README implemented (migration 012). Signed conditional S3 uploads, exact-version reads/binding, SQS partial failures, invalid-file acknowledgment and duplicate delivery are tested. Linux ARM64 Lambda/relay binaries built. AWS stack not deployed. Full local 10,000-profile run: 40 pages, 30,000 pairs → 16,778 conditional matches; duplicate delivery retained one event/run. Invalid browser upload left zero rows/events. Live SES digest received; all three Gateway interpretations validated, repeated cache hit, reported cost $0.0016452. Video, collaborator invitations and submission remain candidate actions.


End-to-end architecture proposal: [ARCHITECTURE.md](ARCHITECTURE.md). Read alongside this record before coding.

## Working agreement: user-led microtasks

2026-10-17 execution override: the user explicitly authorized executing the agreed remaining microtasks sequentially, committing/pushing each, without stopping for routine review. Keep explanations/comments concise. Credentials and consequential access changes still follow applicable tool confirmation rules.

- Commit and push each completed microtask to `https://github.com/groverInnovate/Loan_Eligibility_Engine.git` with a focused commit message. Keep secrets and offline resources excluded.

Explicit user instruction, 2026-10-16: understanding and ownership of technical decisions matter more than simply producing a working submission. The user must be able to explain and defend the implementation in an interview.

- Work on one small, explicitly agreed microtask at a time. Do not implement the entire system or start the next task automatically.
- Before coding, explain the task's purpose, proposed scope/files, important tradeoffs, and acceptance criteria. For an already explicit coding task, proceed within that scope; do not ask redundant permission for routine edits/checks.
- Keep docs, explanations, and code comments concise; add comments only where needed. Avoid unnecessary complexity.
- Keep changes small and reviewable. Do not bundle unrelated refactoring, dependencies, infrastructure, or later workflow features into a task.
- Explain new concepts at the point of use. Identify important assumptions and unresolved decisions; the user owns material technical choices.
- After each task, report what changed, how it works, appropriate verification and results, limitations, and interview-relevant reasoning. Point to the code that demonstrates those ideas.
- Pause for the user's review/questions and next instruction before starting another microtask. A broad roadmap is context, not authorization to execute it all.
- Update this record when the user makes decisions; keep architecture, research, and implementation status consistent.
- Do not claim code is understood merely because it passes tests. Encourage code walkthroughs and reasoning about failures without presenting a compulsory quiz.
- Do not deploy, provision resources, send emails, invite collaborators, or submit the assignment merely because these are future deliverables; act when the user explicitly reaches/authorizes the relevant microtask.

Continuation entry point: [HANDOFF.md](HANDOFF.md).

## 1. Project overview

Assignment: **The Loan Eligibility Engine (Engineering Intern)** for Clickpe (YC W23).

Build an automated system that:

1. Accepts a bulk CSV of user profiles through a minimal UI.
2. Parses, validates, and persists users in PostgreSQL.
3. Discovers personal-loan products and eligibility criteria from 2–3 public financial websites.
4. Matches newly imported users with products they may qualify for through an optimized filtering pipeline.
5. Stores matches and sends personalized notifications to controlled test inboxes.

This is an indicative eligibility system, not a lender's final approval system. Missing user facts or unpublished product criteria must not be invented or silently treated as satisfied.

Assignment source:
https://docs.google.com/document/d/1gmnu-jAi7ngxQK-iL3SkrdIcXPS72ypEgMHfVj8ShCM/edit

Sample CSV:
https://drive.google.com/file/d/1KBaZRkfr7T2kVBKSr_2fr7v2tTe6f8qu/view

## 2. Assignment requirements

### Technology and ingestion

- Backend must use Python or Go. **We chose Go.**
- AWS framework specifies Lambda, RDS for PostgreSQL, and SES. API Gateway is optional.
- Local deployment is acceptable; public AWS deployment is a bonus. Cloud spending is not expected by the assignment.
- Use self-hosted n8n in Docker, with Docker Compose configuration.
- Use an accessible LLM API for specific AI tasks; paid model access is not required.
- Provide `serverless.yml` for the required AWS infrastructure.
- CSV ingestion must be robust, scalable, and event-driven rather than relying on a large synchronous upload-and-process API request.
- Persist imported users in a dedicated PostgreSQL table.
- Provide a minimal CSV-upload UI.

### n8n Workflow A: loan product discovery

- Run on a schedule, such as daily.
- Crawl 2–3 selected public financial websites.
- Extract product name, interest rate, eligibility criteria, and other useful product details.
- Store structured products in `loan_products`.
- Adapting automatically to changing website layouts is optional.

### n8n Workflow B: eligibility matching

- Start through a webhook after a CSV batch is successfully processed.
- Fetch the newly imported users and available loan products/criteria.
- Implement the core matching pipeline within n8n, including SQL executed from n8n where appropriate.
- Save successful user–product relationships in `matches`.
- Implement the **Optimization Treasure Hunt**: a multi-stage pipeline reducing candidate pairs before expensive LLM qualitative checks. Do not call an LLM for every user–product pair.
- The brief explicitly permits a SQL pre-filter followed by more complex n8n checks.

### n8n Workflow C: notifications

- Start after Workflow B completes.
- For users with new matches, construct personalized emails listing matched products.
- Send through the **AWS SES node in n8n**.
- Never send to sample CSV addresses. Use aliases of an inbox controlled by the developer.
- Demonstrate an actual received email in the video.

### Deliverables and submission

- Private GitHub repository containing source code and configuration.
- Invite these exact GitHub usernames as collaborators:
  - `ujjwalkala-clickpe`
  - `HarshSrivastav-Dailype`
  - `ManishBiswal-clickpe`
  - `tushar-clickpe`
- `serverless.yml`.
- `docker-compose.yml`.
- Exported JSON for each n8n workflow.
- Comprehensive `README.md` with architecture diagram, setup/deployment steps, AWS/database credentials configuration in n8n, crawling strategy, and optimization/design decisions.
- A 5–10 minute video explaining workflow nodes and showing the complete live pipeline and received email.
- Submit repository and video links within **72 hours of receiving the assignment email**. Actual email receipt time and deadline have not been supplied.
- Submission form:
  https://docs.google.com/forms/d/e/1FAIpQLSe1ET4U8rOcPM3VGJ8fT5HhigTO9fKuDlsB_wHtB5acWys9XQ/viewform

Evaluation: n8n workflows/optimization 30 points; backend/code quality 30; cloud architecture/integration 20; documentation/presentation 20.

The assignment explicitly expects the candidate to understand and explain the built system. The user intends to use AI for coding and learn concepts as needed; prioritize explainable implementation over unnecessary sophistication.

## 3. Confirmed decisions

### D1: Go backend

Use **Go** for ingestion and backend infrastructure-facing functions.

The user deliberately chose Go despite having no prior backend experience with either Go or Python. Their motivation includes learning Go and building a system in it. Do not revisit the language choice without a concrete reason.

Go's explicit types, compilation, streaming support, and concurrency tools are useful. Language choice alone does not earn architectural quality or performance; database access patterns and reliability matter more for this workload.

### D2: Target AWS deployment, with local development

The intended target is a complete AWS-hosted demonstration that reviewers can access. Develop a reproducible local setup first and preserve it for reviewer reproduction.

AWS account creation, service availability, credit eligibility, budget, region, instance sizes, domain, and reviewer availability duration are **not yet confirmed**. No resources have been provisioned or spending authorized by this file.

A public deployment means exposing the intended application entry point, not exposing PostgreSQL or an unauthenticated n8n editor.

### D3: Option 1 for scalable ingestion

Use **direct-to-S3 upload with temporary upload authorization, followed by S3 → SQS → Go Lambda → RDS PostgreSQL**.

This selection is explicitly confirmed by the user.

Conceptual flow:

```text
Browser → Go upload-authorization API → batch ID + temporary upload permission
Browser → private S3 bucket (CSV bytes go directly to storage)
S3 object-created event → SQS ingestion queue → Go ingestion Lambda
Go ingestion Lambda → validate/stream CSV → PostgreSQL persistence
Successful committed batch → reliable delivery to n8n matching webhook
n8n Workflow B → matches → Workflow C → SES → controlled test inbox
```

The API transports small control messages. It does not proxy the CSV bytes. Queue messages contain object identity/location and job metadata, not the file contents.

#### Why this pattern

- Separates file transfer from database processing and browser request lifetime.
- Stores the source file durably for investigation and replay.
- SQS buffers upload bursts and allows bounded worker concurrency to protect PostgreSQL.
- Retry and dead-letter handling make failures visible and recoverable.
- Fits the assignment's explicit event-driven ingestion requirement.

#### Limits behind the assignment warning

As checked in AWS documentation during discussion:

- API Gateway HTTP API payload limit: 10 MB.
- Synchronous ordinary Lambda invocation payload limit: 6 MB, including its event wrapper. Encoding can further increase payload size.
- API Gateway HTTP API maximum integration timeout: 30 seconds.
- Ordinary Lambda function maximum execution duration: 15 minutes.
- Regional/private REST APIs have different timeout increase options; do not generalize the HTTP API timeout to every API Gateway configuration.

Uploading and parsing in one synchronous request can time out while processing continues, making client retries ambiguous. Returning early while still proxying the CSV does not remove payload limits.

Recheck current AWS quotas before implementation if exact limits affect the design.

#### Implementation requirements for the chosen pattern

- Create a stable `batch_id` and track each import independently.
- Use unique S3 object keys. Bind processing to the intended immutable object identity/version; resolve overwrite/reuse behavior explicitly.
- Temporary upload URLs are not inherently single-use. Do not assume URL expiration prevents reuse before expiry.
- Keep S3 private. Use short-lived, narrowly scoped upload permission; validate uploads server-side.
- Decide presigned PUT versus presigned POST and how size/checksum restrictions will be enforced.
- Trigger only for the intended incoming-object prefix and relevant completed object creation events.
- Expect at-least-once delivery, duplicate events, and possible out-of-order events.
- Make processing idempotent with database constraints and transactional state transitions. SQS does not make database writes exactly-once.
- Stream CSV rows using Go rather than reading the entire file into memory.
- Validate headers, required fields, value formats, and chosen business constraints.
- Write efficiently using batches or PostgreSQL `COPY` into staging followed by merge. Exact persistence approach remains open.
- Define all-or-nothing versus partial-valid-row acceptance explicitly. Never expose an incomplete batch to matching.
- Limit Lambda concurrency and per-invocation database connections based on database capacity.
- Configure SQS visibility timeout to account for worker execution/retries, with a dead-letter queue and replay procedure.
- Start with one file job per queue message. A queue of file jobs does not automatically parallelize one large CSV.
- For SQS batches containing multiple file messages, handle per-message failures correctly; batch size and partial-batch response configuration remain open.
- Track batch progress, accepted/rejected row counts, and useful error details.
- Provide status polling or another appropriate UI status mechanism. Distinguish uploaded, processing, completed, and failed.
- Do not mark database processing complete merely because upload succeeded.
- Notify n8n only after user persistence commits successfully.
- Persist the intent to trigger matching so a crash/webhook outage between database commit and delivery cannot silently lose a batch. Exact outbox/retry mechanism remains open.
- Authenticate the n8n webhook; use bounded retries and prevent duplicate matching.
- Keep identifiers in logs and metrics to connect upload, ingestion, matching, and notification.
- Define retention/cleanup for uploaded CSVs, failed jobs, and logs.

Illustrative states, not finalized schema:
`awaiting_upload → queued → processing → ingested → matching → completed`, with explicit failure states.

Multipart S3 upload is a future option for larger files or unreliable connections; it is not yet selected. It enables part-level transfer retries, not automatic CSV-processing parallelism. Do not split CSV at arbitrary byte boundaries because quoted fields can contain newlines.

#### Alternatives considered

1. **Chosen:** S3 direct upload → SQS → Go Lambda. Best balance for this assignment.
2. S3 direct upload → Go Lambda. Simpler credible design, but less explicit backlog buffering/control.
3. S3 → queued container worker, e.g. ECS/Fargate. Appropriate if jobs exceed ordinary Lambda runtime/resource constraints; extra operations are not currently justified.
4. Go upload server → storage → background worker. Valid, but server carries all upload traffic.
5. Synchronous API Gateway → Lambda upload and processing. Weak assignment fit because of coupled size/time/failure constraints.

### D4: Confirmed lender sources

The user selected **HDFC Bank, ICICI Bank, and Bajaj Finance** on 2026-10-16. Use the official pages documented in `WORKFLOW_A_SOURCE_RESEARCH.md`. The hybrid extraction approach and missing-data/conflict policy are accepted; exact selectors, schemas, and material source-discrepancy resolution remain implementation work.

### D5: Sample-data assumptions

For this assignment's supplied CSV, treat nationality as Indian and `monthly_income` as net monthly income, following the user's proposed assumptions. Document these as configurable demo/dataset assumptions, not observed or independently verified personal facts. Keep their provenance in matching explanations; do not silently apply them to arbitrary future uploads. Currency INR is a proposed accompanying dataset interpretation, to document explicitly.

Do not assume employment tenure, bank relationship, requested loan tenure, employer category, debt obligations, or a mapping from `Business` to a lender's accepted self-employed category. Those remain unknown unless explicitly provided or resolved by a documented rule.

## 4. Go and n8n responsibility boundary

### Batch-scoped persistence decision

User selected the local persistence microtask: keep profiles attached to their
batch, rejecting the entire import on any invalid row. The implemented key is
`(batch_id,user_id)` in `import_users`; IDs can recur across uploads and emails
are not unique. There is no global users/upsert policy yet. The caller now supplies a stable batch ID; duplicate deliveries reuse the saved
result. S3/SQS object binding and crash recovery remain later tasks.

The selected implementation buffers at most 250 profiles per parameterized INSERT
inside one whole-file transaction. It commits profiles and `ingested` status
together, or rolls back all profiles and separately records `failed`. This avoids
a separate staging table for the current local workload. It still retains IDs for
duplicate detection and holds a database transaction for the import duration.

Preserve the assignment's requirement that n8n orchestrates core business logic. Do not put matching entirely inside a Go service and leave n8n as a thin trigger.

| Responsibility | Intended owner |
|---|---|
| Upload authorization and ingestion/status API | Go |
| CSV parsing, validation, efficient persistence | Go + PostgreSQL |
| Ingestion job state and completion handoff | Go + PostgreSQL/AWS |
| Product discovery schedule, fetching, extraction orchestration | n8n Workflow A |
| Product normalization/validation and persistence | n8n nodes/code/SQL, with deliberate LLM use |
| Fetch imported users and products | n8n Postgres nodes |
| Numerical pre-filter | SQL invoked from n8n Workflow B |
| Additional eligibility logic and selective qualitative checks | n8n Workflow B |
| Save matches | n8n Postgres nodes |
| Email grouping, composition, controlled recipient routing | n8n Workflow C |
| Actual email sending | n8n AWS SES node |

n8n can access PostgreSQL directly; Go does not need to proxy every query. Use small webhook payloads such as `{ "batch_id": "..." }` rather than forwarding all imported profiles. Workflow B can invoke Workflow C directly after matching completes.

Workflow A hybrid extraction, Workflow B Option 1, and Workflow C ledger-based SES sending are selected. Exact n8n node configuration, rule schema, cache implementation, and operational wiring still require implementation validation.

## 5. Sample data observations

The supplied CSV was read and inspected:

- 10,000 records.
- Columns: `user_id,name,email,monthly_income,credit_score,employment_status,age`.
- 10,000 unique `user_id` values; 2,632 unique emails.
- Employment values: `Salaried`, `Self-Employed`, `Business`.
- Monthly income: 25,000–150,000.
- Credit score: 650–800.
- Age: 22–50.
- All observed records had seven fields in the initial inspection; this was not a substitute for full ingestion validation.

Important consequences:

- Do not use email as the unique user identity: multiple user IDs share email addresses.
- `name` exists in the actual CSV even though the brief's illustrative field list omits it.
- Location, debt, employment tenure, and other lender-specific facts are absent.
- Currency/units, missing criteria behavior, and employment-category interpretation must be explicit before eligibility logic is implemented.
- Source emails are test data and must never become actual notification destinations.

## 6. Deployment and cost context

Likely AWS components: S3, SQS plus dead-letter queue, Go Lambda functions, RDS PostgreSQL, SES, IAM, VPC/security groups, CloudWatch, and a small EC2 host with EBS for n8n Docker Compose. API Gateway HTTP API and frontend hosting details remain to be selected.

Local setup should offer a reproducible equivalent using Docker-based PostgreSQL and n8n, Go processes/emulation, and selected storage/queue substitutes. Specific emulator/tools are not chosen. Local PostgreSQL is the database engine, not actual RDS. Local services can still call real SES and LLM APIs.

A local email-capture tool does not satisfy the explicit requirement to demonstrate a real SES-delivered email. Verify SES sender and controlled test recipients early; sandbox restrictions affect recipients and sending limits.

Planning estimate discussed: **$35–55/month before credits** for a modest single deployment, no NAT gateway/load balancer, low demo traffic, and small single-instance n8n/RDS resources. Reserve another $5–15 for experimentation. These are rough allowances, not a quote or commitment.

- Target discussed: approximately 30 days of reviewer access; duration not user-confirmed.
- $100 of applicable signup credits should plausibly cover development/testing plus that period, subject to actual resource choices, eligibility, taxes, and credit terms.
- At the time of discussion AWS advertised $100 initial credits for eligible new customers, with opportunities for up to another $100. Verify actual account eligibility, expiration, plan restrictions, and service access.
- An external LLM API is a separate budget unless deliberately using an AWS service covered by applicable credits.
- Budget alerts are not a hard spending cap.
- Persistent EC2/RDS resources dominate demo costs; NAT gateways, load balancers, interface endpoints, excess logs, snapshots, and forgotten duplicate stacks can materially increase costs.
- Avoiding NAT requires deliberate networking design. Do not assume a VPC-connected Lambda gets internet access merely by placing it in a public subnet.
- Stopping RDS does not eliminate storage charges. Include cleanup instructions.

Do not choose exact instances or promise final cost until the region, network path, account restrictions, and measured memory/processing needs are known.

## 7. Open architecture questions

Resolve progressively with the user; do not block independent work unnecessarily.

1. Exact deadline based on assignment email receipt time.
2. AWS account/credits, plan, region, budget, SES access, and reviewer uptime period.
3. Frontend framework/hosting and upload/status endpoint exposure/authentication.
4. Presigned PUT versus POST, upload bounds, immutable object identity, and checksum handling.
5. CSV validation policy, rejected-row reporting, repeated-upload/user update semantics, and transaction/staging strategy.
6. Database schema, migration tooling, connection management, and indexes.
7. Secure network paths between Lambda, S3, RDS, SQS, and n8n without unnecessary recurring networking costs.
8. Reliable committed-ingestion-to-webhook delivery mechanism and duplicate matching protection.
9. Extraction approach, product evidence/provenance, freshness, and handling missing/conflicting criteria. Lenders are selected: HDFC, ICICI, Bajaj.
10. Matching stages, LLM purpose/provider, unknown-vs-failed eligibility semantics, caching, and measurable optimization.
11. Notification deduplication, safe test-alias routing, and failure/retry behavior.
12. n8n persistence, credentials, deployment version, execution retention, and workflow exports.
13. Verification plan, performance measurements, and demonstration script.

## 8. Workflow designs

### Workflow A: confirmed hybrid source-specific extraction

Accepted in the user's statement that all three workflows are decided on 2026-10-16: a bounded, source-specific hybrid crawler inside n8n using the three confirmed lenders. Detailed node/selector implementation remains to be built and verified.

- Separate page retrieval from eligibility interpretation. Browser rendering solves JavaScript delivery, not semantic correctness.
- Maintain an allowlisted registry of 2–3 official lender sources, with seed product/eligibility/rate URLs and bounded same-domain link discovery. An autonomous daily crawl does not require open-ended web search.
- Prefer ordinary HTTP fetching and HTML extraction. Use stable page sections/headings and site-specific adapters, rather than brittle positional selectors or regex against entire HTML.
- Use public structured data or a documented/public API if available and sufficient; do not assume eligibility criteria are present in structured metadata.
- Extract relevant text, then use deterministic parsing for unambiguous fields and schema-constrained LLM extraction for conditional prose where useful. Preserve evidence and validate all output before publication.
- Use browser rendering only if raw HTTP lacks necessary content; do not add a headless browser to every daily fetch by default. Managed extraction APIs add cost and provider dependency and are not currently selected.
- Honor access restrictions and crawling policies, set bounded timeouts/retries, respect rate-limit responses, and avoid login/application flows or bypassing blocks. Failure of one lender should not fail all sources.
- Store source URL, fetch timestamp, source content hash, evidence excerpts, extraction/schema version, and product/rule version. Hash normalized relevant content rather than navigation and dynamic page noise; re-extract when that content or extractor changes.
- Keep last known good product data on fetch/extraction failure, record the failed refresh, and apply an explicit freshness policy. An HTTP 200 can contain a challenge/error page and is not proof of extraction success.
- Preserve conditional rules: employment-specific income thresholds, net/gross income, monthly/annual units, inclusive/exclusive comparisons, geography, age-at-maturity, eligibility requirements versus recommendations, and interest rates advertised as 'starting from'.
- Missing numeric criteria remain unknown, not zero or an invented industry default. Unavailable user facts remain unverified.
- Conflicting lender pages require an explicit authority/review policy, not selecting the most permissive value. Schema-valid JSON does not prove facts are correct; evidence presence does not by itself prove semantic entailment.
- Proposed path: Schedule → source registry → bounded fetching → relevant HTML/text extraction → content-change check → deterministic/LLM interpretation → schema/evidence/semantic checks → versioned database upsert or review/failure record → crawl summary.
- Use a small archived-page fixture set for extraction regression checks; keep recorded demo fixtures explicitly distinct from successful live crawling.
- HDFC and ICICI official pages were inspected as illustrative candidates, not finalized sources. Successful retrieval by a research tool does not prove an n8n HTTP fetch will work from the deployment host.

Approach comparison: official structured feed/API (when available) is deterministic but often incomplete; source-specific HTML parsing is cheap and predictable but needs maintenance; HTML plus constrained LLM interpretation handles prose with validation/cost tradeoffs; browser rendering adds resource and operations costs; agentic web browsing is difficult to bound and unnecessary for the assignment's 2–3 sources.

### Source feasibility investigation, 2026-10-16

Detailed findings: [WORKFLOW_A_SOURCE_RESEARCH.md](WORKFLOW_A_SOURCE_RESEARCH.md).

Confirmed sources: HDFC Bank, ICICI Bank, and Bajaj Finance official pages. Browser inspection and plain HTTP checks found eligibility content in non-script HTML for all three initial pages; linked rate pages also returned HTTP 200 with usable text. Browser rendering is not currently justified. AWS-hosted n8n fetches and extraction regression checks remain untested.

Important refinements: ICICI 700+ is preferred rather than a hard minimum; its self-employed section refers to business instalment loans. Bajaj score cutoff is 650, its age cap applies at maturity, and no universal income minimum was verified in its basic table. HDFC primary eligibility states INR 25,000 net/month, but another official page describes customer-relationship-dependent thresholds; record and resolve that discrepancy rather than silently picking a permissive rule. Missing tenure/nationality/net-income facts cannot be inferred from our CSV. Source-specific evidence and conditional rules are necessary even though HTML retrieval is straightforward.

### Missing facts and conflicting criteria: confirmed policy

Discussed and explicitly accepted by the user on 2026-10-16. This is the matching policy to implement; exact table/column names remain open.

- Evaluate each hard criterion as pass, fail, or unknown. Preferences are separate from hard gates.
- A known, applicable hard failure excludes a pair; missing facts alone do not establish failure or success.
- Candidate statuses should distinguish no known failure but unresolved requirements from passing all published checked requirements. Neither status means lender approval.
- Keep conditional candidates in a separate, clearly labeled result category with outstanding requirements. Include conditional potential matches with passed checks and outstanding requirements in notifications; exact `matches` schema/status names remain to be finalized.
- Do not treat SQL NULLs as failed hard criteria. Exclude only definite failures and preserve unknown applicability for later stages.
- Employment tenure and bank relationship remain unverified. An LLM cannot infer them from age, name, salary, or score.
- For age-at-maturity, requested tenure is needed to evaluate a particular loan term. Optionally compute a supported feasible-tenure range from published term bounds and age, without inventing a requested tenure or claiming the full check passed.
- Distinguish customer-segment conditional rules from genuinely contradictory sources. Preserve all source evidence; prefer configured primary product-specific eligibility/rate sources over generic blogs, with review for material unresolved disagreement. Do not automatically choose the largest or smallest threshold.
- Hypothetical two-branch relationship rule (INR 25k for customers, INR 50k otherwise): an unknown-relationship user below 25k fails both; at >=50k passes the income requirement under both; in between is conditional. This is not a resolution of the observed HDFC page discrepancy.
- Notify with clear language such as potential matches, checks passed, and information still required. Avoid invented probabilities or unqualified eligibility claims.
- Assignment objective is likely-eligibility discovery/matching and workflow integration, not underwriting or recovering unavailable data. Reviewer preferences beyond the written brief are unknown; explain assumptions and limitations in the README/video rather than invent hidden requirements.

### Workflow B / Optimization Treasure Hunt: confirmed Option 1

Presented and explicitly selected by the user on 2026-10-16: Option 1, SQL pre-filter → deterministic n8n rules → selective cached LLM interpretation. The implementation details below guide the build; exact schemas, page sizes, and node configuration still require implementation validation.

Selected: SQL definite-failure pruning → deterministic conditional-rule evaluation inside n8n → optional deduplicated, cached LLM interpretation for genuinely semantic residuals → deterministic final classification and bulk persistence. Reuse validated rule interpretations from Workflow A. No routine LLM call per user–product pair, and no requirement to manufacture model calls when all available facts/rules are structured.

Proposed ranking for this workload:

1. SQL + n8n deterministic rules + selective versioned LLM interpretation/cache. Best assignment fit and extensibility, with careful fallback validation.
2. SQL + deterministic n8n rules, with all LLM interpretation in Workflow A. Simplest strong solution for current structured inputs; explain the brief's allowed alternative and selective-model design explicitly.
3. Almost entirely set-based SQL executed from n8n. Efficient for fixed rules but conditional logic and explanatory workflow structure become harder to inspect/maintain.
4. SQL pruning followed by LLM evaluation of every survivor. Better than every pair, but still redundant/costly and probabilistic for structured facts.
5. All deterministic pair checks inside n8n, using paged data and bounded arrays. Viable correctness/performance baseline for 10k users × 3 products, but transfers/evaluates more pairs outside the database.
6. Group users into exact decision-equivalent cohorts, evaluate each cohort/product, and fan out. An optional measured optimization, not an initial standalone replacement; safe equivalence keys require every relevant input and rule version. Approximate income/score buckets can change outcomes.
7. Go matching service/rule engine called by n8n. Capable technically but weak fit for the explicit in-n8n business-logic requirement; external rule engines add unjustified dependencies here.
8. Embedding/vector/ML top-k retrieval or agent per user. Weak fit for exact thresholds, potential false exclusions, and no training labels/need at this scale.
9. LLM for every pair (including batch prompts). Use only as a theoretical cost baseline; batching can reduce requests without reducing repeated pair judgments/token load.

Pipeline details to retain:

- Authenticated webhook receives `batch_id`; verify ingestion committed and atomically claim a matching run. Acknowledge only after durable acceptance; define recovery/lease/retry for interrupted runs. Duplicate delivery returns/resumes the existing run rather than creating duplicate work.
- Snapshot/select the complete active product-rule set for the run, preserve rule/product versions, and avoid mixing old/new criteria if Workflow A refreshes mid-run. Mark conflicting/stale products according to policy and report excluded coverage.
- Process users from this import using stable keyset pages, with immutable batch membership/user snapshots or explicit user-data versions. Do not fetch all history or hold an unbounded cross-product in n8n memory. Loop Over Items alone does not reduce memory if the entire dataset was already loaded.
- SQL handles batch selection, joins, typed/known mandatory bounds, safe employment gates, rule-version lookup, and set-based writes. Prune only definite failures; unknown values and unknown rule applicability survive. Preferred criteria must never become SQL hard gates.
- A predicate for one unconditional numeric threshold can allow user-null or threshold-null or a passing comparison, but do not flatten employment/relationship branches into one universal threshold.
- SQL's candidate set should be a superset of every pair retained by the complete deterministic policy; measure this against a straightforward reference evaluator.
- n8n Code/IF nodes evaluate conditional branches, rule applicability, missing information, maturity-age semantics, preferences, unresolved source conflicts, and reason generation. Prefer a small allowlisted rule schema/interpreter, not unrestricted evaluation of model-generated code.
- Keep reference and optimized evaluator semantics aligned and versioned. Prefer one canonical rule representation rather than maintaining unrelated SQL and JavaScript interpretations.
- LLM useful cases: source-text interpretation, distinguishing preferred versus mandatory requirements, proposing controlled employment-label mappings, and interpreting future supplied free text. The present CSV contains no rich qualitative profile; most B evaluations should be deterministic.
- LLM cannot infer employment tenure, debts, nationality, relationship, or requested term from name/age/salary; cannot resolve genuine contradictory sources as fact; cannot override definite hard failures.
- Prefer product/rule-level reusable interpretation before user-level calls. Cache keys include source/rule hash, schema/prompt/model version, and every relevant supplied input for user-dependent interpretation. Never cache by product ID alone when rules changed or by approximate user similarity.
- Use bounded structured outputs, source evidence and allowed semantic operators. Failed/ambiguous responses remain unknown or review-required. Do not execute LLM-generated SQL/code or auto-promote uncertain mappings.
- Optional model fallback has a rate/token/time budget, bounded retries and concurrency; no-call/failed-model cases must still preserve correct conditional classification.
- Persist matches/candidates in bulk with run/user/product/rule/input identity and reasons, not one database call per pair. Final states: definite failure excluded; no failure plus unknowns conditional; all applicable published checked rules pass. None imply approval.
- Complete/checkpoint each page transactionally. On retries, deterministic upserts must not duplicate results or notifications. Mark the run complete and reliably initiate Workflow C even when there are zero matches.
- Index batch membership and uniqueness/version lookups first; add range/composite indexes only when actual EXPLAIN measurements justify them. Indexes do not automatically eliminate O(users × products) comparisons for arbitrary rules.
- Start with a measured page size (e.g. 250–1000 users, not a fixed commitment), bounded per-run concurrency, and small rule arrays. Profile execution-data retention as well as runtime memory.

Metrics/demo: actual batch users × snapshotted products, products deferred for conflict/freshness, SQL survivors, deterministic outcomes, unresolved semantic cases, cache hits, model calls/tokens, processing time, database calls, and final candidate statuses. Distinguish baseline theoretical comparisons from actually materialized rows and model-request count from pair-judgment count. Current 3-product sample has 30,000 theoretical pairs, not millions. Most sample ages/scores already satisfy published bounds; do not invent selectivity claims. For scale testing, label generated product/rule/user fixtures as synthetic. Demonstrate matching equivalence, replay safety, and unknown/conflict handling, not only speed.

### Workflow C: confirmed notification approach

Discussed and explicitly accepted on 2026-10-16: ledger/outbox-backed personalized digests through the n8n AWS SES node, controlled test inbox aliases, deduplication, bounded safe retries, and unknown-outcome handling. Exact schema/configuration and numerical demo cap remain implementation choices.

Purpose: after matching completes, send one personalized digest per user with newly notifiable products, including conditional outcomes and outstanding requirements. No matches means no email. Use deterministic HTML/plain-text templates; an LLM is unnecessary for routine composition. Escape all inserted text and use validated lender links.

Proposed flow: Workflow B completes and persists notification intent → invoke C with a run/batch reference → transactionally create/reuse digest jobs for new match events → atomically claim due jobs → validate controlled recipient → render/use frozen payload → send through n8n AWS SES node → persist SES MessageId and accepted status. A recovery trigger finds due durable jobs when the direct B-to-C trigger fails.

Outbox/ledger:

- Store `notifications` (stable ID, logical dedup key, user, controlled destination, frozen payload, status, attempt count, next attempt, claim token, timestamps, SES MessageId/error).
- Store digest membership (`notification_items`) and enforce a unique constraint on the underlying notifiable match event. Notification-key uniqueness alone does not prevent overlapping digests from including the same match.
- Dedup keys must represent the business event, not the n8n execution ID, retry count, or timestamp. Duplicate B/C runs must reuse persisted jobs.
- Distinguish logical matches from evaluation-run records. Proposed initial policy: first discovery of a user/product is a new notification event; unchanged reuploads, reruns, and routine crawl/product-version refreshes do not automatically produce another email. New products can produce a later digest. Re-notification after material changes or eligibility transitions is a separate future policy.
- Frozen digest membership/content makes retries refer to the same intended message. Template deployment changes do not silently create a new notification event.
- Create/assign digest memberships transactionally, then claim via atomic conditional update/row locking. Do not use an unprotected select-then-update sequence. Commit before network sending; do not hold database transactions during SES calls.
- Use claim tokens and conditional state updates; concurrency controls/unique constraints must prevent two workflow executions sending the same queued job.

Suggested states: `pending → claimed → sending → accepted`; explicit `retry_wait`, `failed`, and `unknown` outcomes. `accepted` means SES accepted the request, not that the email arrived in an inbox. Optional later event handling can record delivered/bounced/complained separately.

Failure policy:

- Clear pre-send failures: safely retry preparation after fixing the cause.
- Explicit temporary SES rejection without acceptance: bounded exponential backoff with jitter and rate limits; cap attempts and expose terminal failures.
- Permanent rejection (e.g. invalid/unverified recipient or permissions): fail visibly; do not loop blindly.
- SES MessageId received: persist accepted; if that database write fails while the execution retains MessageId, retry the persistence step, not the send node.
- Timeout/reset, crash during sending, or lost response: mark/stall as `unknown` and reconcile/review; do not automatically reclaim sending jobs and resend. The same problem occurs if SES accepts and n8n crashes before persisting the response.
- Ordinary SES SendEmail has no caller-supplied idempotency token. PostgreSQL uniqueness prevents duplicate jobs and normal retry sends but cannot make the remote send and local commit atomic. Do not promise exactly-once inbox delivery.
- Disable automatic retry on the SES send node for ambiguous outcomes; inspect the chosen n8n node/underlying client retry behavior in the installed version. Do not retry an entire C execution from the send step without the ledger guard.
- A lease can safely recover stale pre-send claims; a stale `sending` attempt needs unknown-outcome handling, not blind lease-based resend. Use bounded send timeouts, conservative stale thresholds, and prevent old workers acting after a claim has been revoked.

SES setup:

- Choose a region and verify sender identity there; configure n8n credentials for that same region with only required send permissions. Confirm supported credential method in the installed node; never put credentials in workflow exports.
- Sandbox is sufficient for a controlled demo with verified recipients; inspect account-specific daily/rate quotas and pace sends accordingly.
- Use a controlled alias derived from a safe user identifier, not the sample email address. Enforce an allowlisted destination/base inbox immediately before every send; no source-CSV To/CC/BCC destinations.
- For a verified base email identity, AWS documents plus-label addressing support; verify actual delivery to chosen Gmail aliases during setup.
- Do not send thousands of demo emails merely to prove 10k-user matching. Proposed demo safety control: preview all jobs but explicitly release a small configurable number (e.g. 2–5). Keep remaining jobs marked deferred, not accepted. Default cap and release mechanism require user selection.
- One user digest is one message to one controlled alias, not a shared multi-user recipient list. Include relevant product rates/sources, passed checks, unverified requirements, and assumption disclosures; avoid claiming approval.

Demonstration: show received SES email; rerun same batch and C without new sends; trigger concurrent claims; test a clear retryable rejection and a simulated ambiguous send; inspect ledger/MessageId/statuses. Record exactly-once limitations in README. Optional SES configuration-set events/SNS can improve reconciliation if the installed SES node can attach correlation data; do not assume that feature is supported without inspection.

## 9. Evidence to demonstrate quality

These are recommended engineering/demo goals, not additional assignment requirements:

- End-to-end processing of the supplied 10,000-user CSV.
- Actual measurements of processing time, stage-by-stage candidate reduction, LLM calls, and failures.
- Duplicate event replay without duplicate logical users/matches.
- A malformed-row scenario and a recoverable processing failure.
- Controlled database load under queued uploads.
- Received test email and visible workflow execution history.
- Reproducible local startup and AWS deployment/cleanup documentation.

Never invent benchmark numbers or claim exactly-once email delivery without a mechanism supporting that claim.

## 10. Technical references

- S3 presigned uploads: https://docs.aws.amazon.com/AmazonS3/latest/userguide/PresignedUrlUploadObject.html
- Presigned URL reuse/overwrite behavior: https://docs.aws.amazon.com/AmazonS3/latest/userguide/using-presigned-url.html
- S3 event delivery: https://docs.aws.amazon.com/AmazonS3/latest/userguide/notification-how-to-event-types-and-destinations.html
- S3 multipart upload: https://docs.aws.amazon.com/AmazonS3/latest/userguide/mpuoverview.html
- API Gateway HTTP API quotas: https://docs.aws.amazon.com/apigateway/latest/developerguide/http-api-quotas.html
- Lambda quotas: https://docs.aws.amazon.com/lambda/latest/dg/gettingstarted-limits.html
- Lambda SQS scaling: https://docs.aws.amazon.com/lambda/latest/dg/services-sqs-scaling.html
- Lambda SQS error handling: https://docs.aws.amazon.com/lambda/latest/dg/services-sqs-errorhandling.html
- Go on Lambda: https://docs.aws.amazon.com/lambda/latest/dg/lambda-golang.html
- SES identities: https://docs.aws.amazon.com/ses/latest/dg/creating-identities.html
- AWS Free Tier terms: https://aws.amazon.com/free/free-tier-faqs/
- n8n documentation: https://docs.n8n.io/

## Local environment audit (2026-10-16)

Read-only checks on the user's Apple Silicon Mac:

- Go `go1.27.2 darwin/arm64` installed and version command succeeds.
- Docker CLI `29.5.2`, running engine `29.6.2`, Compose `v5.3.1`; Docker Desktop present and engine reachable.
- n8n `2.43.7` running in container `epic_lamport`, image `n8nio/n8n:latest`, port 5678. Both `/healthz` and `/healthz/readiness` return HTTP 200. A volume is mounted at `/home/node/.n8n`; its contents/backup completeness were not inspected. No host `n8n` command is needed for this Docker setup.
- Node `v22.22.3`, npm `10.9.8`, Git `2.50.0`, Homebrew `6.0.18` installed.
- PostgreSQL client `psql 14.20` installed. No server responds at `127.0.0.1:5432`. An unrelated PostgreSQL container exists but is stopped; do not reuse/start it for this project without checking ownership and intent. A project-specific PostgreSQL container is recommended; no native PostgreSQL installation is needed.
- `aws`, `serverless`, and `localstack` commands not on current PATH. No LocalStack image was observed. PATH absence does not prove no installation exists elsewhere.
- No software was installed and no containers were started/stopped/reconfigured during this audit.

Next local requirement: project-scoped Docker Compose setup with PostgreSQL and repeatable n8n configuration. Preserve existing n8n volume/work before any migration; pin an explicit tested n8n image version instead of a moving `latest` tag. This is a proposed first infrastructure microtask, not implemented.

Deferred tools: AWS CLI/Serverless for AWS integration/deployment; S3/SQS emulator choice for local ingestion integration. Current LocalStack distribution may require account/license/token setup; verify availability/terms before choosing, rather than promising a no-account free emulator. A local Go event adapter can be used for early parsing/persistence tests. Email capture is optional and cannot replace the final actual SES inbox demonstration. LLM API credentials are needed when implementing live extraction, not to begin CSV/database work.

## Completed microtask: local PostgreSQL + n8n Compose

Implemented and verified on 2026-10-16 with the user's explicit authorization.

- `docker-compose.yml`: project `clickpe-local`, PostgreSQL `17.11-alpine`, n8n `2.43.7`, loopback-only ports 5432/5678, named persistent volumes, startup health dependency and readiness checks. n8n uses PostgreSQL and a stable encryption key, with seven-day execution retention.
- `docker/postgres/01-init-databases.sql`: creates `clickpe`/`clickpe_app` and `n8n`/`n8n_service`; roles are not superusers and cannot connect to each other's database. Application role is a local owner for future migrations, not a final production privilege model.
- `scripts/setup-local.py`, `.env.example`, `.gitignore`: one-time independent random credentials, .env mode 0600, no secret values committed, no overwrite of existing credentials.
- `LOCAL_SETUP.md`: startup/shutdown, connections, persistence, initialization/password caveats, and rollback instructions.
- Original standalone container `epic_lamport` stopped; original `n8ndata` volume untouched. No workflows were listed in the original instance. New instance is fresh PostgreSQL-backed n8n; owner login/setup must be completed by the user at http://localhost:5678. Existing account/credentials were not migrated or claimed to be preserved in the new instance.
- Initial shell-based database hook hit a mounted-script execution permission issue. Replaced it with SQL-only initialization and successfully retested using clean, newly created project volumes; no original data volume was deleted.

Actual verification: Compose configuration valid; both services healthy; both role/password logins successful; cross-database connections rejected; n8n UI and readiness HTTP 200; live n8n-service connection to PostgreSQL; 300 n8n migrations recorded. A temporary application row and n8n-volume marker survived full `docker compose down` / `up` container recreation; both probe artifacts were removed afterward. `.env` mode 0600 and overwrite protection checked; .gitignore behavior verified in a disposable Git repository without initializing this project as Git.

Running services left available for user review. No application schema/features, AWS resources, model calls, or SES sending were added. Stop here for microtask review before implementing the next component.

## Completed microtask: Go module + streaming CSV validator

Implemented on 2026-10-16 after explicit user selection. The user confirmed
whole-import rejection on any invalid row. The validator stops at the first error;
future persistence must stage rows and discard/roll back them on any Scan error.
No partially validated import may be published to matching.

- `go.mod`: local module `clickpe`, Go 1.27, standard library only.
- `internal/ingestion/csv.go`: streaming `Scan(io.Reader, callback)`, typed Profile,
  safe record/field validation errors, duplicate user-ID detection, and exact
  integer-paise income conversion. Repeated emails are accepted.
- Implementation sanity rules: seven exact ordered headers, all fields required,
  bare email syntax, nonnegative decimal income (up to two fractional digits,
  int64 paise limit), score 300–900, age 1–120, and the three sample employment
  labels. These bounds are input checks, not lender eligibility criteria; retain
  Business as its own label. IDs are opaque nonempty strings, not UUID-enforced.
- `internal/ingestion/README.md` documents the contract, staged-callback behavior,
  memory limits, and verification commands. Memory retains one record and a set
  of IDs; this is not constant-memory duplicate detection. Upload size/field
  limits and actual transactional persistence remain future tasks.
- Synthetic fixtures/tests cover malformed CSV, values, duplicate IDs, repeated
  emails, BOM/quoted multiline input, late invalid rows, and callback/read errors.

Actual verification: `go test ./internal/... -count=1 -v` passed including the
optional supplied 10,000-row CSV check; `go vet ./internal/...` passed. Recursive
`go test ./...` encountered the ignored offline pack's module-cache directories;
the documented command targets application packages. Docker Desktop was launched,
both Compose services started and reported healthy, and n8n readiness returned
HTTP 200 with `status: ok`. Owner-account setup was not inspected or performed.

No database ingestion, AWS integration, or business workflows were added. Pause
for user review before the next microtask.

## Completed microtask: batch-scoped transactional PostgreSQL imports

Explicitly authorized after the CSV validator review. Implemented:

- `internal/database/migrations/001_imports.sql`: `import_batches` and
  `import_users`, batch-scoped primary key, foreign key, state/count checks, and
  basic profile constraints. No global user mutation or unique email constraint.
- `internal/database/migrate.go`: embedded, ordered migrations; migration ledger
  with checksums; transaction/advisory lock; repeat application is a no-op. Do not
  edit an applied migration; add a new forward migration instead.
- `internal/ingestion/import.go`: create a durable processing batch, validate and
  write profiles in bounded inserts inside one transaction, then commit the
  ingested transition with the profiles. On error, roll back first, then record
  a failed batch with accepted_rows zero and a safe failure summary.
- `cmd/clickpe`: explicit `migrate` and local `import <path>` commands.
- `scripts/local-go.py`: private local application DSN from .env and offline
  dependency-cache support. No credentials printed or added to source control.
- pgx v5.11.0 from the prepared cache, with application go.mod/go.sum; validator
  parsing itself still uses the standard library only.

Actual verification: real PostgreSQL integration checks passed for 251-row
imports, identical user IDs across batches, repeated emails, exact income,
late invalid/duplicate rows after a 250-row SQL insert, database rejection,
read failure, empty import, repeat migrations/checksum protection, and the supplied
10,000-row CSV. Test data lived in a temporary schema removed afterward.
`go vet ./internal/... ./cmd/...` passed. Migration 001 is applied in local
`clickpe`. Two synthetic CLI batches remain for review: ingested (2 saved rows)
and failed on age at CSV record 3 (0 saved rows). No sample profiles were retained
in application tables by the integration tests. PostgreSQL/n8n reported healthy.

Limits: each call is a fresh import; no S3/SQS/event replay, matching handoff,
outbox, or crash-recovery worker exists yet. A crash/database outage can leave a
processing batch; a lost COMMIT response requires inspection rather than blind
retry. Failure-status persistence is best effort if the database is unavailable.
`validated_rows` is the number parsed before stopping, not the total file size or
accepted count. Stop for user review before selecting the next task.

## Offline train preparation

User reports seven hours travelling with unreliable network, followed by approximately ten hours for completion/submission. These are user-provided planning windows, not a verified assignment-email deadline. Prioritize small reviewed tasks and a complete local demonstration; no change to AWS target has been silently made.

Created `offline-resources/` (excluded from Git), about 1.66 GB: complete 14-part official n8n text bundle; 49 individually named n8n docs; Go Tour and gopls binaries; Go tutorials/85 Go by Example source programs; PostgreSQL/AWS manuals; Docker/frontend/API references; lender HTML/text snapshots; assignment/sample CSV; project note copies; three publisher-downloadable conference videos (~73 minutes) and available subtitles. Video material is supplementary, not a complete beginner course. Original seven-hour plan, Go reading guide, n8n offline practice, local search index, manifests/hashes, and verification notes are included.

Likely AWS/pgx Go packages cached in a separate dependency-smoke module with versioned go.mod/go.sum and GOMODCACHE. This does not create the actual application module or finalize dependency choices. Offline package compilation and Go Tour code execution verified with module network lookups disabled; browser search and all three videos verified. AWS CLI macOS installer cached and signature/notarization verified, not installed. No AWS account configured, workflows imported, email sent, or subsequent application microtask implemented.

Entry points: `offline-resources/index.html`, `offline-resources/START_HERE.md`, `offline-resources/VERIFIED.md`. Library server: `sh offline-resources/tools/start-library.sh` → http://127.0.0.1:8765. Tour server: `sh offline-resources/tools/start-tour.sh` → http://127.0.0.1:3999. Both are loopback-only and require restart after reboot. Local Docker stack remains independent. Real crawling, LLM, SES and AWS deployment require connectivity; fixtures are labeled offline, not evidence of live integration.

## 11. Decision history

- **2026-10-16:** User selected batch-scoped profiles and all-or-nothing transactional persistence. Added the application migration/ledger, pgx importer, CLI, private local runner, and real PostgreSQL integration tests. Applied migration locally; retained only two synthetic CLI batches for review. Queue replay/recovery and workflow handoff remain unimplemented.

- **2026-10-16:** User selected Go module/streaming CSV validator and confirmed whole-import rejection. Implemented the standard-library validator and focused tests; validated all 10,000 sample rows and passed go vet. Started local PostgreSQL/n8n and verified health. Database persistence and workflow implementation remain pending user review/selection.

- **2026-10-16:** Created this record from the assignment and discussion. Recorded Go as the backend language, AWS hosting as the intended target, and explicit selection of direct S3 upload → SQS → Go Lambda → PostgreSQL for scalable ingestion. Captured n8n responsibilities, reliability requirements, cost assumptions, sample-data observations, and unresolved architecture choices. No project code or cloud resources created.
- **2026-10-16:** Added Workflow A approach comparisons and a proposed hybrid retrieval/extraction pipeline. Marked the recommendation and lender candidates as unconfirmed; no change to confirmed architecture decisions.
- **2026-10-16:** Inspected HDFC, ICICI, and Bajaj official pages in browser and verified ordinary HTTP retrieval of eligibility/rate content. Added the source research report, interpretation caveats, robots observations, and remaining AWS/n8n validation. Shortlist remains a recommendation pending user choice.
- **2026-10-16:** User confirmed HDFC, ICICI, and Bajaj. Recorded Indian nationality and net monthly income as scoped sample-data assumptions. Added a proposed three-state criteria policy, conditional candidates, and evidence-based conflict handling; other missing user facts remain unknown.
- **2026-10-16:** User explicitly accepted the missing-data/conflict matching policy. Promoted it to confirmed and documented proposed Workflow B approaches, ranking, SQL/n8n/LLM division, reliability controls, and honest optimization measurements. Detailed Workflow B implementation remains proposed pending selection.
- **2026-10-16:** User selected Option 1 for Workflow B; marked the hybrid SQL/n8n/selective-LLM pipeline confirmed. Added proposed Workflow C outbox/ledger, digest deduplication, SES setup, bounded retries, controlled demo recipients, and explicit unknown-send/exactly-once limitations.
- **2026-10-16:** User accepted Workflow C and stated all workflows are decided. Marked Workflow A hybrid extraction and Workflow C ledger-backed sending confirmed. Added ARCHITECTURE.md with the complete proposed AWS/local topology, private-RDS/no-NAT network paths, Go outbox relay, persistence boundaries, failure recovery, and remaining infrastructure decisions. No cloud deployment or project code created.
- **2026-10-16:** User requested continuation in another chat with user-led microtasks, code review between tasks, and interview-level understanding. Added the working agreement and HANDOFF.md; application coding has not started.
- **2026-10-16:** Audited local tool versions and Docker/n8n health read-only. Recorded available tools, missing local PostgreSQL service, and deferred deployment/emulator tools. Installed nothing and changed no running services.
- **2026-10-16:** Completed authorized Compose microtask; recorded files, fresh initialization, independent databases/roles, original n8n rollback, and actual connection/health/persistence verification. Awaiting user review before the next microtask.
- **2026-10-16:** Prepared and verified offline train reference/tool/media pack at the user's request. Cached resources/tools only; microtask-based application implementation remains paused for user selection/review.

# Loan Eligibility Engine

Upload a CSV of user profiles, discover personal-loan criteria from HDFC Bank, ICICI Bank and Bajaj Finance, and find products each person may qualify for. The system saves the results with reasons and prepares personalized emails for a controlled test inbox.

Built for the Clickpe engineering assignment with Go, PostgreSQL, self-hosted n8n and AWS. A potential match means the published checks support considering that product; missing information and conflicting source claims remain visible. It is not a loan approval.

Go handles ingestion and infrastructure delivery; n8n keeps discovery, matching and notifications visible as workflows. PostgreSQL provides the transactions and SQL filtering that connect them.

**[Open the deployed app](https://x3g7hy5znj.execute-api.ap-southeast-2.amazonaws.com/)** · **[Setup and deployment](docs/SETUP.md)** · **[n8n workflow exports](n8n/workflows/)**

## How it works, and why

![Loan Eligibility Engine architecture: direct S3 upload, queued Go ingestion, PostgreSQL, n8n discovery and matching, and SES notifications](docs/assets/architecture.png)

[Open the diagram in tldraw](https://www.tldraw.com/f/XJmfzkMZ62RHhR9PrURy1).

### 1. Upload and import

The browser asks **API Gateway and a Go API Lambda** for a temporary upload URL, then sends the CSV directly to **private S3**. This keeps large files out of API Gateway and lets processing continue after the browser closes. The same small API serves the UI, progress and paginated results, avoiding another frontend hosting service for this demo.

**S3 → SQS → Go ingestion Lambda** separates upload from processing. SQS absorbs bursts and retries transient failures; repeated failures reach a dead-letter queue. Each batch is bound to an exact S3 object version, and signed uploads prevent overwriting the original file.

Go gives us a small deployable binary and a streaming CSV library, with the same importer running locally and in Lambda. It buffers 250 rows per database insert. All inserts share one transaction: **one invalid row rolls back the whole import**. A successful commit saves the profiles, batch status and one outbox event together. Stable batch IDs and database constraints make duplicate delivery safe. Memory holds the current record, insert buffer and seen user IDs, rather than the whole CSV.

### 2. Discover products — n8n Workflow A

Three daily workflows fetch official eligibility and rate pages through HTTP and HTML nodes. Separate extractors keep each lender's rules understandable and testable; a single generic scraper would hide important differences. HDFC also uses its product-types page.

**PostgreSQL** stores products, versioned rules, source URLs and evidence excerpts. Relevant-content hashes avoid duplicate versions. Missing sections reject a crawl result and preserve the last good version. HDFC's income conflict stays unresolved, Bajaj's maximum age is checked at loan maturity, and ICICI's preferred credit score remains a preference.

**Vercel AI Gateway** provides constrained explanations of qualitative source rules using `openai/gpt-4.1-mini`. Interpretations are cached by product version, model, prompt and schema. Evidence quotes and output structure are validated before matching can use them. The model receives lender evidence only; it cannot invent applicant facts, change numeric thresholds or resolve conflicting claims. Rejected or unavailable interpretations fall back to deterministic explanations.

### 3. Match users — n8n Workflow B

A small **Go outbox relay on EC2** delivers the committed event to an authenticated n8n webhook. This closes the gap between a database commit and a webhook request: if n8n is unavailable, the event stays available for retry.

The webhook creates one matching run and freezes its product versions and available validated interpretations. n8n then processes 1,000-profile pages:

1. **SQL pre-filter:** remove definite failures against known, applicable mandatory criteria.
2. **Deterministic n8n rules:** evaluate the surviving pairs, keeping missing facts, source conflicts and preferences separate.
3. **Cached interpretation:** attach validated source explanations where relevant, without a model call for each user or pair.

This is the Optimization Treasure Hunt approach: do cheap, definite checks first and reuse source interpretation across applicants. Unknowns and conflicts survive SQL pruning so incomplete information cannot silently exclude someone.

Each page saves evaluations and its progress cursor in one transaction. Expiring worker claims allow interrupted runs to resume. Finalization saves matches, metrics and notification intent atomically. Results distinguish `failed`, `conditional_candidate` and `checked_rules_passed`.

### 4. Notify users — n8n Workflow C

After matching completes, a notification outbox drives digest preparation. Each personalized email includes product names, advertised rates, passed checks, outstanding facts or source issues, and official links. Frozen digests and unique match membership prevent repeat preparation from duplicating content.

The **n8n AWS SES node** sends explicitly released jobs to a configured test inbox, never to CSV addresses. An uncertain send is recorded for review rather than blindly retried. SES acceptance is stored separately from actual inbox receipt.

### Hosting choices

The deployment runs in **AWS Sydney (`ap-southeast-2`)**. **EC2 with Docker Compose** keeps n8n and the relay together; **private RDS PostgreSQL** holds application data and n8n's separate database. Lambda and EC2 security groups control database access. An **S3 gateway endpoint** lets private Lambdas read uploads without a NAT Gateway. n8n's editor is available through an SSH tunnel, not a public port.

Single EC2 and RDS instances keep the demo small. They provide durable processing and recovery, but no automatic high availability. The public demo has upload limits and API throttling; it is not a multi-user production service.

## What was verified

The deployed pipeline was tested with the supplied CSV on 17 October 2026:

| Measurement | Result |
|---|---:|
| Imported profiles | 10,000 |
| Possible user–product pairs | 30,000 |
| Pairs retained after SQL pruning | 16,778 |
| Pairs eliminated before n8n evaluation | 44.1% |
| Matching pages | 10 |
| Model calls per applicant or pair | 0 |

All retained pairs were conditional because applicant facts or source conditions remained unresolved. Replaying the same SQS delivery preserved one import event and one matching run. An invalid CSV left zero profiles or import events. Live lender discovery, cached interpretations, S3 overwrite rejection and one SES email received in Gmail were also verified. These are demonstration results, not throughput benchmarks.

Tests cover rollback, duplicate delivery, retries, claim recovery, rule boundaries, SQL/evaluator consistency, pagination, batch isolation, frozen snapshots, missing sections, conflict preservation and notification safety. Commands are in the [setup guide](docs/SETUP.md#checks).

## Try it or explore the code

Use the [small synthetic CSV](internal/ingestion/testdata/valid.csv) or the [assignment's sample data](https://drive.google.com/file/d/1KBaZRkfr7T2kVBKSr_2fr7v2tTe6f8qu/view). Uploads are limited to 16 MiB. Runs assume Indian nationality and net monthly INR income for this dataset; these assumptions are recorded and frozen per run. Other missing facts remain unknown. Refresh starts with a clean screen; **Previous runs** opens history saved in that browser.

| Location | Contents |
|---|---|
| [cmd/](cmd/) · [internal/](internal/) | Go API, ingestion, relay and database migrations |
| [n8n/workflows/](n8n/workflows/) | Importable JSON workflows |
| [n8n/src/](n8n/src/) · [n8n/sql/](n8n/sql/) · [n8n/tests/](n8n/tests/) | Workflow logic, queries and tests |
| [serverless.yml](serverless.yml) | AWS infrastructure |
| [docker-compose.yml](docker-compose.yml) · [cloud Compose](docker-compose.cloud.yml) | Local services and EC2 services |
| [scripts/](scripts/) | Setup, workflow import, tests and Lambda builds |

Setup, AWS deployment, n8n database/AWS credentials, SSH access and cleanup are covered in [docs/SETUP.md](docs/SETUP.md). Credentials and the supplied user dataset are excluded from Git.

## Assignment links

[Assignment brief](https://docs.google.com/document/d/1gmnu-jAi7ngxQK-iL3SkrdIcXPS72ypEgMHfVj8ShCM/edit) · [Repository](https://github.com/groverInnovate/Loan_Eligibility_Engine) · [Submission form](https://docs.google.com/forms/d/e/1FAIpQLSe1ET4U8rOcPM3VGJ8fT5HhigTO9fKuDlsB_wHtB5acWys9XQ/viewform)

The 5–10 minute video walkthrough is pending. Before submission, it should show the n8n nodes, a complete live run and an email received in the test inbox. The brief also requires a private repository with `ujjwalkala-clickpe`, `HarshSrivastav-Dailype`, `ManishBiswal-clickpe` and `tushar-clickpe` invited as collaborators.

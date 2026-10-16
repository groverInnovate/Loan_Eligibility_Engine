# Workflow A: official lender source feasibility

Checked: 2026-10-16, Asia/Kolkata. Status: user confirmed HDFC Bank, ICICI Bank, and Bajaj Finance as the three sources. Extraction implementation and conflict resolution remain to be finalized.

Implementation update, 2026-10-17: ICICI and Bajaj discovery now run in local n8n against live official pages. Repeated runs reuse one product/version per lender. Missing-section and last-good retention tests use n8n's actual HTML converter and archived excerpts. Bajaj extraction excludes AI summaries and preserves maturity/employment caveats. Robots rules were rechecked for ClickpeAssignmentResearch/0.1. AWS retrieval and HDFC extraction remain untested.

## Recommendation

Use HDFC Bank, ICICI Bank, and Bajaj Finance official pages as the initial shortlist. Run n8n HTTP Request → source-specific HTML section extraction → deterministic/schema-constrained interpretation → validation → versioned PostgreSQL upsert. No evidence from these checks requires browser rendering for the initial implementation.

Do not describe this as production-proven. These are point-in-time feasibility checks from the developer machine. n8n-node execution, AWS egress/IP behavior, repeatability, redirects, selector assertions, and failure handling still need implementation tests.

## What was actually checked

- Opened official HDFC, ICICI, and Bajaj pages in the browser; expanded HDFC and ICICI eligibility accordions.
- Made ordinary HTTP GET requests using the explicit user agent `ClickpeAssignmentResearch/0.1`, without browser cookies, login, or JavaScript rendering.
- All three initial eligibility/product URLs returned HTTP 200; relevant criteria were found in HTML text after excluding script/style content.
- Linked rate pages for all three lenders also returned HTTP 200 with rates in non-script text.
- Retrieved each domain's robots.txt. The inspected non-AMP HTML product/eligibility/rate paths were not disallowed under the applicable general rules. Rules are user-agent/path-specific and must be rechecked by the deployed crawler. This is not a blanket permission or a review of website terms.
- Inspected browser DOM structure: HDFC uses heading/list sections; ICICI groups criteria in accordion sections whose text is also in raw HTML; Bajaj publishes a labeled eligibility table and nearby footnotes.
- No API availability claim, production load test, full extraction implementation, or AWS-hosted fetch test was performed.

## 1. HDFC Bank

Recommended primary eligibility page, browser verified:
https://www.hdfc.bank.in/personal-loan/eligibility-criteria?LGCode=MKTG&icid=website_organic_hdfc_search&mc_id=website_organic_hdfc_search

Salaried product page, browser and raw-HTTP verified:
https://www.hdfc.bank.in/personal-loan/loan-for-salaried

Rate page, raw-HTTP verified:
https://www.hdfc.bank.in/personal-loan/interest-rates-and-charges

Observed:

- Salaried employees; primary eligibility page identifies private limited company/public sector employment.
- Age 21–60 years.
- Primary eligibility page states minimum net monthly income INR 25,000.
- Two years of employment, including one with the current employer.
- Salaried product page also lists Indian nationality.
- Rate table: salaried rack interest rate 9.99%–24.00%. Preserve advertised/rack-rate semantics and do not confuse this with historical APR statistics also present on the page.
- No hard numeric credit-score threshold was verified in the inspected eligibility sections. Keep it unknown rather than inserting a generic 750 cutoff.

Extraction: choose the primary eligibility section and labeled lists; parse the rate table separately. Do not extract calculator defaults as product eligibility or rates.

CSV limitations: nationality, employer category, tenure, and whether income is net are absent. A documented dataset assumption may be appropriate for income, but it cannot silently become a source fact.

Source disagreement found during discovery: the official types-of-personal-loan page reports INR 25,000 net monthly income for HDFC customers and INR 50,000 for non-customers:
https://www.hdfc.bank.in/personal-loan/types-of-personal-loan

That variant was observed through web search page content, not separately browser/raw-HTTP tested. The inspected primary eligibility page says INR 25,000 without that distinction. Do not silently merge or select the easiest rule. Use an explicit primary-source policy, preserve the discrepancy, and review whether the pages address distinct offers/customer segments. Until resolved, a broad HDFC recommendation may need a relationship-condition caveat/review status.

## 2. ICICI Bank

Eligibility, browser and raw-HTTP verified:
https://www.icici.bank.in/personal-banking/loans/personal-loan/eligibility

Rates, raw-HTTP verified:
https://www.icici.bank.in/personal-banking/loans/personal-loan/personal-loan-interest-rates

Observed:

- Salaried section: age 18–58, minimum net monthly income INR 30,000, two years of work experience.
- Salary footnote says requirements differ with employer profile/customer relationship.
- General eligibility section describes a score of 700+ as **preferred**, not an unconditional minimum.
- Self-employed section: minimum age 23; maximum age 65 at the end of tenure; two years in the current business and total experience >= 3 years.
- Crucial scope note: the page says self-employed lending is under **business instalment loans**. Do not attach that rule to the salaried personal-loan product or count it as another personal-loan product without explicitly deciding scope.
- Advertised personal-loan rate table: 9.99%–16.50% per annum. The page also contains other historical/benchmark rate numbers; extract the correct table.

Extraction: target the exact general/salaried accordion heading and its content, including the footnote; target rate labels in the rate page. Browser clicks are not required merely because the UI initially collapses content.

CSV limitations: work experience, employer details, bank relationship, debt obligations, and net-vs-gross income basis are unavailable.

## 3. Bajaj Finance

Product/eligibility, browser and raw-HTTP verified:
https://www.bajajfinserv.in/personal-loan?ewRedirected=1

Rates, raw-HTTP verified:
https://www.bajajfinserv.in/personal-loan-processing-fees-and-interest-rates

Observed:

- Indian nationality.
- Eligibility table: age 21–80; adjacent footnote clarifies age must be <=80 **at the end of loan tenure**.
- CIBIL score >=650.
- Customer profile: salaried or self-employed.
- Table also lists public/private/MNC employment; preserve this alongside the self-employed wording as a scope ambiguity rather than applying a salaried employer category to everyone.
- No universal minimum-income threshold was verified in the inspected basic eligibility table. Keep it unknown; do not import a number from an aggregator or salary calculator.
- Interest-rate table: 10%–30.5% per annum.
- Page contains an explicitly AI-generated overview. Prefer labeled lender eligibility/rate sections as extraction evidence, excluding that summary and customer-review text.
- Marketing names such as travel/wedding/medical loans and calculator loan variants do not automatically represent distinct products with independent eligibility rules.

CSV limitations: nationality, employment details, requested tenure, and generic `Business` category mapping are unresolved. Do not automatically equate `Business` with the lender's self-employed classification.

Dataset observation: every sample score is >=650 and ages are 22–50. Therefore Bajaj's published score cutoff will not reduce this particular sample. Report actual filter selectivity; do not fabricate stronger cutoffs to demonstrate optimization.

## Workflow implications

1. Start with one carefully identified personal-loan product per lender rather than inflating counts with SEO pages or use-case marketing pages.
2. Configure 2–3 official URLs per lender if needed; the assignment's number of websites does not restrict the number of pages.
3. Extract criteria, associated footnotes, and rate-table labels together. Exclude nav, calculator controls, AI summaries, and unrelated product content.
4. Store a rule classification: mandatory, conditional, preferred, or unknown. Preserve current-age versus age-at-maturity semantics.
5. Use deterministic parsing for explicit tables/lists; LLM assistance for conditional language. Neither stage may invent missing facts or resolve contradictory sources without an explicit policy.
6. Preserve field-level evidence URL/excerpt, retrieval time, relevant-content hash, and extraction/rule versions.
7. Verify expected headings and labels before accepting a refresh. HTTP 200 alone is insufficient.
8. Reuse unchanged validated extraction when relevant content and extractor version are unchanged.
9. Isolate per-source failures and retain last-good data with explicit freshness limits.
10. Match users as potential candidates with unverified requirements, not as fully approved applicants. Missing facts cannot be recovered through an LLM.

## Remaining validation before calling the implementation robust

- Run actual n8n HTTP/HTML nodes from the AWS host against the selected URLs.
- Confirm robots/usage rules for the final crawler identity and exact paths.
- Resolve HDFC source discrepancy and product/customer scope.
- Establish dataset income and employment-category semantics.
- Implement selector and semantic regression checks against archived HTML examples.
- Demonstrate no-change refresh, duplicate upsert, missing-section rejection, one-source outage, and stale-data behavior.
- Confirm the JSON schema supports conditional/preferred/unknown rules and distinguishes interest from APR and calculator defaults.

The approach is supported by observed retrieval and page structure. Reliability over future layout changes is neither guaranteed nor required by the brief; validation should fail visibly when assumptions stop holding.

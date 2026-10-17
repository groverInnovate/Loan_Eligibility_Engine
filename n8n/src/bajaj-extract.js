const eligibility = $('Extract Eligibility').first().json;
const rates = $('Extract Rates').first().json;
const eligibilityURL = 'https://www.bajajfinserv.in/personal-loan?ewRedirected=1';
const ratesURL = 'https://www.bajajfinserv.in/personal-loan-processing-fees-and-interest-rates';
const clean = value => String(value ?? '').replace(/\s+/g, ' ').trim();
const fail = label => { throw new Error(`Bajaj extraction failed: missing or ambiguous ${label}`); };
const match = (text, pattern, label) => text.match(pattern) || fail(label);
if (clean(eligibility.title) !== 'Personal Loan') fail('product heading');
function row(data, label) {
  if (!Array.isArray(data.labels) || !Array.isArray(data.values) || data.labels.length !== data.values.length) fail('table structure');
  const indexes = data.labels.map((value, index) => clean(value).toLowerCase() === label.toLowerCase() ? index : -1).filter(index => index >= 0);
  if (indexes.length !== 1) fail(label);
  return clean(data.values[indexes[0]]);
}
const nationality = row(eligibility, 'Nationality');
const ageText = row(eligibility, 'Age');
const employer = row(eligibility, 'Employed with');
const creditText = row(eligibility, 'CIBIL Score');
const profile = row(eligibility, 'Customer profile');
if (eligibility.labels.length !== 5) fail('eligibility criteria changed');
const age = match(ageText, /^(\d+) years to (\d+) years\.?$/i, 'age range');
const credit = match(creditText, /^(\d+) or higher\.?$/i, 'CIBIL threshold');
const footnote = match((eligibility.notes ?? []).map(clean).join(' '), /You should be\s+(\d+)\s+years or younger,?\s+at the end of the loan tenure\./i, 'age-at-maturity footnote');
match(nationality, /^Indian\.?$/i, 'nationality');
match(profile, /^(?:Self-employed or Salaried|Salaried or self-employed)\.?$/i, 'customer profile');
match(employer, /^Public, private, or MNC\.?$/i, 'employer categories');
const rateText = row(rates, 'Rate of interest per annum');
const rate = match(rateText, /^(\d+(?:\.\d{1,2})?)%\s+to\s+(\d+(?:\.\d{1,2})?)%\s+per annum\.?$/i, 'annual rate range');
const minAge = Number(age[1]), maturityAge = Number(footnote[1]), score = Number(credit[1]);
const minRate = Math.round(Number(rate[1]) * 100), maxRate = Math.round(Number(rate[2]) * 100);
if (minAge < 1 || maturityAge > 120 || minAge > maturityAge || maturityAge !== Number(age[2]) || score < 300 || score > 900 || minRate <= 0 || maxRate > 10000 || minRate > maxRate) {
  throw new Error('Bajaj extraction failed: invalid or conflicting numeric range');
}
const table = {Nationality: nationality, Age: ageText, 'Employed with': employer, 'CIBIL Score': creditText, 'Customer profile': profile};
const source = excerpt => ({url: eligibilityURL, excerpt});
const ambiguity = 'Customer profile includes self-employed, while the employer-category row lists public/private/MNC employment. Applicability needs review; do not map Business automatically.';
return [{json: {
  product_id: 'bajaj-personal-loan',
  lender: 'Bajaj Finance',
  product_name: 'Bajaj Finance Personal Loan',
  employment_scope: 'Salaried or Self-Employed; employer-category scope unresolved',
  extractor_version: 'bajaj-v2',
  interest_min_bps: minRate,
  interest_max_bps: maxRate,
  rules: [
    {field: 'nationality', operator: 'equals', value: 'Indian', classification: 'mandatory', evidence: source('Nationality: ' + nationality)},
    {field: 'age', operator: 'at_least', value: minAge, unit: 'years', classification: 'mandatory', evidence: source('Age: ' + ageText)},
    {field: 'age_at_maturity', operator: 'at_most', value: maturityAge, unit: 'years', basis: 'end_of_loan_tenure', required_inputs: ['age', 'requested_tenure_months'], classification: 'mandatory', evidence: source(footnote[0])},
    {field: 'credit_score', operator: 'at_least', value: score, classification: 'mandatory', evidence: source('CIBIL Score: ' + creditText)},
    {field: 'employment_status', operator: 'in', values: ['Salaried', 'Self-Employed'], classification: 'conditional', condition: ambiguity, unresolved_mapping: ['Business'], evidence: source('Customer profile: ' + profile + '; Employed with: ' + employer)},
    {field: 'employer_category', operator: 'in', values: ['Public', 'Private', 'MNC'], classification: 'conditional', condition: ambiguity, evidence: source('Employed with: ' + employer)},
    {field: 'monthly_income_paise', operator: 'unspecified', value: null, classification: 'unknown', not_published: true, reason: 'No universal income minimum is stated in the inspected eligibility table.', evidence: source(JSON.stringify(table))}
  ],
  evidence: {
    eligibility: {url: eligibilityURL, table, maturity_footnote: footnote[0], scope_ambiguity: ambiguity},
    interest: {url: ratesURL, excerpt: 'Rate of interest per annum: ' + rateText, basis: 'advertised_annual_interest_not_APR'}
  },
  retrieved_at: new Date().toISOString()
}}];

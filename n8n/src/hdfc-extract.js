const eligibility = $('Extract Eligibility').first().json;
const rates = $('Extract Rates').first().json;
const types = $('Extract Types').first().json;
const eligibilityURL = 'https://www.hdfc.bank.in/personal-loan/eligibility-criteria';
const ratesURL = 'https://www.hdfc.bank.in/personal-loan/interest-rates-and-charges';
const typesURL = 'https://www.hdfc.bank.in/personal-loan/types-of-personal-loan';
const clean = value => String(value ?? '').replace(/\s+/g, ' ').trim();
const fail = label => { throw new Error(`HDFC extraction failed: missing or ambiguous ${label}`); };
function unique(items, pattern, label) {
  if (!Array.isArray(items)) fail(label);
  const matches = items.map(clean).map(text => text.match(pattern)).filter(Boolean);
  if (matches.length !== 1) fail(label);
  return matches[0];
}
if (clean(eligibility.title) !== 'Personal Loan Eligibility Criteria' || eligibility.items?.length !== 4) fail('eligibility section');
if (clean(types.title) !== 'For Salaried' || types.items?.length !== 8) fail('salaried types section');
const employer = unique(eligibility.items, /^Employees working in private limited companies and public sector undertakings, which include central, state, and local government bodies$/, 'employer categories');
const age = unique(eligibility.items, /^Individuals aged (\d+) to (\d+) years$/, 'age');
const experience = unique(eligibility.items, /^People who have been employed for at least (\d+) years, with at least (\d+) year at their current job$/, 'employment tenure');
const primaryIncome = unique(eligibility.items, /^Those with a minimum net monthly income of ₹([\d,]+)\.$/, 'primary income');
const nationality = unique(types.items, /^Nationality:\s*Indian$/, 'nationality');
const typesAge = unique(types.items, /^Age:\s*Minimum (\d+) years to maximum (\d+) years of age$/, 'types age');
const typesExperience = unique(types.items, /^Employment:\s*Minimum (\d+) years of service with at least (\d+) year with the current employer\.$/, 'types employment tenure');
unique(types.items, /^Employees of private limited companies and public sector undertakings like central, state, and local bodies\.$/, 'types employer categories');
const customerIncome = unique(types.items, /^For HDFC Bank customers, minimum net income per month:\s*₹([\d,]+)$/, 'customer income');
const nonCustomerIncome = unique(types.items, /^For non-HDFC Bank customers, minimum net income per month:\s*₹([\d,]+)$/, 'non-customer income');
if (!Array.isArray(rates.labels) || rates.labels.length !== rates.values?.length) fail('rate table');
const indexes = rates.labels.map((label, index) => clean(label) === 'Rack Interest Rate' ? index : -1).filter(index => index >= 0);
if (indexes.length !== 1) fail('rack interest row');
const rateText = clean(rates.values[indexes[0]]);
const rate = rateText.match(/^Salaried:\s*(\d+(?:\.\d{1,2})?)%\s*-\s*(\d+(?:\.\d{1,2})?)%$/) || fail('salaried rack rate range');
const minAge = Number(age[1]), maxAge = Number(age[2]);
const years = Number(experience[1]), currentYears = Number(experience[2]);
const minRate = Math.round(Number(rate[1]) * 100), maxRate = Math.round(Number(rate[2]) * 100);
if (minAge < 1 || maxAge > 120 || minAge > maxAge || years < currentYears || currentYears < 0 || years > 80 || minRate <= 0 || maxRate > 10000 || minRate > maxRate || age[1] !== typesAge[1] || age[2] !== typesAge[2] || experience[1] !== typesExperience[1] || experience[2] !== typesExperience[2]) fail('numeric ranges or cross-page criteria');
const source = (url, excerpt) => ({url, excerpt});
const claim = (scope, match, url) => {
  const value = Number(match[1].replaceAll(',', '')) * 100;
  if (!Number.isSafeInteger(value) || value <= 0) fail('income amount');
  return {scope, value, evidence: source(url, match[0])};
};
const incomeConflict = {
  status: 'unresolved', review_required: true,
  reason: 'The eligibility page gives an unqualified minimum; the types page distinguishes customers and non-customers. No threshold is selected.',
  claims: [claim('unqualified', primaryIncome, eligibilityURL), claim('HDFC Bank customers', customerIncome, typesURL), claim('non-HDFC Bank customers', nonCustomerIncome, typesURL)]
};
return [{json: {
  product_id: 'hdfc-personal-loan-salaried', lender: 'HDFC Bank',
  product_name: 'HDFC Bank Personal Loan (Salaried)', employment_scope: 'Salaried',
  extractor_version: 'hdfc-v2', interest_min_bps: minRate, interest_max_bps: maxRate,
  rules: [
    {field: 'employment_status', operator: 'equals', value: 'Salaried', classification: 'mandatory', evidence: source(typesURL, clean(types.title))},
    {field: 'nationality', operator: 'equals', value: 'Indian', classification: 'mandatory', evidence: source(typesURL, nationality[0])},
    {field: 'age', operator: 'between', min: minAge, max: maxAge, unit: 'years', classification: 'mandatory', evidence: source(eligibilityURL, age[0])},
    {field: 'employer_category', operator: 'in', values: ['Private limited company', 'Public sector undertaking'], classification: 'mandatory', evidence: source(eligibilityURL, employer[0])},
    {field: 'work_experience_years', operator: 'at_least', value: years, classification: 'mandatory', evidence: source(eligibilityURL, experience[0])},
    {field: 'current_employer_years', operator: 'at_least', value: currentYears, classification: 'mandatory', evidence: source(eligibilityURL, experience[0])},
    {field: 'monthly_income_paise', operator: 'unspecified', value: null, basis: 'net_monthly_INR', classification: 'unknown', conflict: incomeConflict},
    {field: 'credit_score', operator: 'unspecified', value: null, classification: 'unknown', not_published: true, reason: 'No numeric cutoff is stated in the inspected eligibility sections.'}
  ],
  evidence: {
    eligibility: {url: eligibilityURL, items: eligibility.items.map(clean)},
    interest: {url: ratesURL, excerpt: 'Rack Interest Rate: ' + rateText, basis: 'advertised_salaried_rack_interest_not_APR'},
    types: {url: typesURL, heading: clean(types.title), items: types.items.map(clean)}
  },
  retrieved_at: new Date().toISOString()
}}];

const eligibility = $('Extract Eligibility').first().json;
const rates = $('Extract Rates').first().json;
const eligibilityURL = 'https://www.icici.bank.in/personal-banking/loans/personal-loan/eligibility';
const ratesURL = 'https://www.icici.bank.in/personal-banking/loans/personal-loan/personal-loan-interest-rates';
const clean = value => String(value ?? '').replace(/\s+/g, ' ').trim();
const requireMatch = (text, pattern, label) => {
  const match = text.match(pattern);
  if (!match) throw new Error(`ICICI extraction failed: missing ${label}`);
  return match;
};
if (clean(eligibility.title) !== 'Personal Loan Eligibility') {
  throw new Error('ICICI extraction failed: missing eligibility page heading');
}
const headings = eligibility.headings;
const sections = eligibility.sections;
if (!Array.isArray(headings) || !Array.isArray(sections) || headings.length !== sections.length) {
  throw new Error('ICICI extraction failed: eligibility section structure changed');
}
const section = heading => {
  const indexes = headings.map((value, index) => clean(value).toLowerCase() === heading.toLowerCase() ? index : -1).filter(index => index >= 0);
  if (indexes.length !== 1) throw new Error(`ICICI extraction failed: missing or ambiguous ${heading}`);
  return clean(sections[indexes[0]]);
};
const general = section('Personal Loan Eligibility Criteria');
const salaried = section('Personal Loan eligibility criteria for Salaried individuals');
const age = requireMatch(salaried, /Age:\s*Between\s+(\d+)\s+years and\s+(\d+)\s+years/i, 'salaried age');
const income = requireMatch(salaried, /Net salary\*{0,2}:\s*Minimum monthly income of\s*(?:₹|INR|Rs\.?)\s*([\d,]+)/i, 'net monthly income');
const experience = requireMatch(salaried, /Total years of work experience:\s*(\d+)\s*years/i, 'work experience');
const caveat = requireMatch(salaried, /The minimum salary requirement will differ[^]*?of the customer\./i, 'salary footnote');
if (!/employer/i.test(caveat[0]) || !/relationship with ICICI Bank/i.test(caveat[0])) {
  throw new Error('ICICI extraction failed: salary condition changed');
}
const credit = requireMatch(general, /A credit score of\s+(\d+)\s+and above is preferred\./i, 'preferred credit score');
if (!Array.isArray(rates.labels) || !Array.isArray(rates.values) || rates.labels.length !== rates.values.length) {
  throw new Error('ICICI extraction failed: rate table structure changed');
}
const rateIndexes = rates.labels.map((label, index) => clean(label).toLowerCase() === 'personal loan interest rates' ? index : -1).filter(index => index >= 0);
if (rateIndexes.length !== 1) throw new Error('ICICI extraction failed: missing or ambiguous advertised rate row');
const rateText = clean(rates.values[rateIndexes[0]]);
const rate = requireMatch(rateText, /^Between\s+(\d+(?:\.\d{1,2})?)%\s+and\s+(\d+(?:\.\d{1,2})?)%\s+per annum$/i, 'annual rate range');
const minAge = Number(age[1]), maxAge = Number(age[2]);
const monthlyIncome = Number(income[1].replaceAll(',', '')) * 100;
const years = Number(experience[1]), score = Number(credit[1]);
const minRate = Math.round(Number(rate[1]) * 100), maxRate = Math.round(Number(rate[2]) * 100);
if (minAge < 1 || maxAge > 120 || minAge > maxAge || !Number.isSafeInteger(monthlyIncome) || monthlyIncome <= 0 || years < 0 || years > 80 || score < 300 || score > 900 || minRate <= 0 || maxRate > 10000 || minRate > maxRate) {
  throw new Error('ICICI extraction failed: invalid numeric range');
}
const source = excerpt => ({url: eligibilityURL, excerpt});
return [{json: {
  product_id: 'icici-personal-loan-salaried',
  lender: 'ICICI Bank',
  product_name: 'ICICI Bank Personal Loan (Salaried)',
  employment_scope: 'Salaried',
  extractor_version: 'icici-v1',
  interest_min_bps: minRate,
  interest_max_bps: maxRate,
  rules: [
    {field: 'employment_status', operator: 'equals', value: 'Salaried', classification: 'mandatory', evidence: source('Personal Loan eligibility criteria for Salaried individuals')},
    {field: 'age', operator: 'between', min: minAge, max: maxAge, unit: 'years', classification: 'mandatory', evidence: source(age[0])},
    {field: 'monthly_income_paise', operator: 'at_least', value: monthlyIncome, basis: 'net_monthly_INR', classification: 'conditional', condition: caveat[0], evidence: source(income[0] + '. ' + caveat[0])},
    {field: 'work_experience_years', operator: 'at_least', value: years, classification: 'mandatory', evidence: source(experience[0])},
    {field: 'credit_score', operator: 'at_least', value: score, classification: 'preferred', evidence: source(credit[0])}
  ],
  evidence: {
    eligibility: {url: eligibilityURL, general_section: general, salaried_section: salaried},
    interest: {url: ratesURL, excerpt: 'Personal Loan interest rates: ' + rateText, basis: 'advertised_annual_interest_not_APR'}
  },
  retrieved_at: new Date().toISOString()
}}];

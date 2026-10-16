const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const {createRequire} = require('node:module');
const {randomBytes} = require('node:crypto');
const input = JSON.parse(fs.readFileSync(0, 'utf8'));
const modules = '/usr/local/lib/node_modules/n8n/node_modules/.pnpm';
const base = fs.readdirSync(modules).find(name => name.startsWith('n8n-nodes-base@'));
const bundled = createRequire(path.join(modules, base, 'node_modules/n8n-nodes-base/package.json'));
const cheerio = bundled('cheerio');
const {getValue} = bundled('./dist/nodes/Html/utils.js');
const pgp = bundled('pg-promise')();
const workflow = input.workflow;
const node = name => workflow.nodes.find(node => node.name === name);
assert.equal(node('Validate Product').parameters.jsCode, input.extractor);
function extract(name, html) {
  const $ = cheerio.load(html);
  return Object.fromEntries(node(name).parameters.extractionValues.values.map(value => {
    const elements = $(value.cssSelector);
    const options = node(name).parameters.options;
    const texts = elements.toArray().map(element => getValue($(element), value, options, 1.2));
    return [value.key, value.returnArray ? texts : getValue(elements, value, options, 1.2)];
  }));
}
function normalize(eligibilityHTML, ratesHTML) {
  const values = {'Extract Eligibility': extract('Extract Eligibility', eligibilityHTML), 'Extract Rates': extract('Extract Rates', ratesHTML)};
  return new Function('$', input.extractor)(name => ({first: () => ({json: values[name]})}))[0].json;
}
const product = normalize(input.eligibility, input.rates);
const isBajaj = input.lender === 'bajaj';
const failurePattern = isBajaj ? /Bajaj extraction failed/ : /ICICI extraction failed/;
let invalidInputs, changedRates;
if (isBajaj) {
  const rule = field => product.rules.find(rule => rule.field === field);
  assert.equal(rule('age').operator, 'at_least');
  assert.equal(rule('age').value, 21);
  assert.equal(rule('age_at_maturity').value, 80);
  assert.equal(rule('age_at_maturity').basis, 'end_of_loan_tenure');
  assert.ok(rule('age_at_maturity').required_inputs.includes('requested_tenure_months'));
  assert.equal(rule('credit_score').value, 650);
  assert.equal(rule('credit_score').classification, 'mandatory');
  assert.equal(rule('employment_status').classification, 'conditional');
  assert.ok(rule('employment_status').values.includes('Self-Employed'));
  assert.ok(!rule('employment_status').values.includes('Business'));
  assert.ok(rule('employment_status').unresolved_mapping.includes('Business'));
  assert.equal(rule('employer_category').classification, 'conditional');
  assert.equal(rule('monthly_income_paise').classification, 'unknown');
  assert.equal(rule('monthly_income_paise').value, null);
  assert.equal(product.interest_min_bps, 1000);
  assert.equal(product.interest_max_bps, 3050);
  assert.match(product.evidence.eligibility.maturity_footnote, /end of the loan tenure/);
  assert.ok(!JSON.stringify(product.evidence).includes('99 years'));
  const missingTable = cheerio.load(input.eligibility);
  missingTable('.dpaop-info-list table').remove();
  const newCriterion = cheerio.load(input.eligibility);
  newCriterion('.dpaop-info-list table tbody').append('<tr><td>Minimum monthly income</td><td>Rs. 25000</td></tr>');
  invalidInputs = [
    [missingTable.html(), input.rates],
    [newCriterion.html(), input.rates],
    [input.eligibility.replaceAll('You should be 80 years or younger, at the end of the loan tenure.', 'Footnote unavailable.'), input.rates],
    [input.eligibility.replaceAll('Customer profile', 'Profile unavailable'), input.rates],
    [input.eligibility.replaceAll('Employed with', 'Employer unavailable'), input.rates],
    [input.eligibility.replaceAll('21 years to 80 years.', '21 years to 79 years.'), input.rates],
    [input.eligibility, input.rates.replaceAll('Rate of interest', 'Other charges')],
    [input.eligibility, '<h1>Temporarily unavailable</h1>'],
  ];
  changedRates = input.rates.replaceAll('30.5%', '31.0%');
} else {
  assert.equal(product.rules.find(rule => rule.field === 'age').max, 58);
  assert.equal(product.rules.find(rule => rule.field === 'monthly_income_paise').classification, 'conditional');
  assert.equal(product.rules.find(rule => rule.field === 'monthly_income_paise').value, 3000000);
  assert.equal(product.rules.find(rule => rule.field === 'credit_score').classification, 'preferred');
  assert.equal(product.interest_min_bps, 999);
  assert.equal(product.interest_max_bps, 1650);
  assert.match(product.evidence.eligibility.salaried_section, /relationship with ICICI Bank/);
  assert.ok(!product.evidence.eligibility.salaried_section.includes('Business vintage'));
  const missingSalaried = cheerio.load(input.eligibility);
  missingSalaried('details').filter((_, element) => missingSalaried(element).find('h3').text().includes('Salaried individuals')).remove();
  invalidInputs = [
    [missingSalaried.html(), input.rates],
    [input.eligibility.replace('Net salary**:', 'Salary data unavailable:'), input.rates],
    [input.eligibility.replace('The minimum salary requirement will differ', 'Salary note unavailable'), input.rates],
    [input.eligibility.replace('700 and above is preferred', '700 and above is mandatory'), input.rates],
    [input.eligibility, '<h1>Temporarily unavailable</h1>'],
  ];
  changedRates = input.rates.replace('16.50%', '17.00%');
}
for (const [eligibility, rates] of invalidInputs) {
  assert.throws(() => normalize(eligibility, rates), failurePattern);
}

async function main() {
  const db = pgp({host:'postgres', port:5432, database:'clickpe', user:'clickpe_app', password:input.password, max:1});
  const connection = await db.connect();
  const schema = 'test_discovery_' + randomBytes(8).toString('hex');
  try {
    await connection.none(`CREATE SCHEMA ${schema}`);
    await connection.none(`SET search_path TO ${schema}`);
    await connection.none(input.migration);
    const save = product => connection.one(node('Save Product').parameters.query, [JSON.stringify(product)]);
    const first = await save(product);
    assert.equal(first.versions_added, 1);
    const repeated = await save({...product, retrieved_at: '2026-10-18T00:00:00Z'});
    assert.equal(repeated.current_version_hash, first.current_version_hash);
    assert.equal(repeated.versions_added, 0);
    assert.deepEqual(await connection.one('SELECT (SELECT count(*)::int FROM loan_products) AS products,(SELECT count(*)::int FROM product_rule_versions) AS versions'), {products:1,versions:1});
    for (const [eligibility, rates] of invalidInputs) {
      await assert.rejects(async () => save(normalize(eligibility, rates)), failurePattern);
    }
    const lastGood = await connection.one('SELECT current_version_hash FROM loan_products');
    assert.equal(lastGood.current_version_hash, first.current_version_hash);
    assert.equal((await connection.one('SELECT count(*)::int AS count FROM product_rule_versions')).count, 1);
    const changed = normalize(input.eligibility, changedRates);
    const revised = await save(changed);
    assert.notEqual(revised.current_version_hash, first.current_version_hash);
    assert.equal((await connection.one('SELECT count(*)::int AS count FROM product_rule_versions')).count, 2);
    console.log(`${isBajaj ? 'Bajaj' : 'ICICI'} tests passed: evidence, rule semantics, repeat upsert, missing sections, last-good retention, version history.`);
  } finally {
    await connection.none('SET search_path TO public');
    await connection.none(`DROP SCHEMA IF EXISTS ${schema} CASCADE`);
    connection.done();
    pgp.end();
  }
}
main().catch(error => {console.error(error.message); pgp.end(); process.exitCode=1;});

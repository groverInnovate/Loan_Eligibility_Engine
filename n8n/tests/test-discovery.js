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
function normalize(eligibilityHTML, ratesHTML, typesHTML = input.types) {
  const values = {'Extract Eligibility': extract('Extract Eligibility', eligibilityHTML), 'Extract Rates': extract('Extract Rates', ratesHTML)};
  if (input.lender === 'hdfc') values['Extract Types'] = extract('Extract Types', typesHTML);
  return new Function('$', input.extractor)(name => ({first: () => ({json: values[name]})}))[0].json;
}
const product = normalize(input.eligibility, input.rates);
const isBajaj = input.lender === 'bajaj';
const isHdfc = input.lender === 'hdfc';
const failurePattern = new RegExp(`${isHdfc ? 'HDFC' : isBajaj ? 'Bajaj' : 'ICICI'} extraction failed`);
let invalidInputs, changedRates;
if (isHdfc) {
  const rule = field => product.rules.find(rule => rule.field === field);
  assert.equal(rule('age').min, 21);
  assert.equal(rule('age').max, 60);
  assert.equal(rule('work_experience_years').value, 2);
  assert.equal(rule('current_employer_years').value, 1);
  assert.equal(rule('nationality').value, 'Indian');
  assert.equal(rule('credit_score').value, null);
  assert.equal(product.interest_min_bps, 999);
  assert.equal(product.interest_max_bps, 2400);
  assert.deepEqual(Object.keys(product.evidence).sort(), ['eligibility', 'interest', 'types']);
  assert.match(product.evidence.interest.basis, /not_APR/);
  assert.deepEqual(rule('monthly_income_paise').conflict.claims.map(claim => claim.value), [2500000, 2500000, 5000000]);
  assertUnresolved(product.rules);
  const missingEligibility = cheerio.load(input.eligibility);
  missingEligibility('#eligibility').remove();
  const missingTypes = cheerio.load(input.types);
  missingTypes('.cmp-teaser__description').remove();
  const extraCriterion = cheerio.load(input.eligibility);
  extraCriterion('.cmp-extended-text').append('<ul><li class="description">New mandatory requirement</li></ul>');
  invalidInputs = [
    [missingEligibility.html(), input.rates, input.types],
    [input.eligibility, input.rates, missingTypes.html()],
    [extraCriterion.html(), input.rates, input.types],
    [input.eligibility.replace('minimum net monthly income', 'income unavailable'), input.rates, input.types],
    [input.eligibility, input.rates.replace('Rack Interest Rate', 'Historical APR'), input.types],
    [input.eligibility, input.rates, input.types.replace('For non-HDFC Bank customers', 'Other customers')],
    [input.eligibility, input.rates, input.types.replace('For HDFC Bank customers', 'Other customers')],
    [input.eligibility, input.rates, input.types.replace('Minimum 21 years', 'Minimum 22 years')],
  ];
  changedRates = input.rates.replace('24.00%', '25.00%');
} else if (isBajaj) {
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
for (const [eligibility, rates, types] of invalidInputs) {
  assert.throws(() => normalize(eligibility, rates, types), failurePattern);
}

function assertUnresolved(rules) {
  const income = rules.find(rule => rule.field === 'monthly_income_paise');
  assert.equal(income.classification, 'unknown');
  assert.equal(income.operator, 'unspecified');
  assert.equal(income.value, null);
  assert.equal(income.conflict.status, 'unresolved');
  assert.equal(income.conflict.review_required, true);
  assert.equal(income.conflict.claims.length, 3);
  for (const claim of income.conflict.claims) {
    assert.match(claim.evidence.url, /^https:\/\/www.hdfc.bank.in\/personal-loan\//);
    assert.ok(claim.evidence.excerpt.includes('income'));
  }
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
    if (isHdfc) {
      const stored = await connection.one('SELECT rules,evidence FROM product_rule_versions');
      assert.deepEqual(stored.rules, product.rules);
      assert.deepEqual(stored.evidence, product.evidence);
      assertUnresolved(stored.rules);
    }
    for (const [eligibility, rates, types] of invalidInputs) {
      await assert.rejects(async () => save(normalize(eligibility, rates, types)), failurePattern);
    }
    const lastGood = await connection.one('SELECT current_version_hash FROM loan_products');
    assert.equal(lastGood.current_version_hash, first.current_version_hash);
    assert.equal((await connection.one('SELECT count(*)::int AS count FROM product_rule_versions')).count, 1);
    const changed = normalize(input.eligibility, changedRates);
    const revised = await save(changed);
    assert.notEqual(revised.current_version_hash, first.current_version_hash);
    assert.equal((await connection.one('SELECT count(*)::int AS count FROM product_rule_versions')).count, 2);
    if (isHdfc) {
      const stored = await connection.many('SELECT rules,evidence FROM product_rule_versions');
      for (const version of stored) {
        assertUnresolved(version.rules);
        assert.equal(version.evidence.eligibility.url, product.evidence.eligibility.url);
        assert.equal(version.evidence.types.url, product.evidence.types.url);
        assert.equal(version.evidence.interest.url, product.evidence.interest.url);
      }
      const conflicting = normalize(input.eligibility, input.rates, input.types.replace('₹50,000', '₹60,000'));
      const conflictRevision = await save(conflicting);
      assert.notEqual(conflictRevision.current_version_hash, first.current_version_hash);
      assertUnresolved(conflicting.rules);
      const persisted = await connection.one('SELECT rules,evidence FROM product_rule_versions WHERE version_hash=$1', [conflictRevision.current_version_hash]);
      assert.deepEqual(persisted.rules, conflicting.rules);
      assert.deepEqual(persisted.evidence, conflicting.evidence);
      assertUnresolved(persisted.rules);
      assert.equal(persisted.rules.find(rule => rule.field === 'monthly_income_paise').conflict.claims[2].value, 6000000);
      assert.equal((await save({...conflicting, retrieved_at: '2026-10-19T00:00:00Z'})).versions_added, 0);
      assert.equal((await connection.one('SELECT count(*)::int AS count FROM product_rule_versions')).count, 3);
    }
    console.log(`${isHdfc ? 'HDFC (including unresolved income conflict)' : isBajaj ? 'Bajaj' : 'ICICI'} tests passed: evidence, rule semantics, repeat upsert, missing sections, last-good retention, version history.`);
  } finally {
    await connection.none('SET search_path TO public');
    await connection.none(`DROP SCHEMA IF EXISTS ${schema} CASCADE`);
    connection.done();
    pgp.end();
  }
}
main().catch(error => {console.error(error.message); pgp.end(); process.exitCode=1;});

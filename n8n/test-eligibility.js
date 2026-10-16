const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const {createRequire} = require('node:module');
const {randomBytes} = require('node:crypto');
const input = JSON.parse(fs.readFileSync(0, 'utf8'));
const node = name => input.workflow.nodes.find(node => node.name === name);
assert.equal(node('Evaluate Eligibility').parameters.jsCode, input.evaluator);
assert.equal(node('Select Candidate Page').parameters.query, input.sql);
const evaluate = (page, options = {}) => new Function('$json', '$', input.evaluator)(page, () => ({first: () => ({json: options})}))[0].json;
const numericRule = (field, operator, value, extra = {}) => ({field, operator, value, classification: 'mandatory', ...extra});
const user = {user_id:'test', age:30, credit_score:700, monthly_income_paise:3000000, employment_status:'Salaried'};
function single(rules, facts = {}, options = {}) {
  return evaluate({candidates:[{...user, ...facts, product_id:'test', version_hash:'v1'}], products:[{product_id:'test', version_hash:'v1', rules}]}, options).evaluations[0];
}
const status = (rules, facts = {}, options = {}) => single(rules, facts, options).status;
for (const [rule, pass, fail] of [
  [numericRule('age', 'at_least', 21), 21, 20],
  [numericRule('age', 'at_most', 60), 60, 61],
  [numericRule('credit_score', 'at_least', 650), 650, 649],
  [numericRule('credit_score', 'equals', 700), 700, 699],
  [numericRule('credit_score', 'at_most', 700), 700, 701],
]) {
  assert.equal(status([rule], {[rule.field]:pass}), 'checked_rules_passed');
  assert.equal(status([rule], {[rule.field]:fail}), 'failed');
}
const ageRange = {field:'age', operator:'between', min:21, max:60, classification:'mandatory'};
for (const age of [21, 60]) assert.equal(status([ageRange], {age}), 'checked_rules_passed');
for (const age of [20, 61]) assert.equal(status([ageRange], {age}), 'failed');
assert.equal(status([ageRange], {age:null}), 'conditional_candidate');
assert.equal(status([numericRule('work_experience_years', 'at_least', 2)]), 'conditional_candidate');
assert.equal(status([numericRule('work_experience_years', 'at_least', 2)], {work_experience_years:2}), 'checked_rules_passed');
assert.equal(status([numericRule('work_experience_years', 'at_least', 2)], {work_experience_years:1}), 'failed');
const maturity = numericRule('age_at_maturity', 'at_most', 80, {basis:'end_of_loan_tenure', unit:'years', required_inputs:['age','requested_tenure_months']});
assert.equal(status([maturity], {age:79}), 'conditional_candidate');
assert.equal(status([maturity], {age:79, requested_tenure_months:12}), 'checked_rules_passed');
assert.equal(status([maturity], {age:79, requested_tenure_months:13}), 'failed');
assert.equal(status([maturity], {age:79, requested_tenure_months:0}), 'conditional_candidate');
const nationality = {field:'nationality', operator:'equals', value:'Indian', classification:'mandatory'};
assert.equal(status([nationality]), 'conditional_candidate');
const assumed = single([nationality], {}, {use_demo_assumptions:true});
assert.equal(assumed.status, 'checked_rules_passed');
assert.match(assumed.passed_checks[0].assumptions[0].provenance, /supplied demo dataset/);
assert.equal(status([nationality], {nationality:'Other'}, {use_demo_assumptions:true}), 'failed');
const income = numericRule('monthly_income_paise', 'at_least', 3000000, {basis:'net_monthly_INR'});
assert.equal(status([income]), 'conditional_candidate');
assert.equal(status([income], {}, {use_demo_assumptions:true}), 'checked_rules_passed');
assert.equal(status([income], {monthly_income_paise:2999999}, {use_demo_assumptions:true}), 'failed');
assert.equal(status([income], {income_basis:'gross_monthly_INR'}, {use_demo_assumptions:true}), 'conditional_candidate');
assert.equal(status([income], {income_basis:'net_monthly_INR'}), 'checked_rules_passed');
const preference = numericRule('credit_score', 'at_least', 750, {classification:'preferred'});
const preferredResult = single([ageRange, preference]);
assert.equal(preferredResult.status, 'checked_rules_passed');
assert.equal(preferredResult.preferences[0].outcome, 'fail');
assert.equal(preferredResult.failure_reasons.length, 0);
assert.equal(status([preference]), 'conditional_candidate');
for (const rule of [null, numericRule('age','unsupported',21), numericRule('age','at_least',null), numericRule('age','at_least','21'), {...ageRange,min:60,max:21}, numericRule('credit_score','at_least',900,{unit:'unrecognized'}), numericRule('new_field','at_least',1), {...income,classification:'conditional',condition:'Relationship dependent'}, {...ageRange,condition:'Unresolved applicability'}, {...ageRange,conflict:{status:'unresolved'}}]) {
  assert.equal(status([rule]), 'conditional_candidate');
}
assert.equal(status([]), 'conditional_candidate');
assert.equal(status([{field:'employment_status',operator:'in',values:{unexpected:true},classification:'mandatory'}], {employment_status:'Business'}), 'conditional_candidate');
assert.equal(status([{field:'employer_category', operator:'in', values:['Private limited company'], classification:'mandatory'}]), 'conditional_candidate');
assert.equal(status([{field:'employer_category', operator:'in', values:['Private limited company'], classification:'mandatory'}], {employer_category:'Private limited company'}), 'checked_rules_passed');
assert.equal(status([{field:'employment_status', operator:'in', values:['Self-Employed'], classification:'mandatory'}], {employment_status:'Business'}), 'conditional_candidate');
const empty = {run_id:'r', run_found:true, next_cursor:'u2', has_more:true, users_scanned:2, candidate_count:0, candidates:[], products:[]};
const emptyResult = evaluate(empty);
assert.equal(emptyResult.next_cursor, 'u2');
assert.equal(emptyResult.has_more, true);
assert.deepEqual(emptyResult.evaluations, []);
assert.throws(() => evaluate({candidates:[{...user,product_id:'missing',version_hash:'v1'}],products:[]}), /frozen product/);
const validate = body => new Function('$json', node('Validate Page').parameters.jsCode)({body})[0].json;
assert.equal(validate({run_id:'r'}).use_demo_assumptions, false);
assert.throws(() => validate({run_id:'r',use_demo_assumptions:'true'}));

const modules = '/usr/local/lib/node_modules/n8n/node_modules/.pnpm';
const base = fs.readdirSync(modules).find(name => name.startsWith('n8n-nodes-base@'));
const bundled = createRequire(path.join(modules, base, 'node_modules/n8n-nodes-base/package.json'));
const cheerio = bundled('cheerio');
const {getValue} = bundled('./dist/nodes/Html/utils.js');
const pgp = bundled('pg-promise')();
const products = input.sources.map(source => {
  const values = {};
  for (const section of ['Eligibility','Rates','Types']) {
    const html = source[section.toLowerCase()];
    if (!html) continue;
    const n = source.workflow.nodes.find(n => n.name === 'Extract '+section);
    const $ = cheerio.load(html);
    values[n.name] = Object.fromEntries(n.parameters.extractionValues.values.map(value => {
      const elements = $(value.cssSelector);
      return [value.key, value.returnArray ? elements.toArray().map(element => getValue($(element), value, n.parameters.options, 1.2)) : getValue(elements, value, n.parameters.options, 1.2)];
    }));
  }
  return new Function('$', source.extractor)(name => ({first: () => ({json:values[name]})}))[0].json;
});
for (const product of products) {
  const p = {...product, version_hash:'v1'};
  const page = {candidates:[{...user,product_id:p.product_id,version_hash:'v1'}],products:[p]};
  const before = JSON.stringify(page);
  const first = evaluate(page);
  assert.equal(first.evaluations[0].status, 'conditional_candidate');
  assert.deepEqual(first, evaluate(page));
  assert.equal(JSON.stringify(page), before);
  if (product.lender === 'ICICI Bank') {
    const low = evaluate({...page,candidates:[{...page.candidates[0],credit_score:649,monthly_income_paise:0}]}).evaluations[0];
    assert.equal(low.status, 'conditional_candidate');
    assert.equal(low.preferences[0].outcome, 'fail');
    assert.ok(low.outstanding_requirements.some(r => r.field === 'monthly_income_paise'));
  }
  if (product.lender === 'HDFC Bank') {
    const conflict = first.evaluations[0].outstanding_requirements.find(r => r.field === 'monthly_income_paise').conflict;
    assert.deepEqual(conflict, product.rules.find(r => r.field === 'monthly_income_paise').conflict);
    assert.equal(conflict.status, 'unresolved');
    assert.equal(conflict.claims.length, 3);
  }
}

async function main() {
  const db = pgp({host:'postgres',port:5432,database:'clickpe',user:'clickpe_app',password:input.password,max:1});
  const connection = await db.connect();
  const schema = 'test_evaluator_' + randomBytes(8).toString('hex');
  try {
    await connection.none(`CREATE SCHEMA ${schema}`);
    await connection.none(`SET search_path TO ${schema}`);
    for (const migration of input.migrations) await connection.none(migration);
    const saveSQL = input.sources[0].workflow.nodes.find(n => n.name === 'Save Product').parameters.query;
    for (const product of products) await connection.one(saveSQL, [JSON.stringify(product)]);
    // A guarded credit unit must survive SQL as well as the evaluator.
    await connection.one(saveSQL, [JSON.stringify({...products[0],product_id:'unsupported-unit',rules:[numericRule('credit_score','at_least',900,{unit:'unrecognized'})]})]);
    const users = [];
    for (const age of [17,18,20,21,58,59,60,61,79,80,81]) {
      for (const credit_score of [649,650,699,700]) {
        for (const employment_status of ['Salaried','Self-Employed','Business']) users.push({user_id:'u'+String(users.length).padStart(3,'0'),age,credit_score,monthly_income_paise:0,employment_status});
      }
    }
    await connection.none("INSERT INTO import_batches (batch_id) VALUES ('test-batch')");
    await connection.none(`INSERT INTO import_users SELECT 'test-batch',u.user_id,'Synthetic User','test@example.com',u.monthly_income_paise,u.credit_score,u.employment_status,u.age FROM jsonb_to_recordset($1::jsonb) AS u(user_id text,monthly_income_paise bigint,credit_score integer,employment_status text,age integer)`, [JSON.stringify(users)]);
    await connection.none("UPDATE import_batches SET status='ingested',accepted_rows=$1,validated_rows=$1,finished_at=now() WHERE batch_id='test-batch'", [users.length]);
    await connection.none("INSERT INTO outbox_events (event_id,event_type,batch_id) VALUES ('users.ingested:test-batch','users.ingested','test-batch')");
    const {run_id} = await connection.one("SELECT accept_matching_run('users.ingested:test-batch','test-batch') AS run_id");
    const first = await connection.one(input.sql, [run_id,null,250]);
    const raw = {...first,candidates:users.flatMap(u => first.products.map(p => ({...u,product_id:p.product_id,version_hash:p.version_hash})))};
    for (const use_demo_assumptions of [false,true]) {
      const baseline = evaluate(raw, {use_demo_assumptions});
      for (const size of [1,7,250]) {
        let cursor = null;
        const sqlPairs = new Map();
        do {
          const page = await connection.one(input.sql, [run_id,cursor,size]);
          const result = evaluate(page, {use_demo_assumptions});
          assert.equal(result.next_cursor, page.next_cursor);
          assert.equal(result.has_more, page.has_more);
          for (const e of result.evaluations) sqlPairs.set(e.user_id+'/'+e.product_id,e);
          if (!page.has_more) break;
          assert.notEqual(page.next_cursor,cursor);
          cursor = page.next_cursor;
        } while (true);
        for (const expected of baseline.evaluations) {
          const actual = sqlPairs.get(expected.user_id+'/'+expected.product_id);
          if (expected.status !== 'failed') assert.ok(actual, `False SQL exclusion: ${expected.user_id}/${expected.product_id}`);
          if (actual) assert.deepEqual(actual, expected);
        }
      }
    }
    console.log('Eligibility tests passed: boundaries, missing facts, preferences, conflicts, explicit demo assumptions, repeat determinism, empty pages, and SQL consistency across 132 users / 528 synthetic pairs.');
  } finally {
    await connection.none('SET search_path TO public');
    await connection.none(`DROP SCHEMA IF EXISTS ${schema} CASCADE`);
    connection.done();
    pgp.end();
  }
}
main().catch(error => {console.error(error.stack);pgp.end();process.exitCode=1;});

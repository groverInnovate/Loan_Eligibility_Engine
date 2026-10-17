const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const {createRequire} = require('node:module');
const {randomBytes} = require('node:crypto');
const input = JSON.parse(fs.readFileSync(0, 'utf8'));
const node = name => input.workflow.nodes.find(node => node.name === name);
assert.equal(node('Evaluate Eligibility').parameters.jsCode, input.evaluator);
assert.equal(node('Select Candidate Page').parameters.query, input.sql);
const serialize = page => new Function('$json',node('Serialize Evaluated Page').parameters.jsCode)(page)[0].json.payload;
assert.ok(node('Save Evaluated Page').parameters.options.queryReplacement.includes('$json.payload'));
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
assert.equal(status([maturity], {age:81}), 'failed');
assert.equal(status([maturity], {age:80}), 'conditional_candidate');
assert.equal(status([{...maturity,unit:'months'}], {age:81}), 'conditional_candidate');
assert.equal(status([{...maturity,required_inputs:['unknown']}], {age:81}), 'conditional_candidate');
for (const version of ['deterministic-v1','deterministic-v2','deterministic-v3']) {
  const old = evaluate({evaluator_version:version,candidates:[{...user,age:81,product_id:'test',version_hash:'v1'}],products:[{product_id:'test',version_hash:'v1',rules:[maturity]}]});
  assert.equal(old.evaluator_version,version);
  assert.equal(old.evaluations[0].status,'conditional_candidate');
}
assert.equal(status([maturity], {age:79}), 'conditional_candidate');
assert.equal(status([maturity], {age:79, requested_tenure_months:12}), 'checked_rules_passed');
assert.equal(status([maturity], {age:79, requested_tenure_months:13}), 'failed');
assert.equal(status([maturity], {age:79, requested_tenure_months:0}), 'conditional_candidate');
const nationality = {field:'nationality', operator:'equals', value:'Indian', classification:'mandatory'};
assert.equal(status([nationality]), 'conditional_candidate');
const assumed = single([nationality], {}, {use_demo_assumptions:true});
assert.equal(assumed.status, 'checked_rules_passed');
assert.match(assumed.passed_checks[0].assumptions[0].provenance, /Configured dataset assumption/);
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
assert.equal(validate({run_id:'r'}).use_demo_assumptions, true);
assert.throws(() => validate({run_id:'r',use_demo_assumptions:'true'}));

const missingFact = single([numericRule('work_experience_years','at_least',2)]);
assert.equal(missingFact.missing_facts.length,1);
assert.equal(missingFact.source_issues.length,0);
const unpublished = {field:'credit_score',operator:'unspecified',value:null,classification:'unknown',not_published:true,reason:'No numeric cutoff is published'};
const disclosed = single([ageRange,unpublished]);
assert.equal(disclosed.status,'checked_rules_passed');
assert.equal(disclosed.unpublished_criteria.length,1);
assert.equal(disclosed.outstanding_requirements.length,0);
assert.equal(status([unpublished]),'conditional_candidate');
assert.equal(status([{...unpublished,not_published:false}]),'conditional_candidate');
assert.equal(status([{...unpublished,conflict:{status:'unresolved'}}]),'conditional_candidate');
assert.equal(status([{...unpublished,conflict:null}]),'conditional_candidate');
assert.equal(status([{...unpublished,condition:'Unresolved applicability'}]),'conditional_candidate');
const sourceRule = {...income,classification:'conditional',condition:'Relationship dependent',evidence:{excerpt:'Minimum income depends on the bank relationship.'}};
const snapshot = {model:'openai/gpt-4.1-mini',prompt_version:'source-v1',schema_version:'interpretation-v1',result:{interpretations:[{rule_index:1,classification:'conditional',explanation:'The bank relationship changes applicability.',evidence_excerpt:sourceRule.evidence.excerpt,unresolved:true}]}};
const interpretedPage = {candidates:[{...user,product_id:'test',version_hash:'v1'}],products:[{product_id:'test',version_hash:'v1',rules:[ageRange,sourceRule,numericRule('work_experience_years','at_least',2)],interpretation:snapshot}]};
const connected = evaluate(interpretedPage).evaluations[0];
assert.equal(connected.known_criteria_passed,true);
assert.equal(connected.missing_facts.length,1);
assert.equal(connected.source_issues.length,1);
assert.equal(connected.source_issues[0].interpretation.explanation,snapshot.result.interpretations[0].explanation);
assert.equal(connected.status,'conditional_candidate');
assert.deepEqual(evaluate(interpretedPage),evaluate(interpretedPage));
for (const changed of [
  {...snapshot.result.interpretations[0],classification:'mandatory'},
  {...snapshot.result.interpretations[0],unresolved:false},
  {...snapshot.result.interpretations[0],evidence_excerpt:'Invented evidence'},
  {...snapshot.result.interpretations[0],rule_index:99},
  {...snapshot.result.interpretations[0],evidence_excerpt:'        '},
  null,
]) {
 const bad=structuredClone(interpretedPage);bad.products[0].interpretation.result.interpretations=[changed];
 const result=evaluate(bad).evaluations[0];
 assert.equal(result.source_issues[0].interpretation,undefined);
 assert.equal(result.status,connected.status);
}
const conflicted=single([{...sourceRule,conflict:{status:'unresolved',claims:[]}}]);
assert.equal(conflicted.source_issues[0].issue_type,'source_conflict');
assert.equal(conflicted.missing_facts.length,0);
const previousVersion=evaluate({...interpretedPage,evaluator_version:'deterministic-v2'},{use_demo_assumptions:true});
assert.equal(previousVersion.evaluator_version,'deterministic-v2');
const oldNationality=evaluate({evaluator_version:'deterministic-v2',candidates:[{...user,product_id:'test',version_hash:'v1'}],products:[{product_id:'test',version_hash:'v1',rules:[nationality]}]},{use_demo_assumptions:true});
assert.match(oldNationality.evaluations[0].passed_checks[0].assumptions[0].provenance,/supplied demo dataset/);
const legacy=evaluate({...interpretedPage,evaluator_version:'deterministic-v1'});
assert.equal(legacy.evaluator_version,'deterministic-v1');
assert.equal(legacy.evaluations[0].missing_facts,undefined);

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
    assert.deepEqual(JSON.parse(serialize(first)),first);
    const raw = {...first,candidates:users.flatMap(u => first.products.map(p => ({...u,product_id:p.product_id,version_hash:p.version_hash})))};
    for (const use_demo_assumptions of [false,true]) {
      const baseline = evaluate(raw, {use_demo_assumptions});
      assert.deepEqual(JSON.parse(serialize(baseline)),baseline);
      for (const size of [1,7,250,1000]) {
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
    const savePageSQL = node('Save Evaluated Page').parameters.query;
    const createRun = async (id, ids, legacyPolicy = true) => {
      await connection.none('INSERT INTO import_batches (batch_id) VALUES ($1)', [id]);
      await connection.none(`INSERT INTO import_users SELECT $1,user_id,name,email,monthly_income_paise,credit_score,employment_status,age FROM import_users WHERE batch_id='test-batch' AND user_id=ANY($2::text[])`, [id,ids]);
      await connection.none("UPDATE import_batches SET status='ingested',accepted_rows=$2,validated_rows=$2,finished_at=now() WHERE batch_id=$1", [id,ids.length]);
      await connection.none("INSERT INTO outbox_events (event_id,event_type,batch_id) VALUES ('users.ingested:' || $1,'users.ingested',$1)", [id]);
      const run=(await connection.one("SELECT accept_matching_run('users.ingested:' || $1,$1) AS run_id", [id])).run_id;
      // Historical settings remain valid when resuming older runs.
      if(legacyPolicy !== true)await connection.none('UPDATE matching_runs SET requested_demo_assumptions=$2 WHERE run_id=$1',[run,legacyPolicy]);
      return run;
    };
    const evaluatedPage = async (id, after, size, demo) => evaluate(await connection.one(input.sql, [id,after,size]), {use_demo_assumptions:demo});
    const persist = async (page, after, size) => (await connection.one(savePageSQL, [JSON.stringify(page),after,size])).page.persistence;
    const state = id => connection.one(`SELECT use_demo_assumptions,evaluator_version,last_user_id,pages_saved,pages_exhausted,
      (SELECT count(*)::int FROM matching_pages WHERE run_id=$1) AS pages,
      (SELECT count(*)::int FROM match_evaluations WHERE run_id=$1) AS evaluations
      FROM matching_runs WHERE run_id=$1`, [id]);
    const ids = users.slice(0,21).map(u => u.user_id);
    const retryRun = await createRun('retry-batch',ids);
    const wrongPolicy = await evaluatedPage(retryRun,null,7,false);
    await assert.rejects(()=>persist(wrongPolicy,null,7),/Upload assumption setting conflicts/);
    assert.equal((await state(retryRun)).pages_saved,0);
    const retryPage = await evaluatedPage(retryRun,null,7,true);
    assert.deepEqual(await persist(retryPage,null,7), {saved:true,duplicate:false,page_number:1});
    const savedState = await state(retryRun);
    assert.equal(savedState.use_demo_assumptions,true);
    assert.equal(savedState.last_user_id,retryPage.next_cursor);
    assert.equal(savedState.evaluations,retryPage.evaluations.length);
    assert.deepEqual(await persist(retryPage,null,7), {saved:true,duplicate:true,page_number:1});
    assert.deepEqual(await state(retryRun),savedState);
    assert.deepEqual((await connection.many('SELECT evaluation FROM match_evaluations WHERE run_id=$1 ORDER BY user_id,product_id', [retryRun])).map(row => row.evaluation),retryPage.evaluations);
    await assert.rejects(() => persist({...retryPage,assumption_policy:'none'},null,7), /setting.*conflicts/);
    await assert.rejects(() => persist({...retryPage,evaluator_version:'different-version'},null,7), /setting.*conflicts/);
    await assert.rejects(() => persist({...retryPage,unexpected_change:true},null,7), /Retry differs/);
    await assert.rejects(() => persist(retryPage,null,8), /Retry differs/);
    assert.deepEqual(await state(retryRun),savedState);
    const second = await evaluatedPage(retryRun,retryPage.next_cursor,7,true);
    await persist(second,retryPage.next_cursor,7);
    const afterSecond = await state(retryRun);
    assert.equal(afterSecond.pages_saved,2);
    await persist(retryPage,null,7);
    assert.deepEqual(await state(retryRun),afterSecond);
    const skipped = await evaluatedPage(retryRun,'u020',7,true);
    await assert.rejects(() => persist(skipped,'u020',7), /does not follow run progress/);

    const rollbackRun = await createRun('rollback-batch',ids,null);
    const rollbackPage = await evaluatedPage(rollbackRun,null,7,true);
    const beforeFailure = await state(rollbackRun);
    await assert.rejects(() => persist({...rollbackPage,next_cursor:'u020'},null,7), /boundary or evaluation count mismatch/);
    await connection.none("ALTER TABLE matching_runs ADD CONSTRAINT test_checkpoint_failure CHECK (batch_id<>'rollback-batch' OR pages_saved=0) NOT VALID");
    try {
      await assert.rejects(() => persist(rollbackPage,null,7), /test_checkpoint_failure/);
      assert.deepEqual(await state(rollbackRun),beforeFailure);
    } finally {
      await connection.none('ALTER TABLE matching_runs DROP CONSTRAINT test_checkpoint_failure');
    }
    await persist(await evaluatedPage(rollbackRun,null,7,false),null,7);
    assert.equal((await state(rollbackRun)).use_demo_assumptions,false);

    const badVersionRun = await createRun('bad-version',ids);
    const badVersionPage = await evaluatedPage(badVersionRun,null,7,true);
    badVersionPage.evaluations[0].version_hash='not-in-snapshot';
    badVersionPage.candidates[0].version_hash='not-in-snapshot';
    await assert.rejects(() => persist(badVersionPage,null,7), /foreign key constraint/);
    assert.equal((await state(badVersionRun)).pages,0);
    assert.equal((await state(badVersionRun)).use_demo_assumptions,null);

    await connection.one(saveSQL, [JSON.stringify({...products[0],product_id:'unsupported-unit',rules:[numericRule('age','at_least',120)]})]);
    const emptyRun = await createRun('empty-page',['u000','u001','u036'],false);
    const noSurvivors = await evaluatedPage(emptyRun,null,2,false);
    assert.equal(noSurvivors.candidate_count,0);
    assert.equal(noSurvivors.users_scanned,2);
    assert.equal(noSurvivors.has_more,true);
    await persist(noSurvivors,null,2);
    const emptyState = await state(emptyRun);
    assert.equal(emptyState.last_user_id,'u001');
    assert.equal(emptyState.pages,1);
    assert.equal(emptyState.evaluations,0);
    assert.equal(emptyState.use_demo_assumptions,false);
    const tail = await evaluatedPage(emptyRun,noSurvivors.next_cursor,2,false);
    await assert.rejects(() => persist({...tail,assumption_policy:'supplied_demo_dataset'},noSurvivors.next_cursor,2), /setting.*conflicts/);
    await persist(tail,noSurvivors.next_cursor,2);
    const finished = await state(emptyRun);
    assert.equal(finished.pages_exhausted,true);
    assert.equal(finished.last_user_id,'u036');
    const terminal = await evaluatedPage(emptyRun,tail.next_cursor,2,false);
    assert.deepEqual(await persist(terminal,tail.next_cursor,2), {saved:false,reason:'already_exhausted'});
    assert.deepEqual(await state(emptyRun),finished);
    const unknown = await evaluatedPage('unknown-run',null,2,false);
    assert.deepEqual(await persist(unknown,null,2), {saved:false,reason:'unknown_run'});
    const workerRun = await createRun('worker-batch',ids);
    const claim = async () => connection.any('SELECT * FROM claim_matching_page($1)',[workerRun]);
    const lease1 = (await claim())[0];
    assert.equal(lease1.after_user_id,null);
    assert.equal(lease1.page_size,1000);
    assert.equal(lease1.use_demo_assumptions,true);
    assert.deepEqual(await claim(),[]);
    const workerPage = await evaluatedPage(workerRun,null,7,true);
    await assert.rejects(() => persist(workerPage,null,7), /claimed by a worker/);
    await connection.none("UPDATE matching_runs SET claimed_until=now()-interval '1 second' WHERE run_id=$1",[workerRun]);
    const lease2 = (await claim())[0];
    assert.notEqual(lease2.claim_token,lease1.claim_token);
    await assert.rejects(() => connection.one('SELECT save_evaluated_page($1,$2,$3,$4)',[JSON.stringify(workerPage),null,7,lease1.claim_token]), /expired or replaced/);
    assert.equal((await state(workerRun)).pages_saved,0);
    await connection.one('SELECT save_evaluated_page($1,$2,$3,$4)',[JSON.stringify(workerPage),null,7,lease2.claim_token]);
    const resumed = (await claim())[0];
    assert.equal(resumed.after_user_id,workerPage.next_cursor);
    const rest = await evaluatedPage(workerRun,resumed.after_user_id,250,true);
    await connection.one('SELECT save_evaluated_page($1,$2,$3,$4)',[JSON.stringify(rest),resumed.after_user_id,250,resumed.claim_token]);
    assert.equal((await state(workerRun)).pages_exhausted,true);
    assert.deepEqual(await claim(),[]);
    const finalize = id => connection.one('SELECT finalize_matching_run($1) AS result',[id]).then(row => row.result);
    assert.equal((await finalize(retryRun)).finalized,false);
    const zeroRun = await createRun('zero-match',['u000','u001']);
    await persist(await evaluatedPage(zeroRun,null,250,true),null,250);
    const zeroFinal = await finalize(zeroRun);
    assert.equal(zeroFinal.finalized,true);
    assert.equal(zeroFinal.matches_added,0);
    assert.equal(zeroFinal.metrics.users_scanned,2);
    assert.equal(zeroFinal.metrics.pairs_considered,8);
    assert.equal((await connection.one('SELECT count(*)::int AS n FROM notification_dispatches WHERE run_id=$1',[zeroRun])).n,1);
    assert.equal((await finalize(zeroRun)).duplicate,true);
    const completionRun = await createRun('finalize-rollback',ids);
    await persist(await evaluatedPage(completionRun,null,250,true),null,250);
    await connection.none("ALTER TABLE notification_dispatches ADD CONSTRAINT test_finalize_failure CHECK (run_id<>'matching:finalize-rollback') NOT VALID");
    try {
      await assert.rejects(() => finalize(completionRun), /test_finalize_failure/);
      assert.equal((await connection.one('SELECT count(*)::int AS n FROM matches WHERE run_id=$1',[completionRun])).n,0);
      assert.equal((await connection.one('SELECT status FROM matching_runs WHERE run_id=$1',[completionRun])).status,'pending');
    } finally {await connection.none('ALTER TABLE notification_dispatches DROP CONSTRAINT test_finalize_failure');}
    const completion = await finalize(completionRun);
    assert.ok(completion.matches_added>0);
    assert.equal((await finalize(completionRun)).duplicate,true);
    assert.equal((await connection.one('SELECT count(*)::int AS n FROM matches WHERE run_id=$1',[completionRun])).n,completion.matches_added);
    const interpretationNode = name => input.interpretation_workflow.nodes.find(n => n.name===name);
    const prepare = source => new Function('$json',interpretationNode('Prepare Interpretation').parameters.jsCode)(source)[0].json;
    const validate = (response,source) => new Function('$json','$',interpretationNode('Validate Interpretation').parameters.jsCode)(response,()=>({first:()=>({json:source})}))[0].json;
    const claimInterpretation = () => connection.any(interpretationNode('Claim Interpretation').parameters.query);
    const interpretedProducts = new Set();
    for (let i=0;i<3;i++) {
      const claimed=(await claimInterpretation())[0];
      assert.ok(claimed);
      assert.ok(!interpretedProducts.has(claimed.product_id));
      interpretedProducts.add(claimed.product_id);
      const prepared=prepare(claimed);
      const interpretations=prepared.selected.map(rule=>({rule_index:rule.rule_index,classification:rule.classification,explanation:'Source wording retains its stated scope.',evidence_excerpt:rule.evidence?.excerpt ?? rule.conflict.claims[0].evidence.excerpt,unresolved:rule.classification==='conditional'||!!rule.conflict}));
      const response={choices:[{message:{content:JSON.stringify({interpretations})}}],usage:{prompt_tokens:100,completion_tokens:50}};
      const checked=validate(response,prepared);
      assert.equal(checked.status,'validated');
      const bad=structuredClone(response);
      const changed=structuredClone(interpretations);changed[0].classification='mandatory';changed[0].evidence_excerpt='Invented source quote';
      bad.choices[0].message.content=JSON.stringify({interpretations:changed});
      assert.equal(validate(bad,prepared).status,'review_required');
      if (prepared.selected.some(rule=>rule.conflict)) {
        const lost=structuredClone(interpretations);lost[0].unresolved=false;
        assert.equal(validate({choices:[{message:{content:JSON.stringify({interpretations:lost})}}]},prepared).status,'review_required');
      }
      await connection.one(interpretationNode('Cache Interpretation').parameters.query,[checked.product_id,checked.version_hash,checked.model,checked.prompt_version,checked.schema_version,checked.claim_token,checked.status,JSON.stringify(checked.result),JSON.stringify(checked.usage),checked.error]);
    }
    assert.deepEqual(await claimInterpretation(),[]);
    const snapshotRun=await createRun('interpretation-snapshot',['u036']);
    const snapshotPage=await evaluatedPage(snapshotRun,null,250,true);
    assert.equal(snapshotPage.products.filter(p=>p.interpretation).length,3);
    assert.ok(snapshotPage.evaluations.some(e=>[...e.source_issues,...e.preferences].some(c=>c.interpretation)));
    const hdfc=snapshotPage.evaluations.find(e=>e.product_id==='hdfc-personal-loan-salaried');
    if(hdfc)assert.ok(hdfc.source_issues.some(c=>c.issue_type==='source_conflict'));
    await persist(snapshotPage,null,250);
    await connection.none("UPDATE interpretation_cache SET result=jsonb_set(result,'{interpretations,0,explanation}','\"A later cached explanation\"') WHERE status='validated'");
    assert.deepEqual(await evaluatedPage(snapshotRun,null,250,true),snapshotPage);
    assert.equal((await persist(await evaluatedPage(snapshotRun,null,250,true),null,250)).duplicate,true);
    assert.equal((await connection.one("SELECT accept_matching_run('users.ingested:interpretation-snapshot','interpretation-snapshot') AS id")).id,snapshotRun);
    const laterRun=await createRun('later-interpretation',['u036']);
    const later=await evaluatedPage(laterRun,null,250,true);
    assert.notDeepEqual(later.products,snapshotPage.products);
    await connection.none("UPDATE interpretation_cache SET status='review_required' WHERE status='validated'");
    const unavailableRun=await createRun('unavailable-interpretation',['u036']);
    const unavailable=await evaluatedPage(unavailableRun,null,250,true);
    assert.ok(unavailable.products.every(p=>!p.interpretation));
    assert.deepEqual(unavailable.evaluations.map(e=>e.status),snapshotPage.evaluations.map(e=>e.status));
    await connection.none("UPDATE interpretation_cache SET status='validated' WHERE status='review_required'");
    await connection.none("ALTER TABLE run_products ADD CONSTRAINT test_snapshot_failure CHECK(run_id<>'matching:interpretation-rollback') NOT VALID");
    try {
      await assert.rejects(()=>createRun('interpretation-rollback',['u036']),/test_snapshot_failure/);
      assert.equal((await connection.one("SELECT count(*)::int AS n FROM matching_runs WHERE batch_id='interpretation-rollback'")).n,0);
      assert.equal((await connection.one("SELECT count(*)::int AS n FROM ingestion_receipts WHERE batch_id='interpretation-rollback'")).n,0);
    } finally {await connection.none('ALTER TABLE run_products DROP CONSTRAINT test_snapshot_failure');}
    const legacyRun=await createRun('legacy-evaluator',['u036']);
    await connection.none("UPDATE matching_runs SET evaluator_version='deterministic-v1' WHERE run_id=$1",[legacyRun]);
    const legacyPage=await evaluatedPage(legacyRun,null,250,true);
    assert.equal(legacyPage.evaluator_version,'deterministic-v1');
    assert.ok(legacyPage.products.every(p=>!p.interpretation));
    await persist(legacyPage,null,250);
    assert.equal((await persist(await evaluatedPage(legacyRun,null,250,true),null,250)).duplicate,true);
    console.log('Matching interpretation tests passed: categorized issues, unpublished criteria, validated explanations, immutable snapshots, missing cache, rollback, replay, and legacy evaluator retries.');
    await connection.one(saveSQL,[JSON.stringify({...products[0],extractor_version:'test-new-source-version'})]);
    const changedInterpretation=(await claimInterpretation())[0];
    assert.equal(changedInterpretation.product_id,products[0].product_id);
    assert.equal(changedInterpretation.attempt_count,1);
    assert.equal(validate({error:'Unavailable'},prepare(changedInterpretation)).status,'failed');
    const prepNode=name=>input.notification_prepare.nodes.find(n=>n.name===name);
    const sendNode=name=>input.notification_send.nodes.find(n=>n.name===name);
    const loadNotifications=()=>connection.any(prepNode('Load Notification Page').parameters.query);
    assert.deepEqual(await loadNotifications(),[]);
    await connection.none("UPDATE notification_settings SET sender='sender@example.com',recipient='owned@example.com'");
    let preparedJobs=0;
    for(let i=0;i<5;i++) {
      const claimed=(await loadNotifications())[0];if(!claimed)break;
      assert.ok(claimed.people.length<=250);
      const rendered=new Function('$json',prepNode('Render Digests').parameters.jsCode)(claimed)[0].json;
      if(rendered.jobs.length) {
        const bad=structuredClone(rendered.jobs);bad[0].payload.to='sample@example.com';
        await assert.rejects(()=>connection.one(prepNode('Save Notification Jobs').parameters.query,[rendered.run_id,rendered.claim_token,JSON.stringify(bad)]),/Unapproved notification target/);
      }
      preparedJobs+=(await connection.one(prepNode('Save Notification Jobs').parameters.query,[rendered.run_id,rendered.claim_token,JSON.stringify(rendered.jobs)])).jobs_added;
    }
    assert.ok(preparedJobs>2);
    const messages=await connection.many('SELECT * FROM notifications');
    for(const message of messages) {
      assert.equal(message.payload.to,'owned@example.com');
      assert.equal(message.status,'deferred');
      assert.match(message.payload.html,/not loan approval/);
    }
    const fakePage={run_id:'r',claim_token:'c',sender:'sender@example.com',recipient:'owned@example.com',people:[{user_id:'x',name:'<img src=x onerror=alert(1)>',matches:[{product_name:'<b>Loan</b>',status:'conditional_candidate',interest_min_bps:1000,interest_max_bps:2000,evaluation:{passed_checks:[],outstanding_requirements:[{field:'age',reason:'Missing'}]},url:'javascript:alert(1)'}]}]};
    const safeHTML=new Function('$json',prepNode('Render Digests').parameters.jsCode)(fakePage)[0].json.jobs[0].payload.html;
    assert.ok(!safeHTML.includes('<img'));
    assert.ok(!safeHTML.includes('javascript:'));
    fakePage.people[0].matches[0].evaluation.outstanding_requirements=[
      {field:'work_experience_years',reason:'Required numeric fact is missing',issue_type:'missing_fact'},
      {field:'monthly_income_paise',reason:'Conflicting source claims',conflict:{status:'unresolved'},interpretation:{explanation:'Conflicting <claims> stay unresolved'}},
    ];
    fakePage.people[0].matches[0].evaluation.passed_checks=[{field:'nationality',assumptions:[{field:'nationality',value:'Indian'}]},{field:'monthly_income_paise',assumptions:[{field:'income_basis',value:'net_monthly_INR'}]}];
    const categorizedMessage=new Function('$json',prepNode('Render Digests').parameters.jsCode)(fakePage)[0].json.jobs[0].payload;
    assert.match(categorizedMessage.text,/Nationality \(assumed Indian nationality\)/);
    assert.match(categorizedMessage.text,/Income requirement \(assumed net monthly INR income\)/);
    assert.match(categorizedMessage.text,/Missing applicant fact/);
    assert.match(categorizedMessage.text,/Source conflict/);
    assert.match(categorizedMessage.html,/Conflicting &lt;claims&gt; stay unresolved/);
    fakePage.people[0].matches[0].url='https://www.icici.bank.in/personal-banking/loans/personal-loan/eligibility';
    const renderWithoutURL=new Function('$json','URL',prepNode('Render Digests').parameters.jsCode);
    assert.match(renderWithoutURL(fakePage,undefined)[0].json.jobs[0].payload.html,/Official product criteria/);
    fakePage.people[0].matches[0].url='https://www.icici.bank.in.evil.example/loan';
    assert.ok(!renderWithoutURL(fakePage,undefined)[0].json.jobs[0].payload.html.includes('href='));
    await assert.rejects(()=>connection.one('SELECT release_notifications(2)'),/not configured and enabled/);
    await connection.none('UPDATE notification_settings SET enabled=true');
    assert.equal((await connection.one('SELECT release_notifications(2) AS n')).n,2);
    assert.equal((await connection.one('SELECT release_notifications(2) AS n')).n,0);
    const claimNotification=()=>connection.any(sendNode('Claim Notification').parameters.query);
    await connection.none("UPDATE notification_settings SET recipient='different@example.com'");
    assert.deepEqual(await claimNotification(),[]);
    await connection.none("UPDATE notification_settings SET recipient='owned@example.com'");
    const sending=(await claimNotification())[0];
    new Function('$json',sendNode('Validate Recipient').parameters.jsCode)(sending);
    await connection.one(sendNode('Record Send Outcome').parameters.query,[sending.notification_id,sending.claim_token,'mock-ses-message']);
    assert.equal((await connection.one('SELECT status FROM notifications WHERE notification_id=$1',[sending.notification_id])).status,'accepted');
    const interrupted=(await claimNotification())[0];
    await connection.none("UPDATE notifications SET claimed_until=now()-interval '1 second' WHERE notification_id=$1",[interrupted.notification_id]);
    assert.deepEqual(await claimNotification(),[]);
    assert.equal((await connection.one('SELECT status FROM notifications WHERE notification_id=$1',[interrupted.notification_id])).status,'ambiguous');
    assert.equal((await connection.one('SELECT count(*)::int AS n FROM notification_items')).n,(await connection.one('SELECT count(*)::int AS n FROM matches')).n);
    console.log('Notification fixture tests passed: frozen digests, zero-match dispatch, controlled recipients, escaping, release cap, accepted MessageId, and interrupted-send ambiguity. No email sent.');
    console.log('LLM fixture tests passed: schema/evidence validation, conflict preservation, no per-user calls, version cache hits/invalidation, and safe gateway failure. No paid requests made.');
    console.log('Finalization tests passed: atomic matches/completion/notification intent, replay, unfinished runs, rollback, and zero matches.');
    console.log('Worker tests passed: exclusive claims, expiry recovery, stale-worker fencing, saved-cursor resume, and exhausted-run exclusion.');
    console.log('Page persistence tests passed: duplicate/old retries, frozen settings/version, rollback after result inserts, snapshot FK, ordered progress, empty survivors, and terminal pages.');
    console.log('Eligibility tests passed: boundaries, missing facts, preferences, conflicts, explicit demo assumptions, repeat determinism, empty pages, and SQL consistency across 132 users / 528 synthetic pairs.');
  } finally {
    await connection.none('SET search_path TO public');
    await connection.none(`DROP SCHEMA IF EXISTS ${schema} CASCADE`);
    connection.done();
    pgp.end();
  }
}
main().catch(error => {console.error(error.stack);pgp.end();process.exitCode=1;});

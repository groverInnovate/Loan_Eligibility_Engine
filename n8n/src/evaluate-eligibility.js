function evaluateLegacy(page, options) {
  const demo = options.use_demo_assumptions === true;
  const products = new Map(page.products.map(product => [JSON.stringify([product.product_id, product.version_hash]), product]));
  if (products.size !== page.products.length) throw new Error('Ambiguous product versions');
  function check(rule, user, index) {
    if (!rule || typeof rule !== 'object' || Array.isArray(rule)) rule = {classification: 'unknown', reason: 'Malformed source rule'};
    const result = {rule_index: index, field: rule.field ?? 'unknown', classification: rule.classification ?? 'unknown', outcome: 'unknown', reason: '', assumptions: [], evidence: rule.evidence ?? null};
    const unknown = (reason, missing = []) => ({...result, reason, missing_fields: missing});
    if ('conflict' in rule) return {...unknown('Source conflict requires review'), conflict: rule.conflict};
    if (!['mandatory', 'conditional', 'preferred', 'unknown'].includes(rule.classification)) return unknown('Unsupported rule classification');
    if (rule.classification === 'unknown') return unknown(rule.reason ?? 'Source does not establish this requirement');
    if (rule.classification === 'conditional' || 'condition' in rule || 'unresolved_mapping' in rule) return unknown('Rule applicability or employment mapping remains unresolved');
    const field = rule.field;
    let actual = user[field];
    if (field === 'nationality' && (actual === null || actual === undefined) && demo) {
      actual = 'Indian';
      result.assumptions.push({field, value: actual, provenance: 'User-approved assumption for the supplied demo dataset'});
    }
    if (field === 'monthly_income_paise' && rule.basis === 'net_monthly_INR') {
      if (user.income_basis == null && demo) {
        result.assumptions.push({field: 'income_basis', value: 'net_monthly_INR', provenance: 'User-approved assumption for the supplied demo dataset'});
      } else if (user.income_basis !== 'net_monthly_INR') {
        return unknown('Net monthly INR income basis is unverified', ['income_basis']);
      }
    } else if ('basis' in rule && !(field === 'age_at_maturity' && rule.basis === 'end_of_loan_tenure')) {
      return unknown('Unsupported rule basis');
    }
    if (field === 'age_at_maturity') {
      if (rule.basis !== 'end_of_loan_tenure') return unknown('Unsupported maturity basis');
      const missing = ['age', 'requested_tenure_months'].filter(key => typeof user[key] !== 'number' || !Number.isFinite(user[key]));
      if (missing.length) return unknown('Age at maturity needs the requested loan term', missing);
      if (user.age < 1 || user.age > 120 || !Number.isSafeInteger(user.requested_tenure_months) || user.requested_tenure_months <= 0) return unknown('Invalid age or requested loan term');
      if ('required_inputs' in rule && (!Array.isArray(rule.required_inputs) || rule.required_inputs.some(key => !['age', 'requested_tenure_months'].includes(key)))) return unknown('Unsupported maturity inputs');
      actual = user.age + user.requested_tenure_months / 12;
    } else if ('required_inputs' in rule) {
      return unknown('Unsupported additional input requirements');
    }
    const numeric = ['age', 'credit_score', 'monthly_income_paise', 'work_experience_years', 'current_employer_years', 'age_at_maturity'];
    const categorical = ['employment_status', 'nationality', 'employer_category'];
    if (numeric.includes(field)) {
      if ('unit' in rule && rule.unit != null && (!['age', 'age_at_maturity', 'work_experience_years', 'current_employer_years'].includes(field) || rule.unit !== 'years')) return unknown('Unsupported rule unit');
      if (typeof actual !== 'number' || !Number.isFinite(actual)) return unknown('Required numeric fact is missing', [field]);
      if (actual < 0 || (field === 'age' && (actual < 1 || actual > 120)) || (field === 'credit_score' && (actual < 300 || actual > 900)) || (field === 'monthly_income_paise' && !Number.isSafeInteger(actual))) return unknown('Invalid numeric fact', [field]);
      const valid = value => typeof value === 'number' && Number.isFinite(value);
      let passed;
      if (rule.operator === 'between' && valid(rule.min) && valid(rule.max) && rule.min <= rule.max) passed = actual >= rule.min && actual <= rule.max;
      else if (valid(rule.value)) {
        if (rule.operator === 'at_least') passed = actual >= rule.value;
        if (rule.operator === 'at_most') passed = actual <= rule.value;
        if (rule.operator === 'equals') passed = actual === rule.value;
      }
      if (passed === undefined) return unknown('Unsupported operator or unknown/invalid numeric bounds');
      return {...result, outcome: passed ? 'pass' : 'fail', reason: `${field} ${passed ? 'satisfies' : 'fails'} ${rule.operator}`};
    }
    if (categorical.includes(field)) {
      if (typeof actual !== 'string' || !actual.trim()) return unknown('Required categorical fact is missing', [field]);
      if (field === 'employment_status' && !['Salaried', 'Self-Employed', 'Business'].includes(actual)) return unknown('Employment label needs review');
      if (field === 'employment_status' && actual === 'Business' && (rule.value === 'Self-Employed' || (Array.isArray(rule.values) && rule.values.includes('Self-Employed')))) return unknown('Business is not mapped to Self-Employed');
      let passed;
      if (rule.operator === 'equals' && typeof rule.value === 'string' && rule.value.trim()) passed = actual === rule.value;
      if (rule.operator === 'in' && Array.isArray(rule.values) && rule.values.length && rule.values.every(value => typeof value === 'string' && value.trim())) passed = rule.values.includes(actual);
      if (passed === undefined) return unknown('Unsupported categorical operator or values');
      return {...result, outcome: passed ? 'pass' : 'fail', reason: `${field} ${passed ? 'satisfies' : 'fails'} ${rule.operator}`};
    }
    return unknown('Unsupported rule field');
  }
  const evaluations = page.candidates.map(user => {
    const product = products.get(JSON.stringify([user.product_id, user.version_hash]));
    if (!product) throw new Error('Candidate is missing its frozen product version');
    const rules = Array.isArray(product.rules) && product.rules.length ? product.rules : [{field: 'product_rules', classification: 'unknown', reason: 'No validated eligibility rules'}];
    const checks = rules.map((rule, index) => check(rule, user, index));
    const preferences = checks.filter(check => check.classification === 'preferred');
    const hard = checks.filter(check => check.classification !== 'preferred');
    const failure_reasons = hard.filter(check => check.outcome === 'fail');
    const outstanding_requirements = hard.filter(check => check.outcome === 'unknown');
    if (!hard.length) outstanding_requirements.push({field: 'product_rules', outcome: 'unknown', reason: 'No hard eligibility requirements established'});
    return {
      user_id: user.user_id, product_id: user.product_id, version_hash: user.version_hash,
      status: failure_reasons.length ? 'failed' : outstanding_requirements.length ? 'conditional_candidate' : 'checked_rules_passed',
      passed_checks: hard.filter(check => check.outcome === 'pass'), failure_reasons, outstanding_requirements, preferences
    };
  });
  const evaluation_counts = {failed: 0, conditional_candidate: 0, checked_rules_passed: 0};
  for (const evaluation of evaluations) evaluation_counts[evaluation.status]++;
  return {...page, evaluator_version: 'deterministic-v1', assumption_policy: demo ? 'supplied_demo_dataset' : 'none', evaluations, evaluation_counts};
}

function evaluatePage(page, options) {
  const evaluated = evaluateLegacy(page, options);
  // Resume existing runs with their original evaluator and retry payloads.
  if (page.evaluator_version === 'deterministic-v1') return evaluated;
  const current = !page.evaluator_version || page.evaluator_version === 'deterministic-v4';
  const candidates = new Map(page.candidates.map(user => [JSON.stringify([user.user_id,user.product_id,user.version_hash]),user]));
  const clean = value => String(value ?? '').replace(/\s+/g, ' ').trim();
  for (const evaluation of evaluated.evaluations) {
    const product = page.products.find(p => p.product_id === evaluation.product_id && p.version_hash === evaluation.version_hash);
    const snapshot = product.interpretation;
    const interpretations = snapshot?.result?.interpretations;
    const checks = [...evaluation.passed_checks, ...evaluation.failure_reasons, ...evaluation.outstanding_requirements, ...evaluation.preferences];
    for (const check of checks) {
      const rule = product.rules?.[check.rule_index];
      const candidate = candidates.get(JSON.stringify([evaluation.user_id,evaluation.product_id,evaluation.version_hash]));
      if (current && rule?.classification === 'mandatory' && rule.field === 'age_at_maturity' && rule.operator === 'at_most' &&
          rule.basis === 'end_of_loan_tenure' && (rule.unit == null || rule.unit === 'years') &&
          !['condition','conflict','unresolved_mapping'].some(key => key in rule) &&
          (!('required_inputs' in rule) || (Array.isArray(rule.required_inputs) && rule.required_inputs.every(key => ['age','requested_tenure_months'].includes(key)))) &&
          typeof rule.value === 'number' && Number.isFinite(rule.value) &&
          typeof candidate?.age === 'number' && candidate.age >= 1 && candidate.age <= 120 && candidate.age > rule.value) {
        check.outcome = 'fail';
        check.reason = 'Current age already exceeds the maximum age at loan maturity';
        delete check.missing_fields;
      }
      if (page.evaluator_version !== 'deterministic-v2') {
        for (const assumption of check.assumptions ?? []) assumption.provenance = 'Configured dataset assumption: Indian nationality and net monthly INR income';
      }
      if (rule?.not_published === true && rule.classification === 'unknown' && rule.operator === 'unspecified' && rule.value === null && !['conflict','condition','unresolved_mapping'].some(key => key in rule)) {
        check.outcome = 'not_published';
        check.reason = rule.reason;
      }
      if (check.outcome === 'unknown') {
        if (check.conflict?.reason) check.reason = check.conflict.reason;
        check.issue_type = check.conflict ? 'source_conflict' : check.missing_fields?.length ? 'missing_fact' : 'source_condition';
      }
      if (Array.isArray(interpretations) && snapshot.model === 'openai/gpt-4.1-mini' && snapshot.prompt_version === 'source-v1' && snapshot.schema_version === 'interpretation-v1') {
        const items = interpretations.filter(item => item && typeof item === 'object' && item.rule_index === check.rule_index);
        const item = items[0];
        const evidence = clean(JSON.stringify(rule?.evidence ?? rule?.conflict?.claims ?? product.evidence));
        if (items.length === 1 && item.classification === check.classification && typeof item.explanation === 'string' && item.explanation.trim() && item.explanation.length <= 1500 && typeof item.evidence_excerpt === 'string' && clean(item.evidence_excerpt).length >= 8 && evidence.includes(clean(item.evidence_excerpt)) && typeof item.unresolved === 'boolean' && (!(rule?.classification === 'conditional' || rule?.conflict) || item.unresolved)) {
          check.interpretation = {explanation:item.explanation,evidence_excerpt:item.evidence_excerpt,unresolved:item.unresolved,model:snapshot.model,prompt_version:snapshot.prompt_version,schema_version:snapshot.schema_version};
        }
      }
    }
    evaluation.unpublished_criteria = evaluation.outstanding_requirements.filter(check => check.outcome === 'not_published');
    if (current) evaluation.failure_reasons = checks.filter(check => check.classification !== 'preferred' && check.outcome === 'fail');
    evaluation.outstanding_requirements = evaluation.outstanding_requirements.filter(check => check.outcome === 'unknown');
    evaluation.missing_facts = evaluation.outstanding_requirements.filter(check => check.issue_type === 'missing_fact');
    evaluation.source_issues = evaluation.outstanding_requirements.filter(check => check.issue_type !== 'missing_fact');
    if (!evaluation.passed_checks.length && !evaluation.failure_reasons.length && !evaluation.outstanding_requirements.length) {
      const issue = {field:'product_rules',outcome:'unknown',issue_type:'source_condition',reason:'No hard eligibility requirements established'};
      evaluation.outstanding_requirements.push(issue);
      evaluation.source_issues.push(issue);
    }
    evaluation.known_criteria_passed = evaluation.passed_checks.length > 0 && evaluation.failure_reasons.length === 0;
    evaluation.status = evaluation.failure_reasons.length ? 'failed' : evaluation.outstanding_requirements.length ? 'conditional_candidate' : 'checked_rules_passed';
  }
  evaluated.evaluator_version = current ? 'deterministic-v4' : page.evaluator_version;
  evaluated.evaluation_counts = {failed:0,conditional_candidate:0,checked_rules_passed:0};
  for (const evaluation of evaluated.evaluations) evaluated.evaluation_counts[evaluation.status]++;
  return evaluated;
}
return [{json: evaluatePage($json, $('Validate Page').first().json)}];

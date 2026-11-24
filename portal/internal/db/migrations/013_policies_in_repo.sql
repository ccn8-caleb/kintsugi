-- Policy rules now live in the repository (.kintsugi/policies/*.yaml), read by
-- the portal and kintsugi-audit alike. Findings keep the rule id as plain text:
-- they are history and outlive rules that are later deleted or renamed.
ALTER TABLE policy_findings DROP CONSTRAINT IF EXISTS policy_findings_rule_id_fkey;
DROP TABLE IF EXISTS policy_rules;

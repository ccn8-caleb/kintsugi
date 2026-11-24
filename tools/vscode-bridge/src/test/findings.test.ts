import assert from 'node:assert/strict';
import { test } from 'node:test';
import { checkable, toProblems } from '../findings';

test('toProblems: severity, 0-based line and a readable message', () => {
  const problems = toProblems(
    [
      { ruleId: 'tf-tags', resourceName: 'main.tf#aws_s3_bucket.a', status: 'violation', missingKeys: ['env', 'owner'], details: { line: 7 } },
      {
        ruleId: 'k8s-tier',
        resourceName: 'gitops/api.yaml#Deployment/api',
        status: 'drift',
        missingKeys: [],
        details: { line: 5, invalid: [{ key: 'kintsugi.tier', value: 'edge', expected: 'one of app, data' }] },
      },
      { ruleId: 'docker-info', resourceName: 'x.yaml#ConfigMap/c', status: 'drift', missingKeys: ['owner'] },
      { ruleId: 'ok', resourceName: 'x', status: 'pass', missingKeys: [] },
    ],
    { 'tf-tags': 'block', 'k8s-tier': 'warn', 'docker-info': 'info' },
  );
  assert.deepEqual(problems, [
    { line: 6, severity: 'error', message: 'aws_s3_bucket.a: missing env, owner', ruleId: 'tf-tags' },
    { line: 4, severity: 'warning', message: 'Deployment/api: kintsugi.tier=edge (expected one of app, data)', ruleId: 'k8s-tier' },
    { line: 0, severity: 'info', message: 'ConfigMap/c: missing owner', ruleId: 'docker-info' },
  ]);
});

test('checkable: manifests and Terraform, not rule files', () => {
  assert.equal(checkable('gitops/apps/api.yaml'), true);
  assert.equal(checkable('infra/main.tf'), true);
  assert.equal(checkable('.kintsugi/policies/tf-required-tags.yaml'), false);
  assert.equal(checkable('README.md'), false);
});

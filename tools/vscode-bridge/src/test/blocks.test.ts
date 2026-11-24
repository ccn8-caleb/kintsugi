import assert from 'node:assert/strict';
import { test } from 'node:test';
import { indentTo, placementHint, promptOrder } from '../blocks';

test('indentTo indents continuation lines only and drops the final newline', () => {
  assert.equal(indentTo('a: 1\nb:\n  c: 2\n', '    '), 'a: 1\n    b:\n      c: 2');
  assert.equal(indentTo('x\n\ny\n', '  '), 'x\n\n  y');
});

test('promptOrder asks required parameters first', () => {
  const order = promptOrder({ properties: { zeta: { type: 'string' }, alpha: { type: 'string' }, team: { type: 'string' } }, required: ['team'] });
  assert.deepEqual(order.map(([n]) => n), ['team', 'alpha', 'zeta']);
});

test('placementHint describes where a block goes', () => {
  assert.equal(placementHint({ mode: 'merge', path: 'metadata.labels' }), 'under metadata.labels');
  assert.equal(placementHint({ mode: 'merge', path: 'spec.template.spec.containers[*]', select: { kind: 'Deployment' } }), 'under spec.template.spec.containers[*] of kind=Deployment');
  assert.equal(placementHint({ mode: 'append' }), 'at the top level of the file');
  assert.equal(placementHint({ mode: 'document' }), '');
});

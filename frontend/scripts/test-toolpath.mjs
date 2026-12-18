import { test } from 'node:test';
import assert from 'node:assert/strict';
import { parsePaths } from '../src/toolpath.ts';
import { travel } from '../src/toolpathTypes.ts';

test('Bambu layer markers exclude startup and avoid double-counting z hops', () => {
  const p = parsePaths([
    'M83', 'G1 X100 E1', '; CHANGE_LAYER', '; Z_HEIGHT: 0.2',
    '; layer num/total_layer_count: 1/2', 'G0 X10 Z.2', '; FEATURE: Outer wall',
    'G1 X20 E1', 'G0 Z1', 'G0 X30', 'G0 Z.2', 'G1 X40 E1',
    '; CHANGE_LAYER', '; Z_HEIGHT: 0.4', '; layer num/total_layer_count: 2/2',
    'G0 Z.4', '; FEATURE: Support', 'G1 X50 E.5', '; FEATURE: Custom', 'G1 X100 E3'
  ].join('\n'));
  assert.deepEqual(p.layers.map(l=>[l.z,l.moves]), [[0.2,2],[0.4,1]]);
  assert.deepEqual([...p.kinds], [0,travel,0,4]);
  assert.equal(p.layers[0].end,p.layers[1].start);
});

test('absolute E resets, retraction, relative XY and unmarked layer fallback', () => {
  const p = parsePaths('G90\nM82\nG1 X2 Z.2 E3\nG1 X3 E2\nG92 E0\nG1 X4 E.1\nG91\nG1 X1 Z.2 E.1');
  assert.equal(p.inferred,true);
  assert.deepEqual(p.layers.map(l=>l.moves),[2,1]);
  assert.deepEqual([...p.kinds], [6,travel,6,6]);
  assert.equal(p.positions.at(-3),5);
});

test('I/J and radius arcs follow semicircles and terminate at commanded points', () => {
  const p = parsePaths('M83\nG1 X10 Y0\nG3 X-10 Y0 I-10 J0 E2\nG2 X10 Y0 R10 E2');
  assert.ok(Math.abs(p.layers[0].distance - 20*Math.PI)<0.15);
  assert.deepEqual([...p.positions.slice(-3)],[10,0,0]);
  assert.ok(p.kinds.length>20);
});

test('travel and priming alone do not produce a layer', () => {
  assert.throws(()=>parsePaths('G0 X10 Y20\nG1 E1\nG1 X5 E0'),/没有可预览/);
});

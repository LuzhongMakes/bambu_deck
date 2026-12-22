import assert from 'node:assert/strict';
import test from 'node:test';
import { dispatchPlan, historyGroups, interruptDispatch, newDispatch, offsetLabel, streamDispatch, updateDispatch } from '../src/batchDispatch.ts';

const pair = ['A', 'B'].map(serial => ({serial, ams_mapping: []}));

test('ordered offsets, bounds, single target and explicit opt-out', () => {
  const plan = dispatchPlan(6, true, '60', 1800);
  assert.equal(offsetLabel(5, plan), '+5 分');
  assert.equal(offsetLabel(0, plan), '立即处理');
  assert.equal(offsetLabel(3, dispatchPlan(4, true, '90', 1800)), '+4 分 30 秒');
  assert.equal(dispatchPlan(1, true, '').seconds, 0);
  assert.equal(dispatchPlan(2, false, '60').seconds, 0);
  assert.equal(dispatchPlan(2, true, '1800', 1800).error, '');
  assert.match(dispatchPlan(2, true, '60').error, /升级/);
  for (const value of ['', '0', '1.5', '1e2', '-1', '1801']) assert.ok(dispatchPlan(2, true, value, 1800).error);
});

test('waiting allows stopping; cancelled targets are not failures in progress or history', () => {
  const run = newDispatch(pair);
  updateDispatch(run, {event:'job_created', job:{id:9}, total:2});
  updateDispatch(run, {event:'printer_start', index:1, serial:'A'});
  updateDispatch(run, {event:'printer_done', index:1, result:{serial:'A', ok:true}});
  updateDispatch(run, {event:'printer_wait', index:2, serial:'B', remaining_seconds:59});
  assert.match(run.summary, /59 秒/);
  assert.equal(run.started, 1);
  updateDispatch(run, {event:'complete', result:{success_count:1, failed_count:0, cancelled_count:1, results:[{serial:'A',ok:true},{serial:'B',cancelled:true}]}});
  assert.deepEqual(run.steps.map(step => step.status), ['success', 'cancelled']);
  assert.deepEqual(historyGroups([{serial:'B',status:'cancelled'}], String), [{label:'已取消', text:'已取消：B'}]);
});

test('chunked UTF-8 NDJSON with no final newline keeps all-failed results', async t => {
  const run = newDispatch(pair);
  const events = [{event:'file_ready', filename:'模型'}, {event:'complete', result:{ok:false, failed_count:2, success_count:0, results:[{serial:'A',error:'已离线'},{serial:'B',error:'忙碌'}]}}];
  const bytes = new TextEncoder().encode(events.map(e => JSON.stringify(e)).join('\n'));
  t.mock.method(globalThis, 'fetch', async () => new Response(new ReadableStream({ start(c) {
    for (let i=0; i<bytes.length; i+=2) c.enqueue(bytes.slice(i,i+2));
    c.close();
  }})));
  await streamDispatch('/mock', {}, event => updateDispatch(run, event), assert.fail);
  assert.equal(run.steps[0].detail, '已离线');
  assert.equal(run.finished, true);
  assert.equal(run.result.failed_count, 2);
});

test('disconnect preserves known receipts and does not suggest remaining devices were cancelled', async t => {
  const run = newDispatch(pair);
  t.mock.method(globalThis, 'fetch', async () => new Response('{"event":"printer_done","index":1,"result":{"serial":"A","ok":true}}\n'));
  await streamDispatch('/mock', {}, event => updateDispatch(run, event), assert.fail).catch(error => interruptDispatch(run, error));
  assert.deepEqual(run.steps.map(step => step.status), ['success', 'unknown']);
  assert.match(run.summary, /核对/);
});

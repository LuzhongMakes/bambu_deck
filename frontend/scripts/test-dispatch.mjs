import assert from 'node:assert/strict';
import test from 'node:test';
import { schedule, canStop, queueFeed, queueSummary, queueState } from '../src/dispatchQueue.ts';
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

const circuits = ['A1', 'A2', 'B1'].map(serial => ({ serial, machine_group: serial[0], ams_mapping: [] }));

test('preview preserves global order unless independent circuits are confirmed', () => {
  const global = schedule(circuits, true, '60', 1800, false, true);
  assert.equal(global.canGroup, true);
  assert.equal(global.grouped, false);
  assert.deepEqual(global.ordered, circuits);
  assert.deepEqual(global.labels, ['批次首台', '+1 分', '+2 分']);
  const grouped = schedule(circuits, true, '60', 1800, true, true);
  assert.deepEqual(grouped.ordered.map(p => p.serial), ['A1', 'B1', 'A2']);
  assert.deepEqual(grouped.labels, ['组内首台', '组内首台', '+1 分']);
  assert.deepEqual(circuits.map(p => p.serial), ['A1', 'A2', 'B1']);
  assert.match(schedule([circuits[0], circuits[2]], true, '60', 1800, true, true).summary, /不额外等待/);
});

test('a single group or missing assignment cannot confirm independent pacing', () => {
  for (const targets of [circuits.slice(0, 2), [...circuits, pair[0]], [...circuits, { ...pair[0], machine_group: ' 未分组 ' }]]) {
    const preview = schedule(targets, true, '60', 1800, true, true);
    assert.equal(preview.canGroup, false);
    assert.equal(preview.grouped, false);
    assert.ok(preview.error);
  }
  assert.equal(schedule(circuits, false, '60', 1800, false, true).canGroup, false);
});

test('last waiting device can be stopped, but not once uploading or already stopped', () => {
  const job = { status: 'running', current: 2, stage: 'printer_wait', remaining_seconds: 53,
    items: [{ status: 'ok' }, { status: 'pending' }] };
  assert.match(queueSummary(job), /已下发 1\/2 台.*53 秒/);
  assert.equal(canStop(job), true);
  assert.equal(canStop({ ...job, stage: 'printer_upload' }), false);
  assert.equal(canStop({ ...job, stopping: true }), false);
  assert.equal(canStop({ ...job, status: 'cancelled' }), false);
  assert.equal(canStop({ status: 'queued', items: job.items }), true);
  assert.match(queueState({ ...job, status: 'interrupted' }), /核对/);
});

test('closing or manually refreshing a queue discards stale replies and errors', async () => {
  const requests = [];
  const updates = [];
  const feed = queueFeed(() => {
    const request = Promise.withResolvers();
    requests.push(request);
    return request.promise;
  }, jobs => updates.push(jobs), message => updates.push(message));
  const old = feed.refresh();
  const latest = feed.refresh();
  requests[1].resolve({ jobs: [{ id: 2 }] });
  await latest;
  requests[0].resolve({ jobs: [{ id: 1 }] });
  await old;
  const closing = feed.refresh();
  feed.stop();
  requests[2].reject(new Error('offline'));
  await closing;
  assert.deepEqual(updates, [[{ id: 2 }]]);
});

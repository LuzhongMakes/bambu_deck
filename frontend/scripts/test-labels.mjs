import assert from 'node:assert/strict';
import test from 'node:test';
import Decoder from '../../frontend_h5/node_modules/qrcode-reader/dist/index.js';
import { labelOrigin, labelURL, labelMatrix } from '../src/printerLabels.ts';
import { afterLogin } from '../../frontend_h5/src/services/tap.ts';

const tag = 'mock_0123456789-ABCDEF';
test('tag URLs exclude local-only hosts, secrets, query strings and arbitrary routes', () => {
  for (const input of ['http://127.0.0.1:8020', 'http://localhost', 'http://[::1]', 'http://0.0.0.0', 'https://a:b@example.org', 'file://example.org', 'https://example.org/?x=1', 'https://example.org/ui']) assert.equal(labelOrigin(input), '');
  assert.equal(labelURL('https://deck.example/', tag), `https://deck.example/t/${tag}`);
  assert.equal(afterLogin(tag), `/pages/printer/index?tag=${tag}`);
  for (const value of ['//example.org', tag+'?op=print', undefined, '..']) {
    assert.equal(afterLogin(value), '/pages/home/index');
    assert.equal(labelURL('https://deck.example', value), '');
  }
});
test('independent decoder reads the same URL as the NDEF writer', () => {
  const url = labelURL('http://192.0.2.1:8020', tag);
  const matrix = labelMatrix(url);
  const width = 6 * matrix.length;
  const data = new Uint8ClampedArray(width * width * 4).fill(255);
  for (let y=0; y<width; y++) for (let x=0; x<width; x++) {
    const start = (y*width + x)*4;
    if (matrix[Math.floor(y/6)][Math.floor(x/6)]) data.fill(0, start, start+3);
  }
  const decoder = new Decoder();
  let decoded;
  decoder.callback = (err, result) => { if (err) throw err; decoded = result.result; };
  decoder.decode({width, height:width, data});
  assert.equal(decoded, url);
});

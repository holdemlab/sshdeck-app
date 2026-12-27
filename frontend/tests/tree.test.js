import test from 'node:test';
import assert from 'node:assert/strict';
import { filterTree, visibleRows, folderPaths, countSessions } from '../src/tree.js';

const session = (name, over = {}) => ({ id: name, name, host: `${name}.host`, target: `u@${name}.host`, note: '', ...over });
const dir = (name, path, folders = [], sessions = [], collapsed = false) => ({ name, path, folders, sessions, collapsed });

const root = dir('', [], [
  dir('Prod', ['Prod'], [dir('web', ['Prod', 'web'], [], [session('web-01'), session('web-02', { note: 'Canary box' })])],
    [session('db', { host: '10.9.9.9', target: 'admin@10.9.9.9' })], true),
  dir('empty', ['empty']),
], [session('home')]);

const rows = (r, filtering) => visibleRows(r, filtering).map((x) => `${x.depth}:${x.type}:${x.node.name}`);

test('rows: folders first, collapsed content hidden', () => {
  assert.deepEqual(rows(root, false), ['0:folder:Prod', '0:folder:empty', '0:session:home']);
  assert.deepEqual(rows(root, true), ['0:folder:Prod', '1:folder:web', '2:session:web-01', '2:session:web-02',
    '1:session:db', '0:folder:empty', '0:session:home']);
});

test('an empty query gives the same tree', () => {
  assert.equal(filterTree(root, ''), root);
  assert.equal(filterTree(root, '   '), root);
});

const found = (q) => rows(filterTree(root, q), true);

test('filter on name, host, target and note, ignoring case', () => {
  assert.deepEqual(found('WEB-01'), ['0:folder:Prod', '1:folder:web', '2:session:web-01']);
  assert.deepEqual(found('10.9.9'), ['0:folder:Prod', '1:session:db']);
  assert.deepEqual(found('admin@'), ['0:folder:Prod', '1:session:db']);
  assert.deepEqual(found('canary'), ['0:folder:Prod', '1:folder:web', '2:session:web-02']);
  assert.deepEqual(found('nothing-like-this'), []);
});

test('a matching folder keeps all its content', () => {
  assert.deepEqual(found('prod'), ['0:folder:Prod', '1:folder:web', '2:session:web-01', '2:session:web-02', '1:session:db']);
  assert.deepEqual(found('empt'), ['0:folder:empty']);
});

test('filtering does not change the input', () => {
  const before = JSON.stringify(root);
  filterTree(root, 'db');
  assert.equal(JSON.stringify(root), before);
});

test('folderPaths and countSessions', () => {
  assert.deepEqual(folderPaths(root), ['Prod', 'Prod/web', 'empty']);
  assert.equal(countSessions(root), 4);
  assert.equal(countSessions(root.folders[0]), 3);
  assert.equal(countSessions(root.folders[1]), 0);
});

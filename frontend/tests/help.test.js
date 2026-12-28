// The help texts: both languages say the same things in the same order.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import * as texts from '../src/help.js';
import { messages } from '../src/i18n.js';

const { help } = texts;
const TOPICS = ['command', 'guide', 'tunnels'];
const kind = (b) => ('h' in b ? 'h' : 'p' in b ? 'p' : 'form' in b ? 'form' : 'code' in b ? 'code' : 'unknown');

test('both languages have the same topics, blocks and examples', () => {
  assert.deepEqual(Object.keys(help).sort(), ['en', 'uk']);
  for (const lang of ['en', 'uk']) assert.deepEqual(Object.keys(help[lang]).sort(), TOPICS, lang);
  for (const topic of TOPICS) {
    const { en, uk } = { en: help.en[topic], uk: help.uk[topic] };
    assert.deepEqual(uk.blocks.map(kind), en.blocks.map(kind), topic);
    const codes = (t) => t.blocks.filter((b) => kind(b) === 'code').map((b) => b.code);
    assert.deepEqual(codes(uk), codes(en), topic);
  }
});

test('no text is empty', () => {
  for (const [lang, topics] of Object.entries(help)) {
    for (const [name, { title, blocks }] of Object.entries(topics)) {
      assert.ok(title?.trim(), `${lang} ${name} title`);
      assert.ok(blocks.length > 0, `${lang} ${name}`);
      blocks.forEach((b, i) => {
        const where = `${lang} ${name} block ${i}`;
        assert.notEqual(kind(b), 'unknown', where);
        const texts = 'h' in b || 'p' in b ? [b.h ?? b.p] : [b.form ?? b.code, b.text];
        for (const text of texts) assert.ok(typeof text === 'string' && text.trim(), where);
      });
    }
  }
});

test('the examples of the specification', () => {
  const codes = (topic) => help.en[topic].blocks.filter((b) => 'code' in b).map((b) => b.code);
  assert.ok(codes('tunnels').length > 0);
  for (const code of codes('tunnels')) assert.match(code, /^[LRD] /);
  assert.deepEqual(codes('command'), ['tmux new -A -s main', 'htop', 'journalctl -f -u nginx', 'docker exec -it app sh',
    'cd /srv/app && exec $SHELL -l', 'sudo -i']);
});

test('only the guide has blocks for one platform, and both languages mark the same', () => {
  for (const lang of ['en', 'uk']) {
    for (const [topic, { blocks }] of Object.entries(help[lang])) {
      for (const b of blocks) {
        if ('on' in b) {
          assert.equal(topic, 'guide', `${lang} ${topic}`);
          assert.ok(['linux', 'android'].includes(b.on), `${lang}: on ${b.on}`);
        }
      }
    }
  }
  assert.deepEqual(help.uk.guide.blocks.map((b) => b.on), help.en.guide.blocks.map((b) => b.on));
});

test('helpBlocks leaves out what belongs to another platform', () => {
  for (const lang of ['en', 'uk']) {
    const all = help[lang].guide.blocks;
    assert.equal(all.length, 51, lang);
    for (const [platform, count] of [['linux', 43], ['android', 35], [undefined, 27], ['plan9', 27]]) {
      const got = texts.helpBlocks(lang, 'guide', platform);
      const want = all.filter((b) => !b.on || b.on === platform);
      assert.equal(got.length, count, `${lang} ${platform}`);
      got.forEach((b, i) => assert.equal(b, want[i], `${lang} ${platform}: block ${i} is not the same object, in order`));
    }
    for (const topic of ['command', 'tunnels']) {
      assert.deepEqual(texts.helpBlocks(lang, topic, 'linux'), help[lang][topic].blocks);
    }
  }
  const headings = (platform) => texts.helpBlocks('en', 'guide', platform).filter((b) => b.h).map((b) => b.h);
  assert.ok(headings('android').includes('Extra keys') && headings('android').includes('In the background'));
  assert.ok(!headings('android').includes('Tray icon'));
  assert.ok(headings('linux').includes('Tray icon') && !headings('linux').includes('Extra keys'));
  assert.ok(headings('linux').includes('Terminal menu') && !headings('android').includes('Terminal menu'));
});

// The guide matches the app: it quotes nothing but what the interface says.
test('every quoted phrase of the guide is a label of the interface', () => {
  for (const [lang, quoted, tray] of [['en', /"([^"]*)"/g, ['Show', 'Hide', 'Quit', 'Update…']],
    ['uk', /«([^»]*)»/g, ['Показати', 'Приховати', 'Закрити', 'Оновити…']]]) {
    const labels = new Set([...Object.values(messages[lang]), ...tray]);
    const phrases = help[lang].guide.blocks.flatMap((b) => [...(b.h ?? b.p).matchAll(quoted)].map((m) => m[1]));
    assert.ok(phrases.length > 30, `${lang}: only ${phrases.length} quoted phrases`);
    assert.deepEqual(phrases.filter((p) => !labels.has(p)), [], lang);
  }
});

// Golden: the exact wording of the guide.
test('the guide is the specified text', () => {
  const golden = JSON.parse(readFileSync(new URL('golden/guide.json', import.meta.url), 'utf8'));
  for (const lang of ['en', 'uk']) assert.deepEqual(help[lang].guide, golden[lang], lang);
});

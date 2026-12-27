import assert from 'node:assert/strict';
import {parseSafely,imageIDs,findImageAt,readingStats} from './visual.js';
const media='0123456789abcdef0123456789abcdef';
const supported=[
 '', 'Hello 中文 한국어\n\n## A heading\n\nA **bold** and *italic* word.\n',
 '- One\n  - Nested\n- Two\n', '~~Removed~~ and `code`.\n',
 '```js\nconst x = 1;\n```\n', '[Example](https://example.org/a) and [image](media:'+media+')',
 '![Alt \\[brackets\\] & 中文](media:'+media+')'
];
const extensions=[
 '| A | B |\n| --- | --- |\n| 1 | 2 |',
 '- [x] task\n- [ ] next', 'Note[^1]\n\n[^1]: Footnote',
 'H~{2}~O and x^{2}', '<div>raw</div>', '![remote](https://example.org/a.png)'
];
for(const s of supported){const result=parseSafely(s);assert(result.doc,JSON.stringify({s,reason:result.reason}));}
for(const s of extensions){const result=parseSafely(s);assert(result.error||result.reason,JSON.stringify(s));}
console.log('Round-trip safety checks passed:',supported.length,'supported,',extensions.length,'preserved in source');

assert.deepEqual(imageIDs('![a](media:'+media+')\n\n`![x](media:'+media+')`\n\n![remote](https://example.org/a.png)\n\n![b](media:'+media+')\n\n```\n![x](media:'+media+')\n```'),[media]);

const sample='Text `![code](media:'+media+')` and ![alt](media:'+media+')';
const found=findImageAt(sample,sample.indexOf('alt'));
assert.equal(found?.src,'media:'+media);
assert.equal(sample.slice(found.from,found.to),'![alt](media:'+media+')');
assert.equal(findImageAt(sample,sample.indexOf('code')),null);

const escaped='![panel \\[A\\]](media:'+media+')';
assert.equal(findImageAt(escaped,3).alt,'panel [A]');
assert.equal(findImageAt(escaped,escaped.length),null,'cursor after image must insert');
assert.equal(findImageAt(escaped,0),null,'cursor before image must insert');
assert.deepEqual(imageIDs('~~~\n![x](media:'+media+')\n~~~\n\nmedia:'+media+'\n\n`'+escaped+'`'),[]);

assert.deepEqual(readingStats(''),{words:0,han:0,minutes:0});
assert.deepEqual(readingStats('## Hello **world** 中文\n\n[Read more](https://example.org/long/path)'),{words:4,han:2,minutes:1});
assert.deepEqual(readingStats('![Small image](media:'+media+')\n\n```js\nconst x = 1;\n```'),{words:5,han:0,minutes:1});

assert.deepEqual(readingStats('inter**nation**al cafe\u0301s'),{words:2,han:0,minutes:1});
assert.deepEqual(readingStats('first\nsecond  \nthird\n\nfourth'),{words:4,han:0,minutes:1});

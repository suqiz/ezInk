// Local acceptance with disposable data, a fresh administrator and a loopback listener.
// EZINK_BINARY=/path/to/ezink node frontend/acceptance-v1_2.mjs [--baseline]
import assert from 'node:assert/strict';
import {spawn, execFileSync} from 'node:child_process';
import {randomBytes} from 'node:crypto';
import {once} from 'node:events';
import {mkdtemp, mkdir, writeFile, unlink} from 'node:fs/promises';
import {createServer} from 'node:net';
import path from 'node:path';
import {setTimeout as delay} from 'node:timers/promises';
import {chromium} from 'playwright-core';

const baseline = process.argv.includes('--baseline');
const binary = path.resolve(process.env.EZINK_BINARY);
const root = await mkdtemp('/tmp/ezink-acceptance-');
const instance = path.join(root, 'instance');
const shots = path.join(root, 'screenshots');
await mkdir(shots);
console.log('Screenshots', shots);
const socket = createServer();
socket.listen(0, '127.0.0.1');
await once(socket, 'listening');
const addr = '127.0.0.1:' + socket.address().port;
socket.close();
await once(socket, 'close');
const base = 'http://' + addr;
const password = randomBytes(32).toString('hex');
const passfile = path.join(root, 'password');
await writeFile(passfile, password, {mode: 0o600});
try {
  execFileSync(binary, ['init', '--instance', instance, '--user', 'writer',
    '--password-file', passfile, '--addr', addr]);
} finally {
  await unlink(passfile);
}
const server = spawn(binary, ['serve', '--instance', instance], {stdio: 'inherit'});
let browser;
const errors = [];
const desktop = {width: 1440, height: 900};
const phone = {width: 390, height: 844};
const pages = ['/','/archives/1','/archives/2','/archives/3','/archives/4',
  '/archives/5','/archives/6','/archives/category/fieldwork','/about','/missing'];

async function open(p, url, status = 200) {
  const response = await p.goto(base + url);
  assert.equal(response.status(), status, url);
  assert.match(response.headers()['x-robots-tag'], /noindex/);
  if (url.startsWith('/admin/')) assert.equal(response.headers()['cache-control'], 'no-store');
  await p.evaluate(() => document.fonts.ready);
  return response;
}

async function checkLayout(p) {
  const {scroll, width, url} = await p.evaluate(() => ({
    scroll: document.documentElement.scrollWidth,
    width: document.documentElement.clientWidth,
    url: location.pathname,
  }));
  assert(scroll <= width, `Horizontal overflow at ${url} ${width}px (actual ${scroll}px)`);
}

async function shot(p, name, fullPage = false) {
  await checkLayout(p);
  await p.screenshot({path: path.join(shots, name + '.png'), fullPage, animations: 'disabled'});
}

async function adminPost(page) {
  const csrf = await page.locator('input[name=csrf]').first().inputValue();
  const headers = {Origin: base, Accept: 'application/json'};
  async function post(route, data, multipart = false) {
    const options = {headers: {...headers}};
    if (multipart) {
      options.multipart = {csrf, ...data};
    } else {
      const fields = new URLSearchParams(data);
      fields.set('csrf', csrf);
      options.headers['Content-Type'] = 'application/x-www-form-urlencoded';
      options.data = fields.toString();
    }
    const result = await page.request.post(base + '/admin/' + route, options);
    if (!result.ok()) throw Error(route + ': ' + result.status() + ' ' + (await result.text()).slice(0, 150));
    return result;
  }
  return post;
}

// The two versions receive the same Markdown and dates through the normal authenticated routes.
async function seed(page) {
  const post = await adminPost(page);
  for (const [name, slug] of [['Fieldwork', 'fieldwork'], ['Essays', 'essays']]) {
    await post('categories', {name, slug});
  }
  const files = {};
  for (const [name, width, height, mimeType] of [
    ['estuary.jpg', 2400, 1600, 'image/jpeg'],
    ['tide-chart.png', 640, 300, 'image/png'],
    ['marker.png', 40, 40, 'image/png'],
    ['unreferenced.jpg', 1000, 1800, 'image/jpeg'],
  ]) {
    const data = await page.evaluate(({width, height, mimeType}) => {
      const canvas = document.createElement('canvas');
      canvas.width = width;
      canvas.height = height;
      const ctx = canvas.getContext('2d');
      if (mimeType === 'image/jpeg') {
        const sky = ctx.createLinearGradient(0, 0, 0, height);
        sky.addColorStop(0, '#b4d4d5');
        sky.addColorStop(.54, '#fbe7c6');
        sky.addColorStop(1, '#698990');
        ctx.fillStyle = sky;
        ctx.fillRect(0, 0, width, height);
        for (let n = 0; n < 5; n++) {
          ctx.beginPath();
          ctx.moveTo(0, height);
          for (let i = 0; i < width; i++) {
            const x = i / width;
            const ridge = Math.sin(x * 8 + n) + .4 * Math.sin(x * 30 + n);
            ctx.lineTo(i, height * (.37 + n * .13 + ridge * .06));
          }
          ctx.lineTo(width, height);
          ctx.fillStyle = ['#91a4a5', '#618282', '#466b6b', '#285054', '#233d42'][n];
          ctx.fill();
        }
      } else {
        ctx.strokeStyle = '#208274';
        ctx.lineWidth = 4;
        ctx.beginPath();
        for (let i = 0; i < width; i++) ctx.lineTo(i, height * (.5 + .35 * Math.cos(i / 28)));
        ctx.stroke();
      }
      return canvas.toDataURL(mimeType, .9).split(',')[1];
    }, {width, height, mimeType});
    const file = {name, mimeType, buffer: Buffer.from(data, 'base64')};
    files[name] = (await (await post('media', {file}, true)).json()).id;
  }
  const article = `At half past six, the river was still moving inland. I watched a piece of driftwood cross the line between two pilings, then stop, turn and travel back the way it had come.

The tide table gave me a time for high water. It said very little about when the current would turn. For that I had to stay on the bank, with a pencil and a watch, until the wind began to lift.

## A different clock

There is a useful distinction between the height of the water and the speed of the current. When I first began keeping these notes, I treated the two as a single observation. That made the figures look tidier than the river itself.

> The most interesting part of the record was the interval between the two times.

![Mist over the estuary](media:${files['estuary.jpg']})

### Reading the *water*

Three things helped me decide which way the river was running.

1. The wake behind a marker
   - A ripple on the upstream side
   - A trail of foam on the other
2. The angle of the mooring lines
3. The direction of the floating reeds[^1]

## Field notes

| Station | First observation | Reversal | Local weather |
| --- | --- | --- | --- |
| North jetty | 06:30 | 07:12 | Light easterly |
| Ferry landing | 06:40 | 07:29 | Fog lifting |

![Tidal curve](media:${files['tide-chart.png']})

### Field notes

The notebook belongs to a particular stretch of river. These measurements are examples of how to observe a change over time, not a forecast of the next high tide.

## 观测与记录

水位和流速并不总是同时变化。清晨的河流很安静，岸边的芦苇却在轻轻摆动。

\`\`\`go
func elapsedMinutes(start, end time.Time) int { return int(end.Sub(start).Minutes()) } // Use both local timestamps from the same station.
\`\`\`

[^1]: The reeds were close to shore, where the water moves more slowly.`;
  const posts = [
    {title: 'The river keeps its own time', date: '2026-12-26', body: article,
      summary: 'A morning beside the estuary, and the small delay between high water and the turning of the current.', categories: [1, 2]},
    {title: 'A desk by the window', date: '2026-11-18', categories: [2],
      body: 'The table came from a school in the next town. Its surface is cut with names, dates and a particularly good drawing of a horse. Every morning I put my notebook over the horse.\n\nWhen I stop writing, I slide the notebook aside and let the horse back into the room.'},
    {title: '从一页手稿开始', date: '2026-09-02', categories: [1], language: 'zh-CN',
      body: '翻开旧笔记本，先看到的是纸边的一行铅笔字。它写在正文的旁边，像是一条通往另一篇文章的小路。\n\n读到这里，我想起了那年秋天在图书馆里度过的下午。'},
    {title: 'What a map leaves out', date: '2025-12-12', categories: [1],
      body: 'A map of the old railway shows every station. It leaves out the small footpath that takes you from the last platform to the sea. On a clear day, you can follow the sound of the waves.\n\n![Station marker](media:' + files['marker.png'] + ')'},
    {title: 'A translation in two voices', date: '2025-07-03',
      body: 'The little word “归” holds both the journey and the homecoming. In English I had to choose a verb, and with it a direction.\n\nI kept both versions in the margin.'},
    {title: 'First light', date: '2024-01-14', body: 'At dawn, the first train crosses the bridge.'},
    {title: 'About', date: '2024-01-01', kind: 'page', slug: 'about',
      body: 'I write about rivers, the history of maps and the notebooks we keep along the way.\n\nThe pieces here are drawn from walks along the coast and afternoons spent in the archive.'},
  ];
  const revisions = [];
  async function save(item, old) {
    const form = {kind: item.kind || 'post', title: item.title, slug: item.slug || old?.slug || '',
      body: item.body, summary: item.summary || '', date: item.date + 'T08:30:00',
      baseline: String(old?.revision || 0), language: item.language || 'en'};
    const fields = new URLSearchParams(form);
    for (const category of item.categories || []) fields.append('category', String(category));
    const route = old ? 'content/' + old.id : 'content';
    return (await post(route, fields)).json();
  }
  for (const item of posts) {
    const {id, revision} = await save(item);
    revisions.push(id + ':' + revision);
    if (!baseline && id === 1) {
      await post('publish', {kind: 'post', revision: revisions[0]});
      await open(page, '/');
      assert.equal(await page.locator('article').count(), 1);
      assert.equal(await page.locator('main a[href^="/page/"]').count(), 0);
      await shot(page, 'one-post');
    }
  }
  const batch = new URLSearchParams({kind: 'all'});
  for (const revision of revisions) batch.append('revision', revision);
  await post('publish', batch);
  await post('settings', {
    title: 'Field Notes', subtitle: 'Essays on water, language and the places between.',
    author: 'Eleanor Reed', license: '© Eleanor Reed', timezone: 'UTC', theme: 'default',
    language: 'en', navigation: 'Writing | /\nAbout | /about',
  });
  await post('settings/publish', {});
  const notebook = {title: 'In the margins of a map', date: '2026-12-27', categories: [1, 2],
    body: 'The first thing I notice about a map is the width of its margins. On this one, the cartographer left just enough room for a name, a date and a short note about the weather.\n\n## A small discovery\n\nIn the lower corner, beside the scale, someone has drawn a little boat in pencil. The boat is sailing away from the coast.'};
  const first = await save(notebook);
  await save({...notebook, body: notebook.body.replace('a little boat', 'a little fishing boat')}, first);
  await save({...posts[1], body: posts[1].body + '\n\nA note to check the date on the desk.'},
    {id: 2, revision: 2, slug: 'a-desk-by-the-window'});
  const removed = await save({title: 'A discarded outline', date: '2026-12-28', body: 'Unpublished outline.'});
  await post('content/' + removed.id + '/trash', {});
  return {first, notebook, files};
}

async function login(p) {
  await open(p, '/admin/login');
  await p.locator('[name=username]').fill('writer');
  await p.locator('[name=password]').fill(password);
  await p.getByRole('button', {name: 'Log In'}).click();
  await p.waitForURL(base + '/admin/');
}

async function commonScreens(p, draft) {
  const prefix = baseline ? 'before-' : '';
  await open(p, '/');
  assert.equal(await p.locator('article').count(), 6);
  assert.equal(await p.locator('script, article img').count(), 0);
  const html = await p.request.get(base + '/');
  console.log('Home HTML', (await html.body()).length, 'bytes');
  await shot(p, prefix + 'home-desktop', true);
  await open(p, '/archives/1');
  await p.locator('article img').first().evaluate(i => i.decode());
  await shot(p, prefix + 'article-desktop');
  await p.setViewportSize(phone);
  await shot(p, prefix + 'article-mobile');
  await open(p, '/');
  await shot(p, prefix + 'home-mobile', true);
  await p.setViewportSize(desktop);
  await open(p, '/admin/');
  await shot(p, prefix + 'dashboard');
  await open(p, '/admin/content/' + draft.id);
  await p.locator('.ProseMirror').waitFor();
  await shot(p, prefix + 'editor-desktop');
  await p.setViewportSize(phone);
  await shot(p, prefix + 'editor-mobile');
  await p.setViewportSize(desktop);
}

async function publicPages(p, {notebook}) {
  const external = [];
  const watch = request => {
    if (!request.url().startsWith(base + '/')) external.push(request.url());
  };
  p.on('request', watch);
  await open(p, '/');
  assert.equal(await p.title(), 'Field Notes');
  assert.match(await p.locator('article').first().innerText(), /A morning beside the estuary/);
  assert.equal(await p.locator('link[rel=canonical]').getAttribute('href'), base + '/');
  await p.keyboard.press('Tab');
  assert(await p.evaluate(() => document.activeElement.matches(':focus-visible') &&
    getComputedStyle(document.activeElement).outlineStyle !== 'none'), 'Visible keyboard focus');
  await p.keyboard.press('Escape');
  await p.evaluate(() => document.activeElement.blur());
  await p.emulateMedia({colorScheme: 'dark'});
  await shot(p, 'home-dark', true);
  await p.setViewportSize(phone);
  await shot(p, 'home-mobile-dark', true);
  await open(p, '/archives/1');
  const article = p.locator('article[itemscope][itemtype="https://schema.org/Article"]');
  assert.equal(await article.getAttribute('itemid'), base + '/archives/1');
  assert.equal(await article.locator('[itemprop="headline"]').count(), 1);
  assert.equal(await article.locator('[itemprop="articleBody"]').count(), 1);
  assert.equal(await article.locator('[itemprop="datePublished"]').count(), 1);
  await shot(p, 'article-mobile-dark');
  await p.setViewportSize(desktop);
  await shot(p, 'article-dark');
  await p.emulateMedia({colorScheme: 'light'});
  const toc = p.locator('.toc').first();
  if (await toc.locator('summary').count() && !(await toc.locator('a').first().isVisible())) {
    await toc.locator('summary').click();
  }
  const links = await toc.locator('a[href^="#"]').evaluateAll(nodes =>
    nodes.map(node => document.getElementById(decodeURIComponent(node.hash.slice(1)))?.id));
  assert(links.length >= 3 && links.every(Boolean) && new Set(links).size === links.length);
  await shot(p, 'contents');
  await toc.locator('a').last().click();
  assert(await p.evaluate(() => document.querySelector(':target') !== null));
  for (const selector of ['table', 'pre']) {
    const block = p.locator('article ' + selector).first();
    await block.scrollIntoViewIfNeeded();
    await checkLayout(p);
  }
  await p.locator('article img').evaluateAll(async nodes => {
    for (const node of nodes) {
      node.scrollIntoView();
      await node.decode();
    }
  });
  await p.evaluate(() => scrollTo(0, 0));
  await shot(p, 'long-article', true);
  assert.equal(await p.locator('.adjacent a[href="/archives/2"]').count(), 1);
  await open(p, '/archives');
  assert.equal(await p.locator('main a[href^="/archives/"]').count(), 6);
  await shot(p, 'archive');
  await open(p, '/archives/category/fieldwork');
  assert.equal(await p.locator('article').count(), 3);
  assert.equal(await p.locator('article img').count(), 0);
  await shot(p, 'category');
  await open(p, '/archives/3');
  assert.equal(await p.locator('html').getAttribute('lang'), 'zh-CN');
  await shot(p, 'article-chinese');
  await open(p, '/about');
  assert.equal(await p.locator('[itemtype="https://schema.org/Article"]').count(), 0);
  assert.equal(await p.locator('.adjacent').count(), 0);
  await shot(p, 'about');
  await open(p, '/missing', 404);
  await shot(p, 'not-found');
  for (const url of ['/feed', '/sitemap.xml', '/archives', '/']) {
    const output = await (await p.request.get(base + url)).text();
    assert(!output.includes(notebook.title) && !output.includes('A discarded outline'));
    if (url === '/feed') assert(output.includes('The notebook belongs to'));
    if (url === '/sitemap.xml') assert(output.includes(base + '/archives</loc>'));
  }
  for (const url of [...pages, '/archives']) {
    await open(p, url, url === '/missing' ? 404 : 200);
    assert.equal(await p.locator('script, img:not([alt])').count(), 0, url);
    for (const [width, height] of [[320, 640], [360, 800], [390, 844], [430, 932],
      [768, 1024], [1024, 768], [1280, 800], [1440, 900], [1920, 1080], [844, 390]]) {
      await p.setViewportSize({width, height});
      await checkLayout(p);
    }
  }
  await p.setViewportSize(desktop);
  await open(p, '/archives/1');
  await p.evaluate(() => { document.documentElement.style.fontSize = '200%'; });
  await checkLayout(p);
  await p.evaluate(() => { document.documentElement.style.fontSize = ''; });
  assert.deepEqual(external, []);
  p.off('request', watch);
  console.log('PASS public routes, summaries, TOC, feeds, language, focus, 10 layouts, 200% text');

  for (const [width, deviceScaleFactor] of [[390, 1], [390, 2], [1440, 1]]) {
    const ctx = await browser.newContext({viewport: {width, height: 900}, deviceScaleFactor});
    const page = await ctx.newPage();
    await open(page, '/archives/1');
    const source = await page.locator('article img').first().evaluate(async img => {
      await img.decode();
      return {url: img.currentSrc, width: img.naturalWidth, srcset: img.srcset};
    });
    assert(source.url.startsWith(base + '/media/') && source.srcset);
    console.log('Image', width, deviceScaleFactor, source.url.slice(base.length));
    await ctx.close();
  }

  // Prototype only. The candidate's bundled CSS is untouched.
  const comparison = await browser.newContext({viewport: desktop, bypassCSP: true});
  const sample = await comparison.newPage();
  await open(sample, '/archives/1');
  await shot(sample, 'editorial');
  await sample.addStyleTag({content: `
    body, body h1, body h2, body h3, body .brand, body article, body .body, body .excerpt {
      font-family: system-ui, sans-serif !important;
    }
    body .body { font-size: 18px; line-height: 1.7; }
    body h1 { font-weight: 650; letter-spacing: -.025em; }
  `});
  await shot(sample, 'minimal-sans');
  await comparison.close();
}

async function management(p, {first, notebook}) {
  const editor = '/admin/content/' + first.id;
  await open(p, '/admin/');
  assert.equal(await p.locator('script[src*="codemirror"]').count(), 0);
  for (const route of ['/admin/', '/admin/media', '/admin/releases', '/admin/trash',
    '/admin/settings', editor, editor + '/history']) {
    await open(p, route);
    for (const [width, height] of [[320, 640], [360, 800], [390, 844], [768, 1024],
      [1024, 768], [1280, 800], [1440, 900]]) {
      await p.setViewportSize({width, height});
      await checkLayout(p);
    }
  }
  await open(p, editor + '/history?revision=' + first.revision);
  assert.match(await p.locator('main').innerText(), /fishing boat/);
  assert.equal(await p.locator('.diff .added').count(), 1);
  assert.equal(await p.locator('.diff .removed').count(), 1);
  assert.equal((await p.locator('.diff').innerText()).split('fishing boat').length, 2);
  await shot(p, 'revision-comparison');
  await open(p, '/admin/media');
  await p.locator('main img').first().evaluate(i => i.decode());
  await shot(p, 'media');
  await open(p, '/admin/releases');
  await shot(p, 'releases');
  await p.locator('input[name=keep]').fill('1');
  await p.getByRole('button', {name:'Preview Cleanup'}).click();
  await p.locator('input[name=confirm]').waitFor();
  await shot(p, 'cleanup-preview');
  await p.locator('input[name=confirm]').check();
  await p.getByRole('button', {name:'Remove Listed Releases'}).click();
  await p.waitForURL('**/admin/releases');
  assert.equal(await p.locator('.releases li').count(), 2);
  await open(p, '/admin/trash');
  assert.match(await p.locator('main').innerText(), /A discarded outline/);
  await shot(p, 'trash');
  await p.getByRole('button', {name: /Restore/}).first().click();
  await p.waitForLoadState('domcontentloaded');
  assert.equal((await p.request.get(base + '/archives/9')).status(), 404);
  await open(p, '/admin/theme-preview');
  await shot(p, 'theme-preview');
  await open(p, '/admin/content/new?kind=post');
  await shot(p, 'new-post');
  await open(p, editor);
  const visual = p.locator('.ProseMirror');
  await visual.waitFor();
  const before = await visual.innerText();
  await p.locator('#focus-toggle').click();
  assert(!(await p.locator('.sidebar').isVisible()));
  await shot(p, 'focus');
  await p.keyboard.press('Escape');
  await p.locator('.sidebar').waitFor();
  assert.equal(await visual.innerText(), before);
  await p.locator('#mode-toggle').click();
  await p.locator('.cm-editor').waitFor();
  await shot(p, 'editor-markdown');
  await p.locator('#mode-toggle').click();
  await visual.waitFor();
  await p.locator('#toggle-preview').click();
  await p.locator('#preview h2').waitFor();
  await shot(p, 'quick-preview');
  await p.locator('#toggle-preview').click();
  await p.locator('#insert-image').click();
  await p.locator('#insert-dialog[open]').waitFor();
  await p.keyboard.press('Escape');
  await p.locator('#insert-dialog').waitFor({state: 'hidden'});
  await p.setViewportSize(phone);
  await p.locator('#settings-toggle').click();
  await p.locator('#content-settings').waitFor();
  await shot(p, 'content-settings');
  await p.keyboard.press('Escape');
  await p.locator('#content-settings').waitFor({state: 'hidden'});
  await p.locator('.mobile-menu summary').focus();
  await p.keyboard.press('Enter');
  await p.locator('.mobile-menu[open]').waitFor();
  await shot(p, 'navigation-mobile');
  await p.keyboard.press('Escape');
  await p.locator('.mobile-menu[open]').waitFor({state: 'hidden'});
  await p.setViewportSize(desktop);
  await open(p, editor);
  assert.equal(await p.locator('[name=title]').inputValue(), notebook.title);
  const current = 'A new heading in the margins';
  await p.locator('[name=title]').fill(current);
  const opened = p.context().waitForEvent('page');
  const response = p.context().waitForEvent('response', r => r.url() === base + '/admin/site-preview');
  await p.locator('.edit-more summary').click();
  assert.match(await p.locator('#site-preview').innerText(), /Current content · published theme/);
  await p.locator('#site-preview').click();
  const preview = await opened;
  const result = await response;
  assert.equal(result.request().method(), 'POST');
  assert.equal(result.status(), 200);
  assert.equal(result.headers()['cache-control'], 'no-store');
  assert.match(result.headers()['x-robots-tag'], /noindex/);
  await preview.locator('article').waitFor();
  assert.match(await preview.locator('article').innerText(), /A new heading in the margins/);
  assert.match(await preview.locator('header').first().innerText(), /Field Notes/);
  await shot(preview, 'site-preview');
  await preview.setViewportSize(phone);
  await shot(preview, 'site-preview-mobile');
  await preview.close();
  await p.locator('[name=title]').fill(notebook.title);
  await p.getByRole('button', {name: 'Save Draft', exact: true}).click();
  await p.waitForFunction(() => document.querySelector('#save-status').textContent === 'Saved draft');
  console.log('PASS editor, settings, keyboard, history, media, releases and trash');
}

async function recovery(p, {first}) {
  const route = '/admin/content/new?kind=post';
  const second = await p.context().newPage();
  const title = p.locator('[name=title]');
  await open(p, route);
  await open(second, route);
  for (const [name, limit] of [['title', 500], ['summary', 2000]]) {
    const field = p.locator('[name=' + name + ']');
    const text = '文'.repeat(Math.floor(limit / 3));
    await field.fill(text + '文');
    assert.match(await field.evaluate(el => el.validationMessage), /UTF-8 bytes/);
    await field.fill(text);
    assert(await field.evaluate(el => el.validity.valid));
  }
  await title.fill('Notes on the evening tide');
  await p.locator('.ProseMirror').click();
  await p.keyboard.insertText('The current turned just as the first lights came on. 潮水开始回落。');
  await p.locator('[name=summary]').fill('A walk between the quay and the bridge.');
  for (const field of await p.locator('[name=category]').all()) await field.check();
  await second.locator('[name=title]').fill('An independent notebook');
  await p.waitForFunction(() => Object.keys(sessionStorage).some(k => k.startsWith('ezink-recovery:')));
  const stored = await p.evaluate(() => Object.keys(sessionStorage)
    .filter(k => k.startsWith('ezink-recovery:')).map(k => sessionStorage[k]).join('\n'));
  assert(!/csrf|password|token/i.test(stored));
  assert(!stored.includes('An independent notebook'));
  await p.evaluate(() => {
    sessionStorage.setItem('ezink-recovery:/admin/content/new:new',
      JSON.stringify({kind: 'post', body: 'Legacy copy', csrf: 'old', password: 'old'}));
    sessionStorage.setItem('ezink-recovery:v2:page:new', '{');
  });
  await p.reload();
  await p.locator('#draft-recovery').waitFor();
  const legacy = await p.evaluate(() => sessionStorage.getItem('ezink-recovery:/admin/content/new:new'));
  assert.doesNotMatch(legacy, /csrf|password/);
  await p.evaluate(() => sessionStorage.removeItem('ezink-recovery:v2:page:new'));
  await shot(p, 'draft-recovery');
  await p.locator('#compare-draft').click();
  assert.match(await p.locator('#local-copy').innerText(), /潮水开始回落/);
  await shot(p, 'draft-comparison');
  await p.keyboard.press('Escape');
  await p.locator('#restore-draft').click();
  assert.equal(await title.inputValue(), 'Notes on the evening tide');
  assert.equal(await p.locator('[name=category]:checked').count(), 2);
  assert.match(await p.locator('[name=summary]').inputValue(), /quay/);
  await p.getByRole('button', {name: 'Save Draft', exact: true}).click();
  await p.waitForURL(/\/admin\/content\/\d+$/);
  await p.locator('.ProseMirror').waitFor();
  assert.equal(await p.evaluate(() => Object.keys(sessionStorage).filter(k => k.startsWith('ezink-recovery:')).length), 0);
  await second.reload();
  await second.locator('#draft-recovery').waitFor();
  await second.locator('#restore-draft').click();
  assert.equal(await second.locator('[name=title]').inputValue(), 'An independent notebook');
  await second.close();

  // A second tab saves an edit first. The stale response must leave both copies intact.
  const editor = '/admin/content/' + first.id;
  const stale = await p.context().newPage();
  stale.on('pageerror', e => errors.push(e.message));
  stale.on('dialog', d => d.accept());
  stale.setDefaultTimeout(7000);
  await open(stale, route);
  await stale.locator('[name=title]').fill('A separate new draft');
  await stale.waitForFunction(() => Object.keys(sessionStorage).some(k => k.endsWith(':new')));
  await open(stale, editor);
  await open(p, editor);
  await title.fill('The cartographer’s notebook');
  const saved = p.waitForResponse(r => r.url().endsWith(editor) && r.request().method() === 'POST');
  await p.getByRole('button', {name: 'Save Draft', exact: true}).click();
  assert((await saved).ok());
  await stale.locator('[name=title]').fill('A notebook for the crossing');
  const conflict = stale.waitForResponse(r => r.url().endsWith(editor) && r.status() === 409);
  await stale.getByRole('button', {name: 'Save Draft', exact: true}).click();
  await conflict;
  await stale.getByText(/Conflict/).first().waitFor();
  await shot(stale, 'conflict');
  await stale.reload();
  await stale.locator('#compare-draft').click();
  assert.match(await stale.locator('#server-copy').innerText(), /cartographer/);
  assert.match(await stale.locator('#local-copy').innerText(), /crossing/);
  await stale.keyboard.press('Escape');
  await stale.locator('#restore-draft').click();
  assert.equal(await stale.locator('[name=baseline]').inputValue(), '0');
  assert.equal(await stale.locator('[name=title]').inputValue(), 'A notebook for the crossing');
  await stale.reload();
  await stale.locator('#restore-draft').click();
  assert.equal(await stale.locator('[name=title]').inputValue(), 'A notebook for the crossing');
  await open(stale, route);
  await stale.locator('#restore-draft').click();
  assert.equal(await stale.locator('[name=title]').inputValue(), 'A separate new draft');
  await stale.close();
  await p.reload();
  assert.equal(await title.inputValue(), 'The cartographer’s notebook');
  console.log('PASS local draft, reload, categories, two tabs, conflict and copy');
}

async function localStorageLimits(p) {
  const page = await p.context().newPage();
  page.on('pageerror', e => errors.push(e.message));
  await page.addInitScript(() => {
    Storage.prototype.setItem = () => { throw new DOMException('Quota exhausted', 'QuotaExceededError'); };
  });
  await open(page, '/admin/content/new?kind=post');
  await page.locator('[name=title]').fill('A private field journal');
  await page.locator('#storage-warning').waitFor();
  await page.locator('#recover-download').waitFor();
  assert.equal(await page.locator('[name=title]').inputValue(), 'A private field journal');
  await page.close();
  console.log('PASS storage quota and local copy');
}

async function logoutClearsRecovery(p) {
  await open(p, '/admin/content/new?kind=post');
  await p.locator('[name=title]').fill('A private draft before sign out');
  await p.waitForFunction(() => Object.keys(sessionStorage).some(k => k.startsWith('ezink-recovery:')));
  const other = await p.context().newPage();
  await open(other, '/admin/content/new?kind=page');
  await other.locator('[name=title]').fill('404');
  assert.equal(await other.locator('[name=slug]').inputValue(), '404-page');
  await other.locator('[name=title]').fill('Unsaved in the tab signing out');
  await other.waitForFunction(() => Object.keys(sessionStorage).some(k => k.startsWith('ezink-recovery:')));
  other.once('dialog', d => d.dismiss());
  await other.getByRole('button', {name: 'Log Out'}).click();
  assert(await other.evaluate(() => Object.keys(sessionStorage).some(k => k.startsWith('ezink-recovery:'))));
  assert(await p.evaluate(() => Object.keys(sessionStorage).some(k => k.startsWith('ezink-recovery:'))));
  other.on('dialog', d => d.accept());
  await other.getByRole('button', {name: 'Log Out'}).click();
  await other.waitForURL('**/admin/login');
  assert.equal(await other.evaluate(() => Object.keys(sessionStorage).filter(k => k.startsWith('ezink-recovery:')).length), 0,
    'The editor must not recreate a draft during logout');
  await p.getByText('Signed out. Download a Copy before leaving.').waitFor();
  assert.equal(await p.evaluate(() => Object.keys(sessionStorage).filter(k => k.startsWith('ezink-recovery:')).length), 0);
  await p.locator('[name=title]').fill('Still editing after sign out');
  await p.evaluate(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))));
  assert.equal(await p.evaluate(() => Object.keys(sessionStorage).filter(k => k.startsWith('ezink-recovery:')).length), 0);
  await other.close();
  console.log('PASS logout clears recovery in the submitting tab and other tabs');
}

async function pagination(p, {files}) {
  await open(p, '/admin/');
  const post = await adminPost(p);
  const longWord = 'interdisciplinary'.repeat(13);
  const stories = [
    {title: 'A single illustration', body: '![Chart](media:' + files['tide-chart.png'] + ')'},
    {title: longWord, body: 'An experiment in long words.\n\n' + longWord},
    {title: '追寻一条河流的源头：' + '冬日沿岸的散步记录'.repeat(5), body: '冬至那天，沿着河流向上走。'},
    {title: 'First light', body: 'The train still crosses the bridge in the early morning.'},
    {title: 'First light', body: '```txt\n' + longWord + '\n```'},
  ];
  let count = 6;
  for (const target of [10, 11, 30]) {
    const batch = new URLSearchParams({kind: 'post'});
    while (count < target) {
      const item = stories[count - 6] || {title: 'Station log ' + count, body: 'The ferry left the harbour at ' + count + ' minutes past six.'};
      const saved = await (await post('content', {
        kind: 'post', title: item.title, body: item.body, language: 'en', slug_auto: '1',
        date: '2027-01-' + String(count).padStart(2, '0') + 'T06:20:00',
      })).json();
      batch.append('revision', saved.id + ':' + saved.revision);
      count++;
    }
    await post('publish', batch);
    await open(p, '/');
    assert.equal(await p.locator('article').count(), 10);
    assert.equal(await p.locator('a[href="/page/2"]').count(), target === 10 ? 0 : 1);
    if (target === 11) {
      await p.setViewportSize({width: 320, height: 640});
      await checkLayout(p);
      await shot(p, 'pagination-mobile');
      await open(p, '/page/2');
      assert.equal(await p.locator('article').count(), 1);
      assert.match(await p.title(), /2/);
      await checkLayout(p);
      await p.setViewportSize(desktop);
    }
  }
  await open(p, '/page/3');
  assert.equal(await p.locator('article').count(), 10);
  await open(p, '/archives');
  assert.equal(await p.locator('main a[href^="/archives/"]').count(), 30);
  console.log('PASS 1, 10, 11, 30 posts and pagination');
}

async function acceptance(page, fixture) {
  await publicPages(page, fixture);
  await management(page, fixture);
  await recovery(page, fixture);
  await localStorageLimits(page);
  const ctx = await browser.newContext({javaScriptEnabled: false, viewport: phone});
  const plain = await ctx.newPage();
  await open(plain, '/archives/1');
  await checkLayout(plain);
  await login(plain);
  await open(plain, '/admin/content/new?kind=post');
  await plain.locator('[name=title]').fill('No scripts required');
  await plain.locator('#body').fill('A plain Markdown draft.');
  await plain.getByRole('button', {name: 'Save Draft', exact: true}).click();
  await plain.waitForURL(/\/admin\/content\/\d+$/);
  assert.equal(await plain.locator('#body').inputValue(), 'A plain Markdown draft.');
  await ctx.close();
  console.log('PASS no JavaScript');
  await pagination(page, fixture);
  await logoutClearsRecovery(page);
}

try {
  for (let i = 0; ; i++) {
    if (i > 100 || server.exitCode !== null) throw Error('Server failed to start');
    if (await fetch(base + '/healthz').then(r => r.ok, () => false)) break;
    await delay(100);
  }
  browser = await chromium.launch({executablePath: process.env.CHROMIUM_PATH, headless: true, args: ['--no-sandbox']});
  const ctx = await browser.newContext({viewport: desktop, reducedMotion: 'reduce'});
  const page = await ctx.newPage();
  page.setDefaultTimeout(7000);
  page.on('pageerror', e => errors.push(e.message));
  page.on('dialog', d => d.accept());
  await open(page, '/');
  await shot(page, baseline ? 'before-empty' : 'empty');
  await open(page, '/admin/login');
  await shot(page, baseline ? 'before-login' : 'login');
  await login(page);
  const fixture = await seed(page);
  await commonScreens(page, fixture.first);
  if (!baseline) await acceptance(page, fixture);
  assert.deepEqual(errors, []);
  console.log('PASS', baseline ? 'Baseline' : 'Acceptance');
} finally {
  await browser?.close();
  if (server.exitCode === null) {
    server.kill('SIGTERM');
    await once(server, 'exit');
  }
}

// Called by benchmark-v1_3.py with an isolated loopback origin and password on stdin.
import {readFileSync} from 'node:fs'
import {chromium} from '../frontend/node_modules/playwright-core/index.mjs'
import assert from 'node:assert/strict'

const base = process.argv[2]
assert.match(base, /^http:\/\/127\.0\.0\.1:\d+$/)
const password = readFileSync(0, 'utf8')
const browser = await chromium.launch({
  executablePath: process.env.CHROMIUM_PATH,
  headless: true,
  args: ['--no-sandbox', '--disable-background-networking',
    '--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1']
})
try {
  const page = await browser.newPage({viewport: {width: 1440, height: 900}})
  page.setDefaultTimeout(15000)
  const errors = []
  page.on('pageerror', error => errors.push(error.message))
  const cdp = await page.context().newCDPSession(page)
  await cdp.send('Network.enable')
  // Do not use Playwright routing here, as it disables Chromium's HTTP cache.
  const requests = new Map()
  let bytes = 0
  cdp.on('Network.requestWillBeSent', ({request, requestId}) => {
    const url = new URL(request.url)
    if (url.protocol === 'data:') return
    assert.equal(url.origin, base)
    requests.set(requestId, request.url)
  })
  cdp.on('Network.loadingFinished', ({requestId, encodedDataLength}) => {
    if (requests.has(requestId)) bytes += encodedDataLength
  })
  async function visit(path) {
    requests.clear()
    bytes = 0
    await page.goto(base + path, {waitUntil: 'networkidle'})
    const timings = await page.evaluate(() => [
      ...performance.getEntriesByType('navigation'),
      ...performance.getEntriesByType('resource')
    ].map(e => ({type: e.initiatorType, transfer: e.transferSize})))
    return {
      cdp_bytes: bytes,
      transfer_bytes: timings.reduce((sum, e) => sum + e.transfer, 0),
      cached_resources: timings.filter(e => !e.transfer).length,
      script_count: timings.filter(e => e.type === 'script').length
    }
  }
  const home = await visit('/')
  assert.equal(home.script_count, 0)
  await page.goto(base + '/admin/login')
  await page.locator('[name=username]').fill('writer')
  await page.locator('[name=password]').fill(password)
  await page.getByRole('button', {name: 'Log in'}).click()
  await page.waitForURL('**/admin/')
  const first = await visit('/admin/content/1000')
  await page.locator('.ProseMirror').waitFor()
  const sourceStart = performance.now()
  await page.locator('#mode-toggle').click()
  await page.locator('.cm-editor').waitFor()
  await page.waitForLoadState('networkidle')
  const source = await page.evaluate(() => performance.getEntriesByType('resource')
    .filter(e => e.name.includes('source-editor'))
    .reduce((total, e) => total + e.transferSize, 0))
  const first_markdown = {additional_transfer_bytes: source, ready_ms: performance.now() - sourceStart}
  await page.goto(base + '/admin/')
  const repeat = await visit('/admin/content/1000')
  await page.locator('.ProseMirror').waitFor()
  await visit('/admin/content/1')
  const visual = page.locator('.ProseMirror')
  await visual.waitFor()
  await visual.focus()
  await page.keyboard.press('Control+End')
  const size = await page.locator('[name=body]').evaluate(el => el.value.length)
  await page.evaluate(() => {
    window.paintDelays = []
    document.addEventListener('keydown', event => {
      const start = event.timeStamp
      requestAnimationFrame(() => window.paintDelays.push(performance.now() - start))
    }, true)
  })
  for (const key of 'spring observations.') {
    await page.keyboard.press(key === ' ' ? 'Space' : key)
    await page.evaluate(() => new Promise(resolve => requestAnimationFrame(resolve)))
  }
  const delays = await page.evaluate(() => window.paintDelays.sort((a, b) => a - b))
  assert.equal(delays.length, 20)
  assert.match(await visual.innerText(), /spring observations\.$/)
  assert.deepEqual(errors, [])
  const visual_ms = {
    chars: size,
    keys: delays.length,
    p50: delays[9],
    p95: delays[18],
    max: delays[19]
  }
  console.log(JSON.stringify({home, first, repeat, first_markdown, visual_ms}))
} finally {
  await browser.close()
}

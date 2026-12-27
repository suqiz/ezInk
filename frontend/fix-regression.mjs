// Creates and stops a disposable loopback instance. Never accepts an external URL.
import {chromium} from 'playwright-core';
import {spawn,spawnSync} from 'node:child_process';
import {mkdtemp,writeFile,mkdir} from 'node:fs/promises';
import {createServer} from 'node:net';
import {deflateSync} from 'node:zlib';
import path from 'node:path';
import assert from 'node:assert/strict';
import {randomUUID} from 'node:crypto';

if(!process.env.EZINK_BINARY)throw Error('Set EZINK_BINARY to the candidate executable.');
const binary=path.resolve(process.env.EZINK_BINARY);
const output=path.resolve(process.env.EZINK_FIX_OUTPUT||await mkdtemp('/tmp/ezink-fix-'));
await mkdir(output,{recursive:true,mode:0o700});
const port=await new Promise((resolve,reject)=>{const s=createServer();s.once('error',reject);s.listen(0,'127.0.0.1',()=>{const p=s.address().port;s.close(()=>resolve(p))})});
const base='http://127.0.0.1:'+port;
const password='synthetic regression '+randomUUID(),passfile=path.join(output,'password'),instance=path.join(output,'instance');
await writeFile(passfile,password,{mode:0o600});
function chunk(type,data){const b=Buffer.concat([Buffer.from(type),data]);let crc=0xffffffff;for(const v of b){crc^=v;for(let i=0;i<8;i++)crc=(crc>>>1)^((crc&1)?0xedb88320:0)}const n=Buffer.alloc(4),c=Buffer.alloc(4);n.writeUInt32BE(data.length);c.writeUInt32BE((crc^0xffffffff)>>>0);return Buffer.concat([n,b,c])}
const ihdr=Buffer.alloc(13);ihdr.writeUInt32BE(2,0);ihdr.writeUInt32BE(2,4);ihdr[8]=8;ihdr[9]=6;
const pixels=Buffer.from([0,255,0,0,255,0,255,0,255, 0,0,0,255,255,255,255,255,255]);
const png=Buffer.concat([Buffer.from([137,80,78,71,13,10,26,10]),chunk('IHDR',ihdr),chunk('IDAT',deflateSync(pixels)),chunk('IEND',Buffer.alloc(0))]);
const file=path.join(output,'sample.png');await writeFile(file,png);
const init=spawnSync(binary,['init','--instance',instance,'--user','writer','--password-file',passfile,'--addr','127.0.0.1:'+port],{encoding:'utf8'});
if(init.status!==0)throw Error(init.stderr||init.stdout);
const server=spawn(binary,['serve','--instance',instance],{stdio:['ignore','pipe','pipe']});let log='';server.stdout.on('data',b=>log+=b);server.stderr.on('data',b=>log+=b);
let browser;
const results=[];
function gate(){let release;const promise=new Promise(r=>release=r);return {promise,release}}
async function check(name,fn){if(process.env.EZINK_TEST_FILTER&&!new RegExp(process.env.EZINK_TEST_FILTER).test(name))return;try{await fn();results.push({name,ok:true});console.log('PASS',name)}catch(e){results.push({name,ok:false,error:e.message});console.log('FAIL',name,e.message)}}
try{
 for(let i=0;;i++){try{if((await fetch(base+'/healthz')).ok)break}catch{}if(i>100||server.exitCode!==null)throw Error(log);await new Promise(r=>setTimeout(r,100))}
 browser=await chromium.launch({headless:true,executablePath:process.env.CHROMIUM_PATH,args:['--no-sandbox']});
 const ctx=await browser.newContext({viewport:{width:1440,height:900}});const page=await ctx.newPage();page.setDefaultTimeout(10000);
 await page.goto(base+'/admin/login');await page.locator('[name=username]').fill('writer');await page.locator('[name=password]').fill(password);await page.getByRole('button',{name:'Log In'}).click();await page.waitForURL('**/admin/');
 const visual=page.locator('.ProseMirror'),body=page.locator('#body'),button=name=>page.getByRole('button',{name,exact:true});
 async function publishAndWait(){
  const navigation=page.waitForEvent('framenavigated');
  const published=page.waitForResponse(r=>r.request().method()==='POST'&&r.url().endsWith('/publish'));
  await button('Publish').click();
  await page.locator('#confirm-publish').click();
  await published;
  await navigation;
  await page.locator('.ProseMirror').waitFor();
 }
 async function fresh(kind='post'){
  await page.goto(base+'/admin/content/new?kind='+kind);
  await visual.waitFor();
  // Each test starts a separate document. Explicitly discard only the
  // unsaved, synthetic draft left by the preceding case in this tab.
  if(await page.locator('#draft-recovery').isVisible()){
   page.once('dialog',dialog=>dialog.accept());
   await page.locator('#discard-draft').click();
  }
  await page.locator('[name=title]').fill('Test '+randomUUID());
 }
 async function saved(){await button('Save Draft').click();await page.locator('.secondary-actions').waitFor();await visual.waitFor()}
 async function input(s){await visual.click();await page.keyboard.insertText(s)}
 async function preview(){await button('Preview').click();await page.locator('#preview').waitFor();await page.waitForFunction(()=>document.querySelector('#preview').innerHTML.length>0)}
 await check('manual draft feedback and consistent homepage typography',async()=>{
  await fresh();await input('First entry');await saved();
  const feedback=page.locator('#save-feedback');
  await feedback.getByText('Draft saved',{exact:true}).waitFor();
  await button('Save Draft').click();
  await feedback.getByText('No changes to save',{exact:true}).waitFor();
  await input(' updated');
  assert.equal(await feedback.textContent(),'');
  await page.waitForFunction(()=>document.querySelector('#save-status').textContent.startsWith('Saved ·'));
  await page.setViewportSize({width:390,height:844});
  try{
   await page.locator('.edit-more summary').click();
   await button('Save Draft').click();
   await feedback.getByText('No changes to save',{exact:true}).waitFor();
  }finally{await page.setViewportSize({width:1440,height:900})}
  await page.route(page.url(),route=>route.abort(),{times:1});
  await input(' more');await button('Save Draft').click();
  await page.locator('#save-status').filter({hasText:'Save failed'}).waitFor();
  assert.equal(await feedback.textContent(),'');
  await publishAndWait();
  await fresh();await input('Second entry');await saved();await publishAndWait();
  const home=await ctx.newPage();
  try{
   await home.goto(base);
   for(const width of [1440,390]){
    await home.setViewportSize({width,height:900});
    const styles=await home.locator('.journal-home .listing').evaluateAll(entries=>entries.slice(0,2).map(entry=>
     ['h2 a','.excerpt'].map(selector=>{
      const {font,color,lineHeight}=getComputedStyle(entry.querySelector(selector));
      return {font,color,lineHeight};
     })));
    assert.equal(styles.length,2);
    assert.deepEqual(styles[0],styles[1]);
   }
  }finally{await home.close()}
 });
 await check('2 publish waits for upload started during save',async()=>{
  await fresh();await input('Original');await saved();const url=page.url();await publishAndWait();await page.goto(url);await visual.waitFor();
  await visual.click();await page.keyboard.press('Control+End');await page.keyboard.insertText(' new text');
  const saveSeen=gate(),saveRelease=gate(),uploadSeen=gate(),uploadRelease=gate();let publishes=0;
  const saveRoute=async r=>{if(r.request().method()!=='POST')return r.continue();const response=await r.fetch();saveSeen.release();await saveRelease.promise;await r.fulfill({response})};
  const uploadRoute=async r=>{uploadSeen.release();await uploadRelease.promise;await r.continue()};
  const listener=r=>{if(r.method()==='POST'&&r.url().endsWith('/publish'))publishes++};
  await page.route('**/admin/content/*',saveRoute);await page.route('**/admin/media',uploadRoute);page.on('request',listener);
  try{
   await button('Publish').click();await saveSeen.promise;
   await button('Insert Image').click();await page.locator('#image-file').setInputFiles(file);await uploadSeen.promise;
   saveRelease.release();await page.waitForFunction(()=>document.querySelector('#save-status').textContent!=='Saving…');
   assert.equal(publishes,0,'publish sent while upload blocked');
   uploadRelease.release();await page.waitForFunction(()=>document.querySelector('.ProseMirror img')&&!document.querySelector('.upload-row'));
   await publishAndWait();
   assert.equal(publishes,1,'only the completed draft is published');
   const publicHTML=await (await ctx.request.get(base+'/archives/'+url.split('/').at(-1))).text();
   assert(publicHTML.includes('new text')&&publicHTML.includes('/media/'));
   await page.goto(url);const markdown=await body.inputValue();assert(markdown.includes('new text')&&/media:[a-f0-9]{32}/.test(markdown));
  }finally{saveRelease.release();uploadRelease.release();await page.unrouteAll({behavior:'wait'});page.off('request',listener)}
 });
 await check('3 visual bold punctuation and literal text',async()=>{
  await fresh();await input('这是示例，继续写作。');
  await visual.locator('p').evaluate(el=>{const r=document.createRange();r.setStart(el.firstChild,2);r.setEnd(el.firstChild,5);const s=getSelection();s.removeAllRanges();s.addRange(r)});
  await page.waitForFunction(()=>getSelection().toString()==='示例，');
  await page.evaluate(()=>new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r))));
  await button('Bold').click();
  assert.equal(await visual.locator('strong').textContent(),'示例，');await preview();
  assert.equal(await page.locator('#preview strong').textContent(),'示例，');
  await button('Write').click();await page.keyboard.press('Control+End');await page.keyboard.insertText(' Use <widget> and <button> here.');
  await preview();await page.waitForFunction(()=>document.querySelector('#preview').textContent.includes('Use <widget> and <button> here.'));
 });
 await check('3 pasted paragraphs and heading',async()=>{
  await fresh();await visual.click();
  await visual.evaluate((el)=>{const dt=new DataTransfer();dt.setData('text/plain','第一段\n\n第二段\n\n第三段');el.dispatchEvent(new ClipboardEvent('paste',{clipboardData:dt,bubbles:true,cancelable:true}))});
  await page.keyboard.press('Control+End');await page.getByLabel('Text style').selectOption('heading2');
  assert.deepEqual(await visual.locator(':scope > *').allTextContents(),['第一段','第二段','第三段']);
  assert.equal(await visual.locator('h2').textContent(),'第三段');
 });
 await check('4 alt survives preview and public output',async()=>{
  await fresh();await visual.click();await button('Insert Image').click();await page.locator('#image-alt').fill('街角（北京） · A & B');
  await page.locator('#image-file').setInputFiles(file);await page.waitForFunction(()=>document.querySelector('.ProseMirror img')&&!document.querySelector('.upload-row'));
  await preview();assert.equal(await page.locator('#preview img').getAttribute('alt'),'街角（北京） · A & B');
  await button('Write').click();await saved();const url=page.url();await publishAndWait();
  const rss=await (await ctx.request.get(base+'/feed')).text();
  const rssAlt=await page.evaluate(xml=>{const d=new DOMParser().parseFromString(xml,'application/xml');const html=d.querySelector('item description').textContent;return new DOMParser().parseFromString(html,'text/html').querySelector('img')?.alt},rss);
  assert.equal(rssAlt,'街角（北京） · A & B');
  await page.goto(url);assert.equal(await visual.locator('img:not(.ProseMirror-separator)').getAttribute('alt'),'街角（北京） · A & B');
 });
 await check('5 upload replaces selected image',async()=>{
  await fresh();await visual.click();await button('Insert Image').click();await page.locator('#image-file').setInputFiles(file);
  await page.waitForFunction(()=>document.querySelector('.ProseMirror img')&&!document.querySelector('.upload-row'));
  await visual.locator('img:not(.ProseMirror-separator)').click();await button('Insert Image').click();assert((await page.locator('#dialog-content h2').textContent()).includes('Edit Image'));
  await page.locator('#image-file').setInputFiles(file);
  await page.waitForFunction(()=>!document.querySelector('.upload-row'));
  assert.equal(await visual.locator('img:not(.ProseMirror-separator)').count(),1);
 });
 await check('6 mobile reserved and invalid slug focus',async()=>{
  await page.setViewportSize({width:390,height:844});await fresh('page');await page.locator('[name=title]').fill('Media');
  await button('Open Content Settings').click();assert.notEqual(await page.locator('[name=slug]').inputValue(),'media');
  await page.locator('[name=slug]').fill('bad space');await button('Close Settings').click();await button('Preview').click();await button('Save Draft').click();
  await page.waitForFunction(()=>document.activeElement?.name==='slug');
  assert(await page.locator('[name=slug]').isVisible());assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
 });
 await check('2 upload first blocks publication',async()=>{
  await page.setViewportSize({width:1440,height:900});await fresh();await input('Upload first');await saved();
  const seen=gate(),release=gate();let count=0;
  const route=async r=>{seen.release();await release.promise;await r.continue()};
  const listen=r=>{if(r.method()==='POST'&&r.url().endsWith('/publish'))count++};
  await page.route('**/admin/media',route);page.on('request',listen);
  try{
   await button('Insert Image').click();await page.locator('#image-file').setInputFiles(file);await seen.promise;
   await button('Publish').click();assert.equal(count,0);
   release.release();await page.waitForFunction(()=>!document.querySelector('.upload-row')&&document.querySelector('.ProseMirror img:not(.ProseMirror-separator)'));
   await publishAndWait();assert.equal(count,1);
  }finally{release.release();await page.unrouteAll({behavior:'wait'});page.off('request',listen)}
 });
 await check('2 typing during save and repeated publish',async()=>{
  await fresh();await input('First');await saved();const seen=gate(),release=gate();let count=0;
  await visual.click();await page.keyboard.press('Control+End');await page.keyboard.insertText(' saved');
  const route=async r=>{if(r.request().method()!=='POST')return r.continue();const response=await r.fetch();seen.release();await release.promise;await r.fulfill({response})};
  const listen=r=>{if(r.method()==='POST'&&r.url().endsWith('/publish'))count++};
  await page.route('**/admin/content/*',route);page.on('request',listen);
  try{
   await button('Publish').click();await seen.promise;await button('Publish').click();
   await visual.click();await page.keyboard.press('Control+End');await page.keyboard.insertText(' newer');
   release.release();await page.waitForFunction(()=>document.querySelector('#save-status').textContent!=='Saving…');
   assert.equal(count,0);assert((await body.inputValue()).includes('newer'));
   await page.unrouteAll({behavior:'wait'});await publishAndWait();assert.equal(count,1);
   assert((await (await ctx.request.get(base+'/')).text()).includes('newer'));
  }finally{release.release();await page.unrouteAll({behavior:'wait'});page.off('request',listen)}
 });
 await check('3 formatting survives mode switch, reopen, publication and RSS',async()=>{
  await fresh();await input('这是示例，继续写作。');
  await visual.locator('p').evaluate(el=>{const r=document.createRange();r.setStart(el.firstChild,2);r.setEnd(el.firstChild,5);getSelection().removeAllRanges();getSelection().addRange(r)});
  await page.evaluate(()=>new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r))));
  await button('Bold').click();assert.equal(await visual.locator('strong').textContent(),'示例，');
  const source=await body.inputValue();await button('Markdown').click();await button('Visual').click();assert.equal(await body.inputValue(),source);
  await saved();const url=page.url();await publishAndWait();
  const home=await (await ctx.request.get(base+'/archives/'+url.split('/').at(-1))).text();assert(home.includes('<strong>示例，</strong>继续写作。'));assert(!home.includes('**示例'));
  const rss=await (await ctx.request.get(base+'/feed')).text();assert(rss.includes('示例，'));
  await page.goto(url);assert.equal(await visual.locator('strong').textContent(),'示例，');
 });
 await check('5 replacement tracks edits and preserves original on cancellation',async()=>{
  await fresh();await input('Before ');await button('Insert Image').click();await page.locator('#image-file').setInputFiles(file);
  const img=visual.locator('img:not(.ProseMirror-separator)');await img.waitFor();const first=await body.inputValue();
  await img.click();await button('Insert Image').click();
  const seen=gate(),release=gate();const route=async r=>{seen.release();await release.promise;await r.continue()};
  await page.route('**/admin/media',route);
  try{
   await page.locator('#image-file').setInputFiles(file);await seen.promise;
   await visual.click({position:{x:5,y:5}});await page.keyboard.press('Control+Home');await page.keyboard.insertText('Prefix ');
   await page.keyboard.press('Control+End');await page.keyboard.insertText(' Suffix');
   release.release();await page.waitForFunction(()=>!document.querySelector('.upload-row'));
   const md=await body.inputValue();assert.equal((md.match(/media:/g)||[]).length,1);assert.notEqual(/media:[a-f0-9]+/.exec(md)[0],/media:[a-f0-9]+/.exec(first)[0]);
   assert(md.includes('Prefix')&&md.includes('Suffix'));assert.equal(await img.count(),1);
   await page.unrouteAll({behavior:'wait'});
   await img.click();await button('Insert Image').click();await page.route('**/admin/media',r=>r.abort());
   await page.locator('#image-file').setInputFiles(file);await button('Cancel').waitFor();await button('Cancel').click();
   assert.equal(await body.inputValue(),md);
   await page.unrouteAll({behavior:'wait'});
   await img.click();await button('Insert Image').click();await page.locator('#image-alt').fill('New alt');await button('Save Alt Text').click();
   assert.equal(await img.getAttribute('alt'),'New alt');await img.click();await button('Insert Image').click();await button('Remove Image').click();
   assert.equal(await img.count(),0);await button('Undo').click();assert.equal(await img.count(),1);
  }finally{release.release();await page.unrouteAll({behavior:'wait'})}
 });
 await check('6 mobile network and conflict recovery controls remain accessible',async()=>{
  await page.setViewportSize({width:390,height:844});await fresh('page');await input('Local text');await saved();
  await visual.click();await page.keyboard.press('Control+End');await page.keyboard.insertText(' changed');
  const match='**/admin/content/*';
  async function controls(label){
   await page.waitForFunction(x=>document.querySelector('#save-status').textContent.includes(x),label);
   for(const name of ['Download Local Copy','Save Draft','Publish']){
    const b=button(name);await b.scrollIntoViewIfNeeded();const box=await b.boundingBox();assert(box&&box.x>=0&&box.x+box.width<=390&&box.y>=0&&box.y+box.height<=844,name+' outside viewport');
    assert(await b.isEnabled());
   }
   assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  }
  await page.route(match,r=>r.abort());await button('Save Draft').click();await controls('Save failed');
  await page.screenshot({path:path.join(output,'mobile-save-error.png')});
  await page.unrouteAll({behavior:'wait'});await page.route(match,r=>r.fulfill({status:409,body:'Conflict'}));
  await button('Save Draft').click();await controls('Conflict');
  await page.screenshot({path:path.join(output,'mobile-conflict.png')});
  await page.unrouteAll({behavior:'wait'});
  for(const width of [768,1440]){await page.setViewportSize({width,height:900});assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));assert(await button('Publish').isVisible())}
 });
 await check('3 punctuation and paste boundaries',async()=>{
  await page.setViewportSize({width:1440,height:900});
  async function selectText(start,end){
   await visual.locator('p').first().evaluate((el,[a,b])=>{const r=document.createRange();r.setStart(el.firstChild,a);r.setEnd(el.firstChild,b);getSelection().removeAllRanges();getSelection().addRange(r)},[start,end]);
   await page.evaluate(()=>new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r))));
  }
  for(const [text,a,b,marked] of [['这是示例。继续。',2,5,'示例。'],['A“示例”B。',1,5,'“示例”'],['中文“word”紧邻',2,8,'“word”']]){
   await fresh();await input(text);await selectText(a,b);await button('Bold').click();
   assert.equal(await visual.locator('strong').textContent(),marked);
   await preview();await page.waitForFunction(()=>document.querySelector('#preview strong')?.textContent.length>0);
   assert.equal(await page.locator('#preview strong').textContent(),marked);
   assert.equal(await page.locator('#preview').textContent().then(t=>t.trim()),text);
   await button('Write').click();await button('Markdown').click();await button('Visual').click();
   assert.equal(await visual.locator('strong').textContent(),marked);
  }
  await fresh();await input('前后');await page.keyboard.press('ArrowLeft');
  await visual.evaluate(el=>{const dt=new DataTransfer();dt.setData('text/plain','第一段\r\n\r\n第二段\r\n\r\n第三段');el.dispatchEvent(new ClipboardEvent('paste',{clipboardData:dt,bubbles:true,cancelable:true}))});
  assert.deepEqual(await visual.locator(':scope > p').allTextContents(),['前第一段','第二段','第三段后']);
  await fresh();await visual.click();await visual.evaluate(el=>{const dt=new DataTransfer();dt.setData('text/plain','一\n二');el.dispatchEvent(new ClipboardEvent('paste',{clipboardData:dt,bubbles:true,cancelable:true}))});
  assert.equal(await visual.locator('p').count(),1);assert.equal(await visual.locator('br:not(.ProseMirror-trailingBreak)').count(),1);
 });
 await check('4 distinct alt text across editor preview public and RSS',async()=>{
  await fresh();await input('Alt examples');const alts=['街角（北京） · A & B','山野笔记，清晨。','A & B','A "quote" [brackets] \\ 中文'];
  for(let i=0;i<alts.length;i++){
   await page.keyboard.press('Control+End');await page.keyboard.press('Enter');await button('Insert Image').click();
   await page.locator('#image-alt').fill(alts[i]);
   if(i===0){await page.locator('#image-file').setInputFiles(file);await page.waitForFunction(()=>!document.querySelector('.upload-row'))}
   else {const id=/media:([a-f0-9]{32})/.exec(await body.inputValue())[1];await page.locator('#library button').filter({has:page.locator('img[src*='+JSON.stringify(id)+']')}).click()}
  }
  const imgs=visual.locator('img:not(.ProseMirror-separator)');assert.deepEqual(await imgs.evaluateAll(xs=>xs.map(x=>x.alt)),alts);
  const md=await body.inputValue();assert.equal(new Set([...md.matchAll(/media:([a-f0-9]{32})/g)].map(m=>m[1])).size,1);
  await preview();await page.waitForFunction(()=>document.querySelectorAll('#preview img').length===4);
  assert.deepEqual(await page.locator('#preview img').evaluateAll(xs=>xs.map(x=>x.alt)),alts);
  await button('Write').click();await saved();const url=page.url();await publishAndWait();
  const home=await (await ctx.request.get(base+'/archives/'+url.split('/').at(-1))).text(),rss=await (await ctx.request.get(base+'/feed')).text();
  const decoded=await page.evaluate(({home,rss})=>{
   const parser=new DOMParser(),h=parser.parseFromString(home,'text/html'),xml=parser.parseFromString(rss,'application/xml');
   return [Array.from(h.querySelectorAll('.body img'),i=>i.alt).slice(0,4),Array.from(parser.parseFromString(xml.querySelector('item description').textContent,'text/html').querySelectorAll('img'),i=>i.alt)];
  },{home,rss});
  assert.deepEqual(decoded,[alts,alts]);await page.goto(url);assert.deepEqual(await imgs.evaluateAll(xs=>xs.map(x=>x.alt)),alts);
 });
 await check('5 removed replacement target cannot overwrite text',async()=>{
  await fresh();await input('Keep text');await button('Insert Image').click();await page.locator('#image-file').setInputFiles(file);
  const img=visual.locator('img:not(.ProseMirror-separator)');await img.waitFor();await img.click();await button('Insert Image').click();
  const seen=gate(),release=gate();await page.route('**/admin/media',async r=>{seen.release();await release.promise;await r.continue()});
  try{
   await page.locator('#image-file').setInputFiles(file);await seen.promise;
   await img.click();await page.keyboard.press('Backspace');await page.keyboard.insertText(' retained');
   release.release();await page.waitForFunction(()=>!document.querySelector('.upload-row'));
   assert.equal(await img.count(),0);assert((await body.inputValue()).includes('retained'));
  }finally{release.release();await page.unrouteAll({behavior:'wait'})}
 });
 await check('6 reserved path and preview show field reason',async()=>{
  await page.setViewportSize({width:390,height:844});await fresh('page');await page.locator('[name=title]').fill('Media');
  await button('Open Content Settings').click();const slug=page.locator('[name=slug]');assert.equal(await slug.inputValue(),'media-page');
  await slug.fill('media');assert((await slug.evaluate(e=>e.validationMessage)).includes('reserved'));
  await slug.fill('bad space');await button('Close Settings').click();await button('Preview').click();await button('Save Draft').click();
  await page.waitForFunction(()=>document.activeElement?.name==='slug');
  assert.equal(await slug.inputValue(),'bad space');assert((await slug.evaluate(e=>e.validationMessage)).includes('lowercase'));
  await page.screenshot({path:path.join(output,'mobile-invalid-slug.png')});
 });
 await check('3 blank paragraphs and pasted list markers survive saving',async()=>{
  await fresh();await input('第一段');await saved();await visual.click();await page.keyboard.press('Control+End');
  await page.keyboard.press('Enter');await page.keyboard.press('Enter');await page.keyboard.insertText('第二段');
  await page.waitForFunction(()=>document.querySelector('#save-status').textContent==='Saved draft');
  await page.reload();assert.deepEqual(await visual.locator('p').allTextContents(),['第一段','第二段']);
  await fresh();await visual.click();
  const lines='要准备的东西\n- 剪刀\n- 胶水';
  await visual.evaluate((el,text)=>{const dt=new DataTransfer();dt.setData('text/plain',text);el.dispatchEvent(new ClipboardEvent('paste',{clipboardData:dt,bubbles:true,cancelable:true}))},lines);
  await saved();assert.equal(await visual.innerText(),lines);
  await preview();assert.equal(await page.locator('#preview p').innerText(),lines);
 });
 await check('2 first save preserves a later upload and 4 empty alt persists',async()=>{
  await fresh();await input('First draft');
  if(await page.locator('#format-toggle[aria-expanded=false]').isVisible())await page.locator('#format-toggle').click();
  const save=gate(),upload=gate(),started=gate(),uploading=gate();
  await page.route('**/admin/content',async r=>{const response=await r.fetch();started.release();await save.promise;await r.fulfill({response})});
  await page.route('**/admin/media',async r=>{uploading.release();await upload.promise;await r.continue()});
  try{
   await button('Save Draft').click();await started.promise;
   await button('Insert Image').click();await page.locator('#image-file').setInputFiles(file);await uploading.promise;
   save.release();await page.waitForURL(/\/admin\/content\/\d+$/);
   upload.release();const img=visual.locator('img[src]');await img.waitFor();
   await page.waitForFunction(()=>document.querySelector('#save-status').textContent==='Saved draft');
   await page.reload();await img.click();
   if(await page.locator('#format-toggle[aria-expanded=false]').isVisible())await page.locator('#format-toggle').click();
   await button('Insert Image').click();
   await page.locator('#image-alt').fill('');await button('Save Alt Text').click();
   await button('Save Draft').click();await page.waitForFunction(()=>document.querySelector('#save-status').textContent==='Saved draft');
   await page.reload();assert.equal(await img.getAttribute('alt'),'');
   await preview();assert.equal(await page.locator('#preview img').getAttribute('alt'),'');
  }finally{save.release();upload.release();await page.unrouteAll({behavior:'wait'})}
 });
 await check('2 delayed publish response blocks a second click', async()=>{
  await fresh();await input('Publish once');await saved();
  const release=gate(),received=gate();let count=0;
  await page.route('**/publish',async r=>{
   count++;const response=await r.fetch({maxRedirects:0});received.release();
   await release.promise;await r.fulfill({response});
  });
  try{
   const b=button('Publish');await b.click();await received.promise;
   assert(await b.isDisabled());const box=await b.boundingBox();await page.mouse.click(box.x+10,box.y+10);
   const loaded=page.waitForEvent('framenavigated');release.release();await loaded;await visual.waitFor();assert.equal(count,1);
  }finally{release.release();await page.unrouteAll({behavior:'wait'})}
 });
 await ctx.close();
}finally{await browser?.close();server.kill('SIGTERM');await new Promise(r=>server.exitCode!==null?r():server.once('exit',r));await writeFile(path.join(output,'server.log'),log);await writeFile(path.join(output,'results.json'),JSON.stringify(results,null,2));console.log('Output',output)}
if(results.some(r=>!r.ok))process.exitCode=1;

// Local-only acceptance. Requires an explicitly selected isolated instance.
import {chromium} from 'playwright-core';
import {readFile,mkdir} from 'node:fs/promises';
import path from 'node:path';
import assert from 'node:assert/strict';
import {randomUUID,createHash} from 'node:crypto';
if(!process.argv.includes('--confirm-preview'))throw Error('Pass --confirm-preview for an isolated test instance.');
const base=process.env.EZINK_URL,passFile=process.env.EZINK_PASSWORD_FILE,fixture=process.env.EZINK_IMAGE_FILE,shots=process.env.EZINK_SCREENSHOTS;
if(!/^http:\/\/127\.0\.0\.1:\d+$/.test(base||'')||!passFile||!fixture||!shots)throw Error('Set loopback EZINK_URL, EZINK_PASSWORD_FILE, EZINK_IMAGE_FILE and EZINK_SCREENSHOTS.');
const password=(await readFile(passFile,'utf8')).trimEnd(),run=randomUUID(),errors=[];
await mkdir(shots,{recursive:true});
const browser=await chromium.launch({executablePath:process.env.CHROMIUM_PATH,headless:true,args:['--no-sandbox']});
const context=await browser.newContext({viewport:{width:1440,height:900}});
const page=await context.newPage();page.setDefaultTimeout(12000);
page.on('pageerror',e=>errors.push(e.message));
page.on('dialog',d=>d.accept());
const shot=async name=>page.screenshot({path:path.join(shots,name+'.png')});
const login=async p=>{await p.goto(base+'/admin/login');await p.locator('[name=username]').fill(process.env.EZINK_USER||'writer');await p.locator('[name=password]').fill(password);await p.getByRole('button',{name:'Log In'}).click();await p.waitForURL('**/admin/');};
const noOverflow=async p=>assert(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),'horizontal overflow');
async function publishAndWait(){
  const navigation=page.waitForEvent('framenavigated');
  const published=page.waitForResponse(r=>r.request().method()==='POST'&&r.url().endsWith('/publish'));
  await page.getByRole('button',{name:'Publish',exact:true}).click();
  await published;
  await navigation;
  await page.locator('.ProseMirror').waitFor();
 }
 try{
 await login(page);
 for(const width of [1440,390]){
   await page.setViewportSize({width,height:900});
   if(width===390)await page.locator('.mobile-menu summary').click();
   const nav=page.locator('.side-nav:visible');
   for(const section of ['settings','account']){
     const icon=nav.locator(`a[href="/admin/${section}"] use`);
     assert.equal(await icon.getAttribute('href'),'#i-'+section);
     assert(await icon.evaluate(el=>el.getBBox().width>0));
   }
   await nav.screenshot({path:path.join(shots,`navigation-${width}.png`)});
 }
 await page.setViewportSize({width:1440,height:900});
 await page.goto(base+'/admin/content/new?kind=post');
 const visual=page.locator('.ProseMirror');await visual.waitFor();
 await page.locator('[name=title]').fill('Notes on the landscape · 山野笔记');
 await visual.click();await page.keyboard.insertText('A quiet morning in the mountains. 清晨的山间很安静。');
 await page.keyboard.press('Enter');await page.keyboard.insertText('First impressions');
 await page.getByLabel('Text style').selectOption('heading2');
 await page.keyboard.press('End');await page.keyboard.press('Enter');await page.keyboard.insertText('A bright view and a little reflection.');
 await page.keyboard.press('Control+Home');await page.keyboard.press('ArrowDown');
 await page.getByRole('button',{name:'Bold',exact:true}).click();
 await page.keyboard.insertText('A thoughtful note. ');
 await page.getByRole('button',{name:'Insert Image'}).click();
 await page.locator('#image-alt').fill('Mountain landscape');
 await page.locator('#image-file').setInputFiles(fixture);
 await page.waitForFunction(()=>document.querySelector('.ProseMirror img')&&!document.querySelector('.upload-row'));
 await noOverflow(page);await shot('workflow-editor-desktop');
 await page.setViewportSize({width:768,height:900});await noOverflow(page);await shot('workflow-editor-tablet');
 await page.setViewportSize({width:390,height:844});await noOverflow(page);await shot('workflow-editor-mobile');
 await page.locator('.edit-more summary').click();
 await page.getByRole('button',{name:'Content Settings',exact:true}).click();assert(await page.locator('#content-settings').isVisible());
 await page.getByRole('button',{name:'Close Settings'}).click();
 await page.getByRole('button',{name:'Preview',exact:true}).click();await page.locator('#preview img').waitFor();await noOverflow(page);
 await page.getByRole('button',{name:'Write',exact:true}).click();
 await page.setViewportSize({width:1440,height:900});
 await page.getByRole('button',{name:'Markdown',exact:true}).click();
 const cm=page.locator('.cm-content');await cm.waitFor();
 const markdown=await page.locator('#body').inputValue();assert(markdown.includes('media:'));assert(!markdown.includes('/admin/media/'));
 await page.getByRole('button',{name:'Visual',exact:true}).click();await visual.waitFor();
 await page.getByRole('button',{name:'Save Draft',exact:true}).click();await page.waitForURL(/\/admin\/content\/\d+$/);await page.locator('.secondary-actions').waitFor();
 const contentURL=page.url(),id=contentURL.split('/').at(-1);
 const savedBody=await page.locator('#body').inputValue(),mediaID=/media:([a-f0-9]{32})/.exec(savedBody)?.[1];assert(mediaID);
 const original=await context.request.get(base+'/admin/media/'+mediaID+'/original');
 assert.equal(original.status(),200);assert(original.headers()['content-disposition'].includes('attachment'));
 assert.equal(createHash('sha256').update(await original.body()).digest('hex'),createHash('sha256').update(await readFile(fixture)).digest('hex'));
 const anonymous=await browser.newContext();const denied=await anonymous.request.get(base+'/admin/media/'+mediaID+'/original',{maxRedirects:0});
 assert.equal(denied.status(),303);await anonymous.close();
 await publishAndWait();
 assert((await (await context.request.get(base+'/')).text()).includes('Notes on the landscape'));
 const rss=await (await context.request.get(base+'/feed')).text();assert(!rss.includes('srcset'));assert(rss.includes(base+'/media/'));
 // Draft isolation and simultaneous editors.
 const second=await context.newPage();await second.goto(contentURL);await second.locator('.ProseMirror').waitFor();
 await page.locator('.ProseMirror').click();await page.keyboard.press('Control+End');await page.keyboard.insertText(' Private draft marker.');
 await page.waitForFunction(()=>document.querySelector('#save-status').textContent==='Published with changes');
 assert(!(await (await context.request.get(base+'/')).text()).includes('Private draft marker'));
 await second.locator('.ProseMirror').click();await second.keyboard.press('Control+End');await second.keyboard.insertText(' Conflicting edit.');
 await second.waitForFunction(()=>document.querySelector('#save-status').textContent.includes('Conflict'));
 assert(await second.getByRole('button',{name:'Download Local Copy'}).isVisible());await second.close();
 // Reuse an uploaded image.
 await page.getByRole('button',{name:'Insert Image'}).click();await page.locator('#library button').first().click();
 await page.getByRole('button',{name:'Save Draft'}).click();await page.waitForFunction(()=>document.querySelector('#save-status').textContent==='Published with changes');
 await publishAndWait();
 // Page creation and history restore.
 await page.goto(base+'/admin/content/new?kind=page');await page.locator('[name=title]').fill('About test '+run);
 await page.locator('.ProseMirror').click();await page.keyboard.insertText('About this journal.');
 await page.getByRole('button',{name:'Save Draft',exact:true}).click();await page.waitForURL(/\/admin\/content\/\d+$/);await page.locator('.secondary-actions').waitFor();
 await publishAndWait();
 await page.goto(contentURL);await page.getByRole('link',{name:'Revision History'}).click();
 await page.getByRole('button',{name:'Restore as Draft'}).last().click();await page.waitForURL(contentURL);
 await page.getByRole('button',{name:'Withdraw',exact:true}).click();
 await page.waitForLoadState('networkidle');
 await page.goto(base+'/admin/releases');await page.getByRole('button',{name:'Restore This Release'}).nth(1).click();
 await page.waitForLoadState('networkidle');
 await page.goto(base+'/');assert((await (await context.request.get(base+'/')).text()).includes('Notes on the landscape'));
assert.equal(await page.locator('article img').count(),0);await page.goto(base+'/archives/'+id);
 await page.locator('.body img').first().evaluate(i=>i.decode());await page.setViewportSize({width:1440,height:900});await noOverflow(page);await shot('workflow-site-desktop');
 await page.setViewportSize({width:390,height:844});await noOverflow(page);await shot('workflow-site-mobile');
 // Each context has an independent image cache and DPR.
 for(const [width,dpr] of [[390,1],[390,2],[1440,1]]){
  const ctx=await browser.newContext({viewport:{width,height:900},deviceScaleFactor:dpr});const p=await ctx.newPage(),requests=[];
  p.on('request',r=>requests.push(r.url()));await p.goto(base+'/archives/'+id);await p.locator('.body img').first().waitFor();
  const info=await p.locator('.body img').first().evaluate(i=>({src:i.currentSrc,srcset:i.srcset,width:i.naturalWidth}));
  assert(info.src.includes('/media/'));assert(info.srcset);assert(!requests.some(u=>u.includes('/original')));
  console.log('responsive',width,dpr,info.src);await ctx.close();
 }
 const anon=await browser.newContext({javaScriptEnabled:false});const np=await anon.newPage();
 await login(np);await np.goto(base+'/admin/content/new?kind=post');assert(await np.locator('#body').isVisible());
 await np.locator('[name=title]').fill('No JS '+run);await np.locator('[name=slug]').fill('no-js-'+run);
 await np.locator('#body').fill('Plain Markdown');await np.getByRole('button',{name:'Save Draft'}).click();
 await np.waitForURL(/\/admin\/content\/\d+$/);await anon.close();
 const broken=await browser.newContext();await broken.route('**/admin/static/*/codemirror.js',r=>r.fulfill({contentType:'text/javascript',body:'throw Error("simulated editor failure")'}));
 const bp=await broken.newPage();await login(bp);await bp.goto(base+'/admin/content/new?kind=post');
 assert(await bp.locator('#body').isVisible());await bp.locator('[name=title]').fill('Fallback '+run);await bp.locator('#body').fill('Fallback text');
 await bp.getByRole('button',{name:'Save Draft'}).click();await bp.waitForURL(/\/admin\/content\/\d+$/);await broken.close();
 assert.deepEqual(errors,[]);
 console.log('Browser acceptance passed',id);
}finally{await browser.close()}

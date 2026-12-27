(() => {
 document.body.classList.add('js-ready');
 const form=document.querySelector('#editor');if(!form)return;
 // The plain form can receive input while deferred editor scripts download.
 // Compare with the rendered defaults before initializing any controls.
 const earlyChanges=Array.from(form.querySelectorAll('input:not([type=hidden]),textarea,select')).some(field=>{
  if(field.type==='checkbox'||field.type==='radio')return field.checked!==field.defaultChecked;
  const initial=field.cloneNode(true);
  if(field.tagName==='SELECT'){
   for(const option of initial.options)option.selected=option.defaultSelected;
  }else initial.value=field.defaultValue;
  return field.value!==initial.value;
 });
 const body=form.elements.body,status=document.querySelector('#save-status'),tools=document.querySelector('#editor-tools');
 const visualMount=document.querySelector('#visual-editor'),sourceLabel=body.closest('label'),warning=document.querySelector('#editor-warning');
 const panel=document.querySelector('#preview-panel'),preview=document.querySelector('#preview'),toggle=document.querySelector('#toggle-preview');
 const settings=document.querySelector('#content-settings'),settingsToggle=document.querySelector('#settings-toggle');
 const dialog=document.querySelector('#insert-dialog'),dialogContent=document.querySelector('#dialog-content'),fileInput=document.querySelector('#image-file');
 const publish=document.querySelector('#publish-button'),csrf=form.elements.csrf.value;
 let adapter=null,mode='plain',version=0,dirty=false,saving=null,timer,previewTimer,previewVersion=0,previewOpen=false,pending=0,customSlug=!!form.elements.slug.value;
 let contentID=Number(form.dataset.contentId||0),uploads=new Map(),activeDialog='',imageRange=null;
 let uploadGeneration=0,publishing=false,visualSafe=true,lastRevision=Number(form.elements.baseline.value);
 const titleInput=form.elements.title;
 // maxlength counts UTF-16 code units, while the server limits UTF-8 bytes.
 const encoder=new TextEncoder();
 const limitedFields=[titleInput,form.elements.summary];
 function validateText(field){
  const size=encoder.encode(field.value).length;
  const reason=field===titleInput&&field.value&&!field.value.trim()?'Enter a title.':
   size>field.maxLength?'Use at most '+field.maxLength+' UTF-8 bytes (currently '+size+').':'';
  field.setCustomValidity(reason);
  const error=document.querySelector('#'+field.name+'-error');
  error.textContent=reason;
  error.hidden=!reason;
  field.setAttribute('aria-invalid',String(!!reason));
 }
 for(const field of limitedFields){
  field.addEventListener('input',()=>validateText(field));
  validateText(field);
 }
 function fitTitle(){titleInput.style.height='auto';titleInput.style.height=titleInput.scrollHeight+'px'}
 titleInput.addEventListener('input',fitTitle);
 // Settings and preview can change the writing width without a window resize.
 let titleWidth;
 const sizeTitle=new ResizeObserver(([entry])=>{
  if(entry.contentRect.width===titleWidth)return;
  titleWidth=entry.contentRect.width;
  if(titleWidth)fitTitle();
 });
 sizeTitle.observe(titleInput);
 fitTitle();
 const editors=window.EZInkEditors;
 const sourceURL=document.querySelector('[data-source-editor]').dataset.sourceEditor;
 let sourceLoading, sourceWanted=false;
 function loadSource(){
  if(window.EZInkSource)return Promise.resolve(true);
  if(!sourceLoading)sourceLoading=new Promise(resolve=>{
   const script=document.createElement('script');
   script.src=sourceURL;
   script.onload=()=>resolve(!!window.EZInkSource);
   script.onerror=()=>{script.remove();sourceLoading=null;resolve(false)};
   document.head.append(script);
  });
  return sourceLoading;
 }
 function showPlainSource(){
  adapter?.destroy();adapter?.remove?.();adapter=null;
  visualMount.hidden=true;sourceLabel.hidden=false;mode='plain';
  tools.classList.add('source-mode');
  tools.querySelectorAll('[data-command],#block-format,#insert-image').forEach(b=>b.disabled=true);
  document.querySelector('#mode-toggle').textContent='Visual';
  tools.hidden=false;
 }
 async function requestSource(focusEditor=true){
  sourceWanted=true;
  const ok=await loadSource();
  if(!sourceWanted)return;
  if(!ok){
   warning.textContent='Markdown tools could not load. Plain text editing remains available.';
   warning.hidden=false;
   if(mode==='visual'){
    adapter.flush();if(!visualSafe)return;
   }
   showPlainSource();
   if(focusEditor)body.focus();
   return;
  }
  if(switchMode('source')&&focusEditor)adapter?.focus();
 }
 let checkpoint, composing=false, loggedOut=false, lastSaved='', publishedRevision=Number(form.dataset.published);
 const storageWarning=document.querySelector('#storage-warning');
 const drafts=window.draftRecovery(form,restoreDraft,()=>{storageWarning.hidden=false;recovery(false)});
 const counts=document.querySelector('#word-count');
 function showCounts(){
  if(!editors?.readingStats){counts.textContent='';return}
  const {words,han,minutes}=editors.readingStats(body.value);
  counts.textContent=words+(words===1?' word':' words')+(han?' · '+han+(han===1?' Chinese character':' Chinese characters'):'')+' · ~'+minutes+' min read';
  counts.title='Estimated reading time: 200 words or 400 Chinese characters per minute.';
 }
 function savedStatus(){
  if(!contentID)return 'New draft';
  if(!publishedRevision)return 'Saved draft';
  return publishedRevision===lastRevision?'Published':'Unpublished changes';
 }
 function remember(){
  clearTimeout(checkpoint);
  if(!dirty||loggedOut)return;
  if(!composing)adapter?.flush?.();
  else if(mode==='source')body.value=adapter.get();
  const local=drafts.write((composing||!visualSafe)?adapter?.snapshot?.():null);
  if(local&&!saving&&status.textContent==='Unsaved changes')status.textContent=navigator.onLine?'Saved locally':'Offline · Saved locally';
  showCounts();
 }
 const feedback=document.querySelector('#save-feedback');
 let feedbackTimer;
 function clearFeedback(){
  clearTimeout(feedbackTimer);
  feedback.textContent='';
 }
 function changed(){
  clearFeedback();
  if(loggedOut){status.textContent='Signed out. Download a copy before leaving.';return}
  dirty=true;
  version++;
  status.textContent='Unsaved changes';
  clearTimeout(checkpoint);
  checkpoint=setTimeout(remember,300);
  clearTimeout(timer);
  if(!composing&&!loggedOut)timer=setTimeout(()=>save(false),1500);
  if(previewOpen){
   ++previewVersion;
   clearTimeout(previewTimer);
   previewTimer=setTimeout(render,400);
  }
 }
 function updateBody(value,safe=true){
  visualSafe=safe;
  body.value=value;
  warning.hidden=safe;
  if(!safe)warning.textContent='This formatting cannot be saved safely. Undo or change the formatting, then save. Your visual input is kept here.';
 }
 function restoreDraft(draft,copy){
  const oldBody=body.value;
  body.value=draft.body;
  if(draft.visual){
   visualSafe=true;
   if(!switchMode('visual',draft.visual)){
    body.value=oldBody;
    return false;
   }
   adapter.flush();
  }else if(editors && !switchMode(mode==='visual'?'visual':'source')){
   // The previous visual document must not overwrite recovered Markdown
   // while the source module downloads.
   showPlainSource();
   requestSource(false);
  }
  for(const name of ['title','summary','slug','date','language','slug_auto']){
   if(typeof draft[name]==='string')form.elements[name].value=draft[name];
  }
  if(copy){
   contentID=lastRevision=publishedRevision=0;
   form.dataset.contentId='';
   form.elements.baseline.value='0';
   form.action='/admin/content';
   form.elements.slug_auto.value='1';
   const bytes=crypto.getRandomValues(new Uint8Array(32));
   form.elements.create_key.value=btoa(String.fromCharCode(...bytes)).replace(/\+/g,'-').replace(/\//g,'_').replace(/=+$/,'');
   document.querySelector('.secondary-actions')?.remove();
   history.replaceState(null,'','/admin/content/new?kind='+draft.kind);
   if(draft.zone!==form.elements.zone.value){
    form.elements.date.value='';
    warning.textContent='Select a publication time in '+form.elements.zone.value+'. The local copy used '+draft.zone+'.';
    warning.hidden=false;
    openSettings();
   }
  }else if(!contentID&&typeof draft.createKey==='string'){
   form.elements.create_key.value=draft.createKey;
  }
  customSlug=form.elements.slug_auto.value!=='1';
  const categories=new Set(draft.categories||[]);
  for(const field of form.querySelectorAll('[name=category]'))field.checked=categories.has(field.value);
  fitTitle();
  limitedFields.forEach(validateText);
  validateSlug();
  changed();
  return true;
 }
 form.addEventListener('compositionstart',()=>{composing=true;clearTimeout(timer)});
 form.addEventListener('compositionend',()=>{composing=false;changed()});
 document.addEventListener('visibilitychange',()=>{if(document.hidden)remember()});
 document.addEventListener('ezink-logout',()=>{loggedOut=true;clearTimeout(timer);status.textContent='Signed out. Download a copy before leaving.';recovery()});
 showCounts();
 function updateTools(){
  if(mode!=='visual'||!adapter)return;
  for(const b of tools.querySelectorAll('[data-command]')){
   const cmd=b.dataset.command;
   if(['strong','em','strike','code','bullet','ordered','quote','codeblock'].includes(cmd))b.setAttribute('aria-pressed',String(adapter.active(cmd)));
   if(cmd==='undo'||cmd==='redo')b.disabled=!adapter[cmd]();
  }
  const select=document.querySelector('#block-format');
  select.value=['heading2','heading3','heading4'].find(x=>adapter.active(x))||'paragraph';
 }
 function switchMode(next,documentCopy){
  if(!editors||pending||composing||next==='source'&&!window.EZInkSource)return false;
  if(next==='visual')sourceWanted=false;
  if(!documentCopy)adapter?.flush?.();
  if(!visualSafe)return false;
  let replacement;
  if(next==='visual'){
   visualMount.hidden=false;
   const old=visualMount.firstElementChild;
   replacement=editors.createVisual(visualMount,body.value,updateBody,updateTools,changed,documentCopy);
   if(replacement.error){visualMount.hidden=!old;warning.textContent=replacement.error;warning.hidden=false;return false}
  }else{
   const mount=document.createElement('div');mount.className='cm-mount';
   sourceLabel.after(mount);
   try{replacement=window.EZInkSource.createSource(mount,body.value,updateBody,updateTools,changed);replacement.remove=()=>mount.remove()}
   catch{mount.remove();return false}
  }
  if(adapter){adapter.destroy();adapter.remove?.()}
  if(next==='source')visualMount.hidden=true;
  else visualMount.hidden=false;
  sourceLabel.hidden=true;adapter=replacement;mode=next;warning.hidden=true;
  tools.classList.toggle('source-mode',mode==='source');
  document.querySelector('#insert-image').disabled=false;
  tools.querySelectorAll('[data-command],#block-format').forEach(b=>b.disabled=mode!=='visual');
  document.querySelector('#mode-toggle').textContent=mode==='visual'?'Markdown':'Visual';
  updateTools();return true;
 }
 if(editors){
  try{
   if(!switchMode('visual')){const reason=warning.textContent;requestSource(false);warning.textContent=reason;warning.hidden=false}
   tools.hidden=false;
  }catch(e){console.error('Editor unavailable',e);sourceLabel.hidden=false;visualMount.hidden=true;tools.hidden=true}
 }
 document.querySelector('#mode-toggle').addEventListener('click',()=>{
  if(mode==='visual'){requestSource();return}
  switchMode('visual');adapter?.focus();
 });
 tools.addEventListener('mousedown',e=>{if(e.target.closest('button'))e.preventDefault()});
 tools.addEventListener('click',e=>{
  const b=e.target.closest('[data-command]');if(!b||mode!=='visual')return;
  const cmd=b.dataset.command;
  if(cmd==='link'){openLink();return}
  adapter.command(cmd);updateTools();
 });
 document.querySelector('#block-format').addEventListener('change',e=>{adapter?.command?.(e.target.value);updateTools()});
 const formatToggle=document.querySelector('#format-toggle');
 formatToggle?.addEventListener('click',()=>{
  const collapsed=tools.classList.toggle('collapsed');
  formatToggle.setAttribute('aria-expanded',String(!collapsed));
  formatToggle.textContent=collapsed?'Format ▾':'Format ▴';
 });
 const compact=matchMedia('(max-width: 600px)');
 if(compact.matches)formatToggle.click();
 compact.addEventListener('change',event=>{
  if(event.matches!==tools.classList.contains('collapsed'))formatToggle.click();
 });
 const reservedSlugs=new Set(['admin','archives','assets','media','feed','sitemap','wp-sitemap','healthz','page','index','robots','404']);
 function slugify(title,kind){
  let slug=title.replace(/[A-Z]/g,c=>c.toLowerCase()).replace(/[^a-z0-9]+/g,'-').replace(/^-|-$/g,'').slice(0,90).replace(/-$/,'');
  if(!slug){
   let hash=2166136261;
   for(const byte of new TextEncoder().encode(title.trim()))hash=Math.imul(hash^byte,16777619)>>>0;
   slug=kind+'-'+hash.toString(16).padStart(8,'0');
  }
  if(kind==='page'&&reservedSlugs.has(slug))slug+='-page';
  return slug;
 }
 if(!contentID&&!customSlug)form.elements.slug_auto.value='1';
 function generateSlug(){
  const title=titleInput.value;
  form.elements.slug.value=title.trim()?slugify(title,form.elements.kind.value):'';
 }
 function validateSlug(){
  const field=form.elements.slug,value=field.value;
  const path=document.querySelector('#path-preview');
  if(path)path.textContent=value||'…';
  const reason=!value&&form.elements.slug_auto.value==='1'?'':!value?'Enter a slug.':!/^[a-z0-9]+(-[a-z0-9]+)*$/.test(value)?'Use lowercase letters, numbers and single hyphens.':
   form.elements.kind.value==='page'&&reservedSlugs.has(value)?'This path is reserved for the site. Choose another slug.':'';
  field.setCustomValidity(reason);
  const message=document.querySelector('#slug-error');
  if(message){message.textContent=reason;message.hidden=!reason;field.setAttribute('aria-invalid',String(!!reason))}
  return !reason;
 }
 form.elements.slug.addEventListener('input',()=>{
  customSlug=!!form.elements.slug.value||!!contentID;
  form.elements.slug_auto.value=customSlug?'0':'1';validateSlug()
 });
 form.elements.title.addEventListener('input',()=>{
  if(!customSlug){generateSlug();validateSlug()}
 });
 const focus=document.querySelector('#focus-toggle');
 function focusMode(enabled){
  const top=window.scrollY;
  const active=document.activeElement;
  document.body.classList.toggle('focus-mode',enabled);
  focus.setAttribute('aria-pressed',String(enabled));
  focus.textContent=enabled?'Exit Focus':'Focus';
  if(enabled)closeSettings();
  else if(!compact.matches&&tools.classList.contains('collapsed'))formatToggle.click();
  fitTitle();
  window.scrollTo(0,top);
  if(active===focus)adapter?.focus();
 }
 focus.onclick=()=>focusMode(!document.body.classList.contains('focus-mode'));
 document.querySelector('#site-preview').onclick=()=>{
  document.querySelector('.edit-more').open=false;
  if(composing||pending){status.textContent='Finish editing or uploading before previewing.';return}
  adapter?.flush?.();
  if(!visualSafe||!form.reportValidity())return;
  const previewForm=document.createElement('form');
  previewForm.method='post';
  previewForm.action='/admin/site-preview';
  previewForm.target='_blank';
  previewForm.rel='noopener';
  const values=new FormData(form);
  values.set('content_id',String(contentID));
  for(const [name,value] of values){
   const field=document.createElement('input');
   field.type='hidden';
   field.name=name;
   field.value=value;
   previewForm.append(field);
  }
  document.body.append(previewForm);
  previewForm.submit();
  previewForm.remove();
 };
 function openSettings(){
  closePreview();
  if(document.body.classList.contains('focus-mode')&&!narrow.matches)focusMode(false);
  settings.open=true;
  settings.classList.add('drawer-open');
  settingsToggle.setAttribute('aria-expanded','true');
  if(matchMedia('(max-width:900px)').matches)document.querySelector('#settings-close').focus();
 }
 function closeSettings(){
  const wasOpen=settings.classList.contains('drawer-open');
  settings.classList.remove('drawer-open');
  settingsToggle.setAttribute('aria-expanded','false');
  if(matchMedia('(max-width:900px)').matches){
   settings.open=false;
   if(wasOpen)settingsToggle.focus();
  }
 }
 const narrow=matchMedia('(max-width:900px)');
 settings.open=false;
 settingsToggle.setAttribute('aria-expanded',String(settings.open));
 narrow.addEventListener('change',event=>{
  settings.classList.remove('drawer-open');
  settings.open=!event.matches;
  settingsToggle.setAttribute('aria-expanded',String(settings.open));
 });
 settingsToggle.addEventListener('click',()=>{
  if(matchMedia('(min-width:901px)').matches){
   if(previewOpen||document.body.classList.contains('focus-mode')){openSettings();return}
   settings.open=!settings.open;
   settingsToggle.setAttribute('aria-expanded',String(settings.open));
  }else if(settings.classList.contains('drawer-open'))closeSettings();
  else openSettings();
 });
 settings.addEventListener('toggle',()=>settingsToggle.setAttribute('aria-expanded',String(settings.open)));
 document.querySelector('#settings-close').addEventListener('click',closeSettings);
 for(const button of document.querySelectorAll('[data-editor-action]')){
  button.addEventListener('click',()=>{
   button.closest('details').open=false;
   document.getElementById(button.dataset.editorAction).click();
  });
 }
 function closePreview(){
  if(!previewOpen)return;
  previewOpen=false;form.querySelector('.writing-layout').classList.remove('preview-open');
  panel.hidden=true;toggle.textContent='Preview';toggle.setAttribute('aria-expanded','false');
 }
 form.addEventListener('invalid',e=>{
  if(e.target===titleInput)closePreview();
  if(settings.contains(e.target)){if(e.target===form.elements.slug)validateSlug();closePreview();openSettings();requestAnimationFrame(()=>e.target.focus())}
  status.textContent='Check the highlighted field.';
 },true);
 async function render(){
  if(composing)return;
  adapter?.flush?.();
  if(!visualSafe)return;
  const current=++previewVersion;
  try{
   const r=await fetch('/admin/render',{method:'POST',body:new URLSearchParams({body:body.value,csrf})});
   if(!r.ok)throw Error();const html=await r.text();if(current===previewVersion)preview.innerHTML=html;
  }catch{if(current===previewVersion)preview.textContent='Preview unavailable. Check the Markdown and try again.'}
 }
 toggle.addEventListener('click',()=>{
  previewOpen=!previewOpen;form.querySelector('.writing-layout').classList.toggle('preview-open',previewOpen);
  panel.hidden=!previewOpen;toggle.textContent=previewOpen?'Write':'Preview';toggle.setAttribute('aria-expanded',String(previewOpen));
  if(previewOpen)render();
 });
 async function save(manual){
  clearTimeout(timer);
  if(composing||loggedOut||form.inert)return false;
  adapter?.flush?.();
  if(!manual&&!contentID&&(!titleInput.value.trim()||
   !(body.value.trim()||form.elements.summary.value.trim()||form.querySelector('[name=category]:checked'))))return false;
  if(!visualSafe){status.textContent='Fix the visual formatting before saving.';recovery();return false}
  if(pending){status.textContent='Wait for image uploads to finish.';return false}
  if(form.elements.slug_auto.value==='1'&&!form.elements.slug.value)generateSlug();
  validateSlug();
  if(!form.checkValidity()){if(manual)form.reportValidity();return false}
  if(saving){const ok=await saving;if(!ok||pending||!visualSafe)return false;if(dirty)return save(manual);return true}
  if(!dirty&&contentID)return true;
  const current=version,saveTitle=titleInput.value;
  let replayed=false;
  status.textContent='Saving…';
  if(dirty)remember();
  saving=(async()=>{
   try{
    const r=await fetch(form.action,{signal:AbortSignal.timeout(30000),method:'POST',body:new URLSearchParams(new FormData(form)),headers:{Accept:'application/json'}});
    if(r.status===401||r.status===403){
     status.textContent='Session expired. Sign in again and reload to recover your draft.';
     recovery();
     return false;
    }
    if(r.status===409){status.textContent='Conflict. Your changes are kept here.';recovery();return false}
    if(!r.ok)throw Error('Save failed');
    const data=await r.json();const wasNew=!contentID;
    replayed=!!data.replayed;
    contentID=data.id;
    form.dataset.contentId=String(contentID);
    form.elements.baseline.value=data.revision;
    lastRevision=data.revision;
    publishedRevision=data.published;
    if(form.elements.slug_auto.value==='1'&&titleInput.value===saveTitle){
     form.elements.slug.value=data.slug;
     validateSlug();
    }
    form.action='/admin/content/'+contentID;
    const link=document.querySelector('.permalink');
    if(link&&data.public_id){
     const url='/archives/'+data.public_id;
     link.replaceChildren(document.createTextNode('Permanent link'),document.createElement('br'));
     const a=document.createElement('a');a.href=url;a.textContent=url;
     const b=document.createElement('button');b.type='button';b.dataset.copyUrl=url;b.textContent='Copy Link';
     link.append(a,' ',b);
    }
    if(wasNew){
     history.replaceState(null,'','/admin/content/'+contentID);
     const actions=document.createElement('section');
     actions.className='secondary-actions';
     const link=document.createElement('a');
     link.href=form.action+'/history';
     link.textContent='Revision History';
     const preview=document.createElement('a');
     preview.href='/admin/preview?id='+contentID;
     preview.textContent='Preview Saved Draft';
     preview.title='Preview the last saved revision in the published theme';
     const trash=document.createElement('form');
     trash.method='post';trash.action=form.action+'/trash';
     trash.dataset.confirm='Move this content to trash?';
     const token=document.createElement('input');
     token.type='hidden';token.name='csrf';token.value=csrf;
     const remove=document.createElement('button');
     remove.className='danger';remove.textContent='Move to Trash';
     trash.append(token,remove);
     actions.append(link,preview,trash);
     form.after(actions);
    }
    const published=document.querySelector('.fallback-publish input[name=revision]');if(published)published.value=data.revision;
    lastSaved='Saved · '+new Date().toLocaleTimeString([], {hour:'2-digit',minute:'2-digit'});
    if(current===version&&!composing&&!replayed){
     dirty=false;
     status.textContent=publishedRevision===lastRevision?'Published':lastSaved+(publishedRevision?' · Unpublished changes':'');
     drafts.clear();
     showCounts();
    }else{
     status.textContent='Unsaved changes';
     remember();
     if(contentID&&!composing)timer=setTimeout(()=>save(false),1500);
    }

    return true;
   }catch{status.textContent='Save failed. Your changes are kept here.';recovery();return false}
  })();
  const ok=await saving;saving=null;
  // A lost creation response may describe an older snapshot. Reconcile the
  // current fields against that revision before reporting a server save.
  if(ok&&replayed&&dirty&&!composing&&!pending)return save(manual);
  return ok;
 }
 function recovery(checkpoint=true){
  if(checkpoint)remember();let b=document.querySelector('#recover-download');if(b)return;
  b=document.createElement('button');b.type='button';b.id='recover-download';b.textContent='Download Local Copy';
  const area=document.createElement('div');area.className='recovery-actions';document.querySelector('.edit-bar').after(area);
  const retry=document.createElement('button');retry.type='button';retry.textContent='Retry';retry.onclick=()=>save(true);
  const compareButton=document.createElement('button');compareButton.type='button';compareButton.textContent='Compare Changes';compareButton.onclick=async()=>{
   if(!contentID){status.textContent='No server draft has been confirmed yet.';return}
   try{
    const response=await fetch('/admin/content/'+contentID);
    if(!response.ok||response.redirected)throw Error();
    const doc=new DOMParser().parseFromString(await response.text(),'text/html');
    const server=doc.querySelector('#editor');if(!server)throw Error();
    adapter?.flush?.();
    document.querySelector('#server-copy').textContent=server.elements.title.value+'\n\n'+server.elements.body.value;
    document.querySelector('#local-copy').textContent=titleInput.value+'\n\n'+body.value;
    document.querySelector('#draft-comparison').showModal();
   }catch{status.textContent='Could not load the server copy. Sign in again if needed.'}
  };
  const login=document.createElement('a');login.href='/admin/login';login.target='_blank';login.rel='noopener';login.textContent='Sign In Again';
  area.append(retry,b,compareButton,login);b.addEventListener('click',()=>{
   adapter?.flush?.();
   const copy=drafts.data();
   if(!visualSafe||composing)copy.visual=adapter?.snapshot?.();
   drafts.download(copy);
  });
 }
 form.addEventListener('input',changed);
 window.addEventListener('offline',()=>{if(dirty){remember();recovery(false)}});
 window.addEventListener('online',()=>{if(dirty&&!loggedOut&&!composing){clearTimeout(timer);timer=setTimeout(()=>save(false),500)}});
 // Creation updates the form and address in place. Keep the editor, selection
 // and undo history alive even when Save draft overlaps the first autosave.
 form.addEventListener('submit',async e=>{
  e.preventDefault();
  clearFeedback();
  const unchanged=contentID&&!dirty&&!saving;
  const ok=await save(true);
  if(!ok||dirty||pending||composing||loggedOut||publishing)return;
  feedback.textContent=unchanged?'No changes to save':'Draft saved';
  feedbackTimer=setTimeout(clearFeedback,3000);
 });
 const review=document.querySelector('#publish-check');
 function reviewPublication(){
  const details=document.querySelector('#publish-details');
  details.replaceChildren();
  const kind=form.elements.kind.value,slug=form.elements.slug.value;
  const url=kind==='post'?(contentID?document.querySelector('.permalink a')?.getAttribute('href')||'/archives/…':'Assigned on save'):'/'+slug;
  const categories=Array.from(form.querySelectorAll('[name=category]:checked'),c=>c.parentElement.textContent.trim()).join(', ')||'None';
  for(const [label,value] of [['Title',titleInput.value],['Public URL',url],['Date',form.elements.date.value+' · '+form.elements.zone.value],
   ['Categories',categories],['Summary',form.elements.summary.value||'Automatic'],['Changes',publishedRevision?'Update to published content':'First publication']]){
   const dt=document.createElement('dt'),dd=document.createElement('dd');dt.textContent=label;dd.textContent=value;details.append(dt,dd);
  }
  const notes=document.querySelector('#publish-notes');
  const messages=[];
  // Compare wall-clock values in the site's timezone, not the browser's.
  try{
   const parts=Object.fromEntries(new Intl.DateTimeFormat('en-CA',{timeZone:form.elements.zone.value,year:'numeric',month:'2-digit',day:'2-digit',hour:'2-digit',minute:'2-digit',second:'2-digit',hourCycle:'h23'}).formatToParts(new Date()).map(p=>[p.type,p.value]));
   const now=parts.year+'-'+parts.month+'-'+parts.day+'T'+parts.hour+':'+parts.minute+':'+parts.second;
   if(form.elements.date.value&&form.elements.date.value>now)messages.push('This future-dated content will be published immediately.');
  }catch{} // Server-side confirmation remains authoritative if timezone formatting fails.
  if(/!\[\]\(/.test(body.value))messages.push('An image has no alternative text.');
  if(form.dataset.sitePending==='true')messages.push('Unpublished site settings will remain private.');
  notes.textContent=messages.join(' ');notes.hidden=!messages.length;
  const confirmButton=document.querySelector('#confirm-publish');
  confirmButton.textContent=publishedRevision?'Update':'Publish';
  return new Promise(resolve=>{
   review.addEventListener('close',()=>resolve(review.returnValue==='confirm'),{once:true});
   confirmButton.onclick=()=>review.close('confirm');
   document.querySelector('#cancel-publish').onclick=()=>review.close('cancel');
   review.returnValue='';review.showModal();
  });
 }
 publish.addEventListener('click',async()=>{
  if(publishing)return;
  if(pending){status.textContent='Wait for image uploads to finish.';return}
  const intent=version,generation=uploadGeneration;
  let navigating=false;
  publishing=true;
  try{
  if(!await save(true))return;
  if(pending||dirty||!visualSafe||version!==intent||uploadGeneration!==generation||Number(form.elements.baseline.value)!==lastRevision){
   status.textContent='Changes occurred. Finish uploads and publish again.';return;
  }
  if(!await reviewPublication())return;
  if(version!==intent||dirty||pending||uploadGeneration!==generation)return;
  // Keep the lock until the server answers. A form.submit() returns
  // immediately, leaving a window for a second publish before navigation.
  publish.disabled=true;
  status.textContent='Publishing…';
  const revision=String(lastRevision);
  const response=await fetch('/admin/content/'+contentID+'/publish',{
   method:'POST',signal:AbortSignal.timeout(60000),body:new URLSearchParams({csrf,revision,confirm_future:'1'})
  });
  if(!response.ok||!response.redirected||response.url!==new URL(form.action,location.href).href){
   status.textContent=response.status===409?'Conflict. Reload the latest revision before publishing.':'Publish failed. Check the release history before retrying.';
   return;
  }
  publishedRevision=Number(revision);
  if(version!==intent||pending||dirty||generation!==uploadGeneration){
   status.textContent=dirty||pending||saving
    ?'Published the saved revision. Later changes are not published.'
    :'Published the saved revision. '+savedStatus();
   return;
  }
  location.assign(response.url);
  navigating=true;
  return;
  }catch{
   status.textContent='Publication unconfirmed. Check the release history before retrying.';
  }finally{
   if(!navigating){publishing=false;publish.disabled=false}
  }
 });
 window.addEventListener('pageshow',e=>{if(e.persisted){publishing=false;publish.disabled=false}});
 document.addEventListener('submit',async e=>{
  const f=e.target;
  if(!f.matches('.secondary-actions form')||e.defaultPrevented)return;
  if(!dirty&&!saving&&!pending)return;
  e.preventDefault();if(await save(true)&&!dirty&&!pending)f.requestSubmit();
 });
 let leavingForLogout=false;
 for(const logout of document.querySelectorAll('form[action="/admin/logout"]')){
  logout.addEventListener('submit',e=>{
   if((dirty||pending||saving||form.inert)&&!confirm('Log out and discard unsaved changes and local drafts?')){
    e.preventDefault();
    return;
   }
   leavingForLogout=true;
  });
 }
 window.addEventListener('beforeunload',e=>{if(!leavingForLogout&&(dirty||pending||saving)){remember();e.preventDefault();e.returnValue=''}});
 document.addEventListener('keydown',e=>{
  if(composing||e.isComposing)return;
  if((e.ctrlKey||e.metaKey)&&e.key.toLowerCase()==='s'){e.preventDefault();form.requestSubmit()}
  if(e.key==='Escape'&&!document.querySelector('dialog[open]')){
   const menu=document.querySelector('.edit-more');
   if(menu.open){menu.open=false;menu.querySelector('summary').focus()}
   else if(settings.classList.contains('drawer-open'))closeSettings();
   else if(previewOpen)closePreview();
   else if(document.body.classList.contains('focus-mode'))focusMode(false);
  }
  if(e.key==='Tab'&&settings.classList.contains('drawer-open')&&matchMedia('(max-width:900px)').matches){
   const fields=settings.querySelectorAll('button,input,textarea,summary');
   const first=fields[0],last=fields[fields.length-1];
   if(e.shiftKey&&document.activeElement===first){e.preventDefault();last.focus()}
   else if(!e.shiftKey&&document.activeElement===last){e.preventDefault();first.focus()}
  }
 });
 function showDialog(html){dialogContent.innerHTML=html;if(!dialog.open)dialog.showModal()}
 function openLink(){
  activeDialog='link';showDialog('<h2>Edit Link</h2><label>URL<input id="link-url" placeholder="https://"></label><p id="dialog-error" role="alert"></p><div class="page-actions"><button type="button" id="link-apply" class="primary">Apply</button><button type="button" id="link-remove">Remove Link</button></div>');
  const input=document.querySelector('#link-url');input.value=adapter.link();input.focus();
  document.querySelector('#link-apply').onclick=()=>{
   const value=input.value.trim();
   if(!/^(https?:\/\/|mailto:|\/[^/]|#|media:[a-f0-9]{32}$)/i.test(value)||/[\s\u0000-\u001f\\]/.test(value)){document.querySelector('#dialog-error').textContent='Enter a safe URL.';return}
   dialog.close();adapter.command('link',value);
  };
  document.querySelector('#link-remove').onclick=()=>{dialog.close();adapter.command('link','')};
 }
 async function openImages(){
  activeDialog='image';
  const range=adapter?.image?.()||null;
  imageRange=range;
  showDialog('<h2>'+(range?'Edit Image':'Insert Image')+'</h2><label>Alternative text<input id="image-alt" placeholder="Describe the image"></label><div class="page-actions"><button type="button" id="choose-file" class="primary">Upload File</button></div><h3>Media Library</h3><label>Scope<select id="image-scope"><option value="all">All images</option><option value="this">This '+(form.elements.kind.value==='page'?'page':'post')+'</option><option value="recent">Recent uploads (last 30 days)</option></select></label><label>Collection<select id="image-collection"><option value="">All collections</option><option value="uncategorized">Uncategorized</option></select></label><form id="image-search" class="filters"><input type="search" name="q" aria-label="Search images" placeholder="Search images or post titles"><button>Search</button></form><div class="dialog-grid" id="library">Loading…</div><div id="library-pages" class="page-actions"></div><div id="image-options"></div>');
  if(range){
   document.querySelector('#image-alt').value=range.alt||'';
   const opts=document.querySelector('#image-options');
   const apply=document.createElement('button');apply.type='button';apply.textContent='Save Alt Text';
   apply.onclick=()=>{adapter.replaceImage(range.src,document.querySelector('#image-alt').value,range);dialog.close()};
   const remove=document.createElement('button');remove.type='button';remove.textContent='Remove Image';
   remove.onclick=()=>{adapter.replaceImage(null,'',range);dialog.close()};opts.append(apply,remove);
  }
  document.querySelector('#choose-file').onclick=()=>fileInput.click();
  const search=document.querySelector('#image-search'),scope=document.querySelector('#image-scope');
  const grid=document.querySelector('#library'),pages=document.querySelector('#library-pages');
  const collection=document.querySelector('#image-collection');
  fetch('/admin/collections?format=json').then(r=>r.ok?r.json():[]).then(list=>{
   if(!collection.isConnected)return;
   for(const c of list){const option=document.createElement('option');option.value=c.id;option.textContent=c.name;collection.append(option)}
  }).catch(()=>{});
  let request=0,controller,chosen=false,debounce;
  function select(m){
   if(chosen||!dialog.open||!search.isConnected)return;
   chosen=true;
   const alt=document.querySelector('#image-alt').value;
   dialog.close();
   if(range)adapter.replaceImage('media:'+m.id,alt,range);
   else {const a=adapter.anchor(crypto.randomUUID());a.finish('media:'+m.id,alt)}
  }
  async function loadLibrary(page){
   const current=++request;controller?.abort();controller=new AbortController();
   const signal=controller.signal;
   const params=new URLSearchParams({q:search.elements.q.value,page});
   const selectedScope=scope.value,selectedCollection=collection.value;
   if(selectedCollection)params.set('collection',selectedCollection);
   grid.textContent='Loading…';pages.replaceChildren();
   try{
    let list=[],more=false;
    if(selectedScope==='this'){
     adapter?.flush?.();
     const source=mode==='source'?adapter.get():body.value;
     const ids=window.EZInkEditors?.imageIDs(source)||[];
     const found=new Map();
     for(let i=0;i<ids.length;i+=100){
      const batch=ids.slice(i,i+100);
      // Each response is paginated. Preserve document order after filtering.
      for(let n=0;;n++){
       const p=new URLSearchParams({q:search.elements.q.value,page:n,ids:batch.join(',')});
       if(selectedCollection)p.set('collection',selectedCollection);
       const r=await fetch('/admin/media-library?'+p,{signal});if(!r.ok)throw Error();
       for(const m of await r.json())found.set(m.id,m);
       if(r.headers.get('X-Has-More')!=='true')break;
      }
     }
     const ordered=ids.filter(id=>found.has(id)).map(id=>found.get(id));
     more=ordered.length>(page+1)*20;list=ordered.slice(page*20,(page+1)*20);
    }else{
     if(selectedScope==='recent')params.set('scope','recent');
     const r=await fetch('/admin/media-library?'+params,{signal});if(!r.ok)throw Error();
     list=await r.json();more=r.headers.get('X-Has-More')==='true';
    }
    if(current!==request||!dialog.open||!search.isConnected)return;
    grid.replaceChildren();
    if(!list.length)grid.textContent='No images found.';
    for(const m of list){
     const b=document.createElement('button');b.type='button';
     const img=document.createElement('img');img.src='/admin/media/'+m.id+'/thumbnail';img.alt='';img.loading='lazy';
     const label=document.createElement('span');label.textContent=m.name;b.append(img,label);grid.append(b);
     b.onclick=()=>select(m);
    }
    for(const [direction,label] of [[-1,'Previous'],[1,'Next']]){
     if(direction<0&&page===0||direction>0&&!more)continue;
     const link=document.createElement('button');link.type='button';link.textContent=label;
     link.onclick=()=>loadLibrary(page+direction);pages.append(link);
    }
   }catch{if(current===request&&dialog.open&&search.isConnected)grid.textContent='Media library unavailable.'}
  }
  search.onsubmit=e=>{e.preventDefault();clearTimeout(debounce);loadLibrary(0)};
  search.elements.q.oninput=()=>{++request;controller?.abort();grid.textContent='Loading…';pages.replaceChildren();clearTimeout(debounce);debounce=setTimeout(()=>loadLibrary(0),200)};
  scope.onchange=collection.onchange=()=>{clearTimeout(debounce);loadLibrary(0)};
  dialog.addEventListener('close',()=>{++request;controller?.abort();clearTimeout(debounce)},{once:true});
  loadLibrary(0);
 }
 document.querySelector('#insert-image').onclick=openImages;
 visualMount.addEventListener('dblclick',e=>{if(e.target.tagName==='IMG')openImages()});
 fileInput.addEventListener('change',()=>{const f=fileInput.files[0];fileInput.value='';if(f){const range=imageRange,alt=document.querySelector('#image-alt')?.value??f.name;dialog.close();upload(f,alt,null,range)}});
 function upload(file,alt,coords,range){
  if(!adapter){status.textContent='Image upload needs the enhanced editor.';return}
  const id=crypto.randomUUID(),anchor=range?adapter.trackImage(range):adapter.anchor(id,coords),row=document.createElement('div');
  row.className='upload-row';tools.after(row);uploads.set(id,row);pending++;uploadGeneration++;
  let xhr=null,stopped=false;
  function cancelUpload(){
   if(stopped)return;stopped=true;xhr?.abort();anchor.finish(null);done();
  }
  function finish(mediaID){
   if(stopped||!uploads.has(id))return;
   stopped=true;const inserted=anchor.finish('media:'+mediaID,alt);done();
   if(inserted===false)status.textContent='The image was removed. The uploaded file remains in the media library.';
  }
  async function attempt(copy=false){
   if(stopped)return;
   const progress=document.createElement('span');progress.textContent='Uploading '+file.name+'…';
   const cancel=document.createElement('button');cancel.type='button';cancel.textContent='Cancel';cancel.onclick=cancelUpload;
   row.replaceChildren(progress,cancel);
   try{
    const m=await new Promise((resolve,reject)=>{
     xhr=new XMLHttpRequest();xhr.open('POST','/admin/media');xhr.setRequestHeader('Accept','application/json');
     xhr.upload.onprogress=e=>{if(e.lengthComputable)progress.textContent='Uploading '+Math.round(e.loaded/e.total*100)+'% · '+file.name};
     xhr.onload=()=>{try{
      const data=JSON.parse(xhr.responseText);
      if(xhr.status===409&&data.duplicate){resolve(data);return}
      if(xhr.status<200||xhr.status>=300)throw Error();resolve(data)
     }catch{reject(Error())}};
     xhr.timeout=60000;xhr.ontimeout=reject;xhr.onerror=reject;xhr.onabort=reject;
     const data=new FormData();data.append('csrf',csrf);data.append('file',file,file.name||'pasted.png');
     if(copy)data.append('copy','1');xhr.send(data);
    });
    if(stopped||!uploads.has(id))return;
    if(m.duplicate){
     window.ezinkDuplicateChoice(row,m.duplicate,async choice=>{
      if(stopped)return;
      if(choice==='cancel'){cancelUpload();return}
      if(choice==='copy'){attempt(true);return}
      try{
       row.replaceChildren(progress,cancel);progress.textContent='Checking image…';
       const r=await fetch('/admin/media-library?ids='+m.duplicate.id,{signal:AbortSignal.timeout(15000)});
       if(!r.ok||!(await r.json()).some(x=>x.id===m.duplicate.id))throw Error();
       finish(m.duplicate.id);
      }catch{if(!stopped)failure()}
     });
     return;
    }
    finish(m.id);
   }catch{if(!stopped&&uploads.has(id))failure()}
  }
  function failure(){
   row.textContent='Upload failed · '+file.name+' ';
   const retry=document.createElement('button');retry.type='button';retry.textContent='Retry';retry.onclick=()=>attempt();
   const cancel=document.createElement('button');cancel.type='button';cancel.textContent='Cancel';cancel.onclick=cancelUpload;row.append(retry,cancel);
  }
  function done(){
   if(!uploads.delete(id))return;
   pending--;row.remove();status.textContent=dirty?'Unsaved changes':savedStatus();
   if(!pending&&dirty&&!composing){clearTimeout(timer);timer=setTimeout(()=>save(false),1500)}
  }
  attempt();
 }
 form.addEventListener('paste',e=>{const f=e.clipboardData?.files[0];if(f){e.preventDefault();e.stopPropagation();upload(f,f.name||'Image')}},true);
 form.addEventListener('dragover',e=>{if(e.dataTransfer?.types.includes('Files'))e.preventDefault()},true);
 form.addEventListener('drop',e=>{const f=e.dataTransfer?.files[0];if(f){e.preventDefault();e.stopPropagation();upload(f,f.name||'Image',{left:e.clientX,top:e.clientY})}},true);
 if(earlyChanges&&!form.inert)changed();
})();

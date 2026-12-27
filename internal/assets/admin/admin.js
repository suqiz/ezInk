// Only explicit logout or a credential change clears another tab's recovery data.
(() => {
 // Shared duplicate prompt. The caller owns the upload and its cancellation.
 window.ezinkDuplicateChoice=(container,media,choose)=>{
  const box=document.createElement('div');box.className='duplicate-choice';
  const img=document.createElement('img');img.className='duplicate-thumb';img.src='/admin/media/'+media.id+'/thumbnail';img.alt='';
  const text=document.createElement('p');text.textContent='An identical original exists. '+media.name+' · '+media.width+' × '+media.height;
  const details=document.createElement('a');details.href='/admin/media/'+media.id+'/details';details.textContent='View Details';details.target='_blank';details.rel='noopener';
  box.append(text,img,details);
  for(const [value,label] of [['existing','Use Existing'],['copy','Upload a Copy'],['cancel','Cancel']]){
   const button=document.createElement('button');button.type='button';button.textContent=label;
   button.onclick=()=>{for(const b of box.querySelectorAll('button'))b.disabled=true;choose(value)};
   box.append(button);
  }
  container.replaceChildren(box);
 };
 const selectionToggle=document.querySelector('[data-selection-toggle]');
 const contentBatch=document.querySelector('[data-content-batch]');
 if(contentBatch){
  const checks=[...contentBatch.querySelectorAll('input[name=revision]')];
  const actions=contentBatch.querySelector('[data-content-batch-actions]');
  if(actions){
   const update=()=>{actions.hidden=!checks.some(check=>check.checked)};
   contentBatch.classList.add('batch-ready');
   for(const check of checks)check.addEventListener('change',update);
   window.addEventListener('pageshow',update);
   update();
  }
 }
 if(selectionToggle){
  const batch=document.querySelector('#media-batch'),checks=[...document.querySelectorAll('input[form="media-batch"]')];
  const count=document.querySelector('[data-selection-count]');
  document.body.classList.add('media-selection-ready');selectionToggle.hidden=false;
  let selecting=false;
  function update(){count.textContent=checks.filter(c=>c.checked).length+' selected'}
  function reset(){for(const c of checks)c.checked=false;update()}
  selectionToggle.onclick=()=>{selecting=!selecting;document.body.classList.toggle('selecting-media',selecting);selectionToggle.textContent=selecting?'Cancel Selection':'Select Images';reset()};
  for(const c of checks)c.onchange=update;
  batch.addEventListener('submit',e=>{if(!checks.some(c=>c.checked)){e.preventDefault();count.textContent='Select at least one image'}});
  window.addEventListener('pageshow',reset);
 }
 const mediaForm=document.querySelector('[data-media-upload]');
 if(mediaForm){
  const result=document.querySelector('[data-upload-result]');let busy=false;
  async function submit(copy=false,retained=null){
   if(busy)return;busy=true;result.textContent='Uploading…';
   const data=retained||new FormData(mediaForm);if(copy)data.set('copy','1');
   try{
    const response=await fetch(mediaForm.action,{method:'POST',body:data,headers:{Accept:'application/json'}});
    if(!response.ok&&response.status!==409){
     result.textContent=response.status===400?await response.text():'Upload failed. Select Upload to retry.';
     return;
    }
    const value=await response.json();
    if(response.status===409&&value.duplicate){
     busy=false;
     window.ezinkDuplicateChoice(result,value.duplicate,async choice=>{
      if(choice==='cancel'){result.replaceChildren();return}
      if(choice==='copy'){submit(true,data);return}
      const check=await fetch('/admin/media-library?ids='+value.duplicate.id).catch(()=>null);
      const found=check?.ok&&(await check.json()).some(m=>m.id===value.duplicate.id);
      if(found)location.href='/admin/media/'+value.duplicate.id+'/details?back='+encodeURIComponent(mediaForm.elements.back.value);
      else result.textContent='The matching image is no longer available. Upload again to retry.';
     });return;
    }
    if(!response.ok)throw Error();
    location.href='/admin/media/'+value.id+'/details?back='+encodeURIComponent(mediaForm.elements.back.value);
   }catch{result.textContent='Upload failed. Select Upload to retry.'}
   finally{busy=false}
  }
  mediaForm.addEventListener('submit',e=>{e.preventDefault();submit()});
 }
 document.body.classList.add('appearance-ready');
 document.addEventListener('click', async event => {
  const button = event.target.closest('[data-copy-url]');
  if (!button) return;
  const url = new URL(button.dataset.copyUrl, location.origin).href;
  try {
   await navigator.clipboard.writeText(url);
   button.textContent = 'Copied';
  } catch {
   window.prompt('Copy this link', url);
  }
 });
 const appearance = document.querySelectorAll('[data-appearance]');
 for (const select of appearance) {
  select.value = document.documentElement.dataset.theme || 'system';
  select.addEventListener('change', () => {
   const value = select.value;
   if (value === 'system') delete document.documentElement.dataset.theme;
   else document.documentElement.dataset.theme = value;
   try {
    if (value === 'system') localStorage.removeItem('ezink-appearance');
    else localStorage.setItem('ezink-appearance', value);
   } catch {}
   for (const other of appearance) other.value = value;
  });
 }
 const prefix = 'ezink-recovery:';
 const channel = typeof BroadcastChannel === 'function' ? new BroadcastChannel('ezink-session') : null;
 function clearDrafts() {
  try {
   for (let i = sessionStorage.length - 1; i >= 0; i--) {
    const key = sessionStorage.key(i);
    if (key.startsWith(prefix)) sessionStorage.removeItem(key);
   }
  } catch {}
 }
 if (channel) channel.onmessage = event => {
  if (event.data === 'logout') {
   clearDrafts();
   document.dispatchEvent(new Event('ezink-logout'));
  }
 };
 document.addEventListener('submit', event => {
  const target = new URL(event.target.action).pathname;
  if (target === '/admin/account' || target === '/admin/backup/import') {
   try { sessionStorage.setItem('ezink-account-update', 'pending'); } catch {}
   return;
  }
  if (target !== '/admin/logout' || event.defaultPrevented) return;
  // BroadcastChannel does not deliver to the sender. Stop this editor's
  // unload and visibility checkpoints before removing the stored copies.
  document.dispatchEvent(new Event('ezink-logout'));
  clearDrafts();
  channel?.postMessage('logout');
 });
 try {
  if (sessionStorage.getItem('ezink-account-update')) {
   sessionStorage.removeItem('ezink-account-update');
   if (location.pathname === '/admin/login' && ['changed','restored'].some(key => new URLSearchParams(location.search).get(key) === '1')) {
    clearDrafts();
    channel?.postMessage('logout');
   }
  }
 } catch {}
 document.addEventListener('click', event => {
  const control = event.target.closest('[data-confirm]');
  if (control && !confirm(control.dataset.confirm)) event.preventDefault();
 });
 document.addEventListener('keydown', event => {
  if (event.key !== 'Escape') return;
  const menu = document.querySelector('.mobile-menu[open]');
  if (menu) {
   menu.open = false;
   menu.querySelector('summary').focus();
  }
 });
})();

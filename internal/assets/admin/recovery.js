// Per-tab storage survives reloads and reauthentication. Only editor fields
// belong here. Session credentials and the form's CSRF token must stay out.
window.draftRecovery = (form, restore, unavailable) => {
 const fields = ['title', 'body', 'summary', 'slug', 'date', 'language', 'slug_auto'];
 const prefix = 'ezink-recovery:v2:' + form.elements.kind.value + ':';
 let draftID = form.dataset.contentId || 'new';
 const key = () => prefix + (form.dataset.contentId || draftID);
 const data = () => {
  const draft = {};
  for (const field of fields) draft[field] = form.elements[field].value;
  draft.categories = Array.from(form.querySelectorAll('[name=category]:checked'), c => c.value);
  draft.baseline = Number(form.elements.baseline.value);
  draft.zone = form.elements.zone.value;
  draft.kind = form.elements.kind.value;
  if (!form.dataset.contentId) draft.createKey = form.elements.create_key.value;
  draft.document = form.dataset.contentId || draftID;
  draft.edited = Date.now();
  return draft;
 };
 const copyID = new URLSearchParams(location.search).get('draft');
 if (!form.dataset.contentId && /^[a-f0-9-]{36}$/.test(copyID)) draftID = copyID;
 let previous = key();
 let legacyName;
 let active = true;
 let stored, legacy;
 try {
  for (let i = sessionStorage.length - 1; i >= 0; i--) {
   const name = sessionStorage.key(i);
   if (!name.startsWith('ezink-recovery:')) continue;
   // A damaged entry must not hide a healthy draft in the same tab.
   let draft;
   try {
    draft = JSON.parse(sessionStorage.getItem(name));
   } catch { unavailable(); continue; }
   if (!draft || typeof draft !== 'object') { unavailable(); continue; }
   if (!name.startsWith('ezink-recovery:v2:')) {
    // Legacy entries contain CSRF tokens. Retain the editing fields only.
    const old = {};
    for (const field of [...fields, 'category', 'baseline', 'kind', '_visualDocument']) old[field] = draft[field];
    try { sessionStorage.setItem(name, JSON.stringify(old)); } catch { unavailable(); }
    if (name === 'ezink-recovery:' + location.pathname + ':' + draftID && old.kind === form.elements.kind.value) {
     legacyName = name;
     old.categories = old.category ? [old.category] : [];
     old.zone = 'UTC';
     old.edited = Date.now();
     old.visual = old._visualDocument;
     legacy = old;
    }
    continue;
   }
   if (Date.now() - draft.edited > 7 * 86400000) sessionStorage.removeItem(name);
   else if (name === previous && typeof draft.body === 'string' && draft.kind === form.elements.kind.value) stored = draft;
  }
 } catch { unavailable(); }
 stored ??= legacy;
 const box = document.querySelector('#draft-recovery');
 const compare = document.querySelector('#draft-comparison');
 const saved = data();
 function download(draft) {
  const blob = new Blob([JSON.stringify(draft, null, 2)], {type: 'application/json'});
  const link = document.createElement('a');
  link.href = URL.createObjectURL(blob);
  link.download = 'ezink-draft-recovery.json';
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 1000);
 }
 function clear() {
  try {
   sessionStorage.removeItem(previous);
   sessionStorage.removeItem(key());
   if(legacyName) sessionStorage.removeItem(legacyName);
   previous = key();
  } catch { unavailable(); }
 }
 function dismiss() {
  stored = null;
  box.hidden = true;
  form.inert = false;
  document.querySelector('.edit-actions').inert = false;
  compare.close();
 }
 if (stored && typeof stored.body === 'string' && stored.kind === saved.kind) {
  const conflict = Number(stored.baseline) !== saved.baseline || stored.zone !== saved.zone;
  box.hidden = false;
  form.inert = true;
  document.querySelector('.edit-actions').inert = true;
  document.querySelector('#draft-message').textContent = conflict
   ? 'The saved revision or time zone has changed. Compare both copies or save your work as a new draft.'
   : 'A local draft was found. ' + new Date(stored.edited).toLocaleString();
  const button = document.querySelector('#restore-draft');
  if (conflict) button.textContent = 'Restore as a New Draft';
  button.onclick = () => {
   const copy = stored;
   if (conflict) draftID = crypto.randomUUID();
   if (restore(copy, conflict)) {
    dismiss();
    if (conflict) {
     const url = new URL(location.href);
     url.searchParams.set('draft', draftID);
     history.replaceState(null, '', url);
    }
    write(copy.visual);
   }
  };
  document.querySelector('#discard-draft').onclick = () => {
   if (!confirm('Discard this local draft?')) return;
   clear();
   dismiss();
  };
  document.querySelector('#download-draft').onclick = () => download(stored);
  document.querySelector('#compare-draft').onclick = () => {
   for (const [name, draft] of [['server', saved], ['local', stored]]) {
    document.querySelector('#' + name + '-copy').textContent =
     [draft.title, draft.slug, draft.date + ' ' + draft.zone, draft.summary, draft.body].join('\n\n');
   }
   compare.showModal();
  };
 }
 document.addEventListener('ezink-logout', () => { active = false; });
 function write(visual) {
   if (!active || stored) return;
   try {
    const draft = data();
    if (visual) draft.visual = visual;
    sessionStorage.setItem(key(), JSON.stringify(draft));
    if (previous !== key()) sessionStorage.removeItem(previous);
    if (legacyName) sessionStorage.removeItem(legacyName);
    previous = key();
   return true;
   } catch { unavailable(); return false; }
 }
 return { clear, download, data, write };
};

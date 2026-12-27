import MarkdownIt from 'markdown-it';
import {Schema, Fragment, Slice} from 'prosemirror-model';
import {EditorState, Plugin, PluginKey, TextSelection, NodeSelection} from 'prosemirror-state';
import {EditorView, Decoration, DecorationSet} from 'prosemirror-view';
import {baseKeymap, toggleMark, setBlockType, wrapIn, chainCommands, exitCode} from 'prosemirror-commands';
import {history, undo, redo, undoDepth, redoDepth} from 'prosemirror-history';
import {keymap} from 'prosemirror-keymap';
import {wrapInList, splitListItem, liftListItem, sinkListItem} from 'prosemirror-schema-list';
import {inputRules, wrappingInputRule, textblockTypeInputRule} from 'prosemirror-inputrules';
import {schema as base, MarkdownParser, MarkdownSerializer, defaultMarkdownParser, defaultMarkdownSerializer} from 'prosemirror-markdown';

const mediaID=/^media:([a-f0-9]{32})$/;
const imageSpec={...base.spec.nodes.get('image'),toDOM(node){
 const id=mediaID.exec(node.attrs.src||'')?.[1];
 return ['img',{src:id?'/admin/media/'+id+'/variant/960':'',alt:node.attrs.alt||'',title:node.attrs.title||null}];
}};
const strike={parseDOM:[{tag:'s'},{tag:'del'}],toDOM(){return ['s',0]}};
export const schema=new Schema({nodes:base.spec.nodes.update('image',imageSpec),marks:base.spec.marks.addBefore('code','strike',strike)});
const md= new MarkdownIt('commonmark',{html:false}).enable('strikethrough');
const gfm=new MarkdownIt({html:true,linkify:false});
// Use the same Markdown tokenizer as the editor, so link destinations and
// formatting markers do not inflate the estimate. Code is included as text.
export function readingStats(source){
 const parts=[];
 for(const block of gfm.parse(source,{})){
  if(block.type==='inline'){
   let line='';
   for(const token of block.children||[]){
    if(token.type==='text'||token.type==='code_inline')line+=token.content;
    else if(token.type==='softbreak'||token.type==='hardbreak')line+=' ';
    else if(token.type==='image')line+=' '+(token.children||[]).map(child=>child.content).join('')+' ';
   }
   parts.push(line);
  }else if(block.type==='fence'||block.type==='code_block')parts.push(block.content);
 }
 const text=parts.join(' '),han=(text.match(/\p{Script=Han}/gu)||[]).length;
 const words=(text.replace(/\p{Script=Han}/gu,' ').match(/[\p{L}\p{N}][\p{L}\p{N}\p{M}]*(?:['’][\p{L}\p{N}][\p{L}\p{N}\p{M}]*)*/gu)||[]).length;
 return {words,han,minutes:Math.ceil(words/200+han/400)};
}
// Capture positions from the Markdown parser so code spans and blocks cannot
// be mistaken for images when editing the source.
const imageRule=gfm.inline.ruler.__rules__.find(rule=>rule.name==='image').fn;
gfm.inline.ruler.at('image',(state,silent)=>{
 const start=state.pos,ok=imageRule(state,silent);
 if(ok&&!silent)state.tokens.at(-1).meta={from:start,to:state.pos};
 return ok;
});

const tokens={...defaultMarkdownParser.tokens,s:{mark:'strike'},image:{node:'image',getAttrs(tok){
 return {src:tok.attrGet('src'),title:tok.attrGet('title')||null,alt:(tok.children||[]).map(t=>t.content).join('')};
}}};
const parser=new MarkdownParser(schema,md,tokens);
// CommonMark delimiters next to punctuation need a punctuation boundary.
// Character references preserve the adjacent visible character.
const serializer=new MarkdownSerializer({...defaultMarkdownSerializer.nodes,
 text(state,node,parent,index){
  const chars=Array.from(node.text);
  const previous=index?parent.child(index-1):null,next=index+1<parent.childCount?parent.child(index+1):null;
  const marked=n=>n?.marks.some(m=>['strong','em','strike'].includes(m.type.name));
  const punctuation=c=>!!c&&/[\p{P}\p{S}]/u.test(c);
  const encodeFirst=!marked(node)&&marked(previous)&&punctuation(Array.from(previous.text||'').at(-1));
  const encodeLast=!marked(node)&&marked(next)&&punctuation(Array.from(next.text||'')[0]);
  const entity=c=>'&#'+c.codePointAt(0)+';';
  let start=0,end=chars.length;
  if(encodeFirst&&end&&!/\s/u.test(chars[0])){state.text(entity(chars[0]),false);start++}
  const last=encodeLast&&end>start&&!/\s/u.test(chars[end-1]);
  if(last)end--;
  if(end>start){
   const text=chars.slice(start,end).join('');
   // A hard break also starts a Markdown line, where list and heading
   // markers have block semantics even inside an existing paragraph.
   if(previous?.type===schema.nodes.hard_break)state.text(state.esc(text,true),false);
   else state.text(text);
  }
  if(last)state.text(entity(chars[end]),false);
 }
},{
 ...defaultMarkdownSerializer.marks,strike:{open:'~~',close:'~~',mixable:true,expelEnclosingWhitespace:true}
},{escapeExtraCharacters:/[~^<]/g});

// CommonMark moves whitespace at the edges of emphasis outside the mark.
// Ignore that distinction when comparing the visible document.
function comparable(doc){
 function normalize(node){
  if(node.isText){
   return node.text.split(/(\s+)/u).filter(Boolean).map(text=>schema.text(text,/^\s+$/u.test(text)?
    node.marks.filter(m=>!['strong','em','strike'].includes(m.type.name)):node.marks));
  }
  if(node.isLeaf)return [node];
  const children=[];node.forEach(child=>children.push(...normalize(child)));
  if(node.isTextblock){
   while(children.length&&children.at(-1).isText){
    const last=children.at(-1),trimmed=last.text.replace(/[ \t]+$/u,'');
    if(trimmed===last.text)break;
    children.pop();if(trimmed){children.push(schema.text(trimmed,last.marks));break}
   }
  }
  if(node.type===schema.nodes.doc){
   // Markdown collapses blank lines between blocks. Only ignore empty
   // top-level paragraphs, preserving structural paragraphs in lists.
   const blocks=children.filter(n=>n.type!==schema.nodes.paragraph||n.content.size);
   return [node.copy(Fragment.fromArray(blocks.length?blocks:[schema.nodes.paragraph.create()]))];
  }
  return [node.copy(Fragment.fromArray(children))];
 }
 return normalize(doc)[0];
}

function normalizeHTML(s){return s.replace(/>\s*\n\s*</g,'><').trim()}
export function parseSafely(source){
 // Preserve extensions that the visual schema cannot represent.
 if(/(^|\n)\s*\[[ xX]\]\s|\[[ xX]\]\s|\[\^[^\]]+\]|\^\{|~\{|(^|\n)\s*\|?\s*:?-{3,}:?\s*\|/.test(source) ||
  gfm.parse(source,{}).some(function hasHTML(t){return t.type==='html_inline'||t.type==='html_block'||t.children?.some(hasHTML)}))
  return {reason:'This Markdown uses tables, tasks, footnotes, scripts or HTML. Continue in Markdown to preserve it.'};
 try{
  const doc=parser.parse(source);
  const output=serializer.serialize(doc);
  if(normalizeHTML(gfm.render(source))!==normalizeHTML(gfm.render(output)))
   return {reason:'This Markdown cannot be converted without changing its meaning. Continue in Markdown to preserve it.'};
  let unsafe=false;
  doc.descendants(n=>{
   if(n.type===schema.nodes.image&&!mediaID.test(n.attrs.src||''))unsafe=true;
   for(const m of n.marks)if(m.type===schema.marks.link&&!safeURL(m.attrs.href))unsafe=true;
  });
  if(unsafe)return {reason:'This Markdown contains an unsupported image or link. Continue in Markdown to preserve it.'};
  return {doc};
 }catch{return {reason:'This Markdown cannot be displayed safely. Continue in Markdown.'}}
}
function safeURL(url){return /^(https?:\/\/|mailto:|\/[^/]|#|media:[a-f0-9]{32}$)/i.test(url||'')&&!/[\s\u0000-\u001f\\]/.test(url)}
const uploadKey=new PluginKey('ezink-uploads');
function uploadPlugin(){return new Plugin({key:uploadKey,state:{
 init(){return DecorationSet.empty},
 apply(tr,set){
  set=set.map(tr.mapping,tr.doc);
  const action=tr.getMeta(uploadKey);
  if(action?.add){const el=document.createElement('span');el.className='upload-placeholder';el.textContent='Uploading…';el.dataset.upload=action.add;
   set=set.add(tr.doc,[Decoration.widget(tr.selection.from,el,{id:action.add,side:1})]);}
  if(action?.addNode){const {id,from,to}=action.addNode;set=set.add(tr.doc,[Decoration.node(from,to,{}, {id})]);}
  if(action?.remove)set=set.remove(set.find(null,null,s=>s.id===action.remove));
  return set;
 }},props:{decorations:s=>uploadKey.getState(s)}})}
function findMarkRange($pos,type){
 const start=$pos.parent.childAfter($pos.parentOffset), before=$pos.parent.childBefore($pos.parentOffset);
 let node=start.node, offset=start.offset, index=start.index;
 if(!node||!type.isInSet(node.marks)){node=before.node;offset=before.offset;index=before.index}
 if(!node)return null;
 const mark=type.isInSet(node.marks);if(!mark)return null;
 let from=$pos.start()+offset,to=from+node.nodeSize;
 for(let i=index-1;i>=0;i--){const n=$pos.parent.child(i);if(!mark.isInSet(n.marks))break;from-=n.nodeSize}
 for(let i=index+1;i<$pos.parent.childCount;i++){const n=$pos.parent.child(i);if(!mark.isInSet(n.marks))break;to+=n.nodeSize}
 return {from,to,mark};
}
export function createVisual(mount,source,notify,selectionChanged,changed,recovery){
 const parsed=parseSafely(source);if(!parsed.doc)return {error:parsed.reason};
 const initial=parsed.doc;
 let doc=initial;
 if(recovery){
  try{
   doc=schema.nodeFromJSON(recovery);
   doc.check();
   doc.descendants(n=>{
    if(n.type===schema.nodes.image&&!mediaID.test(n.attrs.src))throw Error();
    for(const m of n.marks)if(m.type===schema.marks.link&&!safeURL(m.attrs.href))throw Error();
   });
  }catch{return {error:'The visual copy could not be opened. Download it for recovery.'}}
 }
 let pending=false;
 function flush(){
  if(!pending)return;
  pending=false;
  try{
   const doc=view.state.doc;
   const output=doc.eq(initial)?source:serializer.serialize(doc);
   notify(output,comparable(parser.parse(output)).eq(comparable(doc)),true);
  }catch{notify(source,false,true)}
 }
 let view;
 const markCommand=name=>toggleMark(schema.marks[name]);
 const listItem=schema.nodes.list_item;
 const keys={
  'Mod-b':markCommand('strong'),'Mod-i':markCommand('em'),'Mod-Shift-x':markCommand('strike'),'Mod-`':markCommand('code'),
  'Mod-z':undo,'Shift-Mod-z':redo,'Mod-y':redo,
  'Enter':splitListItem(listItem),'Tab':sinkListItem(listItem),'Shift-Tab':liftListItem(listItem),
  'Shift-Enter':(s,d)=>{if(s.selection.$from.parent.type.spec.code)return false;if(d)d(s.tr.replaceSelectionWith(schema.nodes.hard_break.create()).scrollIntoView());return true},
  'Mod-Enter':exitCode
 };
 const rules=inputRules({rules:[
  wrappingInputRule(/^\s*>\s$/,schema.nodes.blockquote),
  wrappingInputRule(/^\s*([-+*])\s$/,schema.nodes.bullet_list,()=>({tight:true})),
  wrappingInputRule(/^(\d+)\.\s$/,schema.nodes.ordered_list,m=>({order:+m[1],tight:true})),
  textblockTypeInputRule(/^(#{1,6})\s$/,schema.nodes.heading,m=>({level:m[1].length})),
  textblockTypeInputRule(/^```([\w-]*)\s$/,schema.nodes.code_block,m=>({params:m[1]}))
 ]});
 view=new EditorView(mount,{state:EditorState.create({doc,plugins:[history(),uploadPlugin(),keymap(keys),keymap(baseKeymap),rules]}),
  attributes:{'aria-label':'Visual editor',role:'textbox','aria-multiline':'true'},
  dispatchTransaction(tr){
   const next=view.state.apply(tr);view.updateState(next);
   if(tr.docChanged){
    pending=true;
    changed();
    // Keep small documents immediately available to the form. Large ones
    // serialize once at the next checkpoint, preview or save.
    if(!view.composing && next.doc.content.size<16000)flush();
   }
   selectionChanged();
  },
  handlePaste(v,e){
   if(e.clipboardData?.files.length)return false;
   const plain=e.clipboardData?.getData('text/plain');if(plain==null)return false;
   e.preventDefault();
   const parts=plain.replace(/\r\n?/g,'\n').split(/\n[ \t]*\n+/);
   const marks=v.state.selection.$from.marks();
   const paragraphs=parts.map(part=>{
    const nodes=[];part.split('\n').forEach((line,i)=>{if(i)nodes.push(schema.nodes.hard_break.create());if(line)nodes.push(schema.text(line,marks))});
    return schema.nodes.paragraph.create(null,nodes);
   });
   const slice=new Slice(Fragment.fromArray(paragraphs),1,1);
   v.dispatch(v.state.tr.replaceSelection(slice).scrollIntoView());return true;
  }
 });
 function run(cmd){const ok=cmd(view.state,view.dispatch,view);view.focus();selectionChanged();return ok}
 function command(name,value){
  const n=schema.nodes,m=schema.marks;
  if(['strong','em','strike','code'].includes(name))return run(markCommand(name));
  if(name==='undo')return run(undo);if(name==='redo')return run(redo);
  if(name==='paragraph')return run(setBlockType(n.paragraph));
  if(name.startsWith('heading'))return run(setBlockType(n.heading,{level:Number(name.at(-1))}));
  if(name==='quote')return run(wrapIn(n.blockquote));
  if(name==='codeblock')return run(setBlockType(n.code_block));
  if(name==='bullet'||name==='ordered'){
   const type=name==='bullet'?n.bullet_list:n.ordered_list;
   const {$from}=view.state.selection;
   for(let d=$from.depth;d>0;d--)if($from.node(d).type===type)return run(liftListItem(n.list_item));
   return run(wrapInList(type,{tight:true}));
  }
  if(name==='rule'){view.dispatch(view.state.tr.replaceSelectionWith(n.horizontal_rule.create()).scrollIntoView());view.focus();return true}
  if(name==='link'){
   const {state:s}=view;let {from,to,empty,$from}=s.selection;
   const range=findMarkRange($from,m.link);if(empty&&range){from=range.from;to=range.to}
   let tr=s.tr.removeMark(from,to,m.link);
   if(value&&safeURL(value)){
    if(from===to){tr=tr.insertText(value,from).addMark(from,from+value.length,m.link.create({href:value}))}
    else tr=tr.addMark(from,to,m.link.create({href:value}));
   }
   view.dispatch(tr.scrollIntoView());view.focus();return true;
  }
 }
 function active(name){
  const s=view.state, type=schema.marks[name];
  if(type)return s.selection.empty?!!type.isInSet(s.storedMarks||s.selection.$from.marks()):s.doc.rangeHasMark(s.selection.from,s.selection.to,type);
  const {$from}=s.selection;
  for(let d=$from.depth;d>0;d--){
   const n=$from.node(d);
   if(name==='paragraph'&&n.type===schema.nodes.paragraph)return true;
   if(name.startsWith('heading')&&n.type===schema.nodes.heading&&n.attrs.level===Number(name.at(-1)))return true;
   if(name==='quote'&&n.type===schema.nodes.blockquote||name==='bullet'&&n.type===schema.nodes.bullet_list||name==='ordered'&&n.type===schema.nodes.ordered_list||name==='codeblock'&&n.type===schema.nodes.code_block)return true;
  }
  return false;
 }
 if(recovery)pending=true;
 return {flush,get:()=>view.state.doc.eq(initial)?source:serializer.serialize(view.state.doc),snapshot:()=>view.state.doc.toJSON(),focus:()=>view.focus(),destroy:()=>view.destroy(),command,active,
  undo:()=>undoDepth(view.state)>0,redo:()=>redoDepth(view.state)>0,
  link:()=>findMarkRange(view.state.selection.$from,schema.marks.link)?.mark.attrs.href||'',
  image:()=>{
   const s=view.state,sel=s.selection;const n=sel.node;
   return n?.type===schema.nodes.image?{src:n.attrs.src,alt:n.attrs.alt,from:sel.from,to:sel.to}:null;
  },
  replaceImage:(src,alt,range)=>{
   const s=view.state;let tr=s.tr;
   if(range)tr=tr.setSelection(TextSelection.create(tr.doc,range.from,range.to));
   if(src)tr=tr.replaceSelectionWith(schema.nodes.image.create({src,alt}));
   else tr=tr.deleteSelection();
   view.dispatch(tr.scrollIntoView());view.focus();
  },
  trackImage:(range)=>{
   const id=crypto.randomUUID(),s=view.state;
   view.dispatch(s.tr.setMeta(uploadKey,{addNode:{id,from:range.from,to:range.to}}));
   return {finish:(src,alt)=>{
    const deco=uploadKey.getState(view.state).find(null,null,s=>s.id===id)[0];
    if(!deco)return false;
    let tr=view.state.tr.setMeta(uploadKey,{remove:id});
    const node=view.state.doc.nodeAt(deco.from);
    if(src&&node?.type===schema.nodes.image)tr=tr.setNodeMarkup(deco.from,null,{...node.attrs,src,alt});
    view.dispatch(tr);return true;
   }};
  },
  anchor:(id,coords)=>{
   if(coords){const hit=view.posAtCoords(coords);if(hit)view.dispatch(view.state.tr.setSelection(TextSelection.near(view.state.doc.resolve(hit.pos))))}
   view.dispatch(view.state.tr.setMeta(uploadKey,{add:id}));
   return {finish:(src,alt)=>{
    const set=uploadKey.getState(view.state), deco=set.find(null,null,s=>s.id===id)[0];
    if(!deco)return;
    let tr=view.state.tr.setMeta(uploadKey,{remove:id});
    if(src)tr=tr.insert(deco.from,schema.nodes.image.create({src,alt}));
    view.dispatch(tr.scrollIntoView());
   }};
  }
 };
}

// Extract only actual Markdown image nodes. Code and text tokens are ignored.
export function imageIDs(source){
 const ids=[],seen=new Set();
 for(const block of gfm.parse(source,{})){
  if(block.type!=='inline')continue;
  for(const token of block.children||[]){
   if(token.type!=='image')continue;
   const id=mediaID.exec(token.attrGet('src')||'')?.[1];
   if(id&&!seen.has(id)){seen.add(id);ids.push(id)}
  }
 }
 return ids;
}

export function findImageAt(source,pos){
 const lines=source.split('\n'),starts=[0];
 for(let i=0;i<lines.length-1;i++)starts.push(starts[i]+lines[i].length+1);
 for(const block of gfm.parse(source,{})){
  if(block.type!=='inline'||!block.map)continue;
  const start=source.indexOf(block.content,starts[block.map[0]]);
  if(start<0||start>starts[block.map[0]]+lines[block.map[0]].length)continue;
  for(const token of block.children||[]){
   if(token.type!=='image'||!token.meta)continue;
   const from=start+token.meta.from,to=start+token.meta.to,src=token.attrGet('src')||'';
   if(pos>from&&pos<to&&mediaID.test(src))return {from,to,src,alt:(token.children||[]).map(t=>t.content).join('')};
  }
 }
 return null;
}

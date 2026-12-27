import {EditorState as CMState} from '@codemirror/state';
import {EditorView as CMView, keymap as cmKeymap, lineNumbers, drawSelection} from '@codemirror/view';
import {defaultKeymap, history as cmHistory, historyKeymap, indentWithTab} from '@codemirror/commands';
import {markdown} from '@codemirror/lang-markdown';

function escapeImageAlt(value){
 return value.replaceAll('\\','\\\\').replaceAll('[','\\[').replaceAll(']','\\]');
}

function createSource(mount,source,notify,selectionChanged,changed){
 let pending=false;
 function flush(){
  if(!pending)return;
  pending=false;
  notify(view.state.doc.toString(),true,true);
 }
 const anchors=new Set();
 const view=new CMView({state:CMState.create({doc:source,extensions:[lineNumbers(),drawSelection(),cmHistory(),markdown(),
  cmKeymap.of([...defaultKeymap,...historyKeymap,indentWithTab]),CMView.lineWrapping,
  CMView.contentAttributes.of({'aria-label':'Markdown editor'}),
  CMView.updateListener.of(u=>{
   if(u.docChanged){
    for(const a of anchors){
     if(a.to!==undefined){
      u.changes.iterChangedRanges((from,to)=>{if(from<a.to&&to>a.pos)a.invalid=true});
      a.to=u.changes.mapPos(a.to,-1);
     }
     a.pos=u.changes.mapPos(a.pos,1);
    }
    pending=true;
    changed();
    if(!u.view.composing && u.state.doc.length<16000)flush();
   }
  })]}),parent:mount});
 return {flush,get:()=>view.state.doc.toString(),focus:()=>view.focus(),destroy:()=>view.destroy(),
  image:()=>window.EZInkEditors?.findImageAt(view.state.doc.toString(),view.state.selection.main.from)||null,
  replaceImage:(src,alt,range)=>{
   if(!range)return false;
   const text=src?'!['+escapeImageAlt(alt)+']('+src+')':'';
   view.dispatch({changes:{from:range.from,to:range.to,insert:text},selection:{anchor:range.from+text.length}});
   view.focus();return true;
  },
  trackImage:range=>{
   const a={pos:range.from,to:range.to,invalid:false};anchors.add(a);
   return {finish:(src,alt)=>{
    anchors.delete(a);if(a.invalid)return false;
    if(!src)return true;
    const text='!['+escapeImageAlt(alt)+']('+src+')';
    view.dispatch({changes:{from:a.pos,to:a.to,insert:text}});return true;
   }};
  },
  anchor:(_id,coords)=>{
   const hit=coords?view.posAtCoords({x:coords.left,y:coords.top}):null;
   const a={pos:hit??view.state.selection.main.from};anchors.add(a);
   return {finish:(src,alt)=>{
    anchors.delete(a);if(!src)return;
    const text='!['+escapeImageAlt(alt)+']('+src+')';
    view.dispatch({changes:{from:a.pos,insert:text},selection:{anchor:a.pos+text.length}});
   }};
  }};
}
window.EZInkSource={createSource};

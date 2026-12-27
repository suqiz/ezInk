import {readFile,writeFile,readdir} from 'node:fs/promises';
import path from 'node:path';
const metas=await Promise.all(['editor-meta.json','source-meta.json'].map(async file=>JSON.parse(await readFile(file,'utf8'))));
const meta={inputs:Object.assign({},...metas.map(m=>m.inputs))};
const packages=new Map();
for (const input of Object.keys(meta.inputs)) {
 if (!input.includes('node_modules/')) continue;
 let dir=path.dirname(path.resolve(input));
 while (dir.includes('node_modules/')) {
  try {
   const pkg=JSON.parse(await readFile(path.join(dir,'package.json'),'utf8'));
   if (pkg.name&&pkg.version) {packages.set(pkg.name+'@'+pkg.version,dir);break;}
  } catch {}
  dir=path.dirname(dir);
 }
}
let out='ezInk editor bundle licenses\n';
for (const [name,dir] of [...packages].sort(([a],[b])=>a.localeCompare(b))) {
 const files=(await readdir(dir)).filter(f=>/^(license|licence|copying|notice)([.\-]|$)/i.test(f));
 if (!files.length) throw Error('Missing license for '+name);
 out+='\n=== '+name+' ===\n';
 for (const f of files) out+=await readFile(path.join(dir,f),'utf8')+'\n';
}
await writeFile('../docs/licenses/frontend.txt',out);

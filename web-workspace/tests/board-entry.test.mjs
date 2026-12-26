import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';

const html=readFileSync(new URL('../../internal/api/static/index.html',import.meta.url),'utf8');
function decideEntry() {
 const calls=[],badge={textContent:''},entry={disabled:false},location={origin:'https://argus.test',assign:url=>calls.push(String(url))};
 const blocked={hidden:true,textContent:'',title:'',label:null,setAttribute(_,value){this.label=value;},removeAttribute(){this.label=null;}};
 const context={URL,URLSearchParams,location,document:{hidden:false,getElementById:id=>id==='decide-count'?badge:id==='decide-blocking'?blocked:entry},showToast:text=>calls.push(text),api:async(path,opts)=>{calls.push({path,opts});return {ok:true,json:async()=>({url:'/decide#ticket=ticket',total:3})};}};
 context.saveLastView=()=>calls.push('save view');
 const script=html.match(/\/\* Decide entry \*\/([\s\S]*?)\/\* End Decide entry \*\//)?.[1];assert.ok(script);
 vm.runInNewContext(script,context);
 return {calls,badge,blocked,entry,context};
}

test('phone Decide launch uses authenticated API headers and current same-origin context',async()=>{
 const {calls,badge,entry,context}=decideEntry();
 await context.refreshDecideCounts();assert.equal(badge.textContent,'3');
 await context.openDecide();assert.equal(calls.at(-1),'https://argus.test/decide#ticket=ticket');
 assert.equal(calls[1].path,'/api/hera/board/decision-link');assert.equal(calls[1].opts.method,'POST');
 context.api=async()=>({ok:false});await context.refreshDecideCounts();assert.equal(badge.textContent,'?');
 await context.openDecide();assert.match(calls.at(-1),/retry/i);assert.equal(entry.disabled,false);
 context.api=async()=>({ok:true,json:async()=>({url:'https://evil.test/decide#ticket=x'})});await context.openDecide();assert.match(calls.at(-1),/retry/i);
});

test('the Decide button names blockers only while there are some',async()=>{
 const {badge,blocked,context}=decideEntry();
 const counts=body=>{context.api=async()=>({ok:true,json:async()=>body});return context.refreshDecideCounts();};
 await counts({total:3,blocking:2});
 assert.deepEqual([badge.textContent,blocked.hidden,blocked.textContent,blocked.label],['3',false,'⚠︎ 2','2 blocking']);
 await counts({total:3});assert.deepEqual([blocked.hidden,blocked.textContent,blocked.label],[true,'',null]);
 await counts({total:3,blocking:1});context.api=async()=>({ok:false});await context.refreshDecideCounts();
 assert.equal(blocked.hidden,true);
});

test('Decide saves the Argus view before opening the Takk fragment URL',async()=>{
 const {calls,context}=decideEntry();
 context.api=async()=>({ok:true,json:async()=>({url:'/decide#ticket=takk-ticket&board=4'})});
 await context.openDecide();
 assert.deepEqual(calls,['save view','https://argus.test/decide#ticket=takk-ticket&board=4']);
});

for (const [code,error] of [['board_unavailable','Board unavailable'],['no_boards','No visible boards']]) {
 test('Decide shows the server message for '+code,async()=>{
  const {calls,entry,context}=decideEntry();
  context.api=async()=>({ok:false,json:async()=>({code,error})});
  await context.openDecide();
  assert.deepEqual(calls,[error]);
  assert.equal(entry.disabled,false);
 });
}

test('the service worker bypasses Decide and uses the new shell cache',async()=>{
 const source=readFileSync(new URL('../../internal/api/static/sw.js',import.meta.url),'utf8');
 const handlers=new Map(),origin='https://argus.test';
 const cached={};
 let opened,assets;
 const caches={
  open:async name=>{opened=name;return {addAll:async paths=>{assets=paths;}};},
  match:async()=>cached,
 };
 const self={location:{origin},addEventListener:(name,handler)=>handlers.set(name,handler),skipWaiting:()=>{}};
 vm.runInNewContext(source,{self,caches,URL,fetch:async()=>({ok:false})});
 let installed;
 handlers.get('install')({waitUntil:promise=>{installed=promise;}});
 await installed;
 assert.ok(Number(opened.match(/^argus-shell-v(\d+)$/)?.[1])>=136);
 assert.ok(assets.includes('/'));
 assert.equal(assets.some(path=>path.startsWith('/decide')),false);
 const fetchResponse=path=>{
  let response;
  handlers.get('fetch')({request:{method:'GET',url:origin+path},respondWith:promise=>{response=promise;}});
  return response;
 };
 for (const path of ['/decide?board=1','/decide/','/decide/app.js','/decide/style.css','/api/v1/boards']) {
  assert.equal(fetchResponse(path),undefined,path);
 }
 assert.equal(await fetchResponse('/'),cached);
});

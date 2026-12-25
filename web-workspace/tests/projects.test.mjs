// Tree rules of the web Projects tab; they mirror internal/tui/hera/rail.go.
import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import vm from 'node:vm';

const source=readFileSync(new URL('../../internal/api/static/vendor/projects.js',import.meta.url),'utf8');
const context={esc:String,escAttr:String,window:{matchMedia:()=>({matches:false})},URL};
vm.runInNewContext(source+'\nglobalThis.t={pjRows,pjTargets,pjGlyph,pjContext,pjFramable,pjRowHTML,spin:n=>{pj.spin=n;}};',context);
const {pjRows,pjTargets,pjGlyph,pjContext,pjFramable,pjRowHTML}=context.t;

let next=1;
const role=(name,extra={})=>({role_id:next++,name,kind:'worker',live:true,task_id:'t'+next,...extra});
const orch=(id,name,roles,extra={})=>({id,name,kanban_status:'active',agent_count:roles.length,roles:[role('coord',{kind:'coordinator',orch_id:id}),...roles],...extra});
const view=(extra={})=>({query:'',group:'active',free:true,arch:false,open:new Set(),hidden:new Set(),...extra});
const shape=rows=>JSON.parse(JSON.stringify(Array.from(rows).map(r=>r.type==='orch'?'  '.repeat(r.depth)+r.orch.name:r.type==='role'?'  '.repeat(r.depth)+r.role.name:r.type==='section'?'['+r.label+']':r.type==='fold'?'fold('+r.count+')':'(empty)')));

function roster(){
  next=1;
  const sub=role('analytics');
  const alpha=orch(1,'alpha',[role('quiet'),role('blocked',{shows_needs_input:true}),sub,role('gone',{archived:true})]);
  const child=orch(2,'analytics-team',[role('backfill',{shows_needs_input:true}),role('dash')],{bridge_parent_orch_id:1,bridge_parent_role_id:sub.role_id});
  const later=orch(3,'later',[role('pinned-one',{pinned:true})],{kanban_status:'backlog'});
  const old=orch(4,'old',[],{archived:true});
  return {orchestrators:[alpha,child,later,old],freelance:[role('solo',{kind:'freelance'})]};
}

test('collapsed coordinators reveal only the chain down to waiting agents',()=>{
  assert.deepEqual(shape(pjRows(roster(),view())),[
    '[Pinned]','pinned-one',
    '[active (1)]','alpha','  blocked','  analytics','    backfill',
    '[backlog (1)]',
    '[Freelance (1)]','solo',
    '[Archive (1)]',
  ]);
});

test('expanding shows agents, the hidden fold, and keeps nested teams folded',()=>{
  const rows=pjRows(roster(),view({open:new Set([1])}));
  assert.deepEqual(shape(rows).slice(2,9),['[active (1)]','alpha','  quiet','  blocked','  analytics','    backfill','fold(1)']);
});

test('one status group is open at a time',()=>{
  const rows=shape(pjRows(roster(),view({group:'backlog'})));
  assert.ok(rows.includes('later'));
  assert.ok(!rows.includes('alpha'));
});

test('a closed group reports how many are waiting inside it',()=>{
  const section=pjRows(roster(),view({group:'backlog'})).find(r=>r.key==='g:active');
  assert.equal(section.waiting,2);
});

test('filtering expands folds and keeps ancestors of a match',()=>{
  assert.deepEqual(shape(pjRows(roster(),view({query:'dash',group:null}))),['[active (1)]','alpha','  analytics','    dash']);
  assert.deepEqual(shape(pjRows(roster(),view({query:'nothing'}))),[]);
});

test('a coordinator-spawned sub-team nests as its own project row',()=>{
  next=1;
  const top=orch(1,'top',[]);
  const spawned=orch(2,'spawned',[],{bridge_parent_orch_id:1,bridge_parent_role_id:top.roles[0].role_id});
  const rows=pjRows({orchestrators:[top,spawned]},view({open:new Set([1])}));
  assert.deepEqual(shape(rows),['[active (1)]','top','  spawned']);
});

test('jump targets walk the tree and name the folds to open',()=>{
  const targets=pjTargets(roster());
  assert.equal(JSON.stringify(Array.from(targets,t=>Array.from(t.open))),JSON.stringify([[1],[1,2]]));
  assert.equal(targets.map(t=>t.root.name).join(),"alpha,alpha");
});

test('glyph precedence matches the TUI',()=>{
  const g=r=>pjGlyph(r).cls;
  assert.equal(g({shows_needs_input:true,active:true}),'needs');
  assert.equal(g({active:true,ready_to_close:true}),'run');
  assert.equal(g({kind:'worker',task_status:'complete',ready_to_close:true}),'accepted');
  assert.equal(g({kind:'coordinator',task_status:'complete',live:true}),'idle');
  assert.equal(g({ready_to_close:true,status:'done'}),'ready');
  assert.equal(g({status:'failed'}),'fail');
  assert.equal(g({status:'done'}),'done');
  assert.equal(g({planned:true}),'off');
  assert.equal(pjGlyph({shows_needs_input:true},true).cls,'off');
});

test('context dot thresholds, never on coordinators',()=>{
  const at=percent=>pjContext({kind:'worker',live:true,context:{percent}})?.cls;
  assert.deepEqual([39,40,65,90].map(at),[undefined,'warm','hot','critical']);
  assert.equal(pjContext({kind:'coordinator',live:true,context:{percent:99}}),null);
});

test('the board pane frames only when the headers allow it',()=>{
  const h=o=>({get:k=>o[k]??null});
  assert.equal(pjFramable(h({'Content-Security-Policy':"default-src 'self'; frame-ancestors 'none'"})),false);
  assert.equal(pjFramable(h({'X-Frame-Options':'DENY'})),false);
  assert.equal(pjFramable(h({'Content-Security-Policy':"frame-ancestors 'self'"})),true);
  assert.equal(pjFramable(h({})),true);
});

test('board attention shows on the project row',()=>{
  next=1;
  const o=orch(1,'p',[]);
  const html=extra=>pjRowHTML({type:'orch',key:'o:1',orch:o,role:{...o.roles[0],...extra},depth:0});
  assert.match(html({board_level:'critical',board_unread:3}),/pj-env critical[^>]*>✉ 3/);
  assert.match(html({board_unavailable:true}),/Board unavailable/);
  assert.doesNotMatch(html({board_unread:0}),/pj-env|pj-blk/);
});

test('a blocker marks the team even when everything is read',()=>{
  next=1;
  const o=orch(1,'p',[]);
  const html=extra=>pjRowHTML({type:'orch',key:'o:1',orch:o,role:{...o.roles[0],...extra},depth:0});
  const read=html({board_unread:0,board_blockers:2});
  assert.match(read,/class="pj-blk" role="img" aria-label="2 blocking"[^>]*>⚠︎ 2</);
  assert.doesNotMatch(read,/pj-env/);
  const both=html({board_level:'critical',board_unread:3,board_blockers:1});
  assert.match(both,/✉ 3/);
  assert.match(both,/aria-label="1 blocking"/);
});

test('a nested team\'s blocker shows on its bridging row',()=>{
  next=1;
  const sub=role('sub');
  const child=orch(2,'sub-team',[],{bridge_parent_orch_id:1,bridge_parent_role_id:sub.role_id});
  child.roles[0].board_blockers=1;
  assert.match(pjRowHTML({type:'role',key:'r:1',role:sub,child,depth:1}),/aria-label="1 blocking"/);
});

test('a promoted sub-coordinator waits once, on its bridging row',()=>{
  next=1;
  const sub=role('sub',{shows_needs_input:true,task_id:'shared'});
  const top=orch(1,'top',[sub]);
  const child=orch(2,'sub-team',[],{bridge_parent_orch_id:1,bridge_parent_role_id:sub.role_id});
  Object.assign(child.roles[0],{shows_needs_input:true,task_id:'shared'});
  const data={orchestrators:[top,child]};
  assert.equal(JSON.stringify(Array.from(pjTargets(data),t=>t.key)),JSON.stringify(['r:'+sub.role_id]));
  assert.equal(pjRows(data,view({group:null})).filter(r=>r.type==='role').length,1);
});

test('a detached role is grey but keeps its glyph',()=>{
  const g=pjGlyph({live:true,session_running:false,shows_needs_input:true});
  assert.equal(g.cls+g.ch,'off?');
  assert.equal(pjGlyph({live:true,session_running:false,task_status:'complete',kind:'worker'}).cls,'accepted');
  assert.equal(pjGlyph({live:true,session_running:true}).cls,'idle');
});

test('some status group is always open',()=>{
  for(const group of [null,'done']){
    const rows=pjRows(roster(),view({group}));
    assert.deepEqual(Array.from(rows).filter(r=>String(r.key).startsWith('g:')&&r.open).map(r=>r.key),['g:active']);
  }
});

test('working markup does not change between spinner frames',()=>{
  const row={type:'role',key:'r:1',role:{role_id:1,name:'w',kind:'worker',active:true},child:null,depth:0};
  const first=pjRowHTML(row);
  context.t.spin(3);
  assert.equal(pjRowHTML(row),first);
});

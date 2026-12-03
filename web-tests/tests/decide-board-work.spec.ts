import {expect,Page} from '@playwright/test';
import { test } from './decide-stream-fixture';
import {readFileSync} from 'node:fs';
import {resolve} from 'node:path';

const shell=readFileSync(resolve(__dirname,'../../internal/api/static/decide.html'),'utf8');
const command='echo  "keep **literal**"\nOpen the Settings panel';

interface WorkItem {
 id:number;
 role_id:number;
 kind:'action'|'todo';
 subject:string;
 body:string;
 updated_at:string;
 blocking?:boolean;
 command?:string;
 trigger?:string;
 trigger_pending?:boolean;
 started_at?:string;
}

async function setupWork(page:Page,ownerKind:'coordinator'|'task'='coordinator'){
 const owner=ownerKind==='task'?{owner_kind:ownerKind,task_name:'Solo rollout'}:{orchestrator:'Test',coordinator:'coord'};
 const items:WorkItem[]=[
  {id:11,role_id:1,kind:'action',blocking:true,command,subject:'Unlock the host',body:'Human-only step',updated_at:'2026-11-20T00:00:00Z'},
  {id:12,role_id:1,kind:'todo',trigger:'after release',trigger_pending:true,subject:'Team follow-up',body:'Aaron does nothing now',updated_at:'2026-11-20T00:00:00Z'}
 ];
 const sends:any[]=[];let uncertain=false,fail=false,closeOnComment=false;
 await page.addInitScript(()=>{Object.defineProperty(navigator,'clipboard',{value:{writeText:async(value:string)=>{(globalThis as any).copiedStep=value;}}});window.close=()=>{};});
 await page.route('**/*',async route=>{
  const path=new URL(route.request().url()).pathname;
  if(path==='/decide')return route.fulfill({contentType:'text/html',body:shell});
  if(path.endsWith('decision-session'))return route.fulfill({json:{session:'test-session',initial_role_id:1}});
  if(path.endsWith('decision-navigation'))return route.fulfill({json:{roles:[{role_id:1,...owner,decisions:0,fyis:0,actions:items.filter(i=>i.kind==='action').length,todos:items.filter(i=>i.kind==='todo').length}]}});
  if(path.endsWith('decide-items'))return route.fulfill({json:{...owner,items}});
  if(path.endsWith('/fyi-actions')){
   const actions=route.request().postDataJSON().actions;sends.push(...actions);
   if(fail){uncertain=true;return route.abort();}
   return route.fulfill({json:{results:actions.map((a:any)=>{
    const at=items.findIndex(i=>i.id===a.item_id),item=items[at];
    const result={item_id:a.item_id,action_id:a.action_id};
    if(a.action==='comment'&&!closeOnComment)return {...result,outcome:'commented',item};
    if(a.action==='start'){
     item.started_at=item.updated_at='2026-11-21T00:00:00Z';
     return {...result,outcome:'started',item};
    }
    if(at>=0)items.splice(at,1);
    if(a.action==='comment')return {...result,outcome:'invalid',item:{...item,resolved:true}};
    return {...result,outcome:'resolved'};
   })}});
  }
  return route.fulfill({status:404});
 });
 await page.goto('http://localhost/decide?role=1&focus=11#t=launch');
 await expect(page.locator('#decision-11')).toBeVisible();
 return {sends,setFailure:(value:boolean)=>{fail=value;},uncertain:()=>uncertain,closeOnComment:()=>{closeOnComment=true;}};
}

test('action and todo notes queue feedback without reducing open counts',async({page})=>{
 const {sends}=await setupWork(page);
 await page.locator('#note-11').fill('   ');
 await expect(page.locator('#submit')).toBeDisabled();
 await page.locator('#note-11').fill('Draft a note for #ai-helpdesk');
 await expect(page.locator('#submit')).toBeEnabled();
 await page.locator('#note-11').fill('');
 await expect(page.locator('#submit')).toBeDisabled();
 await page.locator('#note-11').fill('Draft a note for #ai-helpdesk');
 await expect(page.getByRole('tab',{name:'Actions, 1 open',exact:true})).toBeVisible();
 await page.getByRole('tab',{name:'Todos, 1 open',exact:true}).click();
 await page.locator('#note-12').fill('Check release timing');
 await expect(page.locator('#tally')).toHaveText('2 queued · 1 board');
 await page.locator('#review').click();
 await expect(page.locator('.receipt')).toHaveCount(2);
 await expect(page.locator('.receipt').first()).toContainText('Comment');
 await page.locator('#copy').click();
 const copied=await page.evaluate(()=>(globalThis as any).copiedStep);
 expect(copied).toContain('#11 Unlock the host\ncomment\nDraft a note for #ai-helpdesk');
 expect(copied).toContain('#12 Team follow-up\ncomment\nCheck release timing');
 await page.locator('#submit').click();
 await expect(page.locator('.submit-note')).toContainText('Your responses have been sent.');
 await expect(page.getByRole('tab',{name:'Actions, 1 open',exact:true})).toBeVisible();
 await expect(page.getByRole('tab',{name:'Todos, 1 open',exact:true})).toBeVisible();
 await expect(page.locator('#tally')).toHaveText('0 queued · 0 boards');
 expect(sends.map(a=>[a.item_id,a.action,a.note])).toEqual([
  [11,'comment','Draft a note for #ai-helpdesk'],[12,'comment','Check release timing']
 ]);
 expect(sends.every(a=>a.action_id&&a.expected_updated_at&&!a.annotations)).toBe(true);
});

test('a task board labels work feedback and resolution tips for the task agent',async({page})=>{
 const {sends}=await setupWork(page,'task');
 const card=page.locator('#decision-11');
 await expect(page.getByRole('heading',{name:'Solo rollout',exact:true})).toBeVisible();
 await expect(card.getByRole('button',{name:'Done',exact:true})).toHaveAttribute('data-tip','Mark done. The task agent is notified.');
 await expect(card).toContainText('Submit a note to send feedback to the task agent and keep this open.');
 await card.getByRole('textbox',{name:'Note (optional)'}).fill('Please check the rollout');
 await page.locator('#submit').click();
 await expect(page.locator('.submit-note')).toContainText('Your responses have been sent.');
 await expect(page.getByRole('tab',{name:'Actions, 1 open',exact:true})).toBeVisible();
 expect(sends).toMatchObject([{item_id:11,action:'comment',note:'Please check the rollout'}]);
});

test('a note rejected after closure stays copyable after reload',async({page})=>{
 const {sends,closeOnComment}=await setupWork(page);
 await page.locator('#note-11').fill('Keep this instruction');
 closeOnComment();
 await page.locator('#submit').click();
 await expect(page.locator('.submit-note')).toContainText('0 sent · 1 needs another look');
 await page.reload();
 await expect(page.locator('#submit')).toBeDisabled();
 await page.getByText('1 unsent note, its item is closed',{exact:true}).click();
 await page.getByRole('button',{name:'Copy unsent note',exact:true}).click();
 expect(await page.evaluate(()=>(globalThis as any).copiedStep)).toContain('Keep this instruction');
 expect(sends).toHaveLength(1);
});

test('Start it carries the note and a started todo still accepts feedback',async({page})=>{
 const {sends}=await setupWork(page);
 await page.getByRole('tab',{name:'Todos, 1 open',exact:true}).click();
 await page.locator('#note-12').fill('Please start today');
 await page.getByRole('button',{name:'Start it',exact:true}).click();
 await page.locator('#submit').click();
 await expect(page.locator('#decision-12 .state')).toHaveText('Started');
 await expect(page.getByRole('button',{name:'Done',exact:true})).toHaveCount(0);
 await page.locator('#note-12').fill('Check the first result with me');
 await page.locator('#submit-close').click();
 await expect(page.locator('h1')).toHaveText('Actions sent — you can close this tab');
 await expect(page.locator('.confirmation')).toContainText('1 comments');
 await expect(page.locator('.confirmation')).toContainText('0 completions · 1 started');
 expect(sends.map(a=>[a.action,a.note])).toEqual([
  ['start','Please start today'],['comment','Check the first result with me']
 ]);
});

test('action exact copy and todo dropped share the response queue on desktop and phone',async({page})=>{
 const {sends}=await setupWork(page);
 await expect(page.getByRole('tab',{name:'Actions, 1 open',exact:true})).toHaveAttribute('aria-selected','true');
 await expect(page.locator('#decision-11')).toContainText('Blocking');
 await expect(page.locator('#decision-11 pre')).toHaveText(command);
 await expect(page.locator('#decision-11 .annotation-trigger')).toHaveCount(0);
 await page.getByRole('button',{name:'Copy step for Action #11',exact:true}).click();
 expect(await page.evaluate(()=>(globalThis as any).copiedStep)).toBe(command);
 await page.locator('#note-11').fill('Host unlocked');
 await page.getByRole('button',{name:'Done',exact:true}).click();
 await page.getByRole('tab',{name:'Todos, 1 open',exact:true}).click();
 await expect(page.locator('#decision-12')).toContainText('Waiting for: after release');
 await page.locator('#note-12').fill('No longer needed');
 await page.getByRole('button',{name:'Dropped',exact:true}).click();
 await page.locator('#review').click();
 await expect(page.locator('#main')).toContainText('Done');
 await expect(page.locator('#main')).toContainText('Dropped');
 await page.locator('#submit-close').click();
 await expect(page.locator('h1')).toHaveText('Actions sent — you can close this tab');
 expect(sends.map(a=>({action:a.action,note:a.note}))).toEqual([{action:'done',note:'Host unlocked'},{action:'dropped',note:'No longer needed'}]);
 expect(sends.every(a=>a.action_id&&a.expected_updated_at&&!a.annotations)).toBe(true);
 expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
});

test('uncertain action completion stays frozen over reload and replays identical payload',async({page})=>{
 const state=await setupWork(page);state.setFailure(true);
 await page.getByRole('button',{name:'Done',exact:true}).click();
 await page.locator('#submit').click();
 await expect(page.locator('.submit-note')).toContainText('0 sent · 1 needs another look');
 expect(state.uncertain()).toBe(true);
 await page.reload();
 await expect(page.locator('#note-11')).toBeDisabled();
 await expect(page.getByRole('button',{name:'Done',exact:true})).toBeDisabled();
 state.setFailure(false);await page.locator('#submit-close').click();
 await expect(page.locator('h1')).toHaveText('Actions sent — you can close this tab');
 expect(state.sends).toHaveLength(2);expect(state.sends[1]).toEqual(state.sends[0]);
});

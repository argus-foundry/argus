import {expect,Page} from '@playwright/test';
import {resolve} from 'node:path';
import { test, serveDecideShell } from './decide-stream-fixture';

const command='echo  "keep **literal**"\nOpen the Settings panel';

interface WorkItem {
 id:number;
 role_id:number;
 kind:'action'|'fyi'|'todo';
 subject:string;
 body:string;
 updated_at:string;
 blocking?:boolean;
 command?:string;
 trigger?:string;
 trigger_pending?:boolean;
 started_at?:string;
}

async function setupWork(page:Page,ownerKind:'coordinator'|'task'='coordinator',extraItems:WorkItem[]=[]){
 const owner=ownerKind==='task'?{owner_kind:ownerKind,task_name:'Solo rollout'}:{orchestrator:'Test',coordinator:'coord'};
 const items:WorkItem[]=[
  {id:11,role_id:1,kind:'action',blocking:true,command,subject:'Unlock the host',body:'Human-only step',updated_at:'2026-11-20T00:00:00Z'},
  {id:12,role_id:1,kind:'todo',trigger:'after release',trigger_pending:true,subject:'Team follow-up',body:'Aaron does nothing now',updated_at:'2026-11-20T00:00:00Z'},
  ...extraItems,
 ];
 const sends:any[]=[];let uncertain=false,fail=false,closeOnComment=false;
 await page.addInitScript(()=>{Object.defineProperty(navigator,'clipboard',{value:{writeText:async(value:string)=>{(globalThis as any).copiedStep=value;}}});window.close=()=>{};});
 await page.route('**/*',async route=>{
  const path=new URL(route.request().url()).pathname;
  if(path==='/decide')return serveDecideShell(route);
  if(path.endsWith('decision-session'))return route.fulfill({json:{session:'test-session',initial_role_id:1}});
  if(path.endsWith('decision-navigation'))return route.fulfill({json:{roles:[{role_id:1,...owner,decisions:0,fyis:items.filter(i=>i.kind==='fyi').length,actions:items.filter(i=>i.kind==='action').length,todos:items.filter(i=>i.kind==='todo').length}]}});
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

test.describe('phone completion hand-off',()=>{
 test.use({viewport:{width:390,height:844}});
 test.skip(({isMobile,hasTouch})=>!isMobile||!hasTouch);

 const item=(id:number,kind:WorkItem['kind'],subject:string):WorkItem=>({
  id,role_id:1,kind,subject,body:'Confirm this step before moving on.',updated_at:'2026-11-20T00:00:00Z',
 });

 for(const {kind,tab,label,firstID,response} of [
  {kind:'action',tab:'Actions',label:'Action',firstID:11,response:'Done'},
  {kind:'fyi',tab:'FYIs',label:'FYI',firstID:13,response:'Dismiss'},
  {kind:'todo',tab:'Todos',label:'Todo',firstID:12,response:'Done'},
 ] as const){
  test(`tapping ${response} in ${tab} animates its receipt and advances`,async({page})=>{
   const extra=[item(14,kind,'Verify the release')];
   if(kind==='fyi')extra.unshift(item(13,kind,'Release update'));
   await setupWork(page,'coordinator',extra);
   await page.getByRole('tab',{name:`${tab}, 2 open`,exact:true}).tap();
   const progress=page.locator('#decide-position');
   const first=page.locator(`#decision-${firstID}`),next=page.locator('#decision-14');
   const done=first.getByRole('button',{name:response,exact:true});
   await expect(progress).toHaveText(`${label} 1 of 2`);
   await expect(next).toHaveClass(/waiting/);
   await done.tap();
   await expect(first.locator('.answer-ripple')).toBeAttached();
   const receipt=first.locator('.fold-check');
   await expect(receipt).toBeVisible();
   expect(await first.evaluate(card=>card.getAnimations().some(animation=>
    (animation.effect as KeyframeEffect).getKeyframes().some(frame=>'height' in frame),
   ))).toBe(true);
   if(process.env.DECIDE_SCREENSHOTS){
    await page.screenshot({path:resolve(process.env.DECIDE_SCREENSHOTS,`${kind}-mid-transition.png`)});
   }
   await expect(next).toBeFocused();
   await expect(next.locator('.next-tag')).toHaveText(`Next ${kind==='fyi'?'FYI':kind} · 2 of 2`);
   await expect(progress).toHaveText(`${label} 2 of 2`);
   await expect(first.locator('.fold-answer')).toHaveText(response);
   await expect(page.locator('body:not([data-answering])')).toBeAttached();
   if(process.env.DECIDE_SCREENSHOTS){
    await page.screenshot({path:resolve(process.env.DECIDE_SCREENSHOTS,`${kind}-handoff.png`)});
   }
   await first.getByRole('button',{name:'Undo',exact:true}).tap();
   await expect(done).toBeVisible();
   await expect(page.getByRole('tab',{name:`${tab}, 2 open`,exact:true})).toBeVisible();
  });
 }

 test('reduced motion fades an action receipt and the incoming card',async({page})=>{
  await page.emulateMedia({reducedMotion:'reduce'});
  await setupWork(page,'coordinator',[item(14,'action','Verify the release')]);
  const first=page.locator('#decision-11'),next=page.locator('#decision-14');
  await first.getByRole('button',{name:'Done',exact:true}).tap();
  await expect(next).toBeFocused();
  await expect(next.locator('.next-tag')).toHaveText('Next action · 2 of 2');
  await expect(first.locator('.fold-check')).toBeVisible();
  await expect(page.locator('#decide-position')).toHaveText('Action 2 of 2');
  expect(await next.evaluate(card=>card.getAnimations().map(animation=>
   (animation.effect as KeyframeEffect).getKeyframes().map(frame=>frame.opacity),
  ))).toContainEqual(['0.5','1']);
 });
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
 await expect(page.locator('#submit')).toBeEnabled();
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

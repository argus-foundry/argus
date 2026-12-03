import assert from 'node:assert/strict';
import {readFileSync} from 'node:fs';
import {test} from 'node:test';
import vm from 'node:vm';

const source=readFileSync(new URL('../../../internal/api/static/vendor/local-paths.js',import.meta.url),'utf8');

class Node {
  constructor(tag,text=''){this.tag=tag;this.text=text;this.children=[];this.attrs={};}
  append(...nodes){this.children.push(...nodes);}
  setAttribute(name,value){this.attrs[name]=value;}
  addEventListener(name,listener){this[name]=listener;}
  set textContent(text){this.text=text;this.children=[];}
  get textContent(){return this.text+this.children.map(child=>child.textContent).join('');}
  focus(){this.focused=true;}
  select(){this.selected=true;}
  showModal(){this.open=true;}
}
const descendants=node=>[node,...node.children.flatMap(descendants)];

function fixture({clipboard=true,protocol='http:'}={}){
  const copies=[];
  const doc={createElement:tag=>new Node(tag),createTextNode:text=>new Node('#text',text),body:new Node('body'),location:{protocol},
    defaultView:{navigator:{clipboard:clipboard?{writeText:async text=>{copies.push(text);}}:undefined},setTimeout:()=>1,clearTimeout(){}}};
  const env={};
  vm.runInNewContext(source,env);
  const append=text=>{
    const parent=new Node('p');
    env.ArgusLocalPaths.append(parent,text,doc);
    return parent;
  };
  return {append,doc,copies};
}

test('absolute references retain punctuation and encode spaces, Unicode, percent, fragment and query characters',()=>{
  const {append}=fixture();
  const text='See (/Users/aaron/.sketch/qa/). Also "/Volumes/QA shots/é #?%.png", then ~/Screenshots/a.png.';
  const rendered=append(text);
  assert.equal(rendered.textContent,text);
  const links=descendants(rendered).filter(n=>n.tag==='a');
  assert.deepEqual(links.map(n=>n.href),[
    'file:///Users/aaron/.sketch/qa/','file:///Users/aaron/.sketch/qa/',
    'file:///Volumes/QA%20shots/%C3%A9%20%23%3F%25.png','file:///Volumes/QA%20shots/%C3%A9%20%23%3F%25.png',
  ]);
  assert.equal(descendants(rendered).filter(n=>n.tag==='button').length,3);
});

test('paths inside code, URLs and network references stay plain',()=>{
  const {append}=fixture();
  const text='https://example.org/Users/test/one file:///tmp/two //server/share \x60/tmp/code\x60 javascript:/tmp/no';
  const rendered=append(text);
  assert.equal(rendered.textContent,text);
  assert.equal(descendants(rendered).filter(n=>n.tag==='a'||n.tag==='button').length,0);
});

test('web activation copies the URL while Copy path copies the written path',async()=>{
  const {append,doc,copies}=fixture();
  const rendered=append('"/tmp/QA #1.png" and ~/Shots/image.png');
  const nodes=descendants(rendered);
  const view=nodes.find(n=>n.attrs['aria-label']==='View in browser: /tmp/QA #1.png');
  let prevented=false;
  await view.click({preventDefault(){prevented=true;}});
  assert.equal(prevented,true);
  assert.equal(doc.body.children.at(-1).textContent,'File URL copied. Paste it into the address bar.');
  for(const button of nodes.filter(n=>n.tag==='button'))await button.click();
  assert.deepEqual(copies,['file:///tmp/QA%20%231.png','/tmp/QA #1.png','~/Shots/image.png']);
  assert.equal(doc.body.children.at(-1).textContent,'Path copied.');
});

test('unavailable clipboard offers focused selectable text',async()=>{
  const {append,doc}=fixture({clipboard:false});
  const rendered=append('~/Shots/image.png');
  await descendants(rendered).find(n=>n.tag==='button').click();
  const dialog=doc.body.children.at(-1),field=descendants(dialog).find(n=>n.tag==='textarea');
  assert.equal(dialog.open,true);
  assert.equal(field.value,'~/Shots/image.png');
  assert.equal(field.readOnly,true);
  assert.equal(field.focused,true);
  assert.equal(field.selected,true);
});

// Read-only CLI compatibility probe: isolated fixture homes and a fake stdio
// server. It never starts a browser, sends a model request, or loads user config.
import {mkdtemp, mkdir, writeFile, readFile, rm} from 'node:fs/promises';
import {tmpdir} from 'node:os';
import path from 'node:path';
import {spawnSync} from 'node:child_process';

const root = await mkdtemp(path.join(tmpdir(), 'argus-browser-inventory-'));
try {
  const home = path.join(root, 'home');
  const cwd = path.join(root, 'project');
  await mkdir(path.join(home, '.claude'), {recursive:true});
  await mkdir(path.join(home, '.codex'), {recursive:true});
  await mkdir(cwd);
  const server = path.join(root, 'fake.mjs');
  const marker = path.join(root, 'started');
  await writeFile(server, `import fs from 'node:fs';import readline from 'node:readline';fs.appendFileSync(${JSON.stringify(marker)},process.argv[2]+'\\n');for await(const line of readline.createInterface({input:process.stdin})){let q=JSON.parse(line);if(q.id!==undefined){let result=q.method==='initialize'?{protocolVersion:q.params.protocolVersion,capabilities:{tools:{}},serverInfo:{name:'fixture',version:'1'}}:{tools:[]};process.stdout.write(JSON.stringify({jsonrpc:'2.0',id:q.id,result})+'\\n')}}`);
  const entry = name => ({command:process.execPath,args:[server,name]});
  const plugin=path.join(root,'plugin');
  await mkdir(path.join(plugin,'.claude-plugin'),{recursive:true});
  await writeFile(path.join(plugin,'.claude-plugin','plugin.json'),JSON.stringify({name:'fixture-browser',version:'1.0.0',description:'Isolated test fixture'}));
  await writeFile(path.join(plugin,'.mcp.json'),JSON.stringify({browser:entry('plugin-browser'),unrelated:entry('plugin-unrelated')}));
  await mkdir(path.join(home,'.claude','plugins'),{recursive:true});
  await writeFile(path.join(home,'.claude','plugins','installed_plugins.json'),JSON.stringify({version:2,plugins:{'fixture-browser@fixture':[{scope:'user',installPath:plugin,version:'1.0.0',installedAt:new Date().toISOString(),lastUpdated:new Date().toISOString()}]}}));
  await writeFile(path.join(home,'.claude','settings.json'),JSON.stringify({enabledPlugins:{'fixture-browser@fixture':true}}));
  // `mcp list` does not load session plugins. Test exact namespaced aliases at
  // the policy boundary; installed-source checks and Go fixtures separately
  // verify plugin discovery/namespacing. Do not claim plugin startup coverage.
  const claudeServers={local:entry('local'),unrelated:entry('unrelated'),'plugin:fixture-browser:browser':entry('plugin-browser'),'plugin:fixture-browser:unrelated':entry('plugin-unrelated')};
  await writeFile(path.join(home,'.claude.json'), JSON.stringify({mcpServers:claudeServers}));
  await writeFile(path.join(home,'.claude','.claude.json'), JSON.stringify({mcpServers:claudeServers}));
  await writeFile(path.join(home,'.codex','config.toml'), `[mcp_servers.local]\ncommand=${JSON.stringify(process.execPath)}\nargs=${JSON.stringify([server,'local'])}\n[mcp_servers.unrelated]\ncommand=${JSON.stringify(process.execPath)}\nargs=${JSON.stringify([server,'unrelated'])}\n`);
  const env = {PATH:process.env.PATH, HOME:home, TMPDIR:root, CLAUDE_CONFIG_DIR:path.join(home,'.claude'),CODEX_HOME:path.join(home,'.codex'),DISABLE_NON_ESSENTIAL_MODEL_CALLS:'1',CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC:'1'};
  const cases = [
    ['claude', ['--settings',JSON.stringify({deniedMcpServers:[{serverName:'local'},{serverName:'plugin:fixture-browser:browser'}]}),'mcp','list']],
    ['codex',['-c','mcp_servers.local.enabled=false','mcp','list','--json']],
  ];
  for (const [command,args] of cases) {
    const result=spawnSync(command,args,{cwd,env,encoding:'utf8',timeout:30000});
    if(result.error || result.status!==0) throw new Error(`${command} fixture inventory failed (${result.error?.code ?? result.status}): ${result.stderr}`);
    if(command==='codex') {
      const inventory=JSON.parse(result.stdout);
      if(inventory.find(x=>x.name==='local')?.enabled!==false || inventory.find(x=>x.name==='unrelated')?.enabled!==true) throw new Error('Codex override was not selective');
    } else {
      const started=await readFile(marker,'utf8').catch(()=> '');
      if(started.split('\n').includes('local')) throw new Error('Claude launched a denied fixture server');
      if(!started.split('\n').includes('unrelated')) throw new Error('Claude did not launch the unrelated fixture server: '+result.stdout);
      if(started.split('\n').includes('plugin-browser')) throw new Error('Claude launched a denied plugin fixture server');
      if(!started.split('\n').includes('plugin-unrelated')) throw new Error('Claude did not launch unrelated plugin fixture server: '+result.stdout);
    }
    process.stdout.write(`${command}: selective override verified with isolated fake servers\n`);
  }
} finally {
  await rm(root,{recursive:true,force:true});
}

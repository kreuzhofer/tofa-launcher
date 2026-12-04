import {test} from 'node:test';
import assert from 'node:assert/strict';
import {spawn} from 'node:child_process';
import {setTimeout as delay} from 'node:timers/promises';
import {once} from 'node:events';
import {mkdtempSync,openSync,closeSync,readFileSync,rmSync,readdirSync,writeFileSync} from 'node:fs';
import http from 'node:http';
import os from 'node:os';
import path from 'node:path';
import {fileURLToPath} from 'node:url';
import {createInterface} from 'node:readline';

const serverFile = fileURLToPath(new URL('../internal/tofa/assets/claude/server.mjs', import.meta.url));
const slot = 'claude-fable-5';
const model = 'moonshotai/Kimi-K3.1-Pro';
const first = [{role:'user',content:'synthetic-prompt-marker'}];

async function fixture(t, respond, config = {}) {
  const dir = mkdtempSync(path.join(os.tmpdir(),'tofa-gateway-test-'));
  t.after(() => rmSync(dir,{recursive:true,force:true}));
  const log = path.join(dir,'diagnostic.jsonl');
  const fd = openSync(log,'wx',0o600);
  const calls = [];
  const upstream = http.createServer(async (req,res) => {
    const chunks = [];
    for await (const chunk of req) chunks.push(chunk);
    const body = JSON.parse(Buffer.concat(chunks));
    calls.push({url:req.url, auth:req.headers.authorization, body});
    if (respond) return respond(res,body);
    if (body.stream) {
      res.writeHead(200,{'Content-Type':'text/event-stream'});
      res.end('data: '+JSON.stringify({choices:[{delta:{content:'synthetic-answer-marker'},finish_reason:'stop'}]})+'\n\ndata: [DONE]\n\n');
    } else {
      res.end(JSON.stringify({id:'msg-test',choices:[{message:{role:'assistant',content:'synthetic-answer-marker'},finish_reason:'stop'}]}));
    }
  });
  upstream.listen(0,'127.0.0.1');
  await once(upstream,'listening');
  t.after(() => upstream.close());
  const relay = spawn(process.execPath,[serverFile],{cwd:dir,env:{HOME:dir,NCONNECT_HOME:dir,NCONNECT_STREAM_RETRIES:'0',NCONNECT_BACKGROUND_MODEL:'off'},stdio:['pipe','pipe','inherit',fd]});
  closeSync(fd);
  const exited = once(relay,'exit');
  t.after(async () => { relay.stdin.end(); await exited; });
  const reader = createInterface({input:relay.stdout});
  const ready = once(reader,'line');
  relay.stdin.write(JSON.stringify({endpoint:'http://127.0.0.1:'+upstream.address().port,project:'p',key:'synthetic-project-secret',token:'synthetic-local-secret',model,metadata:{claude_alias:"nebius-kimi-k3-1-pro",claude_bundled_translation:true},desktopSlot:slot,sessionDirectory:dir,...config})+'\n');
  const [port] = await ready;
  const url = 'http://127.0.0.1:'+port;
  const send = async (data, token='synthetic-local-secret', route='/v1/messages') => {
    const res = await fetch(url+route,{method:'POST',headers:{authorization:'Bearer '+token},body:JSON.stringify({model:slot,max_tokens:64,metadata:{user_id:JSON.stringify({session_id:"12345678-4321-4321-a123-123456789abc"})},messages:first,...data})});
    return {status:res.status,text:await res.text()};
  };
  return {calls,send,stop:async () => {relay.stdin.end(); await exited;},activate:()=>writeFileSync(path.join(dir,'route-verified'),''),logs:()=>readFileSync(log,'utf8')};
}

test('the verified Desktop slot exclusively routes to the selected project model', async t => {
  const f = await fixture(t);
  assert.equal((await f.send({})).status,503);
  f.activate();
  assert.equal((await f.send({},'invalid')).status,401);
  assert.equal((await f.send({model})).status,400);
  assert.equal((await f.send({model:'other-slot'})).status,400);
  const count = await f.send({},undefined,'/v1/messages/count_tokens');
  assert.equal(count.status,200);
  assert.ok(JSON.parse(count.text).input_tokens > 0);
  assert.equal(f.calls.length,0);
  const answer = await f.send({stream:true});
  assert.equal(answer.status,200);
  assert.match(answer.text,/synthetic-answer-marker/);
  assert.match(answer.text,/event: message_stop/);
  assert.equal(f.calls.length,1);
  assert.equal(f.calls[0].body.model,model);
  assert.equal(f.calls[0].auth,'Bearer synthetic-project-secret');
  assert.equal(f.calls[0].url,'/chat/completions?ai_project_id=p');
});

test('continuation requires a completed transcript from this launch', async t => {
  const f = await fixture(t);
  f.activate();
  const assistant = {role:'assistant',content:'synthetic-answer-marker'};
  const messages = [...first,assistant,{role:'user',content:'synthetic-follow-up'}];
  assert.equal((await f.send({stream:true,messages})).status,409);
  assert.equal(f.calls.length,0);
  assert.equal((await f.send({stream:true})).status,200);
  assert.equal((await f.send({stream:true,messages:[...first,{...assistant,content:'other model reply'},messages[2]]})).status,409);
  assert.equal((await f.send({stream:true,messages,metadata:{user_id:'same-account-without-session'}})).status,409);
  assert.equal((await f.send({stream:true,metadata:{}})).status,409);
  assert.equal((await f.send({stream:true,messages,metadata:{}})).status,409);
  assert.equal((await f.send({stream:true,messages})).status,200);
  assert.equal(f.calls.length,2);
  assert.match(JSON.stringify(f.calls[1].body.messages),/synthetic-answer-marker/);
});

test('private diagnostics distinguish setup traffic, rejected requests and completed user streams', async t => {
  const f = await fixture(t);
  f.activate();
  await f.send({},'invalid-secret-marker');
  await f.send({max_tokens:1,messages:[{role:'user',content:'.'}],metadata:undefined});
  await f.send({stream:true,metadata:undefined});
  await f.send({stream:false,metadata:undefined});
  await f.send({stream:true,system:'/Users/synthetic/home-marker'});
  await f.send({stream:false,messages:[...first,{role:'assistant',content:'synthetic-answer-marker'},{role:'user',content:'follow up'}]});
  for (let i=0; i<100 && !f.logs().includes('"request_class":"user_turn"'); i++) await delay(10);
  const log = f.logs();
  const closed = log.trim().split('\n').map(JSON.parse).filter(row => row.event === 'response_closed');
  assert.equal(closed.length,6);
  assert.deepEqual(closed.map(r=>r.request_class),['rejected','setup_probe','rejected','rejected','unknown','user_turn']);
  for (const row of closed) {
    assert.equal(row.slot,slot);
    assert.equal(row.model,model);
    assert.ok(typeof row.phase === 'string' && row.phase.length > 0);
    assert.ok(row.request > 0 && row.elapsed_ms >= 0);
  }
  assert.equal(closed[5].complete,true);
  for (const marker of ['invalid-secret','synthetic-project-secret','synthetic-local-secret','home-marker','synthetic-answer','synthetic-prompt']) assert.ok(!log.includes(marker));
});

test('tool result and later user turn preserve the bound history', async t => {
  const f = await fixture(t,(res,body) => {
    const toolResult = body.messages.some(m => m.role === 'tool');
    const delta = toolResult ? {content:'done'} : {tool_calls:[{index:0,id:'call_23',type:'function',function:{name:'TaskCreate',arguments:'{"name":"synthetic-tool-marker"}'}}]};
    res.writeHead(200,{'Content-Type':'text/event-stream'});
    res.end('data: '+JSON.stringify({choices:[{delta,finish_reason:toolResult ? 'stop':'tool_calls'}]})+'\n\ndata: [DONE]\n\n');
  });
  f.activate();
  const tools = [{name:'TaskCreate',input_schema:{type:'object',properties:{name:{type:'string'}}}}];
  const runtime = {role:'system',content:'private-runtime-context'};
  const call = await f.send({stream:true,tools,messages:[...first,runtime]});
  assert.match(call.text,/TaskCreate/);
  const toolUse = {role:'assistant',content:[{type:'tool_use',id:'call_23',name:'TaskCreate',input:{name:'synthetic-tool-marker'}}]};
  const result = {role:'user', content:[{type:'tool_result',tool_use_id:'call_23',content:'synthetic-result-marker'}]};
  const messages = [...first,runtime,toolUse,result];
  const done = await f.send({stream:true,tools,messages:[...messages,runtime]});
  assert.equal(done.status,200,done.text);
  assert.match(done.text,/done/);
  const next = await f.send({stream:true,tools,messages:[...messages,{role:'assistant',content:'done'},{role:'user',content:'What happened?'}]});
  assert.equal(next.status,200,next.text);
  assert.equal(f.calls.length,3);
  assert.match(JSON.stringify(f.calls[2].body.messages),/synthetic-result-marker/);
  assert.doesNotMatch(f.logs(),/synthetic-tool-marker|synthetic-result-marker/);
  await f.stop();
  await assert.rejects(f.send({}),/fetch failed/);
});

test('upstream refusal and truncated streams have no second dispatch', async t => {
  let total = 0;
  const f = await fixture(t,(res,body) => {
    if (++total === 1) {
      res.writeHead(429);
      res.end('synthetic-raw-provider-error-marker');
      return;
    }
    res.writeHead(200,{'Content-Type':'text/event-stream'});
    res.write('data: '+JSON.stringify({choices:[{delta:{content:'partial-stream-marker'}}]})+'\n\n',()=>setImmediate(()=>res.destroy()));
  });
  f.activate();
  const limited = await f.send({stream:true});
  assert.equal(limited.status,429);
  assert.doesNotMatch(limited.text,/raw-provider-error/);
  const broken = await f.send({stream:true});
  assert.equal(broken.status,200);
  assert.match(broken.text,/event: error/);
  assert.doesNotMatch(broken.text,/event: message_stop/);
  await f.stop();
  assert.equal(f.calls.length,2);
  assert.match(f.logs(),/"complete":false/);
  assert.doesNotMatch(f.logs(),/partial-stream-marker|raw-provider-error/);
});

test('rejected transcript diagnostics expose protocol shape without request data', async t => {
  const f = await fixture(t);
  f.activate();
  const messages = [{role:'user',content:[{type:'text',text:'private-prompt'}]},
    {role:'assistant',content:[{type:'tool_use',id:'private-id',name:'private-tool',input:{}}]},
    {role:'user',content:[{type:'tool_result',content:'private-result'}, {type:'private-block-name'}]}];
  assert.equal((await f.send({stream:true,messages})).status,409);
  assert.equal(f.calls.length,0);
  const event = f.logs().split('\n').filter(Boolean).map(JSON.parse).find(e=>e.event==='binding_rejected');
  assert.ok(event);
  assert.deepEqual(event.roles,['user','assistant','user']);
  assert.deepEqual(event.blocks,[['text'],['tool_use'],['tool_result','other']]);
  assert.equal(event.message_count,3);
  assert.equal(event.session_valid,true);
  assert.equal(event.reason,'unbound_transcript');
  assert.doesNotMatch(f.logs(),/private-(prompt|id|tool|result|block-name)|12345678-4321/);
});

test('native fresh task and continuation preserve trailing system context and enforce prior model binding', async t => {
  const f = await fixture(t);
  f.activate();
  // Desktop 7.37095.0's api-request recorded these two roles for a new task.
  const user = {role:'user',content:[{type:'text',text:'private-native-user'}]};
  const system = {role:'system',content:'private-runtime-context'};
  const initial = await f.send({stream:true, messages:[user,system]});
  assert.equal(initial.status,200,initial.text);
  assert.match(initial.text,/event: message_stop/);
  assert.match(JSON.stringify(f.calls[0].body.messages),/private-runtime-context/);
  const history = [user,{role:'assistant',content:'synthetic-answer-marker'},{role:'user',content:'private-next-turn'}];
  const next = await f.send({stream:true,messages:[...history,{...system,content:'updated-runtime-context'}]});
  assert.equal(next.status,200,next.text);
  assert.match(JSON.stringify(f.calls[1].body.messages),/updated-runtime-context/);
  for (const body of [
    {metadata:{},messages:[user,system]},
    {messages:[user,{...system,content:[{type:'tool_result',content:'unproven'}]}]},
    {messages:[user,{role:'assistant',content:'different-model-reply'},history[2],system]},
    {messages:[user,{role:'user',content:'unproven history'}]},
  ]) assert.equal((await f.send({stream:true,...body})).status,409);
  assert.equal(f.calls.length,2);
});

test('a later release explains a saved disabled model without admitting its transcript', async t => {
  const sessionDirectory = mkdtempSync(path.join(os.tmpdir(),'tofa-saved-session-'));
  t.after(() => rmSync(sessionDirectory,{recursive:true,force:true}));
  const firstLaunch = await fixture(t, null, {sessionDirectory});
  firstLaunch.activate();
  assert.equal((await firstLaunch.send({stream:true})).status,200);
  await firstLaunch.stop();
  const [name] = readdirSync(sessionDirectory);
  const marker = path.join(sessionDirectory,name);
  assert.equal(readFileSync(marker,'utf8'),model);
  const nextLaunch = await fixture(t,null,{
    sessionDirectory, model:'zai-org/GLM-5.3', metadata:{claude_alias:'nebius-glm-5-3',claude_bundled_translation:true},
    disabledMains:{[model]:'Paused for provider repair'},
  });
  nextLaunch.activate();
  const history = [...first,{role:'assistant',content:'synthetic-answer-marker'},{role:'user',content:'continue'}];
  for (const messages of [first,history]) {
    const reply = await nextLaunch.send({messages});
    assert.equal(reply.status,409);
    assert.ok(reply.text.includes(model));
    assert.match(reply.text,/Paused for provider repair/);
  }
  writeFileSync(marker,''); // Releases predating the recorded model.
  const legacy = await nextLaunch.send({messages:history});
  assert.equal(legacy.status,409);
  assert.match(legacy.text,/Cannot verify the original model/);
  assert.equal(nextLaunch.calls.length,0);
});

for (const desktop of [true,false]) {
  test(`dedicated ${desktop ? 'desktop' : 'CLI'} sends the routing key with the reviewed translator`, async t => {
    const routingKey = 'dedicated/kimi-test';
    const f = await fixture(t, undefined, {model:routingKey,translationModel:model,desktopSlot:desktop ? slot : null});
    f.activate();
    const response = await f.send({model:desktop ? slot : 'nebius-kimi-k3-1-pro',stream:true});
    assert.equal(response.status,200);
    assert.match(response.text,/synthetic-answer-marker/);
    assert.equal(f.calls.length,1);
    assert.equal(f.calls[0].body.model,routingKey);
  });
}

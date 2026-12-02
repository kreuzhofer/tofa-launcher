// Received once over an inherited pipe. Closing the pipe ends this launch.
import { existsSync, readFileSync, writeSync } from 'node:fs';
import http from 'node:http';
import readline from 'node:readline';
import { Readable } from 'node:stream';
import { timingSafeEqual } from 'node:crypto';
import { AsyncLocalStorage } from 'node:async_hooks';
import { desktopBindings, desktopSession, desktopRequestShape, desktopRequestClass } from './desktop-binding.mjs';
import { handleProxyRequest, mapApiModel, resolveClaudeModel } from './nconnect.mjs';

function logger(model, slot) {
  let bytes = 0;
  let capped = false;
  return event => {
    if (capped) return;
    if (slot && bytes >= 1024 * 1024) {
      event = {event:'request_log_limit'};
      capped = true;
    }
    const route = slot ? {model,slot,phase:'gateway'} : {};
    bytes += writeSync(3, JSON.stringify({utc:new Date().toISOString(), ...route, ...event})+'\n');
  };
}
function resolveEntry(entry) {
  const {id, known, architecture, supported_features} = entry;
  const [input, output] = (architecture?.modality ?? '').split('->');
  if ((output && !output.split('+').includes('text')) || (input && !input.split('+').includes('text')) ||
      (supported_features && !supported_features.includes('tools'))) {
    throw Error('Requires text input, text output and tool calling.');
  }
  let bundled;
  try { bundled = resolveClaudeModel(id); } catch { /* Consult the project catalog below. */ }
  if (bundled) {
    if (id === 'nconnect/auto' || bundled.definition.id !== id || !bundled.definition.tool_call) throw Error('Requires an exact, tool-capable chat model.');
    return bundled;
  }
  if (!known && !(input && output && supported_features?.includes('tools'))) {
    throw Error('Missing catalog metadata for text input, text output or tool calling.');
  }
  const definition = mapApiModel({...entry, context_length: entry.context_length || known?.context_window,
    architecture: architecture ?? {modality: known.input_modalities.join('+')+'->text'},
    supported_features: supported_features ?? ['tools']});
  return {alias: id, definition};
}

if (process.argv[2] === '--models') {
  const choices = JSON.parse(readFileSync(0, 'utf8')).map(entry => {
    try { return {id: entry.id, alias: resolveEntry(entry).alias}; }
    catch (error) { return {id: entry.id, disabled: error.message}; }
  });
  process.stdout.write(JSON.stringify(choices));
} else {
  const lines = readline.createInterface({input: process.stdin});
  lines.once('close', () => process.exit(0));
  lines.once('line', start);
}
function start(line) {
  const {endpoint, project, key, token, model, entry, desktopSlot, sessionDirectory} = JSON.parse(line);
  const {alias, definition} = resolveEntry(entry ?? {id:model});
  if (definition.id !== model) throw Error('unsupported model');
  if (Number(process.versions.node.split('.')[0]) < 22) throw Error('Node.js 22 required');
  const record = logger(model,desktopSlot);
  record({event:'start',model});
  const route = endpoint + '/chat/completions';
  const upstream = new URL(route);
  upstream.searchParams.set('ai_project_id', project);
  const requests = new AsyncLocalStorage();
  let sequence = 0;
  const send = globalThis.fetch;
  globalThis.fetch = async (url, init) => {
    const state = requests.getStore();
    if (!state || state.sent || String(url) !== route || init?.method !== 'POST' ||
        JSON.parse(init.body).model !== model) throw Error('unsupported upstream request');
    state.sent = true;
    const began = Date.now();
    const result = await send(upstream, {method: 'POST', redirect: 'error', body: init.body,
      headers: {'Content-Type':'application/json', Authorization:'Bearer ' + key}, signal:init.signal});
    record({event:'upstream_headers',request:state.id,status:result.status,elapsed_ms:Date.now()-began,stream:JSON.parse(init.body).stream===true});
    if (!result.ok) {
      await result.body?.cancel();
      console.error('TOFA Claude upstream HTTP ' + result.status);
      return new Response(JSON.stringify({error:{message:'Token Factory HTTP ' + result.status}}), {status:result.status});
    }
    return result;
  };
  const bindings = desktopSlot ? desktopBindings(sessionDirectory) : null;
  let active = false;
  const expected = Buffer.from('Bearer ' + token);
  const options = {apiKey:token, baseUrl:endpoint, modelId:desktopSlot ?? alias, targetModelId:model,
    modelName:desktopSlot ?? alias, modelDefinition:definition, authToken:token};
  const server = http.createServer({maxHeaderSize:32768, requestTimeout:30000}, async (req,res) => {
    const reject = (status, message) => {
      if (!res.headersSent) res.writeHead(status, {'Content-Type':'application/json'});
      res.end(JSON.stringify({type:'error',error:{type:'api_error',message}}));
    };
    try {
      const id = ++sequence;
      const began = Date.now();
      let streamFailed = false;
      let requestClass = 'rejected';
      res.once('tofaStreamFailure', status => {
        streamFailed = true;
        record({event:'stream_failed',request:id,status});
      });
      res.once('close', () => record({event:'response_closed',request:id,status:res.statusCode,
        ...(desktopSlot ? {request_class:requestClass} : {}),
        complete:res.statusCode < 400 && !streamFailed && res.writableFinished,elapsed_ms:Date.now()-began}));
      const provided = Buffer.from(req.headers.authorization || '');
      if (provided.length !== expected.length || !timingSafeEqual(expected,provided)) return reject(401,'Unauthorized');
      if (!active) active = existsSync('route-verified');
      if (!active) return reject(503,'Waiting for route verification');
      const path = req.url.split('?')[0];
      if (req.method !== 'POST' || !['/v1/messages','/v1/messages/count_tokens'].includes(path)) return reject(404,'Unsupported route');
      const chunks = [];
      let size = 0;
      for await (const chunk of req) {
        size += chunk.length;
        if (size > 16*1024*1024) return reject(413,'Request too large');
        chunks.push(chunk);
      }
      const bytes = Buffer.concat(chunks);
      let body;
      try {body=JSON.parse(bytes)} catch {return reject(400,'Invalid JSON')}
      if (!body || (desktopSlot ? body.model !== desktopSlot : body.model !== alias && body.model !== model)) return reject(400,'Select the launch model');
      if (bindings && path === '/v1/messages') {
        const session = desktopSession(body, req.headers);
        const reason = bindings.rejection(body,session);
        if (reason) {
          record({event:'binding_rejected', request:id, reason, ...desktopRequestShape(body,req.headers,session)});
          return reject(409,'Cannot verify the original model for this conversation. Start a new conversation.');
        }
        requestClass = desktopRequestClass(body, session);
        if (body.stream === true) record({event:'binding_admitted',request:id,...desktopRequestShape(body,req.headers,session)});
        if (session && body.stream === true) bindings.observe(res, body, session);
      }
      if (desktopSlot && path.endsWith('/count_tokens')) requestClass = 'token_count';
      // Claude Code sends native effort in output_config. The pinned translator
      // applies model-specific bounds to its reasoning_effort input.
      if (typeof body.output_config?.effort === 'string') body.reasoning_effort = body.output_config.effort;
      const replay = Object.assign(Readable.from([Buffer.from(JSON.stringify(body))]),{url:req.url,headers:req.headers,method:req.method});
      await requests.run({sent:false,id},()=>handleProxyRequest(replay,res,options));
    } catch (error) {
      if (!res.headersSent && Number.isInteger(error?.anthropicStatus) && error.anthropicStatus >= 400 && error.anthropicStatus <= 599) {
        return reject(error.anthropicStatus,'Token Factory HTTP ' + error.anthropicStatus);
      }
      record({event:'request_failed',category:'translation_or_transport'});
      if (res.headersSent) res.destroy(); else reject(502,'TOFA Claude request failed');
    }
  });
  server.listen(0,'127.0.0.1',()=>console.log(server.address().port));
}

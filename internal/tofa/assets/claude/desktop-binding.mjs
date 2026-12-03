// Desktop uses the same slot for different models. Keep only keyed transcript
// fingerprints in memory. An unavailable or unrecognised history fails closed.
import {createHash,createHmac,randomBytes} from 'node:crypto';

import {closeSync,constants,fstatSync,fsyncSync,openSync,readSync,writeFileSync} from 'node:fs';
import {join} from 'node:path';

function canonical(_key, value) {
  if (value === null || typeof value !== 'object' || Array.isArray(value)) return value;
  return Object.fromEntries(Object.keys(value).sort().map(key => [key, value[key]]));
}

function normalized({role,content}) {
  const blocks = typeof content === 'string' ? [{type:'text',text:content}] : content;
  // cache_control is an ephemeral caching hint, not conversation content.
  return {role,content:Array.isArray(blocks) ? blocks.map(({cache_control,...block}) => block) : blocks};
}

const uuid = /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i;

export function desktopSession(body, headers) {
  const values = [];
  if (headers['x-claude-code-session-id']) values.push(headers['x-claude-code-session-id']);
  if (typeof body.metadata?.user_id === 'string') {
    try {
      const session = JSON.parse(body.metadata.user_id)?.session_id;
      if (session) values.push(session);
    } catch {
      const session = /_session_([a-f0-9-]+)$/i.exec(body.metadata.user_id);
      if (session) values.push(session[1]);
    }
  }
  return values.length && values.every(value => typeof value === 'string' && uuid.test(value) && value === values[0])
    ? values[0].toLowerCase() : null;
}

// Called only after transcript admission. A session's matched history or its
// tool-bearing composer request corroborates a turn. Stream mode alone says
// nothing about the sender. Desktop 7.37095.0 probes with one fixed body.
export function desktopRequestClass(body, session) {
  if (session && (body.messages.length > 1 || (Array.isArray(body.tools) && body.tools.length))) return 'user_turn';
  if (!session && Object.keys(body).length === 3 && body.max_tokens === 1 &&
      body.messages.length === 1 && Object.keys(body.messages[0]).length === 2 &&
      body.messages[0].role === 'user' && body.messages[0].content === '.') return 'setup_probe';
  return 'unknown';
}

const blockTypes = new Set(['text','image','document','thinking','redacted_thinking','tool_use','tool_result',
  'server_tool_use','tool_search_tool_result','tool_reference','web_search_tool_result','container_upload']);

export function desktopRequestShape(body, headers, session) {
  const messages = Array.isArray(body.messages) ? body.messages : [];
  // Bound both dimensions. Preserve first and latest entries of a long history.
  const sample = messages.length <= 8 ? messages : [...messages.slice(0,4), ...messages.slice(-4)];
  return {
    message_count:messages.length,
    roles:sample.map(m => ['user','assistant','system'].includes(m?.role) ? m.role : 'other'),
    blocks:sample.map(m => typeof m?.content === 'string' ? ['string'] : Array.isArray(m?.content)
      ? m.content.slice(0,8).map(block => blockTypes.has(block?.type) ? block.type : 'other') : ['other']),
    block_counts:sample.map(m => Array.isArray(m?.content) ? m.content.length : typeof m?.content === 'string' ? 1 : 0),
    stream:body.stream === true,
    header_id_present:typeof headers['x-claude-code-session-id'] === 'string',
    metadata_id_present:typeof body.metadata?.user_id === 'string',
    session_valid:typeof session === 'string',
  };
}

// The native new-task trace ends in a system-role string after the user turn.
// This per-request context goes upstream unchanged. It is not a conversation
// reply and may be regenerated before the next request.
function conversationMessages(messages, session) {
  const last = messages?.at(-1);
  return session && last?.role === 'system' && typeof last.content === 'string'
    ? messages.slice(0,-1) : messages;
}

export function desktopBindings(sessionDirectory, model) {
  // A marker must survive a lost first answer and a launcher crash. Only this
  // relay remembers which markers it created; older sessions fail closed.
  const activeSessions = new Set();
  function markerPath(session) {
    return join(sessionDirectory,'session-' + createHash('sha256').update(session).digest('hex'));
  }
  function claim(session) {
    if (activeSessions.has(session)) return null;
    let marker;
    try {
      marker = openSync(markerPath(session),'wx',0o600);
    } catch (error) {
      if (error.code === 'EEXIST') return 'previous_launch';
      throw error;
    }
    try { writeFileSync(marker,model); fsyncSync(marker); } finally { closeSync(marker); }
    const directory = openSync(sessionDirectory,'r');
    try { fsyncSync(directory); } finally { closeSync(directory); }
    activeSessions.add(session);
    return null;
  }
  const secret = randomBytes(32);
  const known = new Set();
  const digest = (messages, session) => createHmac('sha256', secret)
    .update(JSON.stringify([session,messages.map(normalized)],canonical)).digest('hex');
  return {
    previousModel(session) {
      if (!session || activeSessions.has(session)) return null;
      let fd;
      try {
        fd = openSync(markerPath(session), constants.O_RDONLY | constants.O_NOFOLLOW | constants.O_NONBLOCK);
        if (!fstatSync(fd).isFile()) return null;
        const buffer = Buffer.alloc(513);
        const length = readSync(fd,buffer,0,buffer.length,0);
        if (!length || length > 512) return null;
        return buffer.toString('utf8',0,length);
      } catch (error) {
        if (error.code === 'ENOENT') return null;
        throw error;
      } finally {
        if (fd !== undefined) closeSync(fd);
      }
    },
    rejection(body,session) {
      let {messages} = body;
      if (!Array.isArray(messages) || !messages.length) return 'missing_messages';
      messages = conversationMessages(messages,session);
      if (messages.at(-1)?.role !== 'user') return 'last_role';
      if (messages.length === 1) {
        const content = messages[0].content;
        const fresh = typeof content === 'string' || (Array.isArray(content) && content.length > 0 &&
          content.every(block => ['text','image','document'].includes(block?.type)));
        if (!fresh) return 'initial_blocks';
        if (session) return claim(session);
        return desktopRequestClass(body,session) === 'setup_probe' ? null : 'missing_session';
      }
      if (!session) return 'missing_session';
      if (messages.at(-2)?.role !== 'assistant') return 'previous_role';
      return known.has(digest(messages.slice(0,-1),session)) ? null : 'unbound_transcript';
    },
    observe(res, {messages},session) {
      const conversation = conversationMessages(messages,session);
      const blocks = [];
      let supported = true;
      let complete = false;
      const write = res.write;
      // The pinned translator emits each Messages SSE frame in one write.
      // Unknown frame shapes cannot establish a continuation.
      res.write = function(chunk,...args) {
        const match = typeof chunk === 'string' && /^event: [^\n]+\ndata: (.+)\n\n$/.exec(chunk);
        if (!match) supported = false;
        if (supported) {
          try {
            const event = JSON.parse(match[1]);
            if (event.type === 'content_block_start') {
              blocks[event.index] = event.content_block;
            } else if (event.type === 'content_block_delta') {
              const block = blocks[event.index], delta = event.delta;
              switch (delta.type) {
                case 'text_delta': block.text += delta.text; break;
                case 'thinking_delta': block.thinking += delta.thinking; break;
                case 'signature_delta': block.signature += delta.signature; break;
                case 'input_json_delta': block.partial = (block.partial ?? '') + delta.partial_json; break;
                default: supported = false;
              }
            } else if (event.type === 'content_block_stop') {
              const block = blocks[event.index];
              if (block.partial !== undefined) {
                block.input = JSON.parse(block.partial);
                delete block.partial;
              }
            } else if (event.type === 'message_stop') complete = true;
          } catch { supported = false; }
        }
        return write.call(this,chunk,...args);
      };
      res.once('finish', () => {
        if (!complete || !supported || res.statusCode !== 200 || !blocks.length) return;
        const reply = {role:'assistant',content:blocks};
        known.add(digest([...conversation,reply],session));
        // A client may retain the exact observed system item in its transcript.
        if (conversation !== messages) known.add(digest([...messages,reply],session));
        while (known.size > 4096) known.delete(known.values().next().value);
      });
    }
  };
}

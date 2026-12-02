// Desktop uses the same slot for different models. Keep only keyed transcript
// fingerprints in memory. An unavailable or unrecognised history fails closed.
import {createHmac,randomBytes} from 'node:crypto';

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
    ? values[0] : null;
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

export function desktopBindings() {
  const secret = randomBytes(32);
  const known = new Set();
  const digest = (messages, session) => createHmac('sha256', secret)
    .update(JSON.stringify([session,messages.map(normalized)],canonical)).digest('hex');
  return {
    admits({messages},session) {
      if (!Array.isArray(messages) || !messages.length || messages.at(-1)?.role !== 'user') return false;
      if (messages.length === 1) {
        const content = messages[0].content;
        return typeof content === 'string' || (Array.isArray(content) && content.length > 0 &&
          content.every(block => ['text','image','document'].includes(block?.type)));
      }
      return session && messages.at(-2)?.role === 'assistant' && known.has(digest(messages.slice(0,-1),session));
    },
    observe(res, {messages},session) {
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
        known.add(digest([...messages,{role:'assistant',content:blocks}],session));
        if (known.size > 4096) known.delete(known.values().next().value);
      });
    }
  };
}

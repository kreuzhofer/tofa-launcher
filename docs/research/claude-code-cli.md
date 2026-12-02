# Experimental Claude Code CLI

The initial combination is Claude Code 2.1.334, macOS ARM64, and `moonshotai/Kimi-K3.1-Pro`. Install Node.js 22 or newer on PATH. The live check used Node 26.10.0. TOFA locates Claude Code on PATH or in ~/.local/bin. Use the existing TOFA Token Factory login. Claude Code is the client. The interactive launcher selects a project model, and scripts select it with `--model ID`. Kimi was the model used for the initial live qualification. Anthropic documents its gateway support for Claude models. Compatibility here is based on the observed session. [Anthropic gateway documentation](https://code.claude.com/docs/en/llm-gateway)

## Launch behaviour

TOFA fetches the authenticated project catalog and starts a private local relay on an ephemeral IPv4 loopback port. Claude receives a temporary bearer token and model selection through its process environment. The Token Factory credential reaches the relay over an inherited pipe. Only the fixed project endpoint and selected model are eligible for forwarding. Before passing a prompt to Claude, TOFA asks the installed CLI for its effective settings using a control request. The relay admits inference only after Claude confirms the expected model, provider and routing settings. A conflicting provider setting or a client that cannot report its effective settings stops the launch. TOFA rejects upstream redirects. The relay ends when the launcher closes its pipe.

Ollama starts the installed Claude CLI with inherited terminal streams, a process-scoped Anthropic base URL and token, host-managed provider selection, and model tiers pointed at the selected model. Its backend implements Messages. TOFA uses the same process-scoped launch pattern with a private per-session settings file below managed settings in Claude’s precedence order. TOFA leaves the host-managed override disabled. [Settings precedence](https://code.claude.com/docs/en/settings) Token Factory advertises Chat Completions and Responses in its OpenAPI document. An authenticated empty POST to its Messages URL returned HTTP 404. Nebius documents a relay for this integration. [Ollama launcher at the inspected revision](https://github.com/ollama/ollama/blob/abd187bdc55a9e6ebaf96fa0c6e142efd21a769d/cmd/launch/claude.go) · [Token Factory OpenAPI](https://api.tokenfactory.nebius.com/openapi.json) · [Nebius cookbook](https://dev.nebius.com/cookbook/claude-code-token-factory-relay)

The executable embeds the pinned MIT-licensed NConnect translation functions. It needs no separate NConnect installation, shared daemon or shell configuration. The translator receives a disposable home. The fixed endpoint guard permits one upstream Chat Completions request per client Messages request. Claude owns local tool permissions. TOFA does not provide a Codex Guardian or change managed policy for this client. [Pinned NConnect source](https://github.com/Studio1-OSS/nconnect/tree/30d3c4906ce876b030c44204af11f794cc149037)

## Reasoning effort

The installed Claude Code sends the session effort in `output_config.effort`. For example, `tofa launch claude --model moonshotai/Kimi-K3.1-Pro -- --effort high` sends `reasoning_effort: high` to Token Factory. Effort levels are provider hints, with no fixed token budget across models.

| Model on the Claude route | Off, minimal, none or omitted | Low, medium, high | Xhigh or max |
| --- | --- | --- | --- |
| Kimi K3 / K3.1 Pro, DeepSeek V4.1 Flash 1017 | none | same level | max |
| GLM 5.3 / 5.3 Flash | low | same level | max |
| Muse Spark Open | low | same level | xhigh |
| Qwen3.8 27B | none | same level | xhigh |
| GPT-OSS 120B | low | same level | high |

“Omitted” means the client sent no effort field. Claude Code can supply its own session default. The relay omits the upstream effort field for IDs outside its bundled effort mapping and for compaction requests. Chat/tool compatibility and configurable effort are independent capabilities.

## Auto mode review requests

For each TOFA launch, the client gets `CLAUDE_CODE_AUTO_MODE_SERVER=0` and `CLAUDE_CODE_AUTO_MODE_MODEL` set to the relay’s launch-model alias. Claude Code sends the action and relevant transcript through its Messages connection. The relay translates the request to Token Factory Chat Completions. Claude Code interprets the returned text and decides whether to execute the tool. [Claude Code permission modes](https://code.claude.com/docs/en/permission-modes#choose-the-classifier-model)

A loopback experiment with Claude Code 2.1.334 exercised a Bash request to a local HTTP fixture. The client streamed coding turns and issued separate non-streaming review requests with no tools. The first review included a stop sequence, which reached the upstream as `stop`. Every observed upstream request used the selected Kimi model ID. An allow fixture executed the action once after one review. A deny fixture triggered two review calls and zero executions. Malformed text triggered ten review calls and zero executions. These counts describe the observed client version. The experiment establishes the wire contract and enforcement behaviour. It does not measure Kimi’s accuracy as a reviewer.

## Verification and limits

A headless run through the public launch command used a fresh synthetic workspace. The installed Claude Code streamed a response, invoked Read, returned an unpredictable word from the file, and resumed the same session in a second CLI process. The resumed client streamed the correct word from conversation history. The scoped upstream probe observed the selected model and the tool result. The ordinary Claude configuration and credential file hashes compared equal before and after the check. Ordinary Claude subsequently reported an active login. Automated public-launch tests cover a rejected bearer token, rejected model switch and successful translation against an owned upstream.

The first candidate qualifies text, a local read tool and resumed conversation. Interactive terminal rendering, managed enterprise policies, other tools, server-side web search, additional models, other operating systems and Claude Desktop have no qualification claim here. To change models, start another TOFA launch and select the new model. TOFA keeps the existing Claude permission settings in effect.

After the TOFA flags and a literal `--`, the initial CLI supports a final prompt and the flags `--effort`, `--bare`, `--print`/`-p`, `--verbose`, `--include-partial-messages`, `--tools`, `--allowedTools`, `--output-format`, `--session-id`, `--resume` and `--max-turns`. For example:

```sh
tofa launch claude --model moonshotai/Kimi-K3.1-Pro -- --print "Summarize this project."
```

TOFA prints a per-launch JSONL diagnostics path to stderr under its configuration directory in diagnostics/claude. It records model, UTC time, per-launch request number, HTTP status, elapsed time and completion state. Prompts, tool content, responses and credentials are excluded. The files are private to the local user and can be removed after investigation.

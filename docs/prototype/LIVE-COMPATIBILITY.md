# Repeatable live compatibility checks

This opt-in developer harness tests the built launcher and installed Codex against
`moonshotai/Kimi-K3` using the launcher's saved project and credentials. It makes
real inference requests. Python 3.9+ is required for this test harness only; the
launcher remains standalone. The harness currently runs on macOS/Linux.

```sh
go build -o ./tofa ./cmd/tofa
python3 scripts/live_compat.py --launcher ./tofa --runs 3 --output /tmp/tofa-live.json
```

The output file must not already exist. Use `--codex /absolute/path/to/codex` to
select a specific installed client. Each turn defaults to a 180-second deadline;
`--timeout 600` allows up to ten minutes per turn. The observer's socket timeout
uses the selected value, while the parent enforces the total turn deadline across
all requests and tool execution. Each turn's observer accepts at most 12 requests.
These are operational limits, not expectations about Token Factory latency.
The harness does not retry failed runs or switch models/routes. Exit zero means
every requested run passed. A nonzero exit means the combination did not qualify;
inspect the sanitized report rather than treating process success alone as proof.

## What a run proves

Each independent run creates a scratch workspace and client configuration. Codex
reads four numbers and creates a JSON summary, executes a check using its shell
tool, then resumes the exact session to extend the summary. Independent literal
expectations check both results. Qualification requires successful tool execution
and completed turns, the same session identity, preserved input/configuration,
and no missing-model-metadata warning.

Each turn's `file_checks` explains a failed `files_correct` assertion without
exporting generated content. `summary_status` distinguishes a missing/unreadable
file, invalid JSON, a non-object value and a JSON object. `expected_fields_match`
contains booleans for the fixed expected field names, `unexpected_field_count`
counts extra fields without naming them, and `input_preserved` checks the original
input bytes independently of output correctness. Exact object equality and input
preservation remain required; valid JSON or successful tool execution alone
cannot pass the task.

Codex's `exec --json` output supplies session, tool and turn evidence. It does not
expose incremental text tokens. A test-only executable shim therefore places a
loopback SSE observer between Codex and the launcher's real adapter. It forwards
request/response bodies without changing them, flushes incoming lines promptly,
and records only HTTP status, delta counts and elapsed times. Each turn must show
at least two nonempty text deltas before a response completes. This proves observed
incremental events, not a latency SLA or a benchmark of the uninstrumented route.
The production launcher and its upstream connection are unchanged.
The numeric loopback listener binds without reverse DNS; a slow resolver must not
prevent this local observer from starting.

Private observation snapshots are replaced atomically at request start, while
waiting for headers, after headers, at the first delta, and on completion or error.
If the parent terminates a turn, its report retains the last readable snapshot.
`stage` distinguishes waiting for `response_headers` from `adapter_read` stream
reads; `headers_ms` records header latency, `elapsed_ms` records elapsed time at the
last snapshot, and each turn records its overall elapsed time. A snapshot may
predate termination and is not a claim that the request finished. Both Python
3.9 `socket.timeout` and newer timeout exceptions are classified as `timeout`;
other transport errors remain `connection`, without exporting exception text.
Incomplete requests still fail qualification. A diagnostic timeout alone does not
establish a provider rejection or a launcher incompatibility.

Client closure after a completed response is recorded separately from a transport
failure before completion. The scratch workspace's canonical path is predeclared
trusted so Codex's automatic trust recording does not change the config sentinel.

The observer receives only the random local token supplied to Codex. The real
Nebius key stays with the launcher. Raw client output is consumed without being
retained in the report. Temporary Codex session files and generated task files are
removed when the run ends. The report excludes keys, project IDs, prompts, response
bodies, tool output and session IDs. A process killed abruptly may leave its private
temporary directory behind.

The harness compares in-memory hashes of normal Codex `config.toml`/`auth.json`
and launcher `config.yml`/`credentials.yml` before/after. It does not edit them,
write/delete credential-store entries, or publish their hashes. The scratch Codex
process uses an allowlisted environment and workspace-write sandbox with shell
login startup disabled. Version probes also use scratch client settings. Reports
identify each preserved/changed file by a fixed label, without exporting its path,
content or hash. Concurrent changes (including an auth refresh by another process)
fail this check; the report does not attribute the writer. File preservation does not independently prove native
credential-store lifecycle behavior or every aspect of an ordinary client launch.

## Offline validation

```sh
python3 scripts/live_compat_test.py
```

These executable-boundary tests use a fake launcher/client and local synthetic
SSE with dummy tokens. They cover successful repeated runs, incorrect files,
failed tools, a wrong resumed session, absent/empty streaming, metadata warnings,
timeout reporting, completed-response disconnects, scratch trust recording, changed
normal auth files, and
report redaction. A regression supplies unavailable reverse DNS and still requires
successful observation. They never read real credentials or call
Token Factory. Unix CI runs these tests; it never runs the live harness.

The harness follows [official Codex non-interactive execution and explicit session
resume](https://learn.chatgpt.com/docs/non-interactive-mode), checked against the
installed client's help. Evidence applies only to the exact model/client/platform
and route recorded. It does not establish other models, platforms, image support,
context limits, reasoning controls or general coding quality. Current launchers accept eligible experimental models directly.

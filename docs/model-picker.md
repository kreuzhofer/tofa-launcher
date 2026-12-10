# Universal main-model picker contract

Codex CLI, Codex Desktop, Claude Code CLI and experimental Claude Desktop use
the same launch interaction. `tofa models` compares the four launchers for
each authorized project ID. `tofa models --target TARGET` shows the reason for
each decision and the selected launch assumptions.

1. Unconfigured interactive launches first run the existing API-key/project-ID
   login flow and authenticate the catalog. Interactive bare launches then select
   a target client through the same terminal UI.
   Saved logins skip onboarding; their catalog discovery follows app selection.
   Explicit `launch TARGET` skips this step. Desktop is disabled outside macOS
   ARM64; detailed installation/version checks still run at launch. Noninteractive
   bare calls retain their existing CLI behavior; scripts should name the target.
   An explicit `--model ID` bypasses the model picker and is validated normally, including
   an explicitly empty or invalid ID. An omitted interactive main requires
   confirmation every launch, regardless of saved preferences. An omitted
   noninteractive main fails with a target-specific `--model ID` command.
2. Resolve the project and current catalog, route, and effective Guardian before
   presenting choices. Guardian uses the target's default or explicit override,
   with no second picker. Unavailable or incompatible Guardians fail explicitly.
   The diagnostic CLI direct route retains native review and rejects an override.
3. Show supported and experimental choices together, labelled for the exact
   target, route, main and Guardian. Availability, metadata and another target's
   qualification do not grant support. Entries lacking compatible metadata are
   disabled with reasons. Selecting an eligible Experimental model in the picker
   or with an explicit ID is sufficient to launch it. An empty catalog
   or catalog error never broadens the list or silently substitutes a role.
4. Display the target and route. Up/Down selects ready models; Enter confirms.
   Filtering, paging, unavailable-model inspection and details use the shared UI.
   Disabled rows cannot launch. Escape/Ctrl-C cancels. Restore the previous screen,
   cursor and terminal settings on confirmation, cancellation and errors.
5. Revalidate the confirmed model and combination before launching. Start client
   processes and adapters only after confirmation. Target integrations retain
   their ownership, credential, history, routing and approval-policy protections.
   Print the effective main, Guardian, route and support status. Selection does
   not save a preference or alter credentials. Desktop conversations retain their
   recorded main and provider until the user selects a different destination, as described in the Desktop conversation routing ADRs.

Current desktop support records promote DeepSeek V4.1 Flash and GLM 5.3 mains
with GLM 5.3 Flash Guardian on the pinned adapted macOS desktop configuration.
See the [desktop comparison](evaluation/desktop-comparison-2026-09-29.md).
Automatic naming uses its own Token Factory model, independently of these main and Guardian qualifications.
The [CLI refresh](evaluation/cli-refresh-2026-10-02.md) separately promotes DeepSeek,
GLM 5.3 and Kimi mains with GLM Flash Guardian on the adapted macOS ARM64 route.
The [Windows continuation](evaluation/cli-windows-2026-10-05.md) also qualifies
DeepSeek and Kimi with GLM Flash Guardian on the adapted Windows ARM64 route.
Windows AMD64 supports Kimi K3 with GLM Flash Guardian on the adapted Codex CLI route. [Qualification report](evaluation/evidence/cli-windows-amd64-2026-12-10/kimi.json)
Other CLI platforms and combinations remain Experimental. Platform-restricted
records cannot supply a Supported badge outside their verified platforms.

The shared implementation is `resolveModelInventory`, `pickTargetClient`, `pickMainModel`,
and the common terminal runner with `pickerView`.
Callers supply an evidence target and a display name; they own target-specific
startup and policy checks. No new target is supported merely by supplying a name.

Test at the public launcher/PTY boundary with real keys, and through the target's
installed engine/provider boundary where available. Assert selected upstream
identity and policy enforcement, cancellation without startup, explicit errors,
terminal restoration and preservation of native state. Synthetic support records
must remain test-only. Offline routing tests do not constitute model qualification.

Desktop PTY checks run in `TestDesktopPicker` on macOS 26.6.2 arm64. The optional
`TOFA_TEST_DESKTOP_ENGINE` enables actual bundled-engine approval tests. CLI PTY
checks are in `scripts/picker_test.py`; native Windows console/ConPTY coverage
remains outstanding. Cross-builds establish compilation only.

## Desktop conversation selection

The launcher picker sets the initial/default main only. The desktop picker lists
all eligible available Token Factory models for the configured Guardian, including
Experimental choices without opt-in. Existing conversations retain their selected
main when another launcher default is chosen. Changing an existing conversation's
model through the desktop applies to subsequent turns and retains its history,
title, workspace and provider. It does not change another conversation's model.
The launch Guardian applies to all Token Factory mains.

The installed client's catalog has no verified disabled-entry field. Models with
missing or incompatible metadata remain disabled with reasons in the launcher
picker, and launch output explains why they are omitted from the desktop picker.
They cannot be routed by manually supplying an ID. Relaunch to refresh project
availability. CLI confirmation rules remain unchanged.

# Restore Claude Desktop after an interrupted TOFA launch

Quit the temporary Claude Desktop session to return to your previous deployment.
TOFA restores the previous deployment selector and removes its gateway profile.
Reopen Claude Desktop normally.

If TOFA exits unexpectedly, a detached process asks Claude Desktop to quit and
restores the saved deployment. A temporary per-user macOS LaunchAgent runs
recovery at the next login after a restart. Keep the launcher executable in its
installed location while a launch is active. To run recovery yourself, use

```sh
tofa recover claude-desktop
```

If Claude Desktop declines to quit, save your work, quit it, and repeat the
command. Another active TOFA launch holds the exclusive lease until it exits.

TOFA reconciles its own selector, profile entry and gateway settings while
preserving unrelated edits. An ownership conflict identifies the file and
field that changed. Review that edit and the previous value locally before
retrying recovery. The private receipt remains under
`~/Library/Application Support/TOFA/claude-desktop-recovery/` until restoration
succeeds. It can contain private configuration and temporary credentials.
Share the per-launch diagnostics when reporting a problem and keep the receipt
private.

Recovery verifies the actual file displaced by each atomic update. If two edits
compete for the same file while TOFA is returning it to its original location,
the error identifies the affected filename. One version remains at the Desktop
path. The other remains in the recovery directory at `mutation/candidate`.
Save both privately and reconcile their settings before moving the candidate
out of the recovery directory and repeating the recovery command.

Before forwarding a first turn, the gateway creates a private marker
under the recovery directory using a hash of the Desktop session ID. The marker contains only the exact
Token Factory model ID selected for that launch. These markers survive recovery so a later launch can decline a retry from an earlier
session even if its first answer was interrupted. Open a new conversation after
relaunching. If that model has since been disabled, the refusal includes the
model ID and the reason. Older empty markers yield a generic refusal.
An unanswered turn from
a launcher version or deployment that never recorded a marker has the same
request shape as a new chat. Start a new chat when moving from such a
deployment.

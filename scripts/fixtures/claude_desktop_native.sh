#!/bin/sh
# Compiled fixture substitute for AppKit inventory and open -W.
set -eu
if [ "$1" = "-W" ]; then
    [ "$3" = "$HOME/Claude.app" ]
    [ ! -e "$HOME/refuse" ] || exit 1
    if [ -e "$HOME/rewrite-at-start" ]; then
        printf '%s' '{"deploymentMode":"changed-after-launch"}' > "$HOME/Library/Application Support/Claude/claude_desktop_config.json"
    fi
    touch "$HOME/running"
    while [ -e "$HOME/running" ]; do sleep 0.1; done
    exit 0
fi
case "$4" in
    *URLForApplicationWithBundleIdentifier*) [ ! -d "$HOME/Claude.app" ] || echo "$HOME/Claude.app" ;;
    *'Managed Preferences'*) if [ -e "$HOME/managed" ]; then echo true; else echo false; fi ;;
    *'terminate'*)
        if [ -e "$HOME/flush-on-quit" ]; then
            cp "$HOME/flush-on-quit" "$HOME/Library/Application Support/Claude/claude_desktop_config.json"
            rm "$HOME/flush-on-quit"
        fi
        rm -f "$HOME/running"
        echo false ;;
    *'apps.count > 0'*) if [ -e "$HOME/running" ]; then echo true; else echo false; fi ;;
    *) exit 2 ;;
esac

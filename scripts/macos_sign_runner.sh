#!/bin/bash
# GitHub-hosted macOS runner. Remove ephemeral private material on every exit.
set -euo pipefail
set +x
umask 077
scratch=$(mktemp -d "$RUNNER_TEMP/tofa-signing.XXXXXXXX")
export TOFA_SIGNING_KEYCHAIN="$scratch/signing.keychain-db"
cleanup() {
  security delete-keychain "$TOFA_SIGNING_KEYCHAIN" >/dev/null 2>&1 || true
  rm -rf "$scratch"
}
trap cleanup EXIT
printf %s "$P12_BASE64" | /usr/bin/base64 -D > "$scratch/identity.p12"
printf %s "$NOTARY_KEY_BASE64" | /usr/bin/base64 -D > "$scratch/notary.p8"
unset P12_BASE64 NOTARY_KEY_BASE64
password=$(openssl rand -hex 32)
security create-keychain -p "$password" "$TOFA_SIGNING_KEYCHAIN"
security unlock-keychain -p "$password" "$TOFA_SIGNING_KEYCHAIN"
security set-keychain-settings -lut 7200 "$TOFA_SIGNING_KEYCHAIN"
# Register the isolated keychain with the hosted runner's user search list.
security list-keychains -d user -s "$TOFA_SIGNING_KEYCHAIN"
# Import Apple's public intermediate as an ordinary certificate. macOS still
# validates the chain against the system trust store.
curl --fail --silent --show-error --location --proto '=https' --proto-redir '=https' \
  https://www.apple.com/certificateauthority/DeveloperIDG2CA.cer -o "$scratch/issuer.cer"
printf '%s  %s\n' f16cd3c54c7f83cea4bf1a3e6a0819c8aaa8e4a1528fd144715f350643d2df3a "$scratch/issuer.cer" | shasum -a 256 -c -
security import "$scratch/issuer.cer" -k "$TOFA_SIGNING_KEYCHAIN"
security import "$scratch/identity.p12" -k "$TOFA_SIGNING_KEYCHAIN" -P "$P12_PASSWORD" -T /usr/bin/codesign
unset P12_PASSWORD
security set-key-partition-list -S apple-tool:,apple: -s -k "$password" "$TOFA_SIGNING_KEYCHAIN" >/dev/null
xcrun notarytool store-credentials tofa-notary --key "$scratch/notary.p8" --key-id "$NOTARY_KEY_ID" --issuer "$NOTARY_ISSUER" --keychain "$TOFA_SIGNING_KEYCHAIN"
python3 scripts/macos_sign.py "$VERSION" dist signed-dist

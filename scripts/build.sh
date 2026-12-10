#!/bin/sh
set -eu
[ "$#" -eq 1 ] || { echo 'Usage: sh scripts/build.sh VERSION (for example v0.1.0-rc.1)' >&2; exit 1; }
version=$1
case "$version" in ''|latest|.|..|*[!A-Za-z0-9._-]*) echo 'Invalid explicit version' >&2;exit 1;; esac
# Publish a complete fresh directory only after every build succeeds.
[ ! -L dist ] || { echo 'Refusing symlink distribution directory' >&2; exit 1; }
work=$(mktemp -d ./.tofa-dist.XXXXXX)
trap 'rm -rf "$work"' EXIT
trap 'exit 1' HUP INT TERM
cp LICENSE README.md THIRD_PARTY_NOTICES.txt "$work/"
cp scripts/install.sh scripts/install.ps1 scripts/uninstall.sh scripts/uninstall.ps1 "$work/"
# GitHub serves the PowerShell asset as plain script text. Embed the tag for
# prereleases so piping that text to iex cannot resolve a different release.
case "$version" in
 *-*) sed "1s/'latest'/'$version'/" scripts/install.ps1 > "$work/install.ps1" ;;
esac
cp "$(go env GOROOT)/LICENSE" "$work/LICENSE-GO.txt"
cp "$(go env GOROOT)/PATENTS" "$work/PATENTS-GO.txt"
cp internal/tofa/assets/codex-LICENSE "$work/LICENSE-CODEX.txt"
cp internal/tofa/assets/codex-NOTICE "$work/NOTICE-CODEX.txt"
for platform in darwin linux windows;do
 for arch in amd64 arm64;do
  suffix=;[ "$platform" != windows ] || suffix=.exe
  CGO_ENABLED=0 GOOS=$platform GOARCH=$arch go build -trimpath -ldflags "-X main.version=$version" -o "$work/tofa_${version}_${platform}_${arch}${suffix}" ./cmd/tofa
 done
done
(cd "$work"
 # Hash exact bytes on every host, including Git Bash. Both installers consume
 # the same two-space manifest format, without the checksum tool's binary marker.
 if command -v sha256sum >/dev/null 2>&1;then
  sha256sum -b * > SHA256SUMS.raw
 else
  shasum -a 256 -b * > SHA256SUMS.raw
 fi
 sed 's/ \*/  /' SHA256SUMS.raw > SHA256SUMS
 rm SHA256SUMS.raw
)
rm -rf dist
mv "$work" dist
printf '%s\n' 'Built six artifacts. Cross-compilation does not establish native execution or model compatibility.'

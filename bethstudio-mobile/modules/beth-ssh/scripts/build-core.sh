#!/bin/bash
# Gera, no Mac, o que o módulo beth-ssh precisa e que não fica no Git:
#   ios/Frameworks/BethSSHCore.xcframework   núcleo Go (gomobile, versão do go.mod)
#   ios/SwiftTerm/Sources, LICENSE           SwiftTerm no commit abaixo
# Uso: build-core.sh [pasta de trabalho]. Respeita GOPATH, GOCACHE e TMPDIR.
# TARGETS (padrão "ios") passa outros alvos ao gomobile, ex.: TARGETS=ios,macos.
set -euo pipefail
SWIFTTERM_TAG=v1.99.8
SWIFTTERM_COMMIT=4f6daccd1c63da27deac354d112472d3299627a1

here="$(cd "$(dirname "$0")/.." && pwd)"
work="${1:-$(mktemp -d)}"
mkdir -p "$work/bin" "$here/ios/Frameworks"

echo "==> núcleo Go ($(go version | cut -d' ' -f3))"
cd "$here/go"
GOBIN="$work/bin" go install tool # gomobile e gobind nas versões do go.mod
PATH="$work/bin:$PATH" gomobile bind -target="${TARGETS:-ios}" -iosversion=16.4 -trimpath -ldflags="-s -w" \
  -o "$here/ios/Frameworks/BethSSHCore.xcframework" .

echo "==> SwiftTerm $SWIFTTERM_TAG"
src="$work/SwiftTerm-$SWIFTTERM_TAG"
[[ -d "$src" ]] || git -c advice.detachedHead=false clone -q --depth 1 -b "$SWIFTTERM_TAG" https://github.com/migueldeicaza/SwiftTerm "$src"
[[ "$(git -C "$src" rev-parse HEAD)" == "$SWIFTTERM_COMMIT" ]] || { echo "a tag $SWIFTTERM_TAG mudou de commit" >&2; exit 1; }
dest="$here/ios/SwiftTerm"
mkdir -p "$dest/Sources"
# A pasta Mac entra inteira: o iPhone usa AccessibilityService.swift e o resto está em #if os(macOS).
rsync -a --delete --include='*/' --include='*.swift' --exclude='*' --prune-empty-dirs \
  "$src/Sources/SwiftTerm/" "$dest/Sources/"
cp "$src/LICENSE" "$dest/LICENSE"
# o que o plugin de build do pacote faria: versão e tabela do terminfo
xcrun swiftc -parse-as-library "$src"/Sources/SwiftTermBuildInfoGenerator/*.swift -o "$work/bin/swiftterm-gen"
"$work/bin/swiftterm-gen" "$src" "$dest/Sources/SwiftTermBuildInfo.swift" "$dest/Sources/SwiftTermTerminfo.swift"
echo "OK"

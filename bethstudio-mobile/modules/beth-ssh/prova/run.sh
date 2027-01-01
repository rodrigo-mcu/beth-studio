#!/bin/bash
# Prova no Mac (veja main.swift). Sobe um sshd próprio, sem root, só em
# 127.0.0.1, com chaves criadas aqui e sem ler ~/.ssh; encerra no fim.
# Uso: run.sh <pasta de trabalho>, depois de
#   TARGETS=ios,macos scripts/build-core.sh <pasta de trabalho>
set -euo pipefail
here="$(cd "$(dirname "$0")/.." && pwd)"
w="${1:?pasta de trabalho}/prova"
mkdir -p "$w"; chmod 700 "$w"
fw=$(ls -d "$here"/ios/Frameworks/BethSSHCore.xcframework/macos-*)
xcrun swiftc -O -swift-version 5 -module-name SwiftTerm -F "$fw" -framework BethSSHCore -lresolv \
  $(find "$1/SwiftTerm-v1.99.8/Sources/SwiftTerm" -name '*.swift') "$here"/ios/SwiftTerm/Sources/SwiftTerm{BuildInfo,Terminfo}.swift \
  "$here/ios/SshConnection.swift" "$here/prova/main.swift" -o "$w/prova"

export PROVA_PORT="${PROVA_PORT:-42022}" PROVA_KEY="$w/enclave.ref"
[[ -f "$w/host_ed25519" ]] || ssh-keygen -q -t ed25519 -N '' -C prova -f "$w/host_ed25519"
"$w/prova" chave >"$w/authorized_keys"; chmod 600 "$w/authorized_keys"
cat >"$w/sshd_config" <<C
Port $PROVA_PORT
ListenAddress 127.0.0.1
HostKey $w/host_ed25519
AuthorizedKeysFile $w/authorized_keys
PidFile $w/sshd.pid
PasswordAuthentication no
KbdInteractiveAuthentication no
UsePAM no
StrictModes no
MaxStartups 50
C
/usr/sbin/sshd -D -f "$w/sshd_config" -E "$w/sshd.log" & pid=$!
trap 'kill "$pid" 2>/dev/null || true' EXIT
sleep 1
"$w/prova"

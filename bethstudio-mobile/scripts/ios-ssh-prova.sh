#!/bin/bash
# Prova técnica do SSH: compila o app inteiro para aparelho, sem assinatura,
# com ou sem o módulo beth-ssh, para comparar o tamanho. Não lê credenciais, não
# assina e não envia nada. Roda numa CÓPIA do app (muda package.json e ios/).
# Uso, no Mac: PROVA=<pasta> scripts/ios-ssh-prova.sh com|sem [preparar|compilar]
# Disco: o pico é o pod install (os binários de Debug do React Native ocupam
# 1,1 GB nos Pods e mais 0,9 GB no cache do CocoaPods). OPENIAP_APPLE_PATH com uma
# cópia de packages/apple do OpenIAP evita o clone de 376 MB dele.
set -euo pipefail
: "${PROVA:?pasta de trabalho}"
mode="${1:?com ou sem}"
step="${2:-tudo}"
here="$(cd "$(dirname "$0")/.." && pwd)"
case "$here" in "$PROVA"/*) ;; *) echo "rode numa cópia dentro de $PROVA" >&2; exit 1 ;; esac
cd "$here"

if [[ "$step" != compilar ]]; then
  node - "$mode" <<'JS'
const fs = require("fs");
const p = JSON.parse(fs.readFileSync("package.json", "utf8"));
p.expo = { autolinking: { exclude: process.argv[2] === "com" ? [] : ["beth-ssh"] } };
fs.writeFileSync("package.json", JSON.stringify(p, null, 2) + "\n");
JS
  if [[ ! -d ios ]]; then
    echo "==> prebuild"
    npx expo prebuild -p ios --no-install >"$PROVA/prebuild.log" 2>&1
  fi
  echo "==> pod install ($mode)"
  (cd ios && pod install) >"$PROVA/pods-$mode.log" 2>&1
  [[ "$step" != preparar ]] || exit 0
fi

plist=$(ls ios/*/Info.plist | head -1)
pb() { /usr/libexec/PlistBuddy -c "$1" "$plist" >/dev/null 2>&1 || true; }
pb "Delete :BethSshDevScreen"
pb "Delete :NSLocalNetworkUsageDescription"
if [[ "$mode" == com ]]; then
  pb "Add :BethSshDevScreen bool true"
  pb "Add :NSLocalNetworkUsageDescription string 'O Beth Studio usa a rede local só para abrir o terminal SSH no servidor que você escolher.'"
fi

ws=$(ls -d ios/*.xcworkspace | head -1)
echo "==> xcodebuild ($mode: Release, aparelho, sem assinatura)"
st=0
# Sem símbolos de depuração: não mudam o app e poupam uns 200 MB de disco.
xcodebuild -workspace "$ws" -scheme "$(basename "$ws" .xcworkspace)" -configuration Release -destination 'generic/platform=iOS' \
  -derivedDataPath "$PROVA/dd" CODE_SIGNING_ALLOWED=NO COMPILER_INDEX_STORE_ENABLE=NO \
  GCC_GENERATE_DEBUGGING_SYMBOLS=NO build >"$PROVA/build-$mode.log" 2>&1 || st=$?
grep -E "error:|BUILD (FAILED|SUCCEEDED)" "$PROVA/build-$mode.log" | sort -u | head -30 || true
[[ $st -eq 0 ]] || exit "$st"
app=$(ls -d "$PROVA"/dd/Build/Products/Release-iphoneos/*.app | head -1)
mkdir -p "$PROVA/apps"
ditto -c -k --keepParent "$app" "$PROVA/apps/$mode.zip"
echo "app: $(du -sk "$app" | cut -f1) KB; zip: $(du -k "$PROVA/apps/$mode.zip" | cut -f1) KB; executável: $(stat -f %z "$app/$(basename "$app" .app)") bytes"

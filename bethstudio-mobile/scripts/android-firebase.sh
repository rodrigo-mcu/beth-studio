#!/bin/bash
# Publishes a signed release APK of the Beth Studio Android app
# (bethstudio-mobile) to MCU's Firebase App Distribution, the same Firebase
# project the Mobi Android app uses ("sistema-mcu-inte", project number
# 475776412699). Testers get it in the Firebase "App Tester" app; no Google
# Play account is needed.
#
# Runs on the Mac (or any machine with python3, openssl and network), using
# the App Distribution REST API through firebase_distribute.py. Nothing goes
# through the repo: the service account, project number and Beth Studio app id
# stay in ~/credenciais-google/ (see "Secrets and signing" in AGENTS.md).
#
# Credentials read (never printed):
#   ~/credenciais-google/firebase.env            FIREBASE_JSON_KEY (default
#     ~/credenciais-google/play-deploy.json) and FIREBASE_PROJECT_NUMBER,
#     shared with the Mobi Android deploy.
#   ~/credenciais-google/firebase-bethstudio.env FIREBASE_APP_ID for the Beth
#     Studio Android app (package br.com.mcu.bethstudio) registered in that
#     Firebase project; FIREBASE_GROUPS is the default tester group.
#   FIREBASE_ENV_FILE overrides the Beth Studio env file path.
# The service account needs "Firebase App Distribution Admin" on the project
# and the Firebase App Distribution API enabled.
#
# Usage (on the Mac, also over ssh):
#   bethstudio-mobile/scripts/android-firebase.sh --releases
#   bethstudio-mobile/scripts/android-firebase.sh --list-groups
#   CONFIRMO_UPLOAD=1 scripts/android-firebase.sh \
#     --apk /usr/local/mcu/_backup/bethstudio-android/BethStudio-1.0.0-1.apk \
#     [--groups internos] [--testers a@x.com,b@y.com] [--notes "..."] [--keep 3]
#
# --apk is the file built by android-release.sh. Bump android.versionCode in
# app.json for every distributed APK, or App Tester shows the new release as
# the same version and the phone does not offer the update. Uploading needs
# CONFIRMO_UPLOAD=1. By default no release is deleted; --keep N (N > 0) deletes
# the older ones of the Beth Studio app after distributing, keeping the newest N.
# The Mobi app id (firebase.env) is refused.
set -euo pipefail
export PATH="$PATH:/opt/homebrew/bin"

here="$(cd "$(dirname "$0")" && pwd)"
repo_root="$(cd "$here/../.." && pwd)"
py="$here/firebase_distribute.py"
apk=""
groups_arg=""
testers=""
notes=""
keep=0
do_releases=false
do_list_groups=false
do_upload=false

usage() { sed -n '2,/^set -euo/{/^set /d;p;}' "$0" | sed 's/^# \{0,1\}//'; }
die() { echo "ERRO: $*" >&2; exit 1; }

while [ $# -gt 0 ]; do
  case "$1" in
    --apk) apk="${2:?}"; shift;;
    --groups) groups_arg="${2:?}"; shift;;
    --testers) testers="${2:?}"; shift;;
    --notes) notes="${2:?}"; shift;;
    --keep) keep="${2:?}"; shift;;
    --releases) do_releases=true;;
    --list-groups) do_list_groups=true;;
    -h|--help) usage; exit 0;;
    *) die "argumento desconhecido: $1 (veja --help)";;
  esac
  shift
done
if [ -n "$apk" ]; then do_upload=true; fi
$do_releases || $do_list_groups || $do_upload || die "informe --apk <arquivo> (ou --releases, --list-groups; veja --help)"

shared_env="$HOME/credenciais-google/firebase.env"
beth_env="${FIREBASE_ENV_FILE:-$HOME/credenciais-google/firebase-bethstudio.env}"
unset FIREBASE_APP_ID FIREBASE_GROUPS
[ -f "$shared_env" ] && { set -a; . "$shared_env"; set +a; }
# firebase.env is the Mobi app's: never let its app id/group leak into the Beth Studio upload.
mobi_app_id="${FIREBASE_APP_ID:-}"
unset FIREBASE_APP_ID FIREBASE_GROUPS
[ -f "$beth_env" ] || die "arquivo de credenciais ausente: $beth_env"
set -a; . "$beth_env"; set +a

export FIREBASE_JSON_KEY="${FIREBASE_JSON_KEY:-$HOME/credenciais-google/play-deploy.json}"
[ -f "$FIREBASE_JSON_KEY" ] || die "service account não encontrada (FIREBASE_JSON_KEY)."
case "$FIREBASE_JSON_KEY" in "$repo_root"/*) die "a service account não pode ficar dentro do repositório" ;; esac
[ -n "${FIREBASE_PROJECT_NUMBER:-}" ] || die "defina FIREBASE_PROJECT_NUMBER em $shared_env."
[ -n "${FIREBASE_APP_ID:-}" ] || die "defina o FIREBASE_APP_ID do Beth Studio (package br.com.mcu.bethstudio) em $beth_env."
# Releases get uploaded and deleted under this app id: it must never be the Mobi app's.
[ "$FIREBASE_APP_ID" != "$mobi_app_id" ] || die "o FIREBASE_APP_ID de $beth_env é o do app Mobi: use o do Beth Studio."
case "$FIREBASE_APP_ID" in "1:$FIREBASE_PROJECT_NUMBER:android:"?*) ;; *) die "FIREBASE_APP_ID não é um app Android do projeto $FIREBASE_PROJECT_NUMBER." ;; esac
export FIREBASE_PROJECT_NUMBER FIREBASE_APP_ID

command -v python3 >/dev/null || die "python3 não encontrado no PATH."
command -v openssl >/dev/null || die "openssl não encontrado no PATH."
echo ">> app $FIREBASE_APP_ID | credencial: $(basename "$FIREBASE_JSON_KEY") (conteúdo não impresso)"

$do_releases && python3 "$py" releases
$do_list_groups && python3 "$py" groups

if $do_upload; then
  [ -f "$apk" ] || die "APK não encontrado: $apk"
  [ "${CONFIRMO_UPLOAD:-}" = "1" ] || die "o envio exige CONFIRMO_UPLOAD=1."
  [ -n "$groups_arg" ] || groups_arg="${FIREBASE_GROUPS:-}"
  [ -n "$groups_arg$testers" ] || die "informe --groups/--testers (ou FIREBASE_GROUPS no $beth_env): sem destino o release não é distribuído."
  python3 "$py" distribute --apk "$apk" --groups "$groups_arg" --testers "$testers" --notes "$notes" --keep "$keep"
  echo "OK: enviado ao Firebase App Distribution."
fi

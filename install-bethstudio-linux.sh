#!/bin/bash
# Compila e instala o Beth Studio no Linux em modo servidor (sem janela, sem
# bandeja), na pasta do usuário e sem sudo. Detalhes: docs/LINUX.md.
#
# Uso (na raiz do repositório, no próprio Linux):
#   ./install-bethstudio-linux.sh                 # compila tudo, instala e liga o serviço
#   ./install-bethstudio-linux.sh --skip-frontend # reusa frontend/dist
#   ./install-bethstudio-linux.sh --skip-rust     # reusa host e CLI já compilados
#   ./install-bethstudio-linux.sh --no-service    # só instala os programas
#   ./install-bethstudio-linux.sh --ponte         # também liga a ponte de agentes e
#                                                 # registra o servidor MCP no Claude Code
#
# Variáveis:
#   BETHSTUDIO_PREFIX          pasta de instalação (padrão: ~/bethstudio)
#   BETHSTUDIO_PORT            porta da página em 127.0.0.1 (padrão: 47830)
#   BETHSTUDIO_RUST_TOOLCHAIN  toolchain nightly do cargo (padrão: nightly, senão o
#                              primeiro nightly-* instalado)
#
# O serviço é do usuário (systemd --user): host e Studio sobem sozinhos com
# o computador se o "linger" estiver ligado (loginctl show-user $USER -p Linger).
# Parar o serviço para só o Studio; o host e os terminais continuam (KillMode=process).
set -euo pipefail

root="$(cd "$(dirname "$0")" && pwd)"
web="$root/bethstudio-web"
frontend="$web/frontend"
prefix="${BETHSTUDIO_PREFIX:-$HOME/bethstudio}"
port="${BETHSTUDIO_PORT:-47830}"
unit_dir="${XDG_CONFIG_HOME:-$HOME/.config}/systemd/user"
unit="$unit_dir/bethstudio.service"

skip_frontend=0
skip_rust=0
no_service=0
do_ponte=0
for arg in "$@"; do
  case "$arg" in
    --skip-frontend) skip_frontend=1 ;;
    --skip-rust) skip_rust=1 ;;
    --no-service) no_service=1 ;;
    --ponte) do_ponte=1 ;;
    -h|--help) sed -n '2,23p' "$0"; exit 0 ;;
    *) echo "opção desconhecida: $arg" >&2; exit 2 ;;
  esac
done

[[ "$(uname -s)" == "Linux" ]] || { echo "este script só roda no Linux" >&2; exit 1; }
need() { command -v "$1" >/dev/null 2>&1 || { echo "falta: $1" >&2; exit 1; }; }
need go

half=$(( $(nproc) / 2 ))
[[ "$half" -lt 1 ]] && half=1
export GOMAXPROCS="${GOMAXPROCS:-$half}"

# --- frontend ---------------------------------------------------------------
if [[ "$skip_frontend" -eq 0 ]]; then
  echo "==> frontend (pnpm)"
  need node
  pnpm_cmd=(pnpm)
  command -v pnpm >/dev/null 2>&1 || pnpm_cmd=(corepack pnpm)
  (
    cd "$frontend"
    nice "${pnpm_cmd[@]}" install --frozen-lockfile
    nice "${pnpm_cmd[@]}" build
  )
fi
[[ -f "$frontend/dist/index.html" && -f "$frontend/dist/phone/index.html" ]] || {
  echo "frontend/dist incompleto: rode sem --skip-frontend" >&2; exit 1; }

# --- host + CLI (Rust) ------------------------------------------------------
rel="$root/upstream-wezterm/target/release"
if [[ "$skip_rust" -eq 0 ]]; then
  echo "==> host e CLI (cargo release)"
  # O "+toolchain" só existe no cargo do rustup (o da distribuição não aceita).
  cargo_bin="${CARGO_HOME:-$HOME/.cargo}/bin/cargo"
  [[ -x "$cargo_bin" ]] || { need cargo; cargo_bin=cargo; }
  tc="${BETHSTUDIO_RUST_TOOLCHAIN:-nightly}"
  if ! "$cargo_bin" "+$tc" --version >/dev/null 2>&1; then
    alt=$(ls "${RUSTUP_HOME:-$HOME/.rustup}/toolchains" 2>/dev/null | grep '^nightly' | sort | tail -1 || true)
    [[ -n "$alt" ]] || { echo "falta um toolchain nightly do Rust (rustup toolchain install nightly)" >&2; exit 1; }
    tc="$alt"
  fi
  (
    cd "$root/upstream-wezterm"
    nice "$cargo_bin" "+$tc" build --release -p wezterm -p wezterm-mux-server -j "$half"
  )
fi
for b in bethstudio bethstudio-host; do
  [[ -x "$rel/$b" ]] || { echo "falta $rel/$b" >&2; exit 1; }
done

# --- Studio (Go, sem cgo) ---------------------------------------------------
echo "==> Studio (go build)"
dst="$web/webui/dist"
mkdir -p "$dst"
find "$dst" -mindepth 1 ! -name .gitkeep -exec rm -rf {} +
cp -R "$frontend/dist/." "$dst/"
commit=$(git -C "$root" rev-parse --short=8 HEAD 2>/dev/null || echo "?")
(
  cd "$web"
  CGO_ENABLED=0 nice go build -trimpath \
    -ldflags "-s -w -X main.buildTime=$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
    -o "$web/bethstudio-web.linux" .
)
grep -a -q 'Abrindo Beth Studio' "$web/bethstudio-web.linux" || {
  echo "bethstudio-web compilado sem a página embutida" >&2; exit 1; }

# --- instalar ---------------------------------------------------------------
# Cópia + mv: troca o arquivo sem mexer no que está rodando (o processo antigo
# segue com o arquivo velho até reiniciar).
echo "==> instalando em $prefix/bin (commit $commit)"
mkdir -p "$prefix/bin"
install_bin() {
  cp -f "$1" "$prefix/bin/.$2.new"
  chmod 755 "$prefix/bin/.$2.new"
  mv -f "$prefix/bin/.$2.new" "$prefix/bin/$2"
}
install_bin "$web/bethstudio-web.linux" bethstudio-web
install_bin "$rel/bethstudio" bethstudio
install_bin "$rel/bethstudio-host" bethstudio-host
rm -f "$web/bethstudio-web.linux"

if [[ "$no_service" -eq 1 ]]; then
  echo "==> pronto (sem serviço). Para rodar: $prefix/bin/bethstudio-web --server --port $port"
  exit 0
fi

# --- serviço do usuário -----------------------------------------------------
need systemctl
mkdir -p "$unit_dir"
cat > "$unit.new" <<EOF
# Beth Studio em modo servidor (install-bethstudio-linux.sh; docs/LINUX.md).
[Unit]
Description=Beth Studio (host dos terminais e Studio em modo servidor)

[Service]
Type=simple
ExecStart=$prefix/bin/bethstudio-web --server --port $port
WorkingDirectory=%h
Environment=PATH=%h/.local/bin:%h/bin:/usr/local/bin:/usr/bin:/bin
# O host e os terminais vivem fora do Studio: parar ou reiniciar o serviço
# não fecha nenhum terminal.
KillMode=process
Restart=on-failure
RestartSec=5

[Install]
WantedBy=default.target
EOF
mv -f "$unit.new" "$unit"
systemctl --user daemon-reload
systemctl --user enable bethstudio.service >/dev/null
systemctl --user restart bethstudio.service
data="${XDG_CONFIG_HOME:-$HOME/.config}/bethstudio"
for _ in $(seq 1 40); do [[ -f "$data/studio-url" ]] && break; sleep 0.25; done
systemctl --user --no-pager --lines=0 status bethstudio.service || true

if [[ "$(loginctl show-user "$USER" -p Linger --value 2>/dev/null || echo no)" != "yes" ]]; then
  echo "AVISO: o linger está desligado; o serviço só roda com você logado."
  echo "       Para subir com o computador: sudo loginctl enable-linger $USER"
fi

# --- ponte de agentes (opcional) --------------------------------------------
if [[ "$do_ponte" -eq 1 ]]; then
  echo "==> ponte de agentes"
  tok=$(cat "$data/studio-token" 2>/dev/null || true)
  if [[ -n "$tok" ]] && command -v curl >/dev/null 2>&1; then
    curl -fsS -X POST -H "X-BethStudio-Token: $tok" -H "Origin: http://127.0.0.1:$port" \
      -H 'Content-Type: application/json' -d '{"enabled":true}' \
      "http://127.0.0.1:$port/api/ponte/enable" >/dev/null && echo "ponte ligada"
  fi
  if command -v claude >/dev/null 2>&1; then
    if claude mcp get beth-ponte >/dev/null 2>&1; then
      echo "beth-ponte já registrado no Claude Code"
    else
      claude mcp add --scope user beth-ponte -- "$prefix/bin/bethstudio-web" ponte-mcp
    fi
  else
    echo "Claude Code não encontrado; registre depois com:"
    echo "  claude mcp add --scope user beth-ponte -- $prefix/bin/bethstudio-web ponte-mcp"
  fi
fi

echo
echo "==> Beth Studio rodando na porta 127.0.0.1:$port deste computador."
echo "    O endereço com o token está em $data/studio-url (só você lê)."
echo "    De outro PC: ssh -N -L $port:127.0.0.1:$port $USER@$(hostname -I 2>/dev/null | awk '{print $1}')"
echo "    e abra o endereço do arquivo no navegador desse PC."

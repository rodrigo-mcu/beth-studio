# release.ps1 - gera os arquivos de um release do Beth Studio (Windows x64).
#
#   .\release.ps1 -Version 0.2.0                 # build completo + testes + pacotes em dist\release\
#   .\release.ps1 -Version 0.2.0 -SkipHost       # reaproveita bethstudio.exe / bethstudio-host.exe ja' compilados
#   .\release.ps1 -Version 0.2.0 -SkipTests      # (nao recomendado)
#   .\release.ps1 -Version 0.2.0 -Tag            # tambem cria a tag git v0.2.0 (local, nao envia)
#
# Saida em dist\release\:
#   BethStudio-Setup.exe                    instalador de um arquivo so' (o que a maioria baixa)
#   BethStudio-<ver>-windows-x64.zip        versao portatil: descompacte e use
#   BethStudio-ui-<ver>.zip                 so' a interface; ui.json traz version, requires_api e o SHA-256 de cada arquivo
#   bethstudio-proxy-linux-<arch>.tar.gz    servidor do celular (amd64 e arm64) com as licencas, para quem instala a' mao
#   SHA256SUMS.txt                          somas de verificacao (o Studio confere isto antes de instalar)
#   RELEASE_NOTES.md                        texto da versao (a partir do CHANGELOG.md)
#
# A pasta de compilacao do Rust e' a do CARGO_TARGET_DIR; sem ele, upstream-wezterm\target.
#
# Nada aqui envia coisa para a internet. Publicar no site e' o publish-site.ps1 (RELEASING.md).
# Roda em prioridade BelowNormal para nao travar a maquina.
param(
    [Parameter(Mandatory = $true)][string]$Version,
    [switch]$SkipHost,
    [switch]$SkipTests,
    [switch]$AllowDirty,
    [switch]$Tag
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
$Root = $PSScriptRoot
try { (Get-Process -Id $PID).PriorityClass = 'BelowNormal' } catch {}

function Step([string]$m) { Write-Host "`n== $m" -ForegroundColor Cyan }
function Run([string]$what, [scriptblock]$cmd) {
    & $cmd
    if ($LASTEXITCODE -ne 0) { throw "$what falhou (exit $LASTEXITCODE)" }
}

if ($Version -notmatch '^\d+\.\d+\.\d+(-[0-9A-Za-z.]+)?$') { throw "Versao '$Version' invalida: use 0.2.0 ou 0.2.0-rc.1" }

Step "Conferindo o repositorio"
$dirty = git -C $Root status --porcelain
if ($dirty -and -not $AllowDirty) { throw "Ha alteracoes nao commitadas. Commite (ou use -AllowDirty para um teste):`n$dirty" }
# No GitHub Actions o build e' disparado pela propria tag: ela precisa existir.
if (-not $env:GITHUB_ACTIONS -and (git -C $Root tag --list "v$Version")) { throw "A tag v$Version ja' existe." }
$commit = (git -C $Root rev-parse --short HEAD).Trim()

$perl = 'C:\Strawberry\perl\bin'
if (Test-Path $perl) { $env:PATH = "$perl;" + $env:PATH }

# A versao que o Windows mostra nas propriedades do host, da CLI e do instalador (version_info.rs).
$env:BETHSTUDIO_VERSION = $Version

# Os programas em Rust guardam o caminho de cada arquivo compilado. Troca as pastas desta maquina
# por nomes fixos; quando duas servem, vale a ultima. Por CARGO_ENCODED_RUSTFLAGS porque o
# RUSTFLAGS nao aceita pasta com espaco; o cargo usa so' um dos dois, entao o RUSTFLAGS entra junto.
$cargoHome = if ($env:CARGO_HOME) { $env:CARGO_HOME } else { Join-Path $env:USERPROFILE '.cargo' }
$rustupHome = if ($env:RUSTUP_HOME) { $env:RUSTUP_HOME } else { Join-Path $env:USERPROFILE '.rustup' }
$sep = [string][char]0x1f
$flags = @(if ($env:CARGO_ENCODED_RUSTFLAGS) { $env:CARGO_ENCODED_RUSTFLAGS -split $sep } elseif ($env:RUSTFLAGS) { $env:RUSTFLAGS.Trim() -split '\s+' })
$own = @("--remap-path-prefix=$env:USERPROFILE=home", "--remap-path-prefix=$Root=beth-studio",
    "--remap-path-prefix=$cargoHome=cargo", "--remap-path-prefix=$rustupHome=rustup",
    '-Clink-arg=/PDBALTPATH:%_PDB%')
$env:CARGO_ENCODED_RUSTFLAGS = (@($flags | Where-Object { $own -notcontains $_ }) + $own) -join $sep

# O mesmo para o codigo C das dependencias (libssh2): o cl.exe le opcoes do CL. Trocar o CL nao faz
# o cargo recompilar; numa pasta de compilacao antiga, rode antes: cargo clean --release -p libssh2-sys
$trim = '"/d1trimfile:{0}\\"' -f $env:USERPROFILE
if (-not "$env:CL".Contains($trim)) { $env:CL = "$env:CL $trim".Trim() }

function Assert-NoLocalPath([string[]]$Files) {
    $latin = [System.Text.Encoding]::GetEncoding(28591)
    $needles = foreach ($dir in $env:USERPROFILE, $Root) {
        foreach ($d in $dir, $dir.Replace('\', '/'), $dir.Replace('\', '\\')) { $d; $latin.GetString([System.Text.Encoding]::Unicode.GetBytes($d)) }
    }
    $bad = @(foreach ($f in $Files) {
        $text = $latin.GetString([System.IO.File]::ReadAllBytes($f))
        foreach ($n in $needles) {
            $at = $text.IndexOf($n, [System.StringComparison]::OrdinalIgnoreCase)
            if ($at -ge 0) { '{0}: {1}' -f (Split-Path -Leaf $f), ($text.Substring($at, [Math]::Min(160, $text.Length - $at)) -replace '[^\x20-\x7e]', '.'); break }
        }
    })
    if ($bad) { throw "Programa com o caminho de uma pasta desta maquina:`n$($bad -join "`n")" }
}

$target = if ($env:CARGO_TARGET_DIR) { $env:CARGO_TARGET_DIR } else { Join-Path $Root 'upstream-wezterm\target' }
$dist = Join-Path $target 'release'
$web = Join-Path $Root 'bethstudio-web'
$out = Join-Path $Root 'dist\release'
if (Test-Path $out) { Remove-Item -Recurse -Force $out }
New-Item -ItemType Directory -Force $out | Out-Null

# A interface embutida (webui\dist) precisa existir antes dos testes do Go: alguns a leem.
Step "Compilando o Studio (Go + React) versao $Version"
Push-Location $web
try { Run 'build.ps1' { powershell -NoProfile -ExecutionPolicy Bypass -File .\build.ps1 -Version $Version } } finally { Pop-Location }

if (-not $SkipTests) {
    Step "Testes"
    Push-Location $web
    try { Run 'go test' { go test -count=1 ./... } } finally { Pop-Location }
    Push-Location (Join-Path $web 'frontend')
    try {
        if (Get-Command pnpm -ErrorAction SilentlyContinue) { Run 'pnpm install' { pnpm install --frozen-lockfile }; Run 'pnpm test' { pnpm test } }
        else { Run 'pnpm install' { corepack pnpm install --frozen-lockfile }; Run 'pnpm test' { corepack pnpm test } }
    } finally { Pop-Location }
    Push-Location (Join-Path $Root 'upstream-wezterm')
    try { Run 'cargo test wtinator' { cargo +nightly test -p wtinator --lib } } finally { Pop-Location }
}

if (-not $SkipHost) {
    Step "Compilando host e CLI (Rust, demora)"
    Push-Location (Join-Path $Root 'upstream-wezterm')
    try { Run 'cargo build' { cargo +nightly build --release -p wezterm -p wezterm-mux-server } } finally { Pop-Location }
}
foreach ($n in 'bethstudio.exe', 'bethstudio-host.exe') {
    if (-not (Test-Path (Join-Path $dist $n))) { throw "Falta $dist\$n (compile sem -SkipHost)." }
}

Step "Juntando as licencas das dependencias"
$lic = Join-Path $out 'licenses'
Run 'collect-licenses' { python -I (Join-Path $Root 'tools\collect-licenses.py') $lic }
Copy-Item (Join-Path $lic 'THIRD-PARTY-LICENSES.txt') (Join-Path $dist 'THIRD-PARTY-LICENSES.txt') -Force

Step "Empacotando o instalador"
Run 'pack' { powershell -NoProfile -ExecutionPolicy Bypass -File (Join-Path $Root 'pack-bethstudio-setup.ps1') -Dist $dist }
Copy-Item (Join-Path $Root 'dist\BethStudio-Setup.exe') (Join-Path $out 'BethStudio-Setup.exe')

Step "Montando o zip portatil"
$stage = Join-Path $out "BethStudio-$Version"
New-Item -ItemType Directory -Force $stage | Out-Null
foreach ($n in 'bethstudio.exe', 'bethstudio-host.exe', 'bethstudio-web.exe', 'bethstudio-tool.exe', 'bethstudio-ponte-linux-amd64', 'OpenConsole.exe', 'conpty.dll') {
    $p = Join-Path $dist $n
    if (-not (Test-Path $p)) { throw "Falta $p" }
    Copy-Item $p $stage
}
foreach ($n in 'LICENSE.md', 'NOTICE.md') { Copy-Item (Join-Path $Root $n) $stage }
Copy-Item (Join-Path $Root 'docs\THIRD-PARTY-NOTICES.md') $stage
Copy-Item -Recurse $lic (Join-Path $stage 'licenses')
Copy-Item (Join-Path $Root 'upstream-wezterm\LICENSE.md') (Join-Path $stage 'licenses\WezTerm-LICENSE.md')
Step "Conferindo se os programas levam o caminho desta maquina"
$programs = @(Get-ChildItem $stage -File | Where-Object { $_.Extension -ne '.md' } | ForEach-Object { $_.FullName })
$programs += Join-Path $out 'BethStudio-Setup.exe'
$programs += @(Get-ChildItem (Join-Path $web 'vpsinstall\bins') -File | ForEach-Object { $_.FullName })
Assert-NoLocalPath $programs
Compress-Archive -Path $stage -DestinationPath (Join-Path $out "BethStudio-$Version-windows-x64.zip") -CompressionLevel Optimal
Remove-Item -Recurse -Force $stage

Step "Pacote so' da interface"
$uiStage = Join-Path $out 'ui-stage'
New-Item -ItemType Directory -Force $uiStage | Out-Null
Copy-Item -Recurse (Join-Path $web 'frontend\dist\*') $uiStage
$apiLevel = [int](Select-String -Path (Join-Path $web 'uiroot.go') -Pattern '^const apiLevel = (\d+)').Matches[0].Groups[1].Value
$files = [ordered]@{}
Get-ChildItem -Recurse -File $uiStage | Sort-Object FullName | ForEach-Object {
    $rel = $_.FullName.Substring($uiStage.Length + 1).Replace('\', '/')
    $files[$rel] = (Get-FileHash -Algorithm SHA256 $_.FullName).Hash.ToLower()
}
$manifest = [ordered]@{ version = $Version; requires_api = $apiLevel; commit = $commit; files = $files }
$utf8 = New-Object System.Text.UTF8Encoding $false
[System.IO.File]::WriteAllText((Join-Path $uiStage 'ui.json'), (($manifest | ConvertTo-Json -Depth 6) + "`n"), $utf8)
Compress-Archive -Path (Join-Path $uiStage '*') -DestinationPath (Join-Path $out "BethStudio-ui-$Version.zip") -CompressionLevel Optimal
Remove-Item -Recurse -Force $uiStage

Step "Servidor do celular (Linux)"
# Com as licencas junto: a BSD e a MPL exigem que elas acompanhem o programa.
Run 'pacote do proxy' { python -I (Join-Path $Root 'tools\collect-licenses.py') --proxy (Join-Path $web 'vpsinstall\bins') $out }

Step "Conferindo as licencas dentro dos pacotes"
$packages = @("BethStudio-$Version-windows-x64.zip", 'bethstudio-proxy-linux-amd64.tar.gz', 'bethstudio-proxy-linux-arm64.tar.gz') | ForEach-Object { Join-Path $out $_ }
Run 'licencas dos pacotes' { python -I (Join-Path $Root 'tools\collect-licenses.py') --check @packages }

Step "Notas e somas de verificacao"
$cl = Get-Content (Join-Path $Root 'CHANGELOG.md') -Raw -Encoding UTF8
# Primeiro o bloco da versao: o [Unreleased] vem antes dele no arquivo e costuma estar vazio.
$body = ''
foreach ($name in $Version, 'Unreleased') {
    $m = [regex]::Match($cl, "(?ms)^## \[$([regex]::Escape($name))\][^\n]*\n(.*?)(?=^## \[|\z)")
    if ($m.Success) { $body = $m.Groups[1].Value.Trim() }
    if ($body) { break }
}
if (-not $body) { throw "CHANGELOG.md sem notas para a versao $Version" }
@"
# Beth Studio $Version

$body

## Install

**Windows:** download **BethStudio-Setup.exe**, run it and click *Instalar* (Install). Prefer no installer? Use ``BethStudio-$Version-windows-x64.zip``: unzip it and open ``bethstudio-web.exe``.
Requires Windows 10/11 with the Microsoft Edge WebView2 Runtime (already included in current Windows).

Free and open source, under the MIT License (``LICENSE.md``). Source: https://github.com/rodrigo-mcu/beth-studio. Check the files against ``SHA256SUMS.txt``. Third-party credits are in ``NOTICE.md``, ``THIRD-PARTY-NOTICES.md`` and the ``licenses`` folder.

Official site: https://bethstudio.dev/
"@ | Set-Content -Encoding UTF8 (Join-Path $out 'RELEASE_NOTES.md')

$sums = Get-ChildItem $out -File | Where-Object { $_.Name -match '\.(exe|zip|tar\.gz)$' } | Sort-Object Name | ForEach-Object {
    '{0}  {1}' -f (Get-FileHash -Algorithm SHA256 $_.FullName).Hash.ToLower(), $_.Name
}
$sums | Set-Content -Encoding ASCII (Join-Path $out 'SHA256SUMS.txt')

if ($Tag) {
    git -C $Root tag -a "v$Version" -m "Beth Studio $Version"
    Write-Host "Tag v$Version criada (local)."
}

Write-Host "`nPronto: $out" -ForegroundColor Green
Get-ChildItem $out -File | ForEach-Object { '  {0,-45} {1,10:N1} MB' -f $_.Name, ($_.Length / 1MB) }
Write-Host "`nProximo passo: RELEASING.md (testar o instalador numa pasta limpa e publicar com publish-site.ps1)."

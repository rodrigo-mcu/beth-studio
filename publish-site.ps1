# publish-site.ps1 - publica uma versao do Beth Studio em bethstudio.dev.
#
#   .\publish-site.ps1 -Version 0.9.0             # ensaio: confere tudo e monta dist\site, nao envia nada
#   .\publish-site.ps1 -Version 0.9.0 -Publish    # envia os arquivos, confere de fora e publica o site
#   .\publish-site.ps1 -SiteOnly [-Publish]       # so' as paginas, sem versao nova
#
# Antes: .\release.ps1 -Version 0.9.0 (e o .dmg assinado do Mac copiado para dist\release).
#
# Ordem de proposito: primeiro os arquivos, depois a conferencia pelo endereco publico e so' entao
# o site. Se algo falhar no meio, ninguem ve a versao nova.
#
# Credenciais: nenhuma neste repositorio. O rclone usa o remoto configurado nesta maquina (token R2
# "Object Read & Write" so' do bucket) e o wrangler usa `wrangler login` ou CLOUDFLARE_API_TOKEN +
# CLOUDFLARE_ACCOUNT_ID no ambiente ("Cloudflare Pages: Edit"). Sem o ambiente, le a pasta
# %APPDATA%\bethstudio-publicar: pages-token.dpapi e account-id.txt. Veja RELEASING.md.
[CmdletBinding(DefaultParameterSetName = 'Version')]
param(
    [Parameter(Mandatory = $true, ParameterSetName = 'Version')][string]$Version,
    [Parameter(Mandatory = $true, ParameterSetName = 'SiteOnly')][switch]$SiteOnly,
    [switch]$Publish,
    [string]$From = '',
    [string]$Site = '',
    [string]$Stage = '',
    [string]$RcloneRemote = 'r2-bethstudio',
    [string]$Bucket = 'bethstudio-downloads',
    [string]$PagesProject = 'bethstudio-site'
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
$Root = $PSScriptRoot
if (-not $From) { $From = Join-Path $Root 'dist\release' }
if (-not $Site) { $Site = Join-Path $Root 'site' }
if (-not $Stage) { $Stage = Join-Path $Root 'dist\site' }
$FilesBase = 'https://baixar.bethstudio.dev'
$SiteBase = 'https://bethstudio.dev'
$utf8 = New-Object System.Text.UTF8Encoding $false

function Step([string]$m) { Write-Host "`n== $m" -ForegroundColor Cyan }
function Hash([string]$p) {
    # .NET direto: o Get-FileHash some no PowerShell 5.1 aberto de dentro do 7.
    $sha = [System.Security.Cryptography.SHA256]::Create()
    $fs = [System.IO.File]::OpenRead((Resolve-Path -LiteralPath $p).ProviderPath)
    try { return ([System.BitConverter]::ToString($sha.ComputeHash($fs)) -replace '-', '').ToLower() }
    finally { $fs.Dispose(); $sha.Dispose() }
}
function SemKey([string]$v) {
    # 0.9.0-rc.1 vem antes de 0.9.0
    $core, $pre = $v -split '-', 2
    $n = $core.Split('.') | ForEach-Object { '{0:D6}' -f [int]$_ }
    $tail = '~'
    if ($pre) { $tail = ($pre.Split('.') | ForEach-Object { if ($_ -match '^\d+$') { '{0:D6}' -f [int]$_ } else { $_ } }) -join '.' }
    return ($n -join '.') + '-' + $tail
}
function Newer([string]$a, [string]$b) { [string]::CompareOrdinal((SemKey $a), (SemKey $b)) -gt 0 }

$manifestPath = Join-Path $Site 'versions.json'
$redirectsPath = Join-Path $Site '_redirects'
$manifest = [System.IO.File]::ReadAllText($manifestPath) | ConvertFrom-Json
if ($manifest.schema -ne 1) { throw "versions.json: formato $($manifest.schema) desconhecido" }
$manifestText = [System.IO.File]::ReadAllText($manifestPath)
$redirectsText = [System.IO.File]::ReadAllText($redirectsPath)
$upload = @()

# O numero da conta da Cloudflare fica fora do repositorio. Confere antes de enviar qualquer coisa.
if ($Publish -and -not $env:CLOUDFLARE_ACCOUNT_ID) {
    $accountFile = Join-Path $env:APPDATA 'bethstudio-publicar\account-id.txt'
    if (Test-Path -LiteralPath $accountFile) { $env:CLOUDFLARE_ACCOUNT_ID = [System.IO.File]::ReadAllText($accountFile).Trim() }
    if ($env:CLOUDFLARE_ACCOUNT_ID -notmatch '^[0-9a-f]{32}$') {
        throw "Falta o ID da conta da Cloudflare: defina CLOUDFLARE_ACCOUNT_ID ou grave os 32 caracteres em $accountFile. Nada foi enviado."
    }
}

if (-not $SiteOnly) {
    if ($Version -notmatch '^\d+\.\d+\.\d+(-[0-9A-Za-z.]+)?$') { throw "Versao '$Version' invalida: use 0.9.0 ou 0.9.0-rc.1" }
    $pre = $Version.Contains('-')
    Step "Conferindo os arquivos de $Version"
    foreach ($r in $manifest.releases) {
        if (-not (Newer $Version $r.version)) { throw "O site ja' tem a $($r.version). A versao nova precisa ser maior." }
    }
    $mac = "BethStudio-$Version-macos-arm64.dmg"
    $names = @('BethStudio-Setup.exe', "BethStudio-$Version-windows-x64.zip", "BethStudio-ui-$Version.zip",
        'bethstudio-proxy-linux-amd64.tar.gz', 'bethstudio-proxy-linux-arm64.tar.gz')
    foreach ($n in $names) { if (-not (Test-Path -LiteralPath (Join-Path $From $n))) { throw "Falta $n em $From" } }
    $hasMac = Test-Path -LiteralPath (Join-Path $From $mac)
    if ($hasMac) { $names += $mac }
    elseif (-not $pre -and $redirectsText -notmatch '(?m)^/download/mac ') { throw "Falta $mac (o site ainda nao tem versao para Mac)." }
    else { Write-Warning "Sem $mac`: /download/mac continua na versao anterior." }

    $sumsPath = Join-Path $From 'SHA256SUMS.txt'
    $sums = @{}
    foreach ($l in [System.IO.File]::ReadAllLines($sumsPath)) {
        if ($l -match '^([0-9a-fA-F]{64})\s+\*?(\S+)$') { $sums[$Matches[2]] = $Matches[1].ToLower() }
    }
    $files = @()
    foreach ($n in $names) {
        $p = Join-Path $From $n
        $h = Hash $p
        if ($sums.ContainsKey($n)) { if ($sums[$n] -ne $h) { throw "$n nao confere com o SHA256SUMS.txt" } }
        elseif ($n -eq $mac) { $sums[$n] = $h }   # assinado no Mac, depois do release.ps1
        else { throw "$n nao esta' no SHA256SUMS.txt" }
        $files += [ordered]@{ name = $n; url = "$FilesBase/v$Version/$n"; size = (Get-Item -LiteralPath $p).Length; sha256 = $h }
        Write-Host "  $h  $n"
    }

    # Recusa libssh, libgit2/xdiff e copyleft nao aprovado, e pacote sem os avisos
    # (docs\LICENSE-NOTES.md). O instalador leva os mesmos programas do zip.
    $packages = @("BethStudio-$Version-windows-x64.zip", 'bethstudio-proxy-linux-amd64.tar.gz', 'bethstudio-proxy-linux-arm64.tar.gz') | ForEach-Object { Join-Path $From $_ }
    & python -I (Join-Path $Root 'tools\collect-licenses.py') --check @packages
    if ($LASTEXITCODE -ne 0) { throw 'As licencas dos pacotes nao passaram na conferencia. Nao publique.' }

    $sumsOut = Join-Path $From 'SHA256SUMS.txt'
    [System.IO.File]::WriteAllText($sumsOut, ((($names | Sort-Object | ForEach-Object { "$($sums[$_])  $_" }) -join "`n") + "`n"), $utf8)
    $files += [ordered]@{ name = 'SHA256SUMS.txt'; url = "$FilesBase/v$Version/SHA256SUMS.txt"; size = (Get-Item $sumsOut).Length; sha256 = (Hash $sumsOut) }
    $upload = $files

    $entry = [ordered]@{ version = $Version; published = (Get-Date -Format 'yyyy-MM-dd') }
    if ($pre) { $entry.prerelease = $true }
    $entry.files = $files
    # O site guarda so' a ultima versao (Rodrigo, 2027-01-01). Um teste (rc) nao tira a estavel do ar.
    $all = @($entry)
    if ($pre) { $all += @($manifest.releases | Where-Object { -not $_.version.Contains('-') } | Select-Object -First 1) }
    $manifestText = ([ordered]@{ schema = 1; releases = @($all) } | ConvertTo-Json -Depth 6).Replace("`r`n", "`n") + "`n"

    if (-not $pre) {
        $map = [ordered]@{
            'windows' = 'BethStudio-Setup.exe'; 'windows-zip' = "BethStudio-$Version-windows-x64.zip"
            'proxy-linux-amd64' = 'bethstudio-proxy-linux-amd64.tar.gz'; 'proxy-linux-arm64' = 'bethstudio-proxy-linux-arm64.tar.gz'
            'sha256sums' = 'SHA256SUMS.txt'
        }
        if ($hasMac) { $map['mac'] = $mac }
        $keep = @($redirectsText -split "`r?`n" | Where-Object { $_ -and -not ($_ -match '^/download/(\S+) ' -and $map.Contains($Matches[1])) })
        $lines = @($map.Keys | ForEach-Object { "/download/$_ $FilesBase/v$Version/$($map[$_]) 302" })
        $redirectsText = (($keep + $lines) -join "`n") + "`n"
    }
}

Step "Montando $Stage"
if (Test-Path -LiteralPath $Stage) { Remove-Item -Recurse -Force -LiteralPath $Stage }
New-Item -ItemType Directory -Force $Stage | Out-Null
Get-ChildItem -LiteralPath $Site | Where-Object { $_.Name -ne 'README.md' } | Copy-Item -Destination $Stage -Recurse
[System.IO.File]::WriteAllText((Join-Path $Stage 'versions.json'), $manifestText, $utf8)
[System.IO.File]::WriteAllText((Join-Path $Stage '_redirects'), $redirectsText, $utf8)
$checkArgs = @('-I', (Join-Path $Root 'tools\check-site.py'), $Stage)
if (-not ($SiteOnly -and -not $Publish)) { $checkArgs += '--publish' }
& python @checkArgs
if ($LASTEXITCODE -ne 0) { throw 'O site nao passou na conferencia.' }

if (-not $Publish) {
    Write-Host "`nEnsaio pronto em $Stage. Nada foi enviado. Repita com -Publish para publicar." -ForegroundColor Green
    return
}

if (-not $SiteOnly) {
    Step "Enviando os arquivos para v$Version/"
    foreach ($f in $upload) {
        # --immutable: uma versao publicada nunca e' trocada no lugar.
        & rclone copyto (Join-Path $From $f.name) "${RcloneRemote}:$Bucket/v$Version/$($f.name)" --immutable --s3-no-check-bucket --header-upload 'Cache-Control: public, max-age=31536000, immutable'
        if ($LASTEXITCODE -ne 0) { throw "rclone falhou em $($f.name). O site nao foi alterado." }
    }
    Step 'Conferindo pelo endereco publico'
    $tmp = Join-Path ([System.IO.Path]::GetTempPath()) ("bethstudio-check-" + [guid]::NewGuid().ToString('N'))
    try {
        foreach ($f in $upload) {
            Invoke-WebRequest -UseBasicParsing -Uri $f.url -OutFile $tmp
            if ((Hash $tmp) -ne $f.sha256) { throw "$($f.url) nao confere. O site nao foi alterado." }
            Write-Host "  ok  $($f.url)"
        }
    } finally { Remove-Item -Force -ErrorAction SilentlyContinue -LiteralPath $tmp }
}

Step 'Publicando o site'
# Chave "Pages: Edit" cifrada pelo Windows para este usuario (DPAPI), fora do repositorio. O ambiente tem preferencia.
$tokenFile = Join-Path $env:APPDATA 'bethstudio-publicar\pages-token.dpapi'
if (-not $env:CLOUDFLARE_API_TOKEN -and (Test-Path -LiteralPath $tokenFile)) {
    Add-Type -AssemblyName System.Security
    $env:CLOUDFLARE_API_TOKEN = [System.Text.Encoding]::UTF8.GetString([System.Security.Cryptography.ProtectedData]::Unprotect([System.IO.File]::ReadAllBytes($tokenFile), $null, 'CurrentUser'))
}
& npx --yes wrangler@4 pages deploy $Stage --project-name $PagesProject --branch main --commit-dirty=true
if ($LASTEXITCODE -ne 0) { throw 'wrangler falhou. O site continua como estava.' }
[System.IO.File]::WriteAllText($manifestPath, $manifestText, $utf8)
[System.IO.File]::WriteAllText($redirectsPath, $redirectsText, $utf8)

if (-not $SiteOnly) {
    $live = Invoke-RestMethod -UseBasicParsing -Uri "$SiteBase/versions.json?check=$([guid]::NewGuid().ToString('N'))"
    if (-not (@($live.releases) | Where-Object { $_.version -eq $Version })) {
        Write-Warning "$SiteBase/versions.json ainda nao mostra a $Version. Confira o dominio do projeto no Cloudflare Pages."
    } else {
        Write-Host "$SiteBase mostra a $Version." -ForegroundColor Green
        # So' depois de o site mostrar a nova: tira do bucket as pastas que a lista nao cita mais.
        $live_v = @($live.releases | ForEach-Object { "v$($_.version)" })
        $dirs = @(& rclone lsf "${RcloneRemote}:$Bucket" --dirs-only --s3-no-check-bucket)
        if ($LASTEXITCODE -ne 0) { Write-Warning 'Nao deu para listar as versoes antigas no bucket. Nada foi apagado.'; $dirs = @() }
        foreach ($d in $dirs) {
            $old = $d.TrimEnd('/')
            if ($old -notmatch '^v\d+\.\d+\.\d+(-[0-9A-Za-z.]+)?$' -or $live_v -contains $old) { continue }
            & rclone purge "${RcloneRemote}:$Bucket/$old" --s3-no-check-bucket
            if ($LASTEXITCODE -ne 0) { Write-Warning "Nao deu para apagar $old do bucket." } else { Write-Host "  apagada do site: $old" }
        }
    }
    Write-Host "Agora: commite site\versions.json e site\_redirects, e siga o passo 4 do RELEASING.md."
}

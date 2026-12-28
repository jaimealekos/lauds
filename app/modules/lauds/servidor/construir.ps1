# Compila el binario de Linux del servidor.
#
#   powershell -NoProfile -ExecutionPolicy Bypass -File servidor\construir.ps1
#
# El resultado queda en servidor/dist/lauds-linux-amd64, fuera de git por la
# regla dist/ del .gitignore.

$ErrorActionPreference = 'Stop'

$Raiz = $PSScriptRoot
Set-Location -LiteralPath $Raiz

# 1. El Go de esta máquina y sin bajarse otra cadena de herramientas. Si hay un
#    SDK de Go en la carpeta del usuario (donde lo deja golang.org/dl) se usa ese,
#    que puede no estar en el PATH; si no, el go del PATH.
Write-Host "== Paso 1: entorno =="
$SdkGo = Join-Path $env:USERPROFILE 'sdk\go1.27.1\bin'
if (Test-Path -LiteralPath $SdkGo) {
    Write-Host "   `$env:PATH = '$SdkGo;' + `$env:PATH"
    $env:PATH = "$SdkGo;$env:PATH"
}
if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
    Write-Host "ERROR en el paso 1 (entorno): no se encuentra go. Instala Go 1.27 o posterior y ponlo en el PATH." -ForegroundColor Red
    exit 1
}
Write-Host "   `$env:GOTOOLCHAIN = 'local'"
$env:GOTOOLCHAIN = 'local'

# 2. La compilación cruzada, estática y sin rutas de esta máquina.
New-Item -ItemType Directory -Force -Path (Join-Path $Raiz 'dist') | Out-Null
$OrdenBuild = "go build -trimpath -ldflags '-s -w' -o dist/lauds-linux-amd64 ./cmd/lauds-servidor"
Write-Host "== Paso 2: compilación =="
Write-Host "   `$env:CGO_ENABLED = '0'"
Write-Host "   `$env:GOOS = 'linux'"
Write-Host "   `$env:GOARCH = 'amd64'"
Write-Host "   $OrdenBuild"
$env:CGO_ENABLED = '0'
$env:GOOS = 'linux'
$env:GOARCH = 'amd64'
& go build -trimpath -ldflags '-s -w' -o dist/lauds-linux-amd64 ./cmd/lauds-servidor
if ($LASTEXITCODE -ne 0) {
    Write-Host ""
    Write-Host "ERROR en el paso 2 (compilación)." -ForegroundColor Red
    Write-Host "Orden que falló: $OrdenBuild" -ForegroundColor Red
    exit 1
}
Remove-Item Env:\CGO_ENABLED -ErrorAction SilentlyContinue
Remove-Item Env:\GOOS -ErrorAction SilentlyContinue
Remove-Item Env:\GOARCH -ErrorAction SilentlyContinue

# 3. Dónde ha quedado y cuánto ocupa.
$Binario = Join-Path $Raiz 'dist\lauds-linux-amd64'
Write-Host "== Paso 3: resultado =="
if (-not (Test-Path -LiteralPath $Binario)) {
    Write-Host "ERROR en el paso 3 (resultado): la compilación terminó bien pero no existe $Binario." -ForegroundColor Red
    exit 1
}
$Kb = [math]::Round((Get-Item -LiteralPath $Binario).Length / 1KB, 1)
Write-Host ""
Write-Host "Listo: $Binario ($Kb KB)"

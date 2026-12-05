# Construye lauds.exe para Windows con su icono dentro.
#
#   powershell -NoProfile -ExecutionPolicy Bypass -File windows\construir.ps1
#
# Da por hechas las dos cosas que se preparan aparte: el árbol de dependencias
# (vendor/ en la raíz, con `go work vendor`) y el icono (windows/lauds.ico, con
# `node herramientas/iconos.js`). El recurso y el ejecutable que salen
# de aquí van al .gitignore.
#
# rsrc se invoca SIN -manifest: con manifiesto el grupo de iconos pasaría a ser
# el 2 y la ventana de windows-ventana, que pide IconId 1, se quedaría sin
# icono.

$ErrorActionPreference = 'Stop'

$Raiz = $PSScriptRoot
Set-Location -LiteralPath $Raiz

# 1. El árbol de dependencias volcado por `go work vendor` en la raíz.
if (-not (Test-Path -LiteralPath (Join-Path (Split-Path $Raiz) 'vendor'))) {
    Write-Host "ERROR en el paso 1 (dependencias): falta vendor/ en la raíz del repositorio." -ForegroundColor Red
    Write-Host "Ejecuta 'go work vendor' en la raíz antes de construir." -ForegroundColor Red
    exit 1
}

# 2. El icono de lauds.
if (-not (Test-Path -LiteralPath (Join-Path $Raiz 'lauds.ico'))) {
    Write-Host "ERROR en el paso 2 (icono): falta windows/lauds.ico." -ForegroundColor Red
    Write-Host "Genérelo con 'node herramientas/iconos.js' antes de construir." -ForegroundColor Red
    exit 1
}

# 3. El recurso del icono (.syso), sin manifiesto.
$OrdenRsrc = 'go run github.com/akavel/rsrc -ico lauds.ico -arch amd64 -o rsrc_windows_amd64.syso'
Write-Host "== Paso 3: recurso del icono =="
Write-Host "   $OrdenRsrc"
& go run github.com/akavel/rsrc -ico lauds.ico -arch amd64 -o rsrc_windows_amd64.syso
if ($LASTEXITCODE -ne 0) {
    Write-Host ""
    Write-Host "ERROR en el paso 3 (recurso del icono)." -ForegroundColor Red
    Write-Host "Orden que falló: $OrdenRsrc" -ForegroundColor Red
    exit 1
}

# 4. La compilación. CGO_ENABLED a 0 para que no haga falta un compilador de C.
New-Item -ItemType Directory -Force -Path (Join-Path $Raiz 'dist') | Out-Null
# NTFS conserva las mayúsculas del fichero que sobrescribe: se borran el
# ejecutable viejo y el nuevo antes de compilar, para que salga «lauds.exe».
Remove-Item -LiteralPath (Join-Path $Raiz 'dist\Lauds.exe') -ErrorAction SilentlyContinue
Remove-Item -LiteralPath (Join-Path $Raiz 'dist\lauds.exe') -ErrorAction SilentlyContinue
$OrdenBuild = 'go build -mod=vendor -trimpath -ldflags "-H windowsgui -s -w" -o dist/lauds.exe .'
Write-Host "== Paso 4: compilación =="
Write-Host "   `$env:CGO_ENABLED = 0"
Write-Host "   $OrdenBuild"
$env:CGO_ENABLED = '0'
& go build -mod=vendor -trimpath -ldflags '-H windowsgui -s -w' -o dist/lauds.exe .
if ($LASTEXITCODE -ne 0) {
    Write-Host ""
    Write-Host "ERROR en el paso 4 (compilación)." -ForegroundColor Red
    Write-Host "Orden que falló: $OrdenBuild" -ForegroundColor Red
    exit 1
}
Remove-Item Env:\CGO_ENABLED -ErrorAction SilentlyContinue

# 5. Dónde ha quedado y cuánto ocupa.
$Exe = Join-Path $Raiz 'dist\lauds.exe'
if (-not (Test-Path -LiteralPath $Exe)) {
    Write-Host "ERROR en el paso 5 (resultado): la compilación terminó bien pero no existe $Exe." -ForegroundColor Red
    exit 1
}
$Kb = [math]::Round((Get-Item -LiteralPath $Exe).Length / 1KB, 1)
Write-Host ""
Write-Host "Listo: $Exe ($Kb KB)"

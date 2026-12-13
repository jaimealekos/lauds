# Despliega lauds.exe en el directorio diario de la aplicación de Windows.
#
#   powershell -NoProfile -ExecutionPolicy Bypass -File windows\desplegar.ps1
#   powershell -NoProfile -ExecutionPolicy Bypass -File windows\desplegar.ps1 -Destino D:\Apps\lauds
#
# Compila primero con windows/construir.ps1 y copia windows/dist/lauds.exe a la
# carpeta del ejecutable que se abre a diario. Esa carpeta es -Destino; si no se
# indica, la variable de entorno LAUDS_DESTINO; y si tampoco, %LOCALAPPDATA%\lauds.
#
# Del destino solo toca lauds.exe (y lauds.exe.viejo, el anterior apartado):
# nunca lauds.ini, lauds-estado.ini ni ningún otro fichero. Como Windows no deja
# sobrescribir un .exe en ejecución, primero se intenta borrar el actual; si está
# en uso, se renombra a lauds.exe.viejo y el cambio entra al cerrar y reabrir lauds.

param(
    [string]$Destino = ''
)

$ErrorActionPreference = 'Stop'

if (-not $Destino) { $Destino = $env:LAUDS_DESTINO }
if (-not $Destino) { $Destino = Join-Path $env:LOCALAPPDATA 'lauds' }

# Solo rutas absolutas (C:\..., C:/... o \\servidor\...). Lanzado desde Git Bash
# sin comillas, «D:\Apps\lauds» llega como «D:Appslauds», que Windows
# entiende como relativa a la unidad y crea una carpeta basura en D:\.
if ($Destino -notmatch '^([A-Za-z]:[\\/]|\\\\)') {
    Write-Host "ERROR: -Destino debe ser una ruta absoluta y ha llegado «$Destino»." -ForegroundColor Red
    Write-Host "Desde Bash, usa barras normales (D:/Apps/lauds) o pon la ruta entre comillas." -ForegroundColor Red
    exit 1
}

$Raiz = $PSScriptRoot
Set-Location -LiteralPath $Raiz

# 1. Compilar. Si falla, no se despliega nada: nunca un exe viejo.
$Construir = Join-Path $Raiz 'construir.ps1'
Write-Host "== Paso 1: compilación =="
& $Construir
if ($LASTEXITCODE -ne 0) {
    Write-Host ""
    Write-Host "ERROR en el paso 1 (compilación): construir.ps1 falló (código $LASTEXITCODE)." -ForegroundColor Red
    Write-Host "No se despliega: dist\lauds.exe podría ser de una compilación anterior." -ForegroundColor Red
    exit 1
}

$Origen = Join-Path $Raiz 'dist\lauds.exe'
if (-not (Test-Path -LiteralPath $Origen)) {
    Write-Host "ERROR en el paso 1 (compilación): no existe $Origen tras construir." -ForegroundColor Red
    exit 1
}

# 2. Preparar el destino: crearlo si falta y quitar un .viejo de una vez anterior.
Write-Host "== Paso 2: destino =="
Write-Host "   $Destino"
if (-not (Test-Path -LiteralPath $Destino)) {
    New-Item -ItemType Directory -Force -Path $Destino | Out-Null
}
$Viejo = Join-Path $Destino 'lauds.exe.viejo'
if (Test-Path -LiteralPath $Viejo) {
    try {
        Remove-Item -LiteralPath $Viejo -Force
    } catch {
        Write-Host "Aviso: no se pudo borrar $Viejo (sigue en uso); se deja como está: $($_.Exception.Message)" -ForegroundColor Yellow
    }
}

# 3. Reemplazar el exe actual. Primero se intenta borrar; si está en uso (no se
#    puede borrar), se renombra a lauds.exe.viejo y se avisa de que la versión
#    nueva entra al cerrar y reabrir lauds.
$ExeDestino = Join-Path $Destino 'lauds.exe'
Write-Host "== Paso 3: copia =="
if (Test-Path -LiteralPath $ExeDestino) {
    try {
        Remove-Item -LiteralPath $ExeDestino -Force
    } catch {
        try {
            Rename-Item -LiteralPath $ExeDestino -NewName 'lauds.exe.viejo' -Force
        } catch {
            Write-Host "ERROR en el paso 3: no se pudo apartar $ExeDestino (ni borrar ni renombrar)." -ForegroundColor Red
            Write-Host $_.Exception.Message -ForegroundColor Red
            exit 1
        }
        Write-Host "Aviso: lauds.exe estaba abierto; la versión nueva entrará al cerrarlo y volverlo a abrir." -ForegroundColor Yellow
    }
}
Copy-Item -LiteralPath $Origen -Destination $ExeDestino -Force

# 4. Verificar que la copia coincide con el origen.
Write-Host "== Paso 4: verificación =="
$HashOrigen = (Get-FileHash -LiteralPath $Origen -Algorithm SHA256).Hash
$HashDestino = (Get-FileHash -LiteralPath $ExeDestino -Algorithm SHA256).Hash
if ($HashOrigen -ne $HashDestino) {
    Write-Host "ERROR en el paso 4 (verificación): la copia no coincide con $Origen; vuelve a desplegar." -ForegroundColor Red
    Write-Host "  origen: $HashOrigen" -ForegroundColor Red
    Write-Host "  destino: $HashDestino" -ForegroundColor Red
    exit 1
}

$Kb = [math]::Round((Get-Item -LiteralPath $ExeDestino).Length / 1KB, 1)
Write-Host ""
Write-Host "Listo: $ExeDestino ($Kb KB)"
if (-not (Test-Path -LiteralPath (Join-Path $Destino 'lauds.ini'))) {
    Write-Host "Aviso: falta $Destino\lauds.ini; sin él lauds no abre. Crea el fichero con una línea: url = https://tu-servidor" -ForegroundColor Yellow
}

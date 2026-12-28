param(
    [Parameter(Mandatory)][string]$Token,
    [string]$Servidor = "http://nas:8096",
    [ValidateSet("directo", "dialogo")][string]$Modo = "directo",
    [string[]]$RaicesAbrir = @("F:\")
)

# Registra orxata como manejador de magnet:, .torrent y orxata-abrir: del usuario actual.

$ErrorActionPreference = "Stop"

$scriptEnviar = Join-Path $PSScriptRoot "orxata-enviar.ps1"
if (-not (Test-Path -LiteralPath $scriptEnviar -PathType Leaf)) {
    Write-Host "No se encuentra $scriptEnviar. Copia la carpeta clients\windows entera."
    exit 1
}
$comando = "powershell.exe -NoProfile -WindowStyle Hidden -ExecutionPolicy Bypass -File `"$scriptEnviar`" `"%1`""

$scriptAbrir = Join-Path $PSScriptRoot "orxata-abrir.ps1"
if (-not (Test-Path -LiteralPath $scriptAbrir -PathType Leaf)) {
    Write-Host "No se encuentra $scriptAbrir. Copia la carpeta clients\windows entera."
    exit 1
}
$comandoAbrir = "powershell.exe -NoProfile -WindowStyle Hidden -ExecutionPolicy Bypass -File `"$scriptAbrir`" `"%1`""

# Configuración, sin BOM.
$rutaConfig = Join-Path $env:APPDATA "orxata\config.json"
$dirConfig = Split-Path -Parent $rutaConfig
if (-not (Test-Path -LiteralPath $dirConfig)) {
    New-Item -ItemType Directory -Path $dirConfig -Force | Out-Null
}
$datos = [ordered]@{ servidor = $Servidor; token = $Token; modo = $Modo; raices_abrir = $RaicesAbrir } | ConvertTo-Json
[System.IO.File]::WriteAllText($rutaConfig, $datos, (New-Object System.Text.UTF8Encoding($false)))
Write-Host "Configuración escrita en $rutaConfig"

# Registro en HKCU:\Software\Classes.
$claseMagnet = "HKCU:\Software\Classes\magnet"
if (-not (Test-Path -LiteralPath $claseMagnet)) {
    New-Item -Path $claseMagnet | Out-Null
}
Set-Item -Path $claseMagnet -Value "URL:Magnet"
New-ItemProperty -Path $claseMagnet -Name "URL Protocol" -Value "" -PropertyType String -Force | Out-Null
New-Item -Path "$claseMagnet\shell\open\command" -Force | Out-Null
Set-Item -Path "$claseMagnet\shell\open\command" -Value $comando

$claseTorrent = "HKCU:\Software\Classes\orxata.torrent"
New-Item -Path $claseTorrent -Force | Out-Null
New-Item -Path "$claseTorrent\shell\open\command" -Force | Out-Null
Set-Item -Path "$claseTorrent\shell\open\command" -Value $comando

$claseExt = "HKCU:\Software\Classes\.torrent"
if (-not (Test-Path -LiteralPath $claseExt)) {
    New-Item -Path $claseExt | Out-Null
}
Set-Item -Path $claseExt -Value "orxata.torrent"

$claseAbrir = "HKCU:\Software\Classes\orxata-abrir"
New-Item -Path $claseAbrir -Force | Out-Null
Set-Item -Path $claseAbrir -Value "URL:orxata-abrir"
New-ItemProperty -Path $claseAbrir -Name "URL Protocol" -Value "" -PropertyType String -Force | Out-Null
New-Item -Path "$claseAbrir\shell\open\command" -Force | Out-Null
Set-Item -Path "$claseAbrir\shell\open\command" -Value $comandoAbrir
Write-Host "Registrado magnet:, .torrent y orxata-abrir: para el usuario actual"

# Registro como aplicación: sin esto, Windows 11 no deja elegir orxata en
# Configuración > Aplicaciones predeterminadas y manda el magnet del HKLM.
$progIdMagnet = "HKCU:\Software\Classes\orxata.magnet"
New-Item -Path $progIdMagnet -Force | Out-Null
Set-Item -Path $progIdMagnet -Value "URL:Magnet (orxata)"
New-ItemProperty -Path $progIdMagnet -Name "URL Protocol" -Value "" -PropertyType String -Force | Out-Null
New-Item -Path "$progIdMagnet\shell\open\command" -Force | Out-Null
Set-Item -Path "$progIdMagnet\shell\open\command" -Value $comando

$capacidades = "HKCU:\Software\orxata\Capabilities"
New-Item -Path $capacidades -Force | Out-Null
New-ItemProperty -Path $capacidades -Name "ApplicationName" -Value "orxata" -PropertyType String -Force | Out-Null
New-ItemProperty -Path $capacidades -Name "ApplicationDescription" -Value "Envía enlaces magnet y .torrent al servidor orxata" -PropertyType String -Force | Out-Null
New-Item -Path "$capacidades\URLAssociations" -Force | Out-Null
New-ItemProperty -Path "$capacidades\URLAssociations" -Name "magnet" -Value "orxata.magnet" -PropertyType String -Force | Out-Null
New-Item -Path "$capacidades\FileAssociations" -Force | Out-Null
New-ItemProperty -Path "$capacidades\FileAssociations" -Name ".torrent" -Value "orxata.torrent" -PropertyType String -Force | Out-Null

$appsRegistradas = "HKCU:\Software\RegisteredApplications"
if (-not (Test-Path -LiteralPath $appsRegistradas)) {
    New-Item -Path $appsRegistradas | Out-Null
}
New-ItemProperty -Path $appsRegistradas -Name "orxata" -Value "Software\orxata\Capabilities" -PropertyType String -Force | Out-Null
Write-Host "Registrado orxata como aplicación de magnet: y .torrent"

Write-Host "Si magnet sigue abriendo otro programa, elige orxata en Configuración > Aplicaciones > Aplicaciones predeterminadas > orxata (ms-settings:defaultapps?registeredAppUser=orxata): Windows no deja fijarlo por programa."

# Comprueba la conexión e informa.
$base = $Servidor.TrimEnd("/")
try {
    $salud = Invoke-RestMethod -Uri "$base/api/health" -TimeoutSec 10
    Write-Host "orxata responde en $base (versión $($salud.version))"
} catch {
    Write-Host "Aviso: no se pudo conectar con $base. Comprueba que el servidor está en marcha."
}

param()

# Deshace el registro de orxata como manejador de magnet:, .torrent y orxata-abrir:.

$ErrorActionPreference = "Stop"

function Get-ValorDefecto([string]$ruta) {
    if (-not (Test-Path -LiteralPath $ruta)) { return $null }
    return (Get-Item -LiteralPath $ruta).GetValue("")
}

function Remove-ClaseSiEsOrxata([string]$clase) {
    $comando = Get-ValorDefecto "HKCU:\Software\Classes\$clase\shell\open\command"
    if ($comando -and $comando -like "*orxata-enviar.ps1*") {
        Remove-Item -LiteralPath "HKCU:\Software\Classes\$clase" -Recurse -Force
        Write-Host "Eliminada la clase $clase"
    }
}

Remove-ClaseSiEsOrxata "magnet"
Remove-ClaseSiEsOrxata "orxata.torrent"

$claseAbrir = "HKCU:\Software\Classes\orxata-abrir"
if (Test-Path -LiteralPath $claseAbrir) {
    Remove-Item -LiteralPath $claseAbrir -Recurse -Force
    Write-Host "Eliminada la clase orxata-abrir"
}

$ext = "HKCU:\Software\Classes\.torrent"
if ((Get-ValorDefecto $ext) -eq "orxata.torrent") {
    Remove-ItemProperty -LiteralPath $ext -Name "(default)" -ErrorAction SilentlyContinue
    Write-Host "Quitada la asociación .torrent"
}

# Registro como aplicación.
$progIdMagnet = "HKCU:\Software\Classes\orxata.magnet"
if (Test-Path -LiteralPath $progIdMagnet) {
    Remove-Item -LiteralPath $progIdMagnet -Recurse -Force
    Write-Host "Eliminada la clase orxata.magnet"
}

$capacidades = "HKCU:\Software\orxata"
if (Test-Path -LiteralPath $capacidades) {
    Remove-Item -LiteralPath $capacidades -Recurse -Force
    Write-Host "Eliminadas las capacidades de orxata"
}

$appsRegistradas = "HKCU:\Software\RegisteredApplications"
if (Test-Path -LiteralPath $appsRegistradas) {
    $registro = Get-Item -LiteralPath $appsRegistradas
    if ($null -ne $registro.GetValue("orxata")) {
        Remove-ItemProperty -LiteralPath $appsRegistradas -Name "orxata" -Force
        Write-Host "Quitada orxata de las aplicaciones registradas"
    }
}

# Configuración.
$rutaConfig = Join-Path $env:APPDATA "orxata\config.json"
if (Test-Path -LiteralPath $rutaConfig) {
    Remove-Item -LiteralPath $rutaConfig -Force
    Write-Host "Eliminada la configuración $rutaConfig"
}

Write-Host "orxata desinstalado del usuario actual"

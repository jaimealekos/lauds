param([string]$Enlace, [switch]$SoloFunciones)

# Manejador del protocolo orxata-abrir: abre la carpeta de un torrent en el Explorador.

function Get-RutaConfig {
    return (Join-Path $env:APPDATA "orxata\config.json")
}

function ConvertFrom-EnlaceAbrir([string]$enlace) {
    if ([string]::IsNullOrEmpty($enlace)) { return $null }
    $prefijo = "orxata-abrir:"
    if (-not $enlace.StartsWith($prefijo, [System.StringComparison]::OrdinalIgnoreCase)) { return $null }
    $resto = $enlace.Substring($prefijo.Length)
    if ($resto.StartsWith("//")) { $resto = $resto.Substring(2) }
    # El navegador puede añadir una barra final.
    $resto = $resto.TrimEnd("/")
    return [Uri]::UnescapeDataString($resto)
}

function Test-RutaPermitida([string]$ruta, [string[]]$raices) {
    if ([string]::IsNullOrEmpty($ruta)) { return $false }
    # Solo rutas absolutas con letra de unidad; fuera UNC y rutas relativas.
    if ($ruta -notmatch '^[A-Za-z]:\\') { return $false }
    $completa = [IO.Path]::GetFullPath($ruta)
    foreach ($raiz in $raices) {
        if ([string]::IsNullOrEmpty($raiz)) { continue }
        $normalizada = [IO.Path]::GetFullPath($raiz)
        if (-not $normalizada.EndsWith("\")) { $normalizada += "\" }
        if ($completa.StartsWith($normalizada, [System.StringComparison]::OrdinalIgnoreCase)) { return $true }
        if ($completa.TrimEnd("\") -ieq $normalizada.TrimEnd("\")) { return $true }
    }
    return $false
}

function Get-ArgumentosExplorer([string]$ruta, [bool]$esCarpeta) {
    if ($esCarpeta) { return "`"$ruta`"" }
    # Un fichero se selecciona en su carpeta; nunca se abre ni se ejecuta.
    return "/select,`"$ruta`""
}

function Read-RaicesAbrir {
    $ruta = Get-RutaConfig
    if (-not (Test-Path -LiteralPath $ruta -PathType Leaf)) { return @("F:\") }
    try {
        $config = Get-Content -LiteralPath $ruta -Raw -Encoding UTF8 | ConvertFrom-Json
    } catch {
        throw "La configuración de $ruta está dañada: $($_.Exception.Message). Vuelve a ejecutar instalar.ps1."
    }
    if ($null -ne $config.raices_abrir) { return @($config.raices_abrir) }
    return @("F:\")
}

function Show-Error([string]$Texto) {
    Add-Type -AssemblyName System.Windows.Forms
    [System.Windows.Forms.MessageBox]::Show($Texto, "orxata", [System.Windows.Forms.MessageBoxButtons]::OK, [System.Windows.Forms.MessageBoxIcon]::Error) | Out-Null
}

if ($SoloFunciones) { return }

try {
    $ruta = ConvertFrom-EnlaceAbrir $Enlace
    if ($null -eq $ruta) {
        throw "El enlace no es válido: «$Enlace». Se esperaba un enlace orxata-abrir:."
    }
    $raices = Read-RaicesAbrir
    if (-not (Test-RutaPermitida $ruta $raices)) {
        throw "La ruta «$ruta» no está permitida. Añade su raíz al campo raices_abrir de $(Get-RutaConfig) y vuelve a ejecutar instalar.ps1."
    }
    # Se abre la ruta normalizada que se ha validado, sin barra final salvo en "X:\".
    $ruta = [IO.Path]::GetFullPath($ruta)
    if ($ruta.Length -gt 3) { $ruta = $ruta.TrimEnd("\") }
    if (-not (Test-Path -LiteralPath $ruta)) {
        $padre = Split-Path -Parent $ruta
        if ($padre -and (Test-RutaPermitida $padre $raices) -and (Test-Path -LiteralPath $padre)) {
            $ruta = $padre
        } else {
            throw "No existe «$ruta» ni su carpeta padre «$padre»."
        }
    }
    $esCarpeta = Test-Path -LiteralPath $ruta -PathType Container
    Start-Process (Join-Path $env:windir "explorer.exe") -ArgumentList (Get-ArgumentosExplorer $ruta $esCarpeta)
    exit 0
} catch {
    Show-Error $_.Exception.Message
    exit 1
}

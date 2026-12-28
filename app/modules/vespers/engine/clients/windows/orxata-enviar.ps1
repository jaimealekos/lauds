param([string]$Objetivo, [switch]$SoloFunciones)

# Manejador de enlaces magnet: y ficheros .torrent para orxata.

function Get-RutaConfig {
    return (Join-Path $env:APPDATA "orxata\config.json")
}

function Get-TipoObjetivo([string]$o) {
    if ([string]::IsNullOrEmpty($o)) { return $null }
    if ($o.StartsWith("magnet:?", [System.StringComparison]::OrdinalIgnoreCase)) { return "magnet" }
    if ($o.EndsWith(".torrent", [System.StringComparison]::OrdinalIgnoreCase) -and
        (Test-Path -LiteralPath $o -PathType Leaf)) { return "torrent" }
    return $null
}

function New-UrlDialogo([string]$servidor, [string[]]$tokens) {
    $base = $servidor.TrimEnd("/")
    return "$base/#add=$([string]::Join(",", $tokens))"
}

function Get-MensajeResultado([string]$status, [string]$nombre, [string]$mensaje) {
    switch ($status) {
        "error" { return "$nombre`: $mensaje" }
        "merged" { return "Ya estaba: $nombre" }
        default { return "Añadido: $nombre" }
    }
}

function Get-MensajeErrorHttp([int]$codigo, [string]$texto) {
    $detalle = $texto
    try {
        $json = $texto | ConvertFrom-Json
        if ($json.error) { $detalle = $json.error }
    } catch {
        # El cuerpo no era JSON: se muestra el texto tal cual.
    }
    return "El servidor respondió $codigo`: $detalle. Revisa el servidor y el token en $(Get-RutaConfig)."
}

function Read-Configuracion {
    $ruta = Get-RutaConfig
    if (-not (Test-Path -LiteralPath $ruta -PathType Leaf)) {
        throw "No se encuentra la configuración en $ruta. Ejecuta instalar.ps1 para instalar orxata."
    }
    try {
        return (Get-Content -LiteralPath $ruta -Raw -Encoding UTF8 | ConvertFrom-Json)
    } catch {
        throw "La configuración de $ruta está dañada: $($_.Exception.Message). Vuelve a ejecutar instalar.ps1."
    }
}

function New-ContenidoMultipart([string]$tipo, [string]$objetivo) {
    Add-Type -AssemblyName System.Net.Http
    $contenido = New-Object System.Net.Http.MultipartFormDataContent
    if ($tipo -eq "torrent") {
        $bytes = [System.IO.File]::ReadAllBytes($objetivo)
        $parte = New-Object System.Net.Http.ByteArrayContent -ArgumentList @(, $bytes)
        $contenido.Add($parte, "file", [System.IO.Path]::GetFileName($objetivo))
    } else {
        $parte = New-Object System.Net.Http.StringContent($objetivo)
        $contenido.Add($parte, "magnets")
    }
    # La coma evita que PowerShell desenrolle la colección de partes.
    return ,$contenido
}

function Send-Multipart {
    param([string]$Url, [string]$Token, [System.Net.Http.MultipartFormDataContent]$Contenido)
    Add-Type -AssemblyName System.Net.Http
    $cliente = New-Object System.Net.Http.HttpClient
    try {
        $cliente.DefaultRequestHeaders.Add("X-Orxata-Token", $Token)
        $respuesta = $cliente.PostAsync($Url, $Contenido).GetAwaiter().GetResult()
        $texto = $respuesta.Content.ReadAsStringAsync().GetAwaiter().GetResult()
        if (-not $respuesta.IsSuccessStatusCode) {
            throw (Get-MensajeErrorHttp ([int]$respuesta.StatusCode) $texto)
        }
        return ($texto | ConvertFrom-Json)
    } finally {
        $cliente.Dispose()
        $Contenido.Dispose()
    }
}

function Show-Aviso {
    param([string]$Titulo, [string]$Texto, [string]$Nivel = "Info")
    Add-Type -AssemblyName System.Windows.Forms
    Add-Type -AssemblyName System.Drawing
    $icono = New-Object System.Windows.Forms.NotifyIcon
    $icono.Icon = [System.Drawing.SystemIcons]::Information
    $icono.Visible = $true
    if ($Nivel -eq "Error") {
        $globo = [System.Windows.Forms.ToolTipIcon]::Error
    } else {
        $globo = [System.Windows.Forms.ToolTipIcon]::Info
    }
    $icono.ShowBalloonTip(4000, $Titulo, $Texto, $globo)
    Start-Sleep -Seconds 4
    $icono.Dispose()
}

function Show-Error([string]$Texto) {
    Add-Type -AssemblyName System.Windows.Forms
    [System.Windows.Forms.MessageBox]::Show($Texto, "orxata", [System.Windows.Forms.MessageBoxButtons]::OK, [System.Windows.Forms.MessageBoxIcon]::Error) | Out-Null
}

if ($SoloFunciones) { return }

try {
    $config = Read-Configuracion
    $base = $config.servidor.TrimEnd("/")
    $tipo = Get-TipoObjetivo $Objetivo
    if ($null -eq $tipo) {
        throw "El objetivo no es válido: «$Objetivo». Se esperaba un enlace magnet: o un fichero .torrent."
    }
    $contenido = New-ContenidoMultipart $tipo $Objetivo
    if ($config.modo -eq "dialogo") {
        $respuesta = Send-Multipart "$base/api/inspect" $config.token $contenido
        if ($respuesta.errors -and $respuesta.errors.Count -gt 0) {
            throw "$($respuesta.errors[0].name): $($respuesta.errors[0].message)"
        }
        $tokens = @($respuesta.items | ForEach-Object { $_.token })
        Start-Process (New-UrlDialogo $config.servidor $tokens)
    } else {
        $respuesta = Send-Multipart "$base/api/add-direct" $config.token $contenido
        $resultado = @($respuesta.results)[0]
        $texto = Get-MensajeResultado $resultado.status $resultado.name $resultado.message
        if ($resultado.status -eq "error") {
            Show-Aviso -Titulo "orxata" -Texto $texto -Nivel "Error"
        } else {
            Show-Aviso -Titulo "orxata" -Texto $texto
        }
    }
    exit 0
} catch {
    Show-Error $_.Exception.Message
    exit 1
}

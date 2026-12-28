# Pruebas del cliente de Windows (winclient).
# Analiza los cuatro scripts y prueba las funciones puras de orxata-enviar.ps1 y orxata-abrir.ps1.

$ErrorActionPreference = "Stop"
$raiz = Split-Path -Parent $MyInvocation.MyCommand.Path

$script:pasan = 0
$script:fallan = 0

function Comprobar([string]$nombre, [scriptblock]$cuerpo) {
    try {
        & $cuerpo
        $script:pasan++
    } catch {
        $script:fallan++
        Write-Host "FALLO $nombre`: $($_.Exception.Message)"
    }
}

function Test-Parsea([string]$ruta) {
    $tokens = $null
    $errores = $null
    [System.Management.Automation.Language.Parser]::ParseFile($ruta, [ref]$tokens, [ref]$errores) | Out-Null
    if ($errores -and $errores.Count -gt 0) {
        throw "$($errores[0].Message) (línea $($errores[0].Extent.StartLineNumber))"
    }
}

foreach ($f in @("orxata-enviar.ps1", "orxata-abrir.ps1", "instalar.ps1", "desinstalar.ps1")) {
    Comprobar "analiza $f" {
        Test-Parsea (Join-Path $raiz $f)
    }
}

. (Join-Path $raiz "orxata-enviar.ps1") -SoloFunciones
. (Join-Path $raiz "orxata-abrir.ps1") -SoloFunciones

Comprobar "magnet en minúsculas" {
    if ((Get-TipoObjetivo "magnet:?xt=urn:btih:abc") -ne "magnet") { throw "no devolvió magnet" }
}

Comprobar "magnet en mayúsculas" {
    if ((Get-TipoObjetivo "MAGNET:?xt=urn:btih:abc") -ne "magnet") { throw "no devolvió magnet" }
}

Comprobar "ruta de .torrent existente" {
    $tmp = [System.IO.Path]::Combine([System.IO.Path]::GetTempPath(), [System.IO.Path]::GetRandomFileName() + ".torrent")
    [System.IO.File]::WriteAllBytes($tmp, [byte[]](1, 2, 3))
    try {
        if ((Get-TipoObjetivo $tmp) -ne "torrent") { throw "no devolvió torrent" }
    } finally {
        Remove-Item -LiteralPath $tmp -Force
    }
}

Comprobar "texto cualquiera no es objetivo" {
    if ($null -ne (Get-TipoObjetivo "hola")) { throw "no devolvió null" }
}

Comprobar "cadena vacía no es objetivo" {
    if ($null -ne (Get-TipoObjetivo "")) { throw "no devolvió null" }
}

Comprobar ".torrent inexistente no es objetivo" {
    $ruta = [System.IO.Path]::Combine([System.IO.Path]::GetTempPath(), [System.IO.Path]::GetRandomFileName() + ".torrent")
    if ($null -ne (Get-TipoObjetivo $ruta)) { throw "no devolvió null" }
}

Comprobar "fichero existente sin extensión .torrent no es objetivo" {
    $tmp = [System.IO.Path]::GetTempFileName()
    try {
        if ($null -ne (Get-TipoObjetivo $tmp)) { throw "no devolvió null" }
    } finally {
        Remove-Item -LiteralPath $tmp -Force
    }
}

Comprobar "New-UrlDialogo quita la barra final" {
    $r = New-UrlDialogo "http://x:1/" @("a", "b")
    if ($r -ne "http://x:1/#add=a,b") { throw "obtenido '$r'" }
}

Comprobar "New-UrlDialogo sin barra final" {
    $r = New-UrlDialogo "http://x:1" @("a", "b")
    if ($r -ne "http://x:1/#add=a,b") { throw "obtenido '$r'" }
}

Comprobar "New-UrlDialogo con un solo token" {
    $r = New-UrlDialogo "http://x:1/" @("solo")
    if ($r -ne "http://x:1/#add=solo") { throw "obtenido '$r'" }
}

Comprobar "resultado añadido" {
    if ((Get-MensajeResultado "added" "X" "") -ne "Añadido: X") { throw "no coincide" }
}

Comprobar "resultado ya estaba" {
    if ((Get-MensajeResultado "merged" "X" "") -ne "Ya estaba: X") { throw "no coincide" }
}

Comprobar "resultado con error" {
    if ((Get-MensajeResultado "error" "X" "no cabe") -ne "X: no cabe") { throw "no coincide" }
}

Comprobar "error HTTP extrae el campo error" {
    $m = Get-MensajeErrorHttp 401 '{"error":"token incorrecto"}'
    if ($m -notlike "*401*token incorrecto*") { throw "obtenido '$m'" }
    if ($m -notlike "*Revisa el servidor y el token*") { throw "falta la ayuda" }
}

Comprobar "error HTTP con cuerpo no JSON" {
    $m = Get-MensajeErrorHttp 500 "vaya"
    if ($m -notlike "*500*vaya*") { throw "obtenido '$m'" }
}

Comprobar "el contenido multipart sale entero, sin desenrollar" {
    $c = New-ContenidoMultipart "magnet" "magnet:?xt=urn:btih:0000000000000000000000000000000000000000"
    if ($c -isnot [System.Net.Http.MultipartFormDataContent]) { throw "obtenido $($c.GetType().FullName)" }
}

Comprobar "enlace orxata-abrir correcto" {
    $r = ConvertFrom-EnlaceAbrir "orxata-abrir:F%3A%5Corxata%5Cfoo"
    if ($r -ne "F:\orxata\foo") { throw "obtenido '$r'" }
}

Comprobar "enlace orxata-abrir sin distinguir mayúsculas" {
    $r = ConvertFrom-EnlaceAbrir "ORXATA-ABRIR:F%3A%5Corxata"
    if ($r -ne "F:\orxata") { throw "obtenido '$r'" }
}

Comprobar "enlace orxata-abrir con doble barra inicial" {
    $r = ConvertFrom-EnlaceAbrir "orxata-abrir://F%3A%5Corxata"
    if ($r -ne "F:\orxata") { throw "obtenido '$r'" }
}

Comprobar "enlace con otro esquema no vale" {
    if ($null -ne (ConvertFrom-EnlaceAbrir "magnet:?xt=urn:btih:abc")) { throw "no devolvió null" }
    if ($null -ne (ConvertFrom-EnlaceAbrir "")) { throw "no devolvió null con vacío" }
}

Comprobar "enlace decodifica %20 y acentos" {
    $r = ConvertFrom-EnlaceAbrir "orxata-abrir:F%3A%5Corxata%5Cmi%20carpeta%5Cli%20br%C3%B1"
    if ($r -ne "F:\orxata\mi carpeta\li brñ") { throw "obtenido '$r'" }
}

Comprobar "enlace quita la barra final" {
    $r = ConvertFrom-EnlaceAbrir "orxata-abrir:F%3A%5Corxata%5Cfoo/"
    if ($r -ne "F:\orxata\foo") { throw "obtenido '$r'" }
}

Comprobar "ruta permitida dentro de la raíz" {
    if (-not (Test-RutaPermitida "F:\orxata\foo" @("F:\orxata"))) { throw "debería permitirse" }
}

Comprobar "ruta permitida con raíz F:\" {
    if (-not (Test-RutaPermitida "F:\orxata\foo" @("F:\"))) { throw "debería permitirse" }
}

Comprobar "hermano F:\orxataX queda fuera de la raíz F:\orxata" {
    if (Test-RutaPermitida "F:\orxataX\foo" @("F:\orxata")) { throw "debería rechazarse" }
}

Comprobar ".. no escapa de la raíz" {
    if (Test-RutaPermitida "F:\..\x" @("F:\orxata")) { throw "debería rechazarse" }
}

Comprobar "UNC rechazada" {
    if (Test-RutaPermitida "\\servidor\datos\orxata" @("\\servidor\datos")) { throw "debería rechazarse" }
}

Comprobar "ruta relativa rechazada" {
    if (Test-RutaPermitida "orxata\foo" @("F:\orxata")) { throw "debería rechazarse" }
}

Comprobar "sin raíces no se permite nada" {
    if (Test-RutaPermitida "F:\orxata\foo" @()) { throw "debería rechazarse" }
}

Comprobar "argumentos de carpeta" {
    $r = Get-ArgumentosExplorer "F:\orxata\foo" $true
    if ($r -ne '"F:\orxata\foo"') { throw "obtenido '$r'" }
}

Comprobar "argumentos de fichero con /select" {
    $r = Get-ArgumentosExplorer "F:\orxata\foo\a.txt" $false
    if ($r -ne '/select,"F:\orxata\foo\a.txt"') { throw "obtenido '$r'" }
}

Comprobar "la raíz exacta sin barra final está permitida" {
    if (-not (Test-RutaPermitida "F:\orxata" @("F:\orxata"))) { throw "debería permitirse" }
}

$total = $script:pasan + $script:fallan
Write-Host "$total pruebas, $script:fallan fallos"
if ($script:fallan -gt 0) { exit 1 } else { exit 0 }

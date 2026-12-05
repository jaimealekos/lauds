# lauds

Reproductor de música para las bibliotecas de **Plex**. Se instala como un solo
`.exe` en Windows y suena sin depender de nada más.

## 1. Qué es

lauds es una ventana de escritorio que habla con tu servidor de Plex y reproduce
tu música: artistas, álbumes, playlists, colecciones, letras y radio. La interfaz
vive dentro del propio ejecutable, así que no hay que instalar un servidor ni
abrir un navegador aparte.

## 2. Requisitos

- Windows 10 u 11.
- El runtime de WebView2, que ya viene con Windows 11. En Windows 10, si no está
  instalado, se descarga desde el instalador oficial de Microsoft:
  <https://go.microsoft.com/fwlink/p/?LinkId=2124703>.
- Una cuenta de Plex y un servidor de Plex accesible desde el equipo.

## 3. Instalar

Descarga `lauds.exe` y guárdalo donde quieras; no hay instalador ni servicios.
Al abrirlo por primera vez, Windows puede mostrar un aviso de SmartScreen porque
el ejecutable no está firmado con un certificado de pago. Para continuar, pulsa
**Más información** y luego **Ejecutar de todos modos**. La aplicación no cambia
nada del sistema fuera de su carpeta de datos; si activas el arranque con
Windows, añade una entrada en la clave Run del usuario.

## 4. Primer uso

Pulsa **Entrar con Plex** y autoriza la aplicación con tu cuenta. La primera
cuenta que entra queda como dueña de esa instalación; las demás no podrán usarla.
Para cambiar de dueño, cierra lauds del todo (también desde la bandeja del
sistema), borra `propietario.json` de la carpeta de datos (ver el apartado 5) y
vuelve a entrar con la otra cuenta.

## 5. Dónde guarda sus datos

Los datos viven en `%LOCALAPPDATA%\lauds`:

- `data\`: sesiones, ajustes, índice en caché, propietario y estadísticas.
- `public-<hash>\`: la interfaz extraída de la versión que estés usando.
- `lauds.log`: registro de lo que hace el ejecutable.

Junto al `.exe` está `lauds-estado.ini`, con la posición y el tamaño de la
ventana; si no se puede escribir ahí, va a `%AppData%\lauds\lauds-estado.ini`.

Junto al `.exe` puede haber un `lauds.ini` editable. Las claves son:

| Clave | Qué hace |
|---|---|
| `url` | URL de un servidor de lauds. Vacía, se usa el servidor local del propio `.exe`. |
| `puerto` | Puerto del servidor local (por defecto, 32517). |
| `baseplex` | Ruta de la base de datos de Plex, para laudstats y las fechas de alta. |
| `sqlite` | Ejecutable de `sqlite3` que lee esa base. Vacío, se busca en el `PATH`. |
| `ancho` | Ancho inicial de la ventana. |
| `alto` | Alto inicial de la ventana. |

## 6. Edición

La edición está apagada por defecto. Se enciende en **Configuración › Módulos ›
Edición** y sirve para mover, renombrar y ordenar ficheros de la biblioteca.

Para que funcione hay que indicar las carpetas: cada ruta que Plex conoce se
empareja con la ruta que ve este equipo. Por ejemplo, si Plex está en un NAS y ve
la música en `/musica`, y el equipo la tiene montada como unidad de red
`Z:\musica`, se indica ese par.

Lo que no está disponible se oculta solo:

- Sin base de Plex o sin `sqlite3`, no aparecen laudstats ni las fechas de alta.
- Sin carpetas indicadas, no se encuentran las letras `.lrc` que están junto al
  audio y la edición no puede encenderse.

## 7. Soulseek

Soulseek viene apagado por defecto y se enciende en **Configuración › Módulos ›
Soulseek**.

> Soulseek es una red de intercambio entre personas. Descargar o compartir
> material con derechos de autor sin permiso puede ser ilegal donde vives. Lo que
> hagas con él es responsabilidad tuya; lauds no aloja ni controla nada de esa
> red.

## 8. Compilar desde el código

Hace falta Go 1.27 y no se usa la red: las dependencias están en `vendor/`.

Para el ejecutable de Windows:

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File windows/construir.ps1
```

Deja el resultado en `windows/dist/lauds.exe`.

Para el servidor Linux:

```sh
go -C servidor build -o lauds ./cmd/lauds-servidor
```

Sus variables de entorno están documentadas en `lauds.env.ejemplo`, y `public/`
tiene que quedar junto al binario. No se ofrece instalador del servidor.

## 9. Pruebas y licencia

Las pruebas se lanzan con:

```sh
go -C servidor test ./...
go -C windows test ./...
LAUDS_SIN_PRUEBA_ICONO=1 node herramientas/pruebas.js
```

La variable salta la prueba del icono, que depende de la versión de Node.

lauds se publica con licencia MIT; el texto está en `LICENSE`. Las licencias de
lo que no es de este proyecto (tipografías, cargador de WebView2 y dependencias
de la aplicación de Windows) están en `THIRD_PARTY.md`.

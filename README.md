<h1 align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/wordmark-dark.svg">
    <img alt="lauds" src="docs/assets/wordmark.svg" width="246">
  </picture>
</h1>

<p align="center">
  <a href="docs/CHANGELOG.md"><img alt="Versión" src="https://img.shields.io/github/v/release/jaimealekos/lauds"></a>
  <a href="LICENSE"><img alt="Licencia: MIT" src="https://img.shields.io/badge/license-MIT-green"></a>
  <img alt="Plataforma" src="https://img.shields.io/badge/platform-Linux%20%7C%20Windows-lightgrey">
  <img alt="Go" src="https://img.shields.io/badge/Go-1.27-00add8">
</p>

<p align="center"><strong><!-- SINOPSIS_PROGRAMA -->Gestor y reproductor de cine, series y música para Plex<!-- /SINOPSIS_PROGRAMA --></strong></p>

<p align="center"><!-- DESARROLLO_PROGRAMA -->Reúne en una sola aplicación la biblioteca de un&nbsp;servidor&nbsp;Plex<br><br>Reproduce vídeo y música, y da estadísticas de lo visto y&nbsp;lo&nbsp;escuchado<br><br>Detecta ficheros rotos, perdidos y duplicados, y recomprime los que ocupan&nbsp;de&nbsp;más<br><br>Se usa en el navegador o como aplicación&nbsp;de&nbsp;Windows<!-- /DESARROLLO_PROGRAMA --></p>

<p align="center"><a href="https://github.com/jaimealekos/lauds/releases/latest"><strong>Descargar para Linux y Windows</strong></a>: el servidor se instala junto a Plex y se abre en el navegador o con&nbsp;<code>lauds.exe</code>.</p>

![Inicio de vídeo, con los últimos estrenos de la biblioteca](docs/screenshots/01-inicio.png)

## Funciones

- **Vídeo.** Galerías de películas, series y vídeos con búsqueda por título, persona o fichero. Cada biblioteca recuerda su orden y su vista. La ficha enseña reparto, equipo técnico y datos del fichero.
- **Filmografías.** Con los datos públicos de IMDb y TMDb, la ficha de una persona lista su obra y señala qué títulos están en la biblioteca y cuáles faltan.
- **Reproductor.** Lee el fichero tal cual cuando el navegador lo admite, cambia solo el contenedor cuando basta y pide a Plex la conversión en los demás casos. Admite subtítulos externos `.srt`, `.ass`, `.ssa` y `.vtt`, también los que están junto al vídeo y Plex no conoce. Guarda en Plex por dónde va cada vídeo.
- **Música.** Artistas, álbumes, playlists, colecciones, favoritos y explorador de carpetas. Letras sincronizadas de ficheros `.lrc`, de Plex o de LRCLIB. El audio se sirve sin transcodificar.
- **Estadísticas.** Horas, tops, rachas, sesiones y calendario de lo visto y lo escuchado, calculados en el servidor sobre el historial de Plex.
- **Salud.** Busca ficheros perdidos, rotos, duplicados, mal identificados, de baja resolución o sin audio ni subtítulos en español. Borra duplicados, con doble confirmación; el borrado es definitivo.
- **Compresión.** Recomprime a HEVC los vídeos que ocupan de más, en el servidor o en otro equipo con GPU. El original pasa a una papelera que se vacía a los 30 días de aprobar el resultado.
- **Módulos de Música.** Edición de etiquetas y carátulas, radio, podcasts y Soulseek. Vienen desactivados.
- **Descargas.** Cliente BitTorrent con buscador de películas y subtítulos. Viene desactivado.
- **Apariencia.** Modo día, modo noche o el del sistema. Interfaz en castellano e inglés.

| Ficha de película | Biblioteca de música |
|---|---|
| ![Ficha de una película con su reparto](docs/screenshots/02-ficha.png) | ![Inicio de Música con los discos añadidos hace poco](docs/screenshots/03-musica.png) |
| **Estadísticas de lo visto** | **Salud de la biblioteca** |
| ![Calendario y reloj de visionados](docs/screenshots/04-ritmos.png) | ![Problemas encontrados, por gravedad](docs/screenshots/05-salud.png) |

## Requisitos

| Parte | Necesita |
|---|---|
| Servidor | Linux x86_64, en el mismo equipo que Plex Media Server. Lee su base de datos y los ficheros de vídeo del disco |
| `sqlite3` | versión 3.33 o posterior |
| Música | una cuenta de Plex |
| Compresión, Descargas y cambio de contenedor | Docker |
| Filmografías | conexión a internet. Los retratos piden además una clave gratuita de TMDb |
| `lauds.exe` | Windows 10 u 11 de 64 bits, con WebView2 Runtime. Necesita un servidor lauds en marcha |

- lauds copia la base de Plex y trabaja sobre la copia. No la lee si faltan sus ficheros `-wal` y `-shm`, que existen mientras Plex está arrancado.
- El servicio se ejecuta con un usuario que pueda leer la base de Plex.
- Las rutas de serie son las de un NAS de Synology. En otro sistema se cambian en `lauds.json`.
- No lee bibliotecas de Jellyfin ni de Emby.

## Uso

1. Descargar `lauds-0.2.0-linux-x86_64.tar.gz` y descomprimirlo en el equipo de Plex. Contiene el programa, la carpeta `web` y los ejemplos de `deploy`.
2. Copiar `deploy/lauds.json` junto al programa y ajustar las rutas a las del equipo.
3. Arrancar el servidor:

   ```sh
   ./lauds servir -config /ruta/lauds.json
   ```

4. Abrir `http://<servidor>:8097` en el navegador. La primera lectura de la biblioteca empieza sola.
5. Para Música, cambiar de modo con la bobina que hay junto al nombre y elegir **Entrar con Plex**. La primera cuenta que entra queda como propietaria; las demás se rechazan.
6. En Windows, escribir la dirección del servidor en `lauds.ini`, junto a `lauds.exe`, y abrir el programa:

   ```ini
   nas = http://<servidor>:8097
   ```

`deploy/lauds.service` es un ejemplo de servicio de systemd para que arranque con el equipo.

### Motores

Compresión, Descargas y el cambio de contenedor del reproductor corren en una imagen de Docker que se compila en el equipo, porque incluye FFmpeg con licencia GPL. Desde `app/`:

```sh
bash tools/construir.sh
docker compose -f deploy/motores/compose.yaml up -d compresion reproduccion
```

Antes de arrancarlos se ponen en `deploy/motores/compose.yaml` el usuario y las carpetas de vídeo del equipo. Sin los motores funciona lo demás.

### Descargas

Se activa añadiendo `"vespers": {}` a `modules` en `lauds.json`, copiando `deploy/motores/descargas.toml` a la ruta que indica `compose.yaml` y arrancando el motor `descargas`.

> BitTorrent y Soulseek son redes de intercambio entre particulares. Descargar o compartir material protegido por derechos de autor sin autorización puede ser ilegal. El uso es responsabilidad exclusiva del usuario; lauds no aloja ni controla el contenido de esas redes.

## Configuración

### Servidor: `lauds.json`

Todas las claves son opcionales. Las duraciones se escriben como `"6h"` o `"720h"`.

| Clave de `core` | De serie | Efecto |
|---|---|---|
| `listen` | `:8097` | dirección y puerto |
| `trusted_networks` | equipo local, `192.168.1.0/24` y `100.64.0.0/10` | redes desde las que se admite la conexión |
| `data_dir` | `/volume1/apps/lauds/datos` | datos de cada módulo |
| `tmp_dir` | `/volume1/apps/lauds/tmp` | ficheros temporales |
| `web_dir` | `/volume1/apps/lauds/web` | interfaz |

| Clave de `modules` | De serie | Efecto |
|---|---|---|
| `biblioteca.plex_db` | ruta de Synology | base de datos de Plex |
| `biblioteca.plex_data_dir` | ruta de Synology | carpeta de datos de Plex, de donde salen los carteles |
| `biblioteca.refresh_interval` | `6h` | cada cuánto se vuelve a leer Plex |
| `biblioteca.health.removal_enabled` | `true` | permite borrar duplicados desde Salud |
| `vigilia.play.plex_url` | `http://127.0.0.1:32400` | dirección de Plex |
| `vigilia.play.plex_preferences` | ruta de Synology | `Preferences.xml` de Plex |
| `vigilia.play.max_bitrate_kbps` | `20000` | tope de las conversiones de Plex |
| `vigilia.cine.enabled` | `true` | base de cine de IMDb y TMDb |
| `vigilia.cine.tmdb.token_path` | `tmdb.token`, en la carpeta de la base de cine | fichero con la clave de TMDb |
| `scriptorium.url` | `http://127.0.0.1:8098` | motor de compresión |
| `lauds.plex_db` | vacía | base de Plex para las estadísticas de Música. Sin ella no se muestran |
| `lauds.lyrics_online` | `true` | busca letras en LRCLIB |

Música y Descargas solo arrancan si su sección, `lauds` o `vespers`, está en `modules`. El ejemplo incluye la de Música.

**lauds no pide contraseña en vídeo, Salud, Compresión ni Descargas**: cualquier equipo de `trusted_networks` puede usarlos, también para borrar. No se debe exponer a internet.

### Windows: `lauds.ini`

| Clave | De serie | Efecto |
|---|---|---|
| `nas` | `https://lauds.local:9443` | dirección del servidor |
| `ancho`, `alto` | `1440`, `900` | tamaño inicial de la ventana; `900` y `600` como mínimo |
| `puerto` | `32519` | puerto local de la aplicación |

`lauds.exe` guarda sus datos y una copia local de la biblioteca en la carpeta `datos`, junto al ejecutable.

## Compilación

Go 1.27, con las dependencias en `vendor/`. Las órdenes se lanzan desde `app/`.

| Orden | Resultado |
|---|---|
| `bash tools/construir.sh --sin-motores` | `build/lauds`, después de pasar las pruebas. Pide Node para las de la interfaz |
| `bash tools/montar-web.sh` | `build/web`, la carpeta de `web_dir` |
| `bash tools/construir-escritorio.sh` | `build/escritorio/lauds.exe` |
| `bash tools/construir.sh` | además, la imagen `lauds-motores` |

El servidor y sus pruebas son solo para Linux.

## Privacidad

lauds no envía estadísticas ni datos de uso. Estas funciones consultan servidores externos:

| Función | Servidor |
|---|---|
| Entrada en Música | `plex.tv` |
| Base de cine | `datasets.imdbws.com`, `api.themoviedb.org`, `image.tmdb.org` |
| Letras | `lrclib.net` |
| Traducción de letras | `translate.googleapis.com`, `api.mymemory.translated.net` |
| Edición de etiquetas y carátulas | `musicbrainz.org`, `coverartarchive.org`, `itunes.apple.com`, `api.deezer.com` |
| Radio y podcasts | `radio-browser.info`, `itunes.apple.com` y el servidor de cada emisora o podcast |
| Soulseek | la red Soulseek |
| Descargas | la red BitTorrent, `yts.gg`, `yts-subs.com`, `rest.opensubtitles.org`, `subdl.com` |

## Licencia

MIT; el texto está en [LICENSE](LICENSE). Las licencias de terceros, en [app/THIRD_PARTY.md](app/THIRD_PARTY.md). Los datos de cine proceden de IMDb y TMDb; este producto usa la API de TMDb, pero no está avalado ni certificado por TMDb.

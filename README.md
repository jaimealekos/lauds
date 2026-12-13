# lauds 0.1.1

![Inicio](capturas/inicio.png)

## Presentación

Los reproductores de música que existen para Plex son nefastos a la hora de
gestionar una biblioteca grande. Con decenas de miles de pistas, la navegación
se vuelve lenta, la organización es pobre y faltan herramientas básicas. lauds
nació de esa carencia: es el reproductor que siempre había imaginado para mi
propia colección y flujo de trabajo.

lauds permite organizar la música con la misma soltura que Spotify, y en
algunos aspectos con más: playlists, colecciones, favoritos, valoraciones y un
explorador que respeta la estructura de carpetas del disco. A cada álbum y a
cada canción se le pueden añadir notas propias. Las playlists se pueden
exportar en un zip.

Las estadísticas de escucha se calculan en local, sobre el historial de Plex, y
no envían nada a terceros. Ofrecen lo mismo que los resúmenes de Spotify, y
más: horas reales escuchadas, tops por periodo, rachas, sesiones, reloj de
escucha y mapa de calor anual.

Además, permite crear playlists de una categoría "inferior" a las playlists
habituales de escucha, pensada para tomar apuntes de trabajo en una colección
grande.

Dos módulos opcionales amplían el uso más allá de la biblioteca local. El de
radio reproduce emisoras de internet y el de podcasts permite suscribirse por
catálogo o por RSS, con descargas y velocidad de reproducción por podcast.
En ambos casos la experiencia está al nivel de Spotify o lo supera.

El módulo de Soulseek sirve para completar las copias de seguridad de la música
que el usuario ya posee en CD: localiza el disco en la red y lo descarga con un
solo clic. Su uso es responsabilidad de cada usuario, como se detalla en el
apartado de módulos opcionales.

## Índice

1. Descripción
2. Características
3. Requisitos
4. Instalación
5. Primer arranque
6. Ficheros
7. Configuración
8. Módulos opcionales
9. Compilación
10. Pruebas
11. Licencia

## 1. Descripción

lauds se conecta a un servidor de Plex con la cuenta del usuario y reproduce su
biblioteca de música. Al arrancar descarga el índice completo de la biblioteca
y trabaja con él en memoria, de modo que la navegación, la búsqueda y el
filtrado no esperan a la red. El audio se sirve tal como está en el disco, sin
transcodificar.

El ejecutable levanta un servidor HTTP propio en `127.0.0.1` y lo muestra en una
ventana WebView2. No instala servicios ni modifica el sistema.

## 2. Características

**Biblioteca.** Artistas, álbumes, playlists, colecciones, favoritos y un
explorador de carpetas que sigue la estructura real del disco. Búsqueda global
sobre el índice en memoria. Exportación de una playlist a un fichero ZIP, sin
recomprimir el audio.

![Álbum](capturas/album.png)

![Playlist](capturas/playlist.png)

**Reproducción.** Vista a pantalla completa de la pista en curso, con carátula,
valoración y datos técnicos del fichero (formato, bits y frecuencia de
muestreo).

![Sonando ahora](capturas/sonando-ahora.png)

**Letras.** Letras sincronizadas por línea, leídas de ficheros `.lrc` junto al
audio, de las etiquetas que expone Plex o de LRCLIB. Traducción opcional
mostrada bajo cada verso.

**laudstats.** Estadísticas de escucha calculadas sobre el historial de Plex:
horas reales escuchadas, tops de artistas, álbumes y temas, rachas, sesiones,
reloj de escucha por horas, mapa de calor anual, hallazgos, estado de la
biblioteca y resumen del año. Todos los datos se calculan en local.

![laudstats: resumen](capturas/laudstats-resumen.png)

![laudstats: ritmos](capturas/laudstats-ritmos.png)

**Mapa de la biblioteca.** Representación de todos los álbumes como columnas,
una por disco, con la altura proporcional al número de pistas y el color tomado
de la portada. Indica qué parte de la colección no ha sonado nunca.

![Mapa de la biblioteca](capturas/mapa.png)

**Edición.** Editor de metadatos y carátulas que escribe en las etiquetas FLAC y
MP3 y en Plex. Consulta MusicBrainz y fuentes de carátulas. Renombrar, mover y
borrar carpetas desde el explorador. Favoritos, valoraciones, notas, playlists
e historial se conservan al mover los ficheros. Toda operación se puede
deshacer con Ctrl+Z.

![Editor de metadatos](capturas/edicion.png)

**Radio y podcasts.** Emisoras de internet con historial de títulos. Podcasts
por catálogo de Apple Podcasts o por RSS, con descargas, capítulos,
transcripciones con búsqueda, velocidad por podcast y realce de voz.

![Podcasts](capturas/podcasts.png)

**Otros.** Interfaz en castellano e inglés. Atajos de teclado completos,
consultables en la ayuda. Ventana sin marco de sistema, con opción de mantenerla
siempre visible y de arrancar con Windows.

## 3. Requisitos

- Windows 10 u 11, de 64 bits.
- WebView2 Runtime. Viene con Windows 11; para Windows 10 se obtiene del
  instalador de Microsoft: <https://go.microsoft.com/fwlink/p/?LinkId=2124703>.
- Una cuenta de Plex y un servidor de Plex Media Server accesible desde el
  equipo.
- Para laudstats y las fechas de alta: acceso a la base de datos de Plex y el
  ejecutable `sqlite3`. Sin ellos, esas partes no se muestran.

## 4. Instalación

No hay instalador. Se copia `lauds.exe` a cualquier carpeta y se ejecuta.

El ejecutable no está firmado digitalmente. La primera vez, Windows SmartScreen
puede detener el arranque; se continúa con **Más información** › **Ejecutar de
todos modos**.

## 5. Primer arranque

La pantalla inicial ofrece **Entrar con Plex**. La autorización se hace en
plex.tv mediante un código PIN; lauds no recibe la contraseña.

La primera cuenta que entra queda registrada como propietaria de la instalación.
Las demás cuentas reciben un error de acceso. Para cambiar de propietario se
cierra lauds por completo, incluido el icono de la bandeja del sistema, se borra
`propietario.json` de la carpeta de datos y se vuelve a entrar.

## 6. Ficheros

`%LOCALAPPDATA%\lauds\`

| Ruta | Contenido |
|---|---|
| `data\` | Sesiones, ajustes, índice en caché, propietario y estadísticas. |
| `public-<hash>\` | Interfaz extraída de la versión en uso. |
| `webview2\` | Datos de WebView2. |
| `lauds.log` | Registro del programa, rotado. |

Junto al ejecutable:

| Fichero | Contenido |
|---|---|
| `lauds.ini` | Configuración. Opcional. |
| `lauds-estado.ini` | Posición y tamaño de la ventana. Si la carpeta no admite escritura, se guarda en `%AppData%\lauds\`. |

## 7. Configuración

`lauds.ini` admite las siguientes claves. Todas son opcionales.

| Clave | Descripción | Por defecto |
|---|---|---|
| `url` | Dirección de un servidor lauds externo. Si está vacía, se usa el servidor interno. | vacía |
| `puerto` | Puerto del servidor interno. | 32517 |
| `baseplex` | Ruta de la base de datos de Plex. | vacía |
| `sqlite` | Ruta de `sqlite3`. Si está vacía, se busca en el `PATH`. | vacía |
| `ancho` | Ancho inicial de la ventana, en píxeles. | |
| `alto` | Alto inicial de la ventana, en píxeles. | |

Las demás preferencias se cambian en **Configuración**, dentro del programa.

## 8. Módulos opcionales

Edición, Radio, Podcasts y Soulseek vienen desactivados. Se activan en
**Configuración › Módulos**.

### 8.1. Edición

Requiere declarar las carpetas de la biblioteca: cada ruta tal como la ve Plex
se empareja con la ruta tal como la ve el equipo. Ejemplo: Plex en un NAS lee la
música en `/musica` y el equipo la monta como `Z:\musica`.

Sin carpetas declaradas, la edición no se puede activar y no se leen las letras
`.lrc` situadas junto al audio. lauds no escribe ni borra nada fuera de esas
carpetas. Los borrados piden confirmación y son definitivos.

### 8.2. Soulseek

Cliente de la red Soulseek para buscar y descargar música.

> Soulseek es una red de intercambio entre particulares. Descargar o compartir
> material protegido por derechos de autor sin autorización puede ser ilegal en
> su jurisdicción. El uso es responsabilidad exclusiva del usuario; lauds no
> aloja ni controla el contenido de esa red.

![Soulseek](capturas/soulseek.png)

## 9. Compilación

Se necesita Go 1.27. Las dependencias están en `vendor/`; la compilación no usa
la red.

Ejecutable de Windows (resultado en `windows/dist/lauds.exe`):

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File windows/construir.ps1
```

Servidor para Linux:

```sh
go -C servidor build -o lauds ./cmd/lauds-servidor
```

El servidor necesita la carpeta `public/` junto al binario. Sus variables de
entorno se describen en `lauds.env.ejemplo`. No se distribuye instalador para el
servidor.

## 10. Pruebas

```sh
go -C servidor test ./...
go -C windows test ./...
LAUDS_SIN_PRUEBA_ICONO=1 node herramientas/pruebas.js
```

`LAUDS_SIN_PRUEBA_ICONO` omite la comprobación de los iconos, cuyo resultado
depende de la versión de zlib de Node.

## 11. Licencia

MIT. El texto completo está en `LICENSE`. Las licencias de los componentes de
terceros (tipografías, cargador de WebView2 y dependencias de la aplicación de
Windows) están en `THIRD_PARTY.md`.

![Acerca de](capturas/acerca.gif)

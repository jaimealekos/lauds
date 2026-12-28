# Arquitectura — orxata

## Objetivo y alcance
Hace: cliente BitTorrent sin interfaz local para el servidor (Debian 13, x86_64). Corre como servicio systemd y se maneja desde una web propia (puerto 8095), una extensión de Brave, un manejador de Windows y una CLI. Atiende dos usos:
- **Compartir**: siembra perpetua. Los datos viven en `/datos/orxata/compartir/<subcarpeta>/`, con 3 o 4 subcarpetas.
- **Puntual**: descarga en `/datos/orxata/puntual/`. Al terminar se mueve opcionalmente a la carpeta elegida al añadir y, una vez movida, sale de orxata. Si no se movió, siembra hasta un ratio o un tiempo límite, se para y acaba retirándose, o se procesa como película (vídeo + subtítulo español al NAS de Plex).

Incluye: alta por lotes (varios .torrent y magnets, un diálogo y un OK), selección de ficheros, fusión de duplicados, guardia de montaje y de espacio, límites de bajada y subida, UPnP/NAT-PMP, lista de bloqueo de IPs, estadísticas globales y por torrent con visor, búsqueda con plugins de qBittorrent (nova2), RSS con reglas, avisos por ntfy y por la extensión, login con contraseña y redes de confianza, CLI.

No hace: VPN ni atado a interfaz, importación desde otros clientes, creación de torrents, añadir datos existentes, carpeta vigilada, descarga del contenido al navegador, API compatible con qBittorrent ni bookmarklet.

## Pila
- Python 3.13 del sistema. Paquetes de Debian, sin pip: `python3-libtorrent` 2.0.11, `python3-aiohttp` 3.11.16 y, para pruebas, `python3-pytest` 8.3.5, `python3-pytest-asyncio` 0.25.1 y `python3-pytest-aiohttp` 1.1.0.
- Estado: SQLite (`sqlite3` de la biblioteca estándar) más los ficheros resume de libtorrent.
- Frontend: HTML, CSS y JavaScript plano con módulos ES. Sin compilación, sin npm y sin librerías externas.
- Extensión: Chromium Manifest V3 (Brave), JavaScript plano.

## Módulos
| Módulo | Responsabilidad (una frase) | Nivel | Depende de | Contrato |
|---|---|---|---|---|
| `config` | Carga la configuración de arranque (TOML) y define los ajustes de ejecución con validación. | trivial | — | docs/modulos/config.md |
| `store` | Persistencia SQLite: registros de torrents, totales, tráfico, ajustes, kv, búsqueda y RSS. | normal | config | docs/modulos/store.md |
| `paths` | Rutas: subcarpetas de compartir, validación de destinos, explorador de carpetas y traducción a `F:\`. | trivial | config | docs/modulos/paths.md |
| `auth` | Contraseña, cookies de sesión firmadas, token de API y redes de confianza. | trivial | store | docs/modulos/auth.md |
| `inspect` | Analiza .torrent y magnets para la vista previa y calcula el identificador del torrent. | trivial | — | docs/modulos/inspect.md |
| `blocklist` | Interpreta listas de bloqueo de IPs (P2P, DAT y CIDR, con o sin gzip). | trivial | — | docs/modulos/blocklist.md |
| `rules` | Decisiones puras: fin de siembra y plan de acciones de guardias y ciclo de vida. | normal | config | docs/modulos/rules.md |
| `engine` | Envoltorio de la sesión de libtorrent: alta, control, estado, alertas y resume data. | complejo | config, inspect | docs/modulos/engine.md |
| `stats` | Registra el tráfico por horas y agrega series y resúmenes para el visor. | normal | store | docs/modulos/stats.md |
| `notify` | Avisos: anillo en memoria para la web y la extensión, y envío a ntfy. | trivial | — | docs/modulos/notify.md |
| `subs` | Subtítulos españoles: busca `.srt` en la carpeta, extrae pistas incrustadas con ffmpeg y descarga probando yts-subs.com, opensubtitles.org y subdl.com (config `subs_sources`). | normal | — | docs/modulos/subs.md |
| `subsync` | Comprueba la sincronía de un `.srt` contra la voz del vídeo (ffmpeg + numpy, método de ffsubsync) y la corrige: desfase y velocidad de fotogramas. | normal | — | docs/modulos/subsync.md |
| `movie` | Carpeta de película: título y año, vídeo principal, nombre final y montaje en `<raíz>/<año>/<carpeta>/`. | normal | subs | docs/modulos/movie.md |
| `service` | Lógica de aplicación: lotes, «Procesar película», ciclo periódico, eventos del motor y vista combinada. | normal | config, store, paths, inspect, rules, engine, notify, subs, subsync, movie | docs/modulos/service.md |
| `search` | Gestor y ejecutor aislado (subproceso) de plugins nova2 de qBittorrent y trabajos de búsqueda. | normal | config, store | docs/modulos/search.md |
| `feedmeta` | Saca de cada elemento RSS los datos para mostrarlo: póster, tamaño, categoría, semillas, nota, sinopsis, IMDb/TMDB… Puro. | normal | — | docs/modulos/feedmeta.md |
| `imdb` | Póster, título y año de un código IMDb (API de sugerencias, sin clave), con caché en el Store. | normal | store | docs/modulos/imdb.md |
| `film` | Ficha de película (título en castellano, director, guion, reparto, sinopsis, nota, póster grande) de un código IMDb por su GraphQL pública, con caché en el Store. | normal | store | docs/modulos/film.md |
| `yts` | Últimas películas de YTS por su API JSON, agrupadas (película → versiones). | normal | — | docs/modulos/yts.md |
| `rss` | Interpreta feeds RSS/Atom (y YTS vía yts) con sus datos (feedmeta), pósters (imdb, inyectado), guarda un histórico completo por feed con sus leídos, sondea cada feed a su intervalo, aplica reglas y añade lo nuevo. | normal | store, feedmeta, yts | docs/modulos/rss.md |
| `web` | Servidor aiohttp: autenticación, estáticos, SSE y API de torrents, alta, carpetas, ajustes y avisos. | normal | auth, service, stats, notify, paths, store | docs/modulos/web.md |
| `webextra` | Rutas HTTP de búsqueda, RSS y estadísticas. | normal | web, search, rss, stats, service | docs/modulos/webextra.md |
| `main` | Punto de entrada: cableado, tareas periódicas, señales y apagado ordenado. | trivial | todos los de Python | docs/modulos/main.md |
| `cli` | Orden `orxata` en el servidor: add, list, status, passwd y token. | trivial | config, auth, store | docs/modulos/cli.md |
| `ui` | Interfaz web principal: lista, alta por lotes, detalles, ajustes y conexión. | normal | API (docs/API.md), docs/UI.md | docs/modulos/ui.md |
| `uiextra` | Pantallas de búsqueda, estadísticas y RSS. | normal | ui | docs/modulos/uiextra.md |
| `extension` | Extensión de Brave: intercepta magnets y .torrent y los envía (directo o con diálogo). Recoge avisos. | normal | API | docs/modulos/extension.md |
| `winclient` | Manejador de Windows para `magnet:` y `.torrent` que envía al servidor. | trivial | API | docs/modulos/winclient.md |
| `deploy` | Unidad systemd, script de instalación y despliegue en el servidor. | trivial | main, cli | docs/modulos/deploy.md |

El contrato HTTP común a `web`, `webextra`, `ui`, `uiextra`, `extension`, `winclient` y `cli` está en **docs/API.md**. Manda sobre cualquier otro documento.

## Orden de implementación
1. `config`, `inspect`, `blocklist`, `notify`, `subs`, `subsync`, `movie`
2. `store`, `paths`, `rules`
3. `auth`, `stats`, `engine`
4. `service`, `search`, `rss`, `film`
5. `web`, `webextra`
6. `main`, `cli`
7. `ui`, `uiextra`, `extension`, `winclient`
8. `deploy`

Sin dependencias circulares.

## Estructura de ficheros
```
orxata/                 paquete Python (uno por módulo; search es subpaquete)
  __main__.py           python3 -m orxata → main.run()
  static/               frontend (ui, uiextra)
tests/                  pytest, un fichero por módulo: tests/test_<modulo>.py
clients/extension/      extensión de Brave
clients/windows/        manejador de Windows
deploy/                 systemd e instalación
docs/                   ARQUITECTURA, API, UI y contratos
```

## Integración
- Punto de entrada: `python3 -m orxata` (`orxata/__main__.py` llama a `orxata.main.run()`).
- Configuración: TOML en la ruta de `ORXATA_CONFIG` (por defecto `/srv/orxata/config.toml`). Si el fichero no existe, valen los valores por defecto documentados en `docs/modulos/config.md`. Los ajustes que se editan desde la web viven en SQLite (`Settings`).
- Despliegue: código en `/srv/orxata/app`, configuración en `/srv/orxata/config.toml`, estado en `/srv/orxata/state` (SSD). Datos en `/datos/orxata`. Servicio `orxata.service` con `User=usuario` y `Restart=always`.
- Pruebas: se ejecutan **en el servidor** porque libtorrent solo está instalado allí. El repositorio está en `/datos/code/github/orxata`, que es el mismo directorio que `F:\code\github\orxata`. Comando: `ssh servidor "cd /datos/code/github/orxata && python3 -m pytest -q tests/test_<modulo>.py"`. Las pruebas nunca usan red externa; las de `engine` usan sesiones libtorrent locales sin DHT, LSD, UPnP ni NAT-PMP.
- Pruebas de integración previstas: arranque completo con estado temporal; lote de dos .torrent y un magnet con la API real; duplicado fusionado; puntual que termina, se mueve, para de sembrar y se recoge; pérdida de montaje que pausa todo y lo reanuda al volver; búsqueda con un plugin falso; reinicio que conserva torrents y estadísticas.

## Interfaz de usuario
Detalle visual en **docs/UI.md** (lo escribe el rol `grafico`). Estructura fija:
- **Barra superior** fija: marca, botón principal **Añadir**, campo de búsqueda (abre la pantalla Buscar), velocidades globales ↓ ↑ y menú (Estadísticas, RSS, Ajustes).
- **Pestañas de la lista**, cada una con su contador: Descargando · Descargado · Compartiendo · Errores. Por defecto se abre la primera con contenido, en ese orden de prioridad: Errores si hay alguno; si no, Descargando; si está vacía, Descargado.
  - Descargando: torrents no terminados (incluye metadatos, comprobando, en cola y pausados sin terminar).
  - Descargado: puntuales terminados aún en orxata. Si tenían «Mover a…», al terminar de moverse salen de la lista (los ficheros quedan en el destino). Botón **Procesar película** en cada fila: deja vídeo + `.srt` español con el mismo nombre (se busca en este orden: pista incrustada → subtítulo de la carpeta → descarga de yts-subs.com, opensubtitles.org o subdl.com), el usuario elige destino (carpeta local o compartida por Samba, definida en Ajustes) y año, mueve (con barra de progreso de la copia) a `<raíz del destino>/<año>/<carpeta>/`, borra lo demás y quita el torrent. Sin subtítulo: avisa y no toca nada.
  - Compartiendo: torrents de tipo compartir terminados, agrupados por subcarpeta.
  - Errores: error del motor o pausados por guardia.
- **Fila**: nombre, barra de progreso, tamaño, ↓/↑, ETA o ratio según la pestaña, y acciones al pasar el ratón (pausar/reanudar, copiar ruta de Windows, borrar).
- **Panel lateral de detalles** al pulsar una fila: General, Ficheros (prioridades), Pares y Trackers.
- **Diálogo de alta por lotes**: zona de soltar y botón de ficheros, área para pegar magnets, lista de elementos con nombre, tamaño, aviso de duplicado y desplegable de ficheros, selector de tipo Compartir/Puntual, subcarpeta de compartir (o nueva) o "mover al terminar a" (explorador de carpetas con favoritos y recientes), casilla "añadir pausado" y **OK**. Soltar ficheros en cualquier punto de la página abre el diálogo.
- **Banda de alerta** bajo la barra superior cuando hay guardia de montaje o de espacio.
- **Ajustes**, con la sección **Velocidad** en primer lugar. Luego Puntuales, Disco, Red, Lista de bloqueo, Avisos y Acceso (contraseña, token y descarga de la extensión).
- Responsive (móvil), tema claro u oscuro automático y atajos de teclado.

## Decisiones de diseño
- libtorrent embebido en un solo proceso Python — es el motor de qBittorrent y Deluge, probado durante años, y los plugins nova2 son Python.
- Paquetes de Debian en lugar de pip — versiones fijadas por la distribución, con actualizaciones de seguridad y sin compilar nada.
- Plugins de búsqueda en subproceso con tiempo límite — un plugin roto o que se cuelgue no tumba el servicio, y su memoria se libera al acabar.
- SSE en lugar de WebSocket — unidireccional, simple, y el navegador reconecta solo.
- Guardia de montaje (punto de montaje y marcador `/datos/orxata/.orxata`) — el servidor puede apagar `/datos` (`servidor-disco2-off.service`), y sin la guardia libtorrent re-descargaría a un directorio vacío.
- Los avisos del navegador van por la extensión y no por la API Notification — la web es HTTP en la tailnet, no es contexto seguro y Notification no está disponible.
- Identificador de torrent = hash v1 en hexadecimal (40 caracteres) si existe y, si no, hash v2 completo (64) — es estable y coincide entre inspect y engine.

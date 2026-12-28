# API HTTP — orxata

Contrato común a `web`, `webextra`, `ui`, `uiextra`, `extension`, `winclient` y `cli`. Base: `http://servidor:8095`. Todo JSON en UTF-8. Tiempos en segundos epoch (enteros), tamaños en bytes y velocidades en bytes/s.

## Convenciones
- Errores: código HTTP 400 (petición inválida), 401 (sin autenticar), 403 (falta cabecera CSRF), 404 (no existe o caducado), 409 (conflicto) o 500. Cuerpo `{"error": "<mensaje en castellano que dice qué falló y qué hacer>"}`.
- Autenticación. La petición pasa si se cumple una de estas condiciones:
  1. La IP de origen está en `trusted_networks` (configuración) y el navegador no lleva la cookie `orxata_out=1` (la pone «Cerrar sesión»).
  2. Lleva la cabecera `X-Orxata-Token: <token>` con el token de API.
  3. Lleva la cookie `orxata_session` válida. En este caso, todo método distinto de GET exige además la cabecera `X-Orxata-Request: 1`; sin ella, 403.
- Sin autenticar: rutas `/api/*` → 401. La ruta `/` sirve igualmente `index.html`, y la UI muestra el login al recibir 401.
- Sin autenticación: `GET /api/health`, `GET /api/session`, `POST /api/login`, `GET /` y `GET /static/*`.
- Identificador `id` de torrent: hash v1 en hexadecimal en minúsculas (40 caracteres) o, si el torrent es solo v2, hash v2 (64).

## Tipos

**TorrentView**
```json
{"id": "hex", "name": "str", "kind": "compartir|puntual", "share_sub": "str|null",
 "state": "metadata|checking|queued|downloading|seeding|paused|moving|error",
 "tab": "descargando|descargado|compartiendo|errores",
 "progress": 0.0, "size": 0, "done": 0, "down_rate": 0, "up_rate": 0, "eta": "int|null",
 "ratio": 0.0, "uploaded": 0, "downloaded": 0, "seeding_seconds": 0, "peers": 0, "seeds": 0,
 "save_path": "str", "content_path": "str", "windows_path": "str|null",
 "move_to": "str|null", "moved": false, "paused": false, "guard": "null|mount|space",
 "seeding_stopped": false, "processing": false, "process_stage": "null|queued|subs|sync|moving", "process_queue_pos": "int|null",
 "process_progress": "null|{copied:int, total:int, rate:float, eta:int|null}",
 "process_episodes": "null|{done:int, total:int}", "process_error": "str|null",
 "process_unsynced": false,
 "movie": "null|{title:str, year:int|null, folder:str, series:bool}", "error": "str|null", "added_at": 0, "finished_at": "int|null"}
```
`tab`: `errores` si `state == "error"` o `guard != null`; si no, `descargando` si no ha terminado; si no, `descargado` si `kind == "puntual"`; si no, `compartiendo`.
`windows_path` es `content_path` traducido con `path_map`, o `null` si no hay correspondencia.

`processing`: true con `process_stage` en `subs`, `sync` o `moving` (no con `queued`); mientras tanto no se puede borrar. `process_stage`: etapa de «Procesar película» (`queued` en la cola, `subs` busca el subtítulo, `sync` comprueba la sincronía, `moving` copia al NAS); null si no se procesa. `process_queue_pos`: posición (desde 1) en la cola, solo con `queued`. `process_progress`: progreso de la copia al NAS (bytes copiados y totales, `rate` en bytes/s desde que empezó la copia, `eta` en segundos o null); null mientras limpia la carpeta, si el destino está en el mismo disco o si no se procesa. `process_episodes`: avance de una serie en procesado (episodios terminados y total); null si no se procesa una serie. `process_error`: motivo del último fallo de procesado (se borra al volver a encolarla, reanudarla o borrarla). `process_unsynced`: true si el último procesado dejó el subtítulo junto al vídeo sin sincronía fiable y sigue pendiente de confirmar con «Mover igualmente»; false si se encola, se reanuda o se borra. `movie`: solo en puntuales; `title` y `year` salen del nombre y `folder` es el nombre de la carpeta final (`name` sin la extensión de vídeo si la lleva), sin tocar el disco. `series` es true si el nombre parece una serie (`SxxEyy`, `SNN`, `Season` o `Temporada`); entonces `title`, `year` y `folder` salen del nombre de la serie (`show_title`/`show_folder`).

**Global**
```json
{"down_rate": 0, "up_rate": 0,
 "guard": "null|mount|space", "free_bytes": 0, "dht_nodes": 0,
 "counts": {"descargando": 0, "descargado": 0, "compartiendo": 0, "errores": 0}}
```

**Destination** (carpeta de destino de «Procesar»)
```json
{"id": 1, "label": "str", "kind": "local|smb", "path": "str", "username": "str",
 "has_password": false, "shown": "str"}
```
`path` es una ruta absoluta del servidor para `local` o `//servidor/recurso[/subcarpeta]` para `smb`. `shown` es la ruta para enseñar: en local, traducida con `path_map` si hay correspondencia; en smb, `\\servidor\recurso\sub`. La contraseña nunca sale en la API; `has_password` dice si hay una guardada.

**Preview** (elemento pendiente de alta; caduca a la hora)
```json
{"token": "hex32", "id": "hex", "name": "str", "size": 0, "files": [{"index": 0, "path": "str", "size": 0}],
 "duplicate": false, "source": "file|magnet|url"}
```
Magnet sin metadatos: `size = -1`, `files = []` y `name` = parámetro `dn`, o el id si no hay `dn`.

**AddResult**: `{"token": "str|null", "id": "str|null", "name": "str", "status": "added|merged|error", "message": "str"}`. `merged` = ya existía y se le añadieron los trackers nuevos.

**Notice**: `{"id": 1, "at": 0, "level": "info|success|warning|error", "title": "str", "message": "str", "torrent_id": "str|null"}`.

**Settings**: objeto con los campos de `Settings` de docs/modulos/config.md, con sus mismos nombres. `rss_hidden_languages` es la lista de idiomas ocultos en todos los feeds (tokens como `"tr"` o `"@india"`): lista de códigos de 2 o 3 letras o `@india`, sin repetidos y como mucho 64; se normaliza a minúsculas y un valor inválido devuelve 400 con el mensaje del campo. `search_tabs_max` limita las pestañas de búsqueda guardadas: entero 1–100 (por defecto 20); fuera de rango devuelve 400.

## Sesión y acceso
| Método y ruta | Entrada | Salida |
|---|---|---|
| GET /api/health | — | `{"ok": true, "version": "str"}` |
| GET /api/session | — | `{"authenticated": bool, "trusted": bool, "password_set": bool}` |
| POST /api/login | `{"password"}` | 200 `{"ok": true}` y cookie; 401 si no coincide; 409 si no hay contraseña definida («Define una contraseña con `orxata passwd` en el servidor») |
| POST /api/logout | — | `{"ok": true}`, borra la cookie de sesión y, si hay contraseña definida, pone `orxata_out=1` (httponly, Strict, 10 años): la IP de confianza deja de valer en ese navegador hasta el siguiente login, que la borra. `trusted` en `/api/session` refleja esa marca. Con contraseña definida, el navegador que entra por IP de confianza recibe `orxata_trust` (httponly, Strict, 10 años; la pone `/api/session`, cualquier respuesta autenticada y el login); si la que lleva no es la actual (la contraseña cambió), la IP de confianza no le vale hasta volver a entrar. |
| POST /api/password | `{"password"}` (mínimo 8 caracteres) | `{"ok": true, "relogin": true}`. Cierra todas las sesiones: las cookies firmadas y la marca `orxata_trust` de la red de confianza dejan de valer (también los SSE abiertos, en ≤1 s). A quien llama le borra la cookie y le pone `orxata_out=1`, venga por cookie o por red de confianza. El token de API no se ve afectado |
| GET /api/token | — | `{"token": "str"}` |
| POST /api/token/rotate | — | `{"token": "str"}` |

## Estado y torrents
| Método y ruta | Entrada | Salida |
|---|---|---|
| GET /api/state | — | `{"torrents": [TorrentView], "global": Global}` |
| GET /api/events | — | SSE (ver abajo) |
| GET /api/torrents/{id} | — | `{"torrent": TorrentView, "files": [{"index","path","size","progress","priority"}], "peers": [{"ip","client","down_rate","up_rate","progress","flags"}], "trackers": [{"url","tier","status":"working|updating|error|idle","message","seeds","peers"}]}` |
| POST /api/torrents/{id}/pause, /resume, /recheck, /reannounce | — | `{"ok": true}` |
| POST /api/process | `{"ids": [str], "destination": int, "years": {id: int}}` | `{"results": [{"id","ok","message"}]}`, en el orden de `ids`. Encola «Procesar película o serie»: una detrás de otra en segundo plano; el resultado de cada una llega como aviso (`success` o `error`) y el estado se ve en `process_stage`. `years` es opcional (el año que falta se deduce del nombre); en series el año puede faltar si el nombre lo parece. Un id rechazado no impide los demás. 400 si `ids` no es una lista de textos no vacía, si `destination` no es un entero de un destino existente («Elige un destino.») o si `years` no es un objeto de enteros («Año no válido.») |
| POST /api/process/force | `{"ids": [str]}` | `{"results": [{"id","ok","message"}]}`, en el orden de `ids`. Encola «Mover igualmente» de películas o series con el subtítulo revisado (`process_unsynced`): mueve con la categoría y el año de la primera vez, sin buscar ni sincronizar subtítulos. Comprueba que todos los vídeos y subtítulos sigan junto a la descarga. Un id rechazado no impide los demás; el resultado de cada uno llega como aviso y el estado se ve en `process_stage`. 400 si `ids` no es una lista de textos no vacía. Rechaza cada id sin pendiente («Esta película no tiene un subtítulo pendiente de confirmar.») o si algún vídeo o subtítulo ya no existe («El vídeo o el subtítulo ya no están junto a la descarga; vuelve a procesarla.») |
| DELETE /api/torrents/{id}?files=0\|1 | — | `{"ok": true}` |
| POST /api/torrents/{id}/files | `{"priorities": [int]}` (una por fichero; 0 no descargar, 1 baja, 4 normal, 7 alta) | `{"ok": true}` |
| POST /api/torrents/bulk | `{"ids": [str], "action": "pause|resume|remove|remove_files"}` | `{"results": [{"id","ok": bool,"message"}]}` |

**SSE `/api/events`**: al conectar, `event: full` con `{"torrents": [...], "global": {...}}`. Después, cada segundo, `event: delta` con `{"upsert": [TorrentView que cambió], "removed": [id], "global": Global}`. Cuando hay un aviso, `event: notice` con un Notice. Cada 15 s, un comentario `: ping`. Si se supera el cupo de clientes SSE simultáneos, responde 503 `{"error": "..."}`.

## Destinos de «Procesar»
| Método y ruta | Entrada | Salida |
|---|---|---|
| GET /api/destinations | — | `{"destinations": [Destination]}` |
| POST /api/destinations | `{"label","kind","path","username"?,"password"?}` | 201 con el Destination creado. 400 con el mensaje de validación |
| PUT /api/destinations/{id} | mismo cuerpo; `password` opcional (ausente = conservar, cadena vacía = sustituir) | 200 con el Destination; 404 si no existe |
| DELETE /api/destinations/{id} | — | `{"ok": true}`; 404 si no existe |

Validación: etiqueta no vacía y de 40 caracteres como mucho; `kind` `local` o `smb`; en local la ruta debe ser absoluta; en smb se acepta `//servidor/recurso/sub`, `\\servidor\recurso\sub` o `smb://servidor/recurso/sub` y se guarda normalizada. Antes de guardar se comprueba que la raíz exista y sea una carpeta. Una etiqueta repetida (sin distinguir mayúsculas) da 400 («Ya hay un destino llamado «X».»).

## Alta
| Método y ruta | Entrada | Salida |
|---|---|---|
| POST /api/inspect | multipart: campos `file` (repetibles, .torrent) y/o `magnets` (texto, uno por línea) | `{"items": [Preview], "errors": [{"name","message"}]}` |
| GET /api/inspect/{token} | — | Preview; 404 si caducó |
| POST /api/add | `{"items": [{"token","priorities": [int]\|null}], "kind": "compartir\|puntual", "share_sub": "str\|null", "move_to": "str\|null", "paused": bool}` | `{"results": [AddResult]}` |
| POST /api/add-direct | multipart: `file` (repetible) y/o `magnets`; opcionales `kind`, `share_sub` y `move_to` | `{"results": [AddResult]}` |

En `/api/add`, `share_sub` es obligatorio si `kind = compartir` (si no existe, se crea) y se ignora en puntual. `move_to` solo vale en puntual y debe estar dentro de `browse_roots`. `/api/add-direct` usa `default_kind` y `default_share_sub` de Settings para lo que no venga.

## Carpetas
| Método y ruta | Entrada | Salida |
|---|---|---|
| GET /api/share-subs | — | `{"subs": [{"name","path","windows_path","count"}]}` (`count` = torrents en esa subcarpeta) |
| POST /api/share-subs | `{"name"}` | el objeto sub creado |
| GET /api/dirs?path= | sin `path`: raíces | `{"path": "str\|null", "windows_path": "str\|null", "parent": "str\|null", "dirs": [{"name","path"}]}` |
| POST /api/dirs/mkdir | `{"parent","name"}` | `{"path"}` |
| GET /api/dirs/places | — | `{"favorites": [path], "recent": [path]}` |
| POST /api/dirs/favorites | `{"path","favorite": bool}` | `{"favorites": [...], "recent": [...]}` |

`recent` se actualiza con cada `move_to` usado en un alta (máximo 8, el más reciente primero).

## Ajustes, red y avisos
| Método y ruta | Entrada | Salida |
|---|---|---|
| GET /api/settings | — | Settings |
| PUT /api/settings | Settings parcial | Settings completo; 400 con el campo inválido |
| GET /api/net | — | `{"listen_port","listening": bool,"upnp": "off\|pending\|ok\|error","incoming": bool,"dht_nodes","blocklist_ranges","blocklist_updated_at": "int\|null"}` |
| POST /api/blocklist/refresh | — | `{"ranges": int}` |
| GET /api/notifications?since=N | — | `{"last_id": int, "items": [Notice con id > N]}` |

## Estadísticas (webextra)
| Método y ruta | Salida |
|---|---|
| GET /api/stats/summary | `{"all_time": {"up","down","ratio"}, "today": {"up","down"}, "month": {"up","down"}, "torrents": {"active","seeding","total_ever"}, "since": "int\|null"}` |
| GET /api/stats/series?granularity=hour\|day\|month&count=N | `{"granularity", "points": [{"t","up","down"}]}`. Por defecto `count` es 48, 30 o 12 según la granularidad; máximo 400. Puntos sin tráfico a 0, del más antiguo al más reciente. |
| GET /api/stats/top?limit=20&order=uploaded\|ratio\|seeding_time | `{"items": [{"id","name","uploaded","downloaded","ratio","seeding_seconds","active": bool}]}` |

## Búsqueda (webextra)
**Result**: `{"name","link","size": int (-1 desconocido),"seeds": int (-1),"leech": int (-1),"engine_url","desc_link","plugin","pub_date": "int|null","sources": [plugin]}`.

| Método y ruta | Entrada | Salida |
|---|---|---|
| GET /api/search/plugins | — | `{"plugins": [{"name","display_name","url","version","categories": [str],"enabled": bool,"source_url": "str\|null"}]}` |
| POST /api/search/plugins | multipart `file` (.py), JSON `{"url"}` o JSON `{"filename","source"}` | el plugin instalado |
| GET /api/search/plugins/{name}/source | — | `{"name","source"}` |
| PUT /api/search/plugins/{name} | `{"source"?: str, "source_url"?: str\|null}` (al menos uno) | el plugin |
| POST /api/search/plugins/{name} | `{"enabled": bool}` | el plugin |
| DELETE /api/search/plugins/{name} | — | `{"ok": true}` |
| POST /api/search/plugins/update | — | `{"updated": [name], "errors": [{"name","message"}]}` |
| POST /api/search | `{"query","category": "all","plugins": [name]\|null}` | `{"job": "str", "tab": "str"}` (el mismo id) |
| GET /api/search/jobs/{job} | — | `{"job","query","status": "running\|done\|cancelled","engines": {"<plugin>": "running\|done\|timeout\|error: <msg>"},"results": [Result]}` (ordenados por seeds descendente) |
| DELETE /api/search/jobs/{job} | — | `{"ok": true}` |
| POST /api/search/fetch | `{"plugin","link"}` | Preview |
| GET /api/search/tabs | — | `{"items": [{"id","query","category","plugins": [name]\|null,"at","status","count"}]}` (más nueva al final, sin resultados) |
| GET /api/search/tabs/{id} | — | `{"id","query","category","plugins","at","status","engines","results"}`; 404 si no existe |
| DELETE /api/search/tabs/{id} | — | `{"ok": true}` (cancela si corre y la borra); 404 si no existe |
| DELETE /api/search/tabs | — | `{"ok": true}` |
| GET /api/search/saved | — | `{"items": [{"query","category"}]}` |
| POST /api/search/saved | `{"query","category"}` | lista nueva |
| DELETE /api/search/saved | `{"query","category"}` | lista nueva |

Categorías: `all, anime, books, games, movies, music, pictures, software, tv`.

## RSS (webextra)
**Rule**: `{"id","name","feed_id": "int|null (null = todos)","include": "regex","exclude": "regex|''","kind","share_sub": "str|null","move_to": "str|null","enabled": bool}`.

| Método y ruta | Entrada | Salida |
|---|---|---|
| GET /api/rss/feeds | — | `{"feeds": [{"id","host","name","enabled","last_checked": "int\|null","last_error": "str\|null","kind": "rss\|yts","max_items": int,"interval_min": int,"next_check": "int\|null","item_count": int,"history_count": int,"unread_count": int,"quick_puntual": bool}]}` (`quick_puntual`: Descargar en la web añade el torrent como puntual al momento, sin diálogo; por defecto `false`; `item_count` es la última lectura y `history_count`/`unread_count`, el histórico completo y lo que queda sin leer) |
| POST /api/rss/feeds | `{"url","name","max_items"?,"interval_min"?}` | el feed, misma forma que en GET (nunca lleva la URL: puede llevar la clave del tracker; solo `host`) (`kind` según la URL: `yts` para YTS, que se lee por su API; por defecto 200 novedades cada 24 h en YTS y 100 cada hora en el resto) |
| POST /api/rss/feeds/order | `{"ids": [int, ...]}` (todos los feeds, sin repetidos) | `{"feeds": [...]}` igual que `GET /api/rss/feeds`, en el orden nuevo. 400 si `ids` no es una lista de enteros o no coincide con los feeds existentes |
| POST /api/rss/feeds/{id} | `{"name"?,"enabled"?,"max_items"? (10–500),"interval_min"? (15–10080),"quick_puntual"? (bool)}` | el feed; `max_items` es el tamaño de página del histórico; 400 si un valor está fuera de rango o `quick_puntual` no es booleano |
| POST /api/rss/feeds/{id}/refresh | — | `{"added": int, "feed": Feed}` (lee ese feed ahora, sin esperar a su intervalo) |
| DELETE /api/rss/feeds/{id} | — | `{"ok": true}` |
| GET /api/film/{imdb} | — | `{"film": {"imdb","url","title","original_title","year","certificate","runtime_min","countries": [str],"genres": [str],"rating","votes","metascore","plot","poster","directors": [str],"writers": [str],"cast": [{"name","character","photo"}]}}` (ficha de IMDb en castellano; claves siempre presentes, `null`/`[]` si faltan; detalle en docs/modulos/film.md). 400 código mal formado, 404 IMDb no lo tiene, 502 IMDb no responde |
| GET /api/rss/feeds/{id}/items | — | `{"items": [{"guid","title","published": "int\|null","added": "int\|null","matched_rule": "int\|null","meta": FeedMeta}]}` (última lectura; `added` es el epoch en que orxata incorporó la entrada y puede ser `null`). **Sin `link`** (lleva la clave del tracker); `guid` es un identificador opaco (`sha256` del guid del feed, 16 hex) que solo sirve para `fetch`. **FeedMeta**: dict con solo las claves encontradas de docs/modulos/feedmeta.md (`image`, `page`, `size`, `category`, `type`, `resolution`, `genre`, `rating`, `runtime`, `seeders`, `leechers`, `completed`, `uploader`, `note`, `synopsis`, `imdb`, `tmdb`, `tvdb`) más, si el póster sale de IMDb, `poster_source: "imdb"`, `imdb_title` e `imdb_year`. En YTS, además `genres`, `year`, `language`, `mpa_rating`, `trailer` y el elemento lleva `"versions": [{"guid","quality","source","codec","bit_depth","audio","size","seeders","leechers","published","repack","matched_rule"}]` (una por torrent; el `guid` de la versión es el que se pasa a `fetch`) |
| GET /api/rss/feeds/{id}/history?offset=0&limit=100 | `offset` ≥ 0 y `limit` 1–500 (por defecto 0 y 100) | `{"items": [Item como en /items, con "read": bool], "total": int, "unread_count": int}`: histórico completo del feed de lo más reciente a lo más antiguo; `total` y `unread_count` cubren todo el histórico. Mismos datos y **sin `link`**. `offset`/`limit` inválidos → 400; feed inexistente → 404 |
| POST /api/rss/feeds/{id}/read | `{"guids": [str, ...]}` o `{"all": true}` | `{"unread_count": int}`; marca esos elementos (o todo el histórico) como leídos. Lista vacía, valores no cadena o cuerpo sin `guids` ni `all` → 400; feed inexistente → 404 |
| POST /api/rss/feeds/{id}/fetch | `{"guid"}` | Preview (el servidor descarga el .torrent del elemento, con la clave del feed, y lo registra como en `/api/search/fetch`). 404 si el guid no está en el histórico; 502 si no se pudo descargar o no es un torrent válido |
| GET /api/rss/rules | — | `{"rules": [Rule]}` |
| POST /api/rss/rules | Rule sin id | Rule |
| PUT /api/rss/rules/{id} | Rule | Rule |
| DELETE /api/rss/rules/{id} | — | `{"ok": true}` |
| POST /api/rss/refresh | — | `{"added": int}` (lee todos los feeds activos ahora) |
| GET /api/yts/movies | query `q`, `quality`, `genre`, `min_rating`, `sort`, `page` (todos opcionales) | `{"items": [Item como en GET /api/rss/feeds/{id}/items, con versions], "movie_count": int, "page": int, "page_size": int}` (explora el catálogo entero de YTS; 400 si un filtro no vale; 502 si YTS no responde) |
| POST /api/yts/fetch | `{"guid"}` | Preview como en `/api/rss/feeds/{id}/fetch`. 400 sin `guid`; 404 si la versión ya no está en la lista; 502 si no se pudo descargar |

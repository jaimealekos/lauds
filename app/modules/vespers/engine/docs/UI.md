# UI — orxata

Especificación visual y de comportamiento de la interfaz web (módulos `ui` y `uiextra`). Ficheros: `orxata/static/index.html`, `orxata/static/style.css` y `orxata/static/js/*.js`. HTML, CSS y JavaScript plano con módulos ES; sin librerías, sin fuentes externas, sin imágenes salvo SVG en línea. El contrato de datos es **docs/API.md** y manda sobre este documento.

Principios: minimalista, ordenado e intuitivo. Lo que más se usa (las cuatro pestañas de la lista y Buscar, Procesar película, pausa) está siempre a un clic y en el mismo sitio; añadir no tiene botón fijo: soltar, pegar o la tecla `a` (5, 9); lo que más se lee (progreso, velocidad, ETA o ratio, guardia) va en primer plano, con números tabulares. Un solo color de acento; el resto del color solo comunica estado.

---

## 1. Tokens CSS

Todo valor de color, tamaño, radio y sombra sale de estas variables. Ningún componente usa un color literal.

### 1.1 Color

```css
:root {
  color-scheme: light dark;
  /* Tema claro (por defecto) */
  --bg:            #f5f6f8;  /* fondo de página */
  --surface:       #ffffff;  /* filas, tarjetas, diálogos, panel, barra superior */
  --surface-2:     #eef0f3;  /* fila con puntero encima, cabeceras de grupo, campos de solo lectura */
  --border:        #d5d9df;  /* separadores y bordes de tarjetas (decorativo) */
  --ctrl-border:   #7d8590;  /* borde de campos, casillas y selectores (3,73:1 sobre --surface) */
  --text:          #1b1f24;  /* texto principal */
  --text-2:        #57606a;  /* texto secundario, etiquetas, unidades */
  --accent:        #0a63c9;  /* acento, enlaces, foco, bajada, barra de progreso */
  --accent-hover:  #0954ab;
  --accent-soft:   #e6f0fb;  /* fondo de seleccionado y de pestaña activa */
  --on-accent:     #ffffff;  /* texto sobre --accent y --danger */
  --up:            #1a7f37;  /* subida, sembrando, éxito */
  --up-soft:       #e6f4ea;
  --danger:        #c0281a;  /* error, borrar */
  --danger-hover:  #a32114;
  --danger-soft:   #fdecea;
  --warning:       #8a5a00;  /* guardia, aviso */
  --warning-soft:  #fff3d1;
  --track:         #e1e4e8;  /* carril de la barra de progreso */
  --scrim:         rgba(16, 18, 20, 0.40);  /* velo bajo diálogos y panel superpuesto */
  --skeleton:      #e9ecef;
}

@media (prefers-color-scheme: dark) {
  :root {
    --bg:            #101214;
    --surface:       #181b1f;
    --surface-2:     #22262b;
    --border:        #33393f;
    --ctrl-border:   #6e7781;
    --text:          #e6e8eb;
    --text-2:        #9aa3ad;
    --accent:        #4c9dff;
    --accent-hover:  #6cb0ff;
    --accent-soft:   #15263b;
    --on-accent:     #0b1220;  /* en oscuro el texto sobre acento y peligro es oscuro */
    --up:            #3fb950;
    --up-soft:       #12261a;
    --danger:        #ff7b72;
    --danger-hover:  #ff958e;
    --danger-soft:   #3a1a19;
    --warning:       #e3b341;
    --warning-soft:  #33280f;
    --track:         #2c3137;
    --scrim:         rgba(0, 0, 0, 0.60);
    --skeleton:      #23272c;
  }
}
```

Colores por papel:

| Papel | Claro | Oscuro |
|---|---|---|
| Fondo | `#f5f6f8` | `#101214` |
| Superficie | `#ffffff` | `#181b1f` |
| Texto | `#1b1f24` | `#e6e8eb` |
| Texto secundario | `#57606a` | `#9aa3ad` |
| Acento / bajada | `#0a63c9` | `#4c9dff` |
| Éxito / subida / sembrando | `#1a7f37` | `#3fb950` |
| Error | `#c0281a` | `#ff7b72` |
| Aviso / guardia | `#8a5a00` | `#e3b341` |

### 1.2 Tipografía

```css
:root {
  --font: system-ui, -apple-system, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif;
  --mono: ui-monospace, "Cascadia Mono", "Segoe UI Mono", Consolas, "Liberation Mono", monospace;

  --fs-xs: 12px;  --lh-xs: 16px;   /* pie, etiquetas, contadores, ejes */
  --fs-sm: 13px;  --lh-sm: 18px;   /* texto secundario, segunda línea de fila */
  --fs-md: 14px;  --lh-md: 20px;   /* cuerpo, nombre de torrent, controles */
  --fs-lg: 16px;  --lh-lg: 24px;   /* subtítulo, título de sección y de diálogo */
  --fs-xl: 20px;  --lh-xl: 28px;   /* título de pantalla */
  --fs-rss-meta: 20px; --lh-rss-meta: 26px;  /* año y nota en la línea del título de RSS (14.3) */
  --fs-rss-name: 21px; --lh-rss-name: 28px;  /* nombre en la línea del título de RSS (14.3–14.5b) */
  --fs-2xl: 28px; --lh-2xl: 34px;  /* cifras de tarjetas de estadísticas */
}
html { font-family: var(--font); font-size: var(--fs-md); line-height: var(--lh-md); color: var(--text); background: var(--bg); -webkit-font-smoothing: antialiased; }
.num { font-variant-numeric: tabular-nums; }   /* toda cifra que cambia: velocidades, %, ETA, ratio, tamaños, contadores */
```

| Nivel | Tamaño / interlineado | Grosor | Espaciado entre letras |
|---|---|---|---|
| Título de pantalla (h1) | 20px / 28px | 600 | -0.01em |
| Subtítulo, título de sección o diálogo (h2) | 16px / 24px | 600 | 0 |
| Cuerpo y nombre de torrent | 14px / 20px | 400 (nombre: 500) | 0 |
| Secundario | 13px / 18px | 400 | 0 |
| Pie y ejes | 12px / 16px | 400 | 0 |
| Etiqueta (cabecera de columna, etiqueta de campo, contador) | 12px / 16px | 500 | 0.02em |
| Cifra de tarjeta | 28px / 34px | 600 | -0.02em |
| Rutas y hashes | `--mono` 12px / 16px | 400 | 0 |

Sin mayúsculas forzadas en ningún sitio. En `<640px` el cuerpo sigue en 14px; los campos de texto usan 16px para que iOS no amplíe la página al enfocarlos.

### 1.3 Espaciado, medidas, radios, sombras, capas y movimiento

```css
:root {
  --sp-1: 4px; --sp-2: 8px; --sp-3: 12px; --sp-4: 16px; --sp-5: 24px; --sp-6: 32px; --sp-7: 48px;

  --topbar-h: 60px;
  --band-h: 44px;          /* altura mínima de banda de alerta */
  --tabs-h: 48px;
  --row-h: 60px;           /* fila de torrent en ≥640px */
  --ctrl-h: 44px;          /* botones, campos, selectores, pestañas */
  --icon: 20px;            /* icono dentro de botón */
  --icon-sm: 16px;         /* icono en línea con texto */
  --content-max: 1440px;   /* ancho máximo de la lista */
  --form-max: 760px;       /* ancho máximo de Ajustes, RSS y formularios */
  --panel-w: 480px;        /* panel de detalles */
  --dialog-w: 720px;       /* diálogo de alta */
  --dialog-sm-w: 440px;    /* confirmaciones */
  --film-w: 640px;         /* ficha de película (14.7), flotante y diálogo táctil */
  --film-max-h: 720px;     /* alto máximo de la ficha flotante */
  --film-poster-w: 200px;  /* póster de la ficha (alto 300px) */
  --film-poster-w-sm: 120px; /* póster en la hoja móvil (alto 180px) */
  --film-tint-opacity: 0.12; /* tinte del póster difuminado; igual en claro y oscuro, tope por contraste (20.1) */
  --rss-poster-w: 140px;   /* carátula de la tabla RSS en ≥1024px (14.3); 112px en 640–1023px y 96px en <640px (14.4) */
  --rss-poster-h: 210px;   /* 2:3; 168px en 640–1023px y 144px en <640px */
  --rss-cols: minmax(250px, 1fr) 96px 96px 88px 72px 64px 96px 164px; /* columnas de la tabla RSS tras el póster; cambia por ancho (14.3, 14.4) */

  --r-sm: 4px;    /* barra de progreso, insignias */
  --r-md: 8px;    /* botones, campos, chips cuadrados, filas de lista en móvil */
  --r-lg: 12px;   /* tarjetas, diálogos, panel, menús */
  --r-pill: 999px;/* contadores, chips de filtro, interruptores */

  --shadow-1: 0 1px 2px rgba(16, 24, 40, 0.06), 0 1px 3px rgba(16, 24, 40, 0.10);   /* tarjetas, barra superior */
  --shadow-2: 0 4px 12px rgba(16, 24, 40, 0.12), 0 2px 4px rgba(16, 24, 40, 0.08);  /* menús, toasts, barra de selección */
  --shadow-3: 0 16px 40px rgba(16, 24, 40, 0.22);                                    /* diálogos y panel */

  --z-topbar: 100; --z-band: 90; --z-selbar: 150; --z-scrim: 190; --z-panel: 200;
  --z-dialog: 300; --z-menu: 350; --z-toast: 400; --z-drop: 500; --z-tooltip: 600;

  --t-fast: 120ms;  --t-med: 200ms;  --ease: cubic-bezier(0.2, 0, 0, 1);
  --focus: 0 0 0 2px var(--bg), 0 0 0 4px var(--accent);
}
@media (prefers-color-scheme: dark) {
  :root {
    --shadow-1: 0 1px 2px rgba(0, 0, 0, 0.40);
    --shadow-2: 0 4px 12px rgba(0, 0, 0, 0.50), 0 0 0 1px var(--border);
    --shadow-3: 0 16px 40px rgba(0, 0, 0, 0.60), 0 0 0 1px var(--border);
  }
}
@media (prefers-reduced-motion: reduce) {
  :root { --t-fast: 0ms; --t-med: 0ms; }
  .bar.indeterminate, .skeleton, .film-skel { animation: none !important; }
  .spinner { animation-duration: 1.6s !important; }
}
```

Regla de espaciado: dentro de un control, 8 o 12; entre controles relacionados, 8; entre grupos, 16 o 24; entre secciones, 32. Márgenes laterales de página: 12px (`<640`), 16px (640–1023), 24px (`≥1024`).

### 1.4 Formatos de cifras

Una sola función por formato (`js/format.js`), locale `es-ES`:

| Dato | Regla | Ejemplos |
|---|---|---|
| Tamaño | base 1024, unidades `B, KB, MB, GB, TB`, 3 cifras significativas, coma decimal | `812 KB`, `1,23 GB`, `12,3 GB`, `123 GB` |
| Tamaño desconocido (`-1`) | `—` | |
| Velocidad | tamaño + `/s`; 0 o menos de 1 KB/s → `—` en `--text-2` | `2,41 MB/s` |
| Porcentaje | `progress*100` con 1 decimal si < 100, sin decimales en 100; nunca redondear a 100 si no es 1.0 (tope 99,9) | `45,2 %`, `100 %` |
| ETA | `null` → `∞`; `<60 s` → `<1 min`; `<1 h` → `12 min`; `<1 d` → `3 h 05 min`; `<100 d` → `4 d 7 h`; resto → `>99 d` | |
| Ratio | 2 decimales; `≥100` → `100+` | `1,45` |
| Duración (siembra) | `<1 h` → `42 min`; `<1 d` → `5 h 20 min`; resto → `12 d 4 h` | |
| Fecha absoluta | `dd/mm/aaaa hh:mm` | `07/10/2026 14:05` |
| Fecha relativa (listas) | `hace 5 min`, `hace 3 h`, `hace 2 d`; ≥30 d → fecha `dd/mm/aaaa`; atributo `title` con la absoluta | |

Espacio fino no separable (` `) entre cifra y unidad y antes de `%`.

---

## 2. Iconos

Un único `<svg style="display:none">` al principio de `<body>` con un `<symbol>` por icono; se usan con `<svg class="i" aria-hidden="true"><use href="#i-nombre"/></svg>`.

```css
.i { width: var(--icon); height: var(--icon); flex: none; stroke: currentColor; fill: none;
     stroke-width: 2; stroke-linecap: round; stroke-linejoin: round; }
.i-sm { width: var(--icon-sm); height: var(--icon-sm); }
```

Todos con `viewBox="0 0 24 24"`. Lo que figura como `circle`/`rect` va como elemento propio dentro del `symbol`. "relleno" = el elemento lleva `fill="currentColor" stroke="none"`.

| id | Uso | Contenido |
|---|---|---|
| `i-logo` | marca, favicon | `path d="M6 4h12l-1.6 15.2a2 2 0 0 1-2 1.8H9.6a2 2 0 0 1-2-1.8z"`, `path d="M6.6 9.5h10.8"`, `path d="M13 4l2.5-2.5"` (vaso con pajita) |
| `i-plus` | Añadir | `path d="M12 5v14M5 12h14"` |
| `i-search` | Buscar | `circle cx="11" cy="11" r="7"`, `path d="M20 20l-4-4"` |
| `i-down` | bajada, descargando | `path d="M12 4v16M6 14l6 6 6-6"` |
| `i-up` | subida, sembrando | `path d="M12 20V4M6 10l6-6 6 6"` |
| `i-pause` | pausar, en pausa | `rect x="6" y="5" width="4" height="14" rx="1"`, `rect x="14" y="5" width="4" height="14" rx="1"` |
| `i-play` | reanudar | `path d="M7 4.5v15l12-7.5z"` |
| `i-copy` | copiar ruta | `rect x="9" y="9" width="11" height="11" rx="2"`, `path d="M15 9V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v7a2 2 0 0 0 2 2h3"` |
| `i-trash` | borrar | `path d="M4 7h16M10 11v6M14 11v6M6 7l1 12a2 2 0 0 0 2 2h6a2 2 0 0 0 2-2l1-12M9 7V4h6v3"` |
| `i-film` | Procesar película, procesando | `rect x="3" y="4" width="18" height="16" rx="2"`, `path d="M7 4v16M17 4v16M3 9h4M3 15h4M17 9h4M17 15h4"` (tira de película) |
| `i-check` | casilla, hecho | `path d="M5 12.5l4.5 4.5L19 7"` |
| `i-warning` | aviso de sincronía | triángulo con exclamación (24×24, trazo estándar) |
| `i-x` | cerrar, quitar | `path d="M6 6l12 12M18 6L6 18"` |
| `i-more` | más acciones | tres `circle` relleno `r="1.75"` en `cx="12"` y `cy` 5, 12 y 19 |
| `i-chev-down` / `-up` / `-right` / `-left` | desplegables, volver | `path d="M6 9l6 6 6-6"` / `"M6 15l6-6 6 6"` / `"M9 6l6 6-6 6"` / `"M15 6l-6 6 6 6"` |
| `i-folder` | carpeta | `path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"` |
| `i-folder-plus` | nueva carpeta | el de `i-folder` + `path d="M12 10.5v5M9.5 13h5"` |
| `i-star` | favorito (vacío) / relleno = favorito activo | `path d="M12 3.5l2.6 5.3 5.9.9-4.25 4.1 1 5.8L12 16.9l-5.25 2.7 1-5.8L3.5 9.7l5.9-.9z"` |
| `i-clock` | en cola, recientes | `circle cx="12" cy="12" r="9"`, `path d="M12 7v5l3 2"` |
| `i-magnet` | magnet, metadatos | `path d="M6 3v8a6 6 0 0 0 12 0V3h-4v8a2 2 0 0 1-4 0V3z"`, `path d="M6 7h4M14 7h4"` |
| `i-file` | fichero .torrent | `path d="M6 3h8l4 4v14H6zM14 3v4h4"` |
| `i-shield` | guardia | `path d="M12 3l8 3v6c0 4.5-3.4 8.3-8 9-4.6-.7-8-4.5-8-9V6z"`, `path d="M12 8v5M12 16h.01"` |
| `i-alert` | error | `circle cx="12" cy="12" r="9"`, `path d="M12 7.5v5.5M12 16.5h.01"` |
| `i-info` | aviso informativo | `circle cx="12" cy="12" r="9"`, `path d="M12 11v5.5M12 7.5h.01"` |
| `i-move` | moviendo | `path d="M5 12h14M13 6l6 6-6 6"` |
| `i-refresh` | comprobar, reintentar, actualizar | `path d="M20 11a8 8 0 1 0-2.3 5.7M20 4v7h-7"` |
| `i-card` | ficha de película (14.7) | `rect x="3" y="5" width="18" height="14" rx="2"`, `circle cx="8.5" cy="11" r="2"`, `path d="M5.5 16.5c.6-1.6 1.6-2.4 3-2.4s2.4.8 3 2.4"`, `path d="M14 10h4M14 14h4"` (tarjeta con retrato y dos renglones) |
| `i-external` | abrir en el sitio | `path d="M14 4h6v6M20 4l-9 9M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5"` |
| `i-drop` | zona de soltar | `path d="M12 3v12M7 10l5 5 5-5M4 17v2a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-2"` |
| `i-stats` | Estadísticas | `path d="M4 20h16M7 16v-5M12 16V6M17 16V9"` |
| `i-rss` | RSS | `circle cx="5.5" cy="18.5" r="1.5"` relleno, `path d="M4 11a9 9 0 0 1 9 9M4 4a16 16 0 0 1 16 16"` |
| `i-settings` | Ajustes | `path d="M4 7h10M18 7h2M4 17h4M12 17h8"`, `circle cx="16" cy="7" r="2"`, `circle cx="10" cy="17" r="2"` |
| `i-logout` | cerrar sesión | `path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4M16 17l5-5-5-5M21 12H9"` |
| `i-eye` | mostrar token | `path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7S2 12 2 12z"`, `circle cx="12" cy="12" r="3"` |
| `i-keyboard` | atajos | `rect x="2.5" y="6" width="19" height="12" rx="2"`, `path d="M6 10h.01M10 10h.01M14 10h.01M18 10h.01M7 14h10"` |
| `i-bolt` | descarga rápida puntual (14.3.1) | `path d="M13 2.5L5 13.5h6l-1 8 8-11h-6z"` (rayo) |
| `i-spinner` | cargando | `circle cx="12" cy="12" r="9" stroke-opacity="0.25"`, `path d="M21 12a9 9 0 0 0-9-9"`; clase `.spinner { animation: spin 0.8s linear infinite }`, `@keyframes spin { to { transform: rotate(360deg) } }` |

Favicon: `<link rel="icon" href="data:image/svg+xml,...">` con `i-logo` en trazo `#0a63c9`, `stroke-width="2"`, sin relleno.

---

## 3. Controles base

Todo elemento pulsable mide al menos 44×44 px de área de acierto. Los que se dibujan más pequeños (chips de 32px, casillas de 18px) amplían su área con `.hit::after { content: ""; position: absolute; inset: -6px; }` (el padre lleva `position: relative`) o se envuelven en una etiqueta de 44px.

Foco: `:focus-visible { outline: none; box-shadow: var(--focus); }` en todos los controles. Nunca se quita el foco sin sustituirlo. Las filas de lista usan `outline: 2px solid var(--accent); outline-offset: -2px;`.

### 3.1 Botones

Altura `--ctrl-h` (44px), padding horizontal 16px (con icono: 12px izquierda, separación icono-texto 8px), radio `--r-md`, texto 14px peso 500, transición `background var(--t-fast) var(--ease)`.

| Variante | Reposo | Puntero encima | Pulsado | Desactivado |
|---|---|---|---|---|
| Primario | fondo `--accent`, texto `--on-accent` | fondo `--accent-hover` | `transform: translateY(1px)` | opacidad 0.45, `cursor: not-allowed` |
| Secundario | fondo `--surface`, borde 1px `--ctrl-border`, texto `--text` | fondo `--surface-2` | fondo `--border` | opacidad 0.45 |
| Fantasma (barra, filas) | fondo transparente, texto `--text-2` | fondo `--surface-2`, texto `--text` | fondo `--border` | opacidad 0.35 |
| Peligro | fondo `--danger`, texto `--on-accent` | fondo `--danger-hover` | `translateY(1px)` | opacidad 0.45 |
| Botón de icono | 44×44, fantasma, icono 20px centrado | como fantasma | como fantasma | opacidad 0.35 |

Foco: `--focus`. Cargando: el botón conserva su ancho (`min-width` fijado al ancho actual al empezar), el texto se sustituye por `i-spinner` de 20px centrado, `aria-busy="true"` y `disabled`. Todo botón de icono lleva `aria-label` y `title` con el mismo texto.

### 3.2 Campos de texto, número, hora y selector

Altura 44px, padding 0 12px, fondo `--surface`, borde 1px `--ctrl-border`, radio `--r-md`, texto 14px (16px en `<640px`), marcador de posición en `--text-2`.

- Puntero encima: borde `--text-2`.
- Foco: borde `--accent` y `--focus`.
- Desactivado: fondo `--surface-2`, texto `--text-2`, opacidad 1.
- Solo lectura: fondo `--surface-2`, sin borde visible (`border-color: transparent`).
- Error: borde `--danger` 1px más `box-shadow: 0 0 0 1px var(--danger)`; debajo, mensaje 12px/16px en `--danger` con `i-alert` 16px delante, `id` enlazado con `aria-describedby` y `aria-invalid="true"` en el campo. El mensaje de error del servidor (`{"error"}`) se muestra literal. El error se quita al editar el campo.
- Etiqueta encima, 12px peso 500 `--text-2`, margen inferior 4px. Ayuda debajo, 12px `--text-2`, margen superior 4px.
- Rutas: fuente `--mono`.
- `<select>`: `appearance: none`, `i-chev-down` 16px a 12px del borde derecho (fondo SVG en línea en CSS como `background-image` con el mismo trazo), padding derecho 36px.
- Campo con unidad (velocidades): `[número 120px][selector de unidad 88px]` unidos, el número con radio solo a la izquierda.

### 3.3 Casilla, radio, interruptor y control segmentado

- Casilla: 18×18, radio 4px, borde 1.5px `--ctrl-border`, fondo `--surface`. Marcada: fondo y borde `--accent`, `i-check` 14px en `--on-accent` con `stroke-width: 3`. Indeterminada: barra horizontal 10×2 en `--on-accent` sobre `--accent`. Puntero encima: borde `--accent`. Foco: `--focus` en la casilla. Desactivada: opacidad 0.45. Se envuelve en `<label>` de 44×44 como mínimo.
- Radio: 18×18 circular, mismos colores; marcado: punto interior de 8px `--accent`.
- Interruptor (booleanos de Ajustes y RSS): pista 36×20 radio pill, fondo `--ctrl-border`; encendido: fondo `--accent`; pomo 16×16 `--surface` con `--shadow-1`, desplazamiento 16px, transición `--t-fast`. `role="switch"` y `aria-checked`. Área de acierto 44×44.
- Control segmentado (Compartir/Puntual, Horas/Días/Meses, modo de velocidad): contenedor `--surface-2`, radio `--r-md`, padding 2px; segmentos de 40px de alto (más los 2px de padding = 44px), texto 14px 500 `--text-2`; seleccionado: fondo `--surface`, texto `--text`, `--shadow-1`. `role="radiogroup"` con `role="radio"` y `aria-checked`; flechas ← → mueven la selección.

### 3.4 Enlaces

Texto `--accent`, sin subrayado; con puntero encima o foco, subrayado 1px con `text-underline-offset: 3px`. Visitado: igual. Enlaces externos llevan `i-external` 16px detrás y `target="_blank" rel="noopener noreferrer"`.

### 3.5 Insignias, contadores y chips

- Contador (pestañas): pill, alto 20px, padding 0 7px, 12px 600 `.num`; neutro: fondo `--surface-2`, texto `--text-2` (Descargando, Descargado y Compartiendo, siempre); Errores con > 0: fondo `--danger`, texto `--on-accent`; en 0 siempre neutro.
- Insignia de estado: alto 20px, radio `--r-sm`, padding 0 6px, 12px 500, fondo `*-soft` y texto del color fuerte (`--danger` sobre `--danger-soft`, etc.).
- Chip (subcarpetas, favoritos, búsquedas guardadas, motores): alto 32px + `.hit`, radio pill, padding 0 12px, borde 1px `--border`, texto 13px; seleccionado: fondo `--accent-soft`, borde `--accent`, texto `--accent`.

### 3.6 Barra de progreso

```css
.bar { height: 6px; border-radius: var(--r-sm); background: var(--track); overflow: hidden; }
.bar > i { display: block; height: 100%; width: calc(var(--p) * 100%); background: var(--bar-color, var(--accent));
           transition: width var(--t-med) linear; }
.bar.indeterminate > i { width: 100%; background: repeating-linear-gradient(45deg, var(--bar-color, var(--accent)) 0 8px, var(--track) 8px 16px);
                         background-size: 22.63px 22.63px; animation: stripes 1s linear infinite; }
@keyframes stripes { to { background-position: 22.63px 0; } }
```
`role="progressbar"`, `aria-valuemin="0"`, `aria-valuemax="100"`, `aria-valuenow` (sin él si es indeterminada), `aria-label="Progreso de <nombre>"`.

### 3.7 Menús y ventanas emergentes

Fondo `--surface`, radio `--r-lg`, `--shadow-2`, padding 4px, ancho mínimo 220px. Elemento: alto 44px, padding 0 12px, icono 20px + texto 14px, separación 12px; puntero encima o foco: fondo `--surface-2`. Separador: 1px `--border` con margen 4px 0. Se abren a 4px del botón, alineados a su borde derecho. `role="menu"`/`menuitem` (o `menuitemradio`), flechas ↑ ↓ recorren, Esc cierra y devuelve el foco al botón, clic fuera cierra.

Información emergente (`title` nativo) en todos los botones de icono. Tooltips propios solo en gráficos (sección 13).

---

## 4. Estructura general y navegación

```
<body>
  svg de símbolos (oculto)
  header.topbar            fija, z --z-topbar
  div.band#conn            banda de conexión (oculta salvo desconexión)
  div.band#guard           banda de guardia (oculta salvo guardia)
  main#view                pantalla según la ruta
  aside#details            panel de detalles (oculto)
  div#selbar               barra de selección (oculta)
  div#toasts               role="region" aria-label="Avisos"
  div#drop                 velo de soltar (oculto)
  dialog#add, dialog#confirm, dialog#process, dialog#keys
</body>
```

Rutas por almohadilla (`location.hash`), una pantalla visible:

| Ruta | Pantalla |
|---|---|
| `#/` o vacía | Lista con la pestaña en memoria `listTab` (7.1); la dirección no se reescribe |
| `#/lista/<descargando\|descargado\|compartiendo\|errores>` | Lista con esa pestaña (y pasa a ser `listTab`); un valor desconocido se trata como `#/` |
| `#/buscar` | Buscar (12): la última pestaña activa en esta página abierta; si no hay o ya no existe, la más nueva; sin pestañas, «Nueva búsqueda» |
| `#/buscar/nueva` | Buscar: «Nueva búsqueda», con el foco en la consulta |
| `#/buscar/<id>` | Buscar: esa pestaña (`id` = id del trabajo, 32 cifras hexadecimales). Si ya no existe: toast `info` «Esa búsqueda ya no está» y `history.replaceState` a `#/buscar` |
| `#/buscar?q=<texto>&cat=<categoria>` | Enlaces antiguos: lanza la búsqueda (`POST /api/search`) y reemplaza la ruta por `#/buscar/<id>` con `history.replaceState`; `cat` ausente = `all`; `q` vacía = `#/buscar/nueva` |
| `#/ajustes/motores` (y `#/buscar/motores`) | Ajustes: Motores de búsqueda (15.7). `nueva` y `motores` son palabras reservadas: nunca son un id |
| `#/estadisticas` | Estadísticas |
| `#/rss` y `#/rss/reglas` | RSS: Feeds / Reglas |
| `#/rss/yts?q=&quality=&genre=&min_rating=&sort=&page=` | RSS: Catálogo YTS (14.8); solo van en la query los valores que no son los de por defecto |
| `#/ajustes` y `#/ajustes/<seccion>` | Ajustes, desplazado a la sección |

Si la ruta nueva lleva a la pantalla ya montada y su módulo exporta `update(params)`, el enrutador llama a `update(params)` en lugar de desmontar y volver a montar (lo usa el catálogo YTS para que Atrás y Adelante cambien filtros o página sin recargar los feeds).

Funciones puras en `routes.js` (probadas con node, sin navegador):
- `parseSearchRoute(hash)` → `{kind: "last"}` (`#/buscar`), `{kind: "new"}` (`#/buscar/nueva`, o `?q=` vacía), `{kind: "tab", id}` (`#/buscar/<id>`), `{kind: "legacy", query, category}` (`#/buscar?q=…&cat=…`, `category` por defecto `"all"`).
- `activeNav(hash, listTab)` → la clave del único destino activo de la barra (5): `descargando`, `descargado`, `compartiendo`, `errores`, `buscar`, `estadisticas`, `rss` o `ajustes`. `#/`, vacía, `#/lista/…` con valor desconocido y cualquier ruta desconocida (el enrutador muestra la Lista) → `listTab`; `#/lista/<t>` → `t`; `#/buscar…` → `buscar`, salvo `#/buscar/motores` → `ajustes`; `#/estadisticas…`, `#/rss…`, `#/ajustes…` → la suya.

La barra superior y las bandas están en todas las pantallas salvo el login. Ninguna pantalla lleva botón «← Lista»: la Lista y sus cuatro pestañas están siempre en la barra (5). Pantallas distintas de la Lista llevan cabecera `header.screen-head`: h1 (1.2) a la izquierda y, a la derecha (`margin-left: auto` en el primer botón), las acciones de la pantalla si las tiene, separadas 8px; fila de 56px de alto mínimo, `display: flex; align-items: center; gap: 8px`, 16px de margen inferior. La Lista no lleva cabecera visible: su h1 es el nombre de la pestaña mostrada («Descargando»), oculto visualmente (`.sr-only`). Medido hoy (15/11, antes del cambio): la cabecera de Buscar empieza en y = 76 (60 de barra + 16 de padding de `main`); con la barra de dos filas (5) empieza en y = 124.

`document.title`: `orxata · ↓ 2,41 MB/s ↑ 312 KB/s`; si hay errores, prefijo `(3) `. Se actualiza como mucho cada 2 s.

---

## 5. Barra superior

Fija arriba, fondo `--surface`, borde inferior 1px `--border`, sin sombra. Padding horizontal 16px (≥640px) y 12px (`<640px`). Tiene dos formas:
- **Dos filas** (`<1440px`): fila 1 de 60px y fila 2 de 48px; `--topbar-h: 108px` (el token se redefine dentro de `@media (max-width: 1439px)` para que `body`, el panel y las cabeceras pegajosas lo sigan). Es la misma altura que antes sumaban la barra (60) y la fila de pestañas de la Lista (48).
- **Una fila** (≥1440px): 60px, `--topbar-h: 60px` (valor de 1.3).

```css
.topbar { display: grid; grid-template-columns: auto 1fr auto auto; grid-template-rows: 60px 48px;
          grid-template-areas: "brand . speeds nav" "main main main main";
          column-gap: 12px; row-gap: 0; align-items: center; }   /* column-gap: 8px en 640–1023px, 4px en <640px */
.brand { grid-area: brand; flex: none; }   .mainnav { grid-area: main; }
.speeds { grid-area: speeds; }             .topnav { grid-area: nav; }
@media (max-width: 1439px) { :root { --topbar-h: 108px; } }
@media (min-width: 1440px) {
  .topbar { display: flex; gap: 12px; }
  .speeds { margin-left: auto; }          /* sustituye al antiguo .spacer, que desaparece */
}
```

Orden en el DOM, igual en todos los anchos (y orden de tabulación): marca, navegación principal, velocidades (no enfocables), navegación secundaria. En dos filas la navegación principal se pinta en la fila 2 pero se recorre justo después de la marca: es lo primero que se usa. Ya no hay botón **Añadir** ni campo de búsqueda: se añade con la tecla `a`, soltando o pegando en la página y desde el estado vacío de Descargando (9, 11, 18); se busca con el destino **Buscar** o la tecla `/`.

1. **Marca**: enlace a `#/` (Lista con `listTab`, 7.1), `i-logo` 24px en `--accent` + "orxata" 16px peso 700, `letter-spacing: -0.01em`, separación icono-texto 4px; ancho 76px (medido). Área mínima 44×44 (`min-width: 44px; min-height: 44px; justify-content: center`), `flex: none` (medido hoy: a 1024px se encoge a 58px y recorta el texto). `aria-label="orxata, ir a la lista"`. En `<640px`, solo el icono (44×44). No se marca nunca como activa: el activo de la Lista es su pestaña.

2. **Navegación principal**: `<nav class="mainnav" aria-label="Torrents y búsqueda">`, alineada a la izquierda tras la marca (en una fila) o al principio de la fila 2 (en dos filas). Cinco enlaces y un separador, en este orden:

   | Elemento | Etiqueta HTML | Contenido | Activo (`aria-current="page"`) |
   |---|---|---|---|
   | Descargando | `<a href="#/lista/descargando">` | "Descargando" + contador `global.counts.descargando` | `activeNav(...) == "descargando"` |
   | Descargado | `<a href="#/lista/descargado">` | "Descargado" + contador `descargado` | `== "descargado"` |
   | Compartiendo | `<a href="#/lista/compartiendo">` | "Compartiendo" + contador `compartiendo` | `== "compartiendo"` |
   | Errores | `<a href="#/lista/errores">` | "Errores" + contador `errores` (rojo si > 0, 3.5) | `== "errores"` |
   | Separador | `<span class="mainnav-sep" aria-hidden="true">` | raya vertical 1×24px `--border`, `flex: none; align-self: center`, `margin: 0 4px` (≥800px) o `0 2px` (`<800px`) | nunca |
   | Buscar | `<a href="#/buscar">` | `i-search` 20px + "Buscar" | `== "buscar"` |

   - El texto va en `<span class="mainnav-label">`; el contador es el de 3.5 (pill, alto 20px, padding 0 7px, 12px 600 `.num`; neutro `--surface-2`/`--text-2`; Errores > 0: `--danger`/`--on-accent`). Los contadores están en todas las pantallas y se actualizan con cada `delta` del SSE, sin animación. Sin `aria-label`: el nombre accesible sale del contenido ("Descargando 3"); iconos con `aria-hidden="true"`.
   - **En línea** (≥800px; en la fila 1 desde 1440px): `display: flex; align-items: center; gap: 4px; justify-self: start`. Cada enlace: alto 44px, padding 0 12px, radio `--r-md`, texto 14px 500, `white-space: nowrap`, contador a 8px del texto. Buscar: padding 0 16px 0 12px, icono a 8px del texto (como los destinos con texto de la navegación secundaria).
   - **Apilada** (`<800px`, fila 2 a todo el ancho): `display: flex; gap: 0; align-self: stretch`. Cada enlace es una columna `flex: 1 1 auto; min-width: 44px; height: 48px; padding: 0 2px; flex-direction: column; justify-content: center; align-items: center; gap: 2px; border-radius: 0`: arriba el contador (Buscar: `i-search` 20px), debajo la etiqueta 12px/16px 500 con `max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap`. Las columnas toman el ancho de su etiqueta y se reparten el sobrante; si una fuente más ancha (Roboto, SF; sin medir) no cupiera, la etiqueta se corta con elipsis y nunca aparece desplazamiento horizontal.
   - **Carga inicial** (hasta el primer `event: full`): contadores con "–". **Sin conexión**: conservan el último valor (la banda 6.2 ya avisa).

3. **Velocidades globales** (solo lectura). ≥800px: dos bloques en fila con 16px entre ellos: `i-down` 16px en `--accent` + valor 14px 600 `.num` alineado a la derecha en un ancho fijo de 84px; `i-up` 16px en `--up` + valor igual (ancho total 224px, medido). `<800px`: apiladas en dos líneas de 12px/16px 600, valor de 64px (ancho total 84px con la flecha de 16px y 4px de separación, medido). `aria-live="off"`; el bloque lleva `title` "Bajada / subida totales" y `role="group" aria-label="Velocidad total"`.
4. **Navegación secundaria** (no hay desplegable en ningún ancho). `<nav class="topnav" aria-label="Secciones">` con, en este orden:

   | Elemento | Etiqueta HTML | Icono | `aria-label` = `title` | Texto visible | Activo (`aria-current="page"`) |
   |---|---|---|---|---|---|
   | Estadísticas | `<a href="#/estadisticas">` | `i-stats` | "Estadísticas" | "Estadísticas" (≥1600px) | `activeNav(...) == "estadisticas"` |
   | RSS | `<a href="#/rss">` | `i-rss` | "RSS" | "RSS" (≥1600px) | `== "rss"` (incluye `#/rss/reglas` y `#/rss/yts`) |
   | Ajustes | `<a href="#/ajustes">` | `i-settings` | "Ajustes" | "Ajustes" (≥1600px) | `== "ajustes"` (incluye secciones y `#/buscar/motores`) |
   | Atajos de teclado | `<button aria-haspopup="dialog">`, abre `dialog#keys` | `i-keyboard` | "Atajos de teclado" | ninguno; oculto en `<640px` | nunca |
   | Cerrar sesión | `<button>`, `POST /api/logout` y recarga | `i-logout` | "Cerrar sesión" | ninguno; oculto en `<640px` (se cierra desde Ajustes › Acceso, 15.8) | nunca; **no se pinta** si `/api/session` devolvió `trusted: true` y `password_set: false` (dejaría fuera sin forma de volver) |

   Lo habitual son 4 elementos (red de confianza; medido el 15/11: `trusted: true`); sin ella, 5 en ≥640px. Los tres primeros son destinos (enlaces: admiten clic central y pestaña nueva); los dos últimos, acciones (botones). `aria-label` y `title` siempre presentes, con el mismo texto que el visible cuando lo hay (WCAG 2.5.3). El texto va en `<span class="topnav-label">`; cuando no se ve, `display: none`. Iconos con `aria-hidden="true"`.

   **Forma según ancho:**
   - ≥1600px: destinos con icono 20px + texto 14px peso 500 (alto 44px, padding 0 16px 0 12px, separación icono-texto 8px; anchos medidos 128 / 80 / 102px); acciones solo icono, 44×44.
   - 640–1599px: los cinco solo icono, 44×44 (`.icon-btn`).
   - `<640px`: Estadísticas, RSS y Ajustes solo icono 44×44, pegados (`gap: 0`, ancho 132px), en la fila 1; Atajos y Cerrar sesión ocultos (`display: none`: sin teclado físico Atajos no sirve y la tecla `?` sigue abriendo la ayuda).
   - Separación interna del grupo: 4px (`gap: var(--sp-1)`) en ≥640px. Separación respecto a las velocidades: 16px en ≥640px (el `gap` de la barra más `margin-left` en `.topnav`: 4px en ≥1024px, 8px en 640–1023px) y 4px en `<640px` (`margin-left: 0`). Sin línea divisoria.

**Activo único.** En cada `hashchange` (y al cambiar `listTab`) se calcula `activeNav(location.hash, listTab)` (4), se pone `aria-current="page"` en ese único elemento de toda la barra (navegación principal o secundaria) y se quita de todos los demás. En la Lista, también en `#/`, es su pestaña; en `#/buscar…`, Buscar; en Estadísticas, RSS y Ajustes, su destino de la derecha y ninguno de los cinco de la izquierda. Nunca hay dos activos.

**Estados** de los enlaces de las dos navegaciones (iguales en todos los anchos salvo donde se dice):
- Reposo: fondo transparente, icono y texto `--text-2`, radio `--r-md` (0 en las columnas apiladas).
- Puntero encima: fondo `--surface-2`, icono y texto `--text`.
- Pulsado: fondo `--border`, icono y texto `--text`.
- Foco: `--focus` (`box-shadow: 0 0 0 2px var(--bg), 0 0 0 4px var(--accent)`); en las columnas apiladas, que van pegadas, por dentro: `box-shadow: inset 0 0 0 2px var(--accent)`.
- Activo (`[aria-current="page"]`): fondo `--accent-soft`, icono y texto `--accent`, texto peso 600 (medido: 600 no ensancha el texto respecto a 500, la barra no salta) y raya inferior interior de 2px `--accent` (`box-shadow: inset 0 -2px 0 var(--accent)`; con foco: `box-shadow: var(--focus), inset 0 -2px 0 var(--accent)`), para que el activo no dependa solo del fondo (`--accent-soft` sobre `--surface` es 1,15:1 en claro y 1,13:1 en oscuro). Con el puntero encima no cambia; pulsado: fondo `--border`, `--text`. El contador conserva su aspecto (3.5).
- Cargando (solo Cerrar sesión): `i-spinner` 20px en lugar del icono, `aria-busy="true"` y `disabled`, ancho conservado.
- Error (solo Cerrar sesión): vuelve a reposo y toast `error` "No se pudo cerrar sesión" con el mensaje del servidor literal.
- Desactivado: no aplica (las rutas son locales; sin conexión siguen activos).
- Transición: `background var(--t-fast) var(--ease), color var(--t-fast) var(--ease)`.

**Forma de la barra por rango** (la fila 2 es la navegación principal):

| Rango | Filas | Fila 1 | Fila 2 |
|---|---|---|---|
| `<640px` | dos (108px), `column-gap: 4px` | marca solo icono · velocidades apiladas (84px) · Estadísticas, RSS y Ajustes solo icono (132px) | apilada, 5 columnas a todo el ancho |
| 640–799px | dos (108px), `column-gap: 8px` | marca con texto · velocidades apiladas · secundaria solo icono, con Atajos y Cerrar sesión | apilada, 5 columnas a todo el ancho |
| 800–1023px | dos (108px), `column-gap: 8px` | marca con texto · velocidades en fila (224px) · secundaria solo icono | en línea, a la izquierda |
| 1024–1439px | dos (108px), `column-gap: 12px` | igual que 800–1023px | en línea, a la izquierda |
| 1440–1599px | una (60px), `gap: 12px` | marca con texto · principal en línea · (`margin-left: auto`) velocidades en fila · secundaria solo icono | — |
| ≥1600px | una (60px) | igual, con Estadísticas, RSS y Ajustes con texto | — |

**Comprobación de anchos.** Anchos de texto medidos el 15/11 en Chromium sin ventana en la estación con la pila `--font` (resuelve a Segoe UI; 500 y 600 miden igual): "Descargando" 83,2px (a 12px: 71,3), "Descargado" 75,0 (64,3), "Compartiendo" 91,8 (78,6), "Errores" 44,4 (38,0), "Buscar" 41,7 (35,8); "orxata" 16px 700: 48,9. Contador (12px 600 + 14px de padding): 1 cifra 21px, 2 cifras 26px, 3 cifras 35px. Enlaces en línea con contador de 3 cifras (peor caso, el de la tabla): Descargando 151, Descargado 142, Compartiendo 159, Errores 112, Buscar 98 (12 + 20 + 8 + 42 + 16); con el separador (1 + 2×4 de margen + 2×4 de `gap` = 17) y 3 `gap` de 4px, la navegación principal en línea mide **691px** (656px con contadores de 2 cifras). Apilada, el mínimo es la suma de etiquetas de 12px + 4px de padding (Errores y Buscar suben a 44px de mínimo): 75 + 68 + 83 + 44 + 5 (separador 1 + 2×2) + 44 = **320px**. En ≥640px se descuentan 17px de barra de desplazamiento clásica de Windows (no medida: el Chromium sin ventana usa barra superpuesta) y el padding.

| Ancho | Disponible | Fila 1 (4 / 5 elementos secundarios) | Holgura fila 1 | Fila 2 | Holgura fila 2 |
|---|---|---|---|---|---|
| 360px | 336px | 44 + 84 + 132 + 3×4 = 272 | 64px | 320 (apilada) | 16px, repartidos entre columnas |
| 375px | 351px | 272 | 79px | 320 | 31px |
| 640px | 591px | 76 + 84 + 188 + 3×8 + 8 = 380 / 428 | 211 / 163px | 320 (apilada; las columnas crecen hasta 591) | 271px |
| 800px | 751px | 76 + 224 + 188 + 3×8 + 8 = 520 / 568 | 231 / 183px | 691 (en línea) | 60px (95 con 2 cifras) |
| 1024px | 975px | 76 + 224 + 188 + 3×12 + 4 = 528 / 576 | 447 / 399px | 691 | 284px |
| 1280px | 1231px | 528 / 576 | 703 / 655px | 691 | 540px |
| 1400px | 1351px | 528 / 576 | 823 / 775px | 691 | 660px |
| 1440px (una fila) | 1391px | 76 + 691 + 224 + 188 + 3×12 + 4 = 1219 / 1267 | 172 / 124px | — | — |
| 1600px (una fila, secundaria con texto) | 1551px | 76 + 691 + 224 + 366 + 3×12 + 4 = 1397 / 1445 | 154 / 106px | — | — |

(188 = 4×44 + 3×4, medido; con Cerrar sesión, +48. 366 = 128 + 80 + 102 + 44 + 3×4, medido.) Por debajo de 800px la principal en línea no cabe (691 > 591 a 640px), por eso se apila; por debajo de 1440px no cabe en una fila con la secundaria (a 1400px: 1303 + 48 = 1351, holgura 0 sin red de confianza).

Medido hoy (15/11, barra anterior, red de confianza): una fila de 60px en ≥640px (a 1400px: marca 76×44 en (16, 8), velocidades 224×20, secundaria 366×44; por debajo de 1280px, secundaria 188×44) y dos filas de 108px en `<640px`; a 360px la página desborda 4px en horizontal (`scrollWidth` 364) por la fila de pestañas de la Lista (`.tabs` con margen −16px dentro de un `main` de padding 12px), que desaparece con este cambio.

---

## 6. Bandas de alerta

Bajo la barra superior, ancho completo, en el flujo (empujan el contenido; no tapan). Alto mínimo 44px, padding 8px y márgenes laterales de página, texto 14px, icono 20px a la izquierda, acciones a la derecha. Orden si hay varias: conexión primero, guardia después.

### 6.1 Guardia (`global.guard != null`)
Fondo `--warning-soft`, borde inferior 1px `--warning`, icono `i-shield` en `--warning`, texto en `--text`, primera frase en peso 600. `role="alert"` (solo al aparecer; al cambiar de texto se reutiliza el nodo).
- `mount`: "**El disco /datos no está montado.** Todos los torrents están en pausa y se reanudarán solos cuando vuelva."
- `space`: "**Queda poco espacio en /datos: 12,3 GB libres.** Las descargas están en pausa hasta que se libere espacio." (cifra de `global.free_bytes`).
- Acción: botón secundario "Ver afectados" → pestaña Errores.

### 6.2 Conexión SSE
Ver sección 17.

---

## 7. Lista de torrents

### 7.1 Pestaña mostrada y estilo de pestaña
La Lista ya no tiene fila de pestañas: Descargando, Descargado, Compartiendo y Errores son enlaces de la barra superior (5, navegación principal), con su contador. La Lista empieza directamente, a 16px de la barra (12px en `<640px`, el padding de `main`), con la cabecera de columnas (≥640px, 7.3 y 7.7) o con la primera tarjeta (`<640px`). Las flechas ← → e Inicio/Fin ya no cambian de pestaña de la lista (son enlaces de navegación); las teclas `1`–`4` sí, desde cualquier pantalla (18).

**Pestaña en memoria (`listTab`).** La Lista recuerda en memoria la última pestaña mostrada mientras la página esté abierta (no se guarda en el navegador). `#/lista/<tab>` la muestra y la fija como `listTab`; `#/` (también la marca) muestra `listTab` sin reescribir la dirección, y el activo de la barra es esa pestaña (5). Valor inicial, una sola vez al llegar el primer `event: full` (hasta entonces, esqueleto, 11), aunque la página se abra en otra pantalla: Errores si `errores > 0`; si no, Descargando si `descargando > 0`; si no, Descargado si `descargado > 0`; si no, Descargando. Si la página se abre con `#/lista/<tab>`, esa ruta manda y la regla no se aplica. Los cambios posteriores de los contadores no cambian de pestaña. Cambiar de pestaña vacía la selección (7.9) y lleva la página arriba (`scrollTo(0, 0)`).

**Estilo de pestaña `.tab`** (ya no lo usa la Lista; lo usan el panel de detalles 8, RSS 14.1 y Buscar 12): fila de `--tabs-h` (48px), fondo `--bg`, borde inferior 1px `--border`, dentro del ancho de contenido. `role="tablist"`, cada pestaña `role="tab"` con `aria-selected` y `aria-controls`. Pestaña: alto 48px, padding 0 16px, texto 14px 500 `--text-2` + 8px + contador (3.5). Activa: texto `--text`, peso 600, subrayado inferior 2px `--accent` (borde de 2px pegado a la línea de la fila). Puntero encima: texto `--text`, fondo `--surface-2`. Foco: `--focus` dentro (`box-shadow: inset 0 0 0 2px var(--accent)`). Flechas ← → cambian de pestaña; Inicio/Fin van a la primera/última.

El resumen «12 torrents · 340 GB» pasa al pie de la lista (7.10).
### 7.2 Orden de las filas (fijo, sin ordenación manual)
- Descargando: estado (`downloading`, `metadata`, `checking`, `moving`, `queued`, `paused`) y dentro, `added_at` descendente.
- Descargado: `finished_at` descendente (lo último terminado arriba).
- Compartiendo: agrupado por `share_sub` en orden alfabético (`localeCompare` `es`); dentro, `name` alfabético.
- Errores: `added_at` descendente.

### 7.3 Cabecera de columnas (≥640px; en tableta con las columnas de 7.7)
Alto 32px, texto 12px 500 `--text-2`, sin fondo, borde inferior 1px `--border`. Primera celda: casilla maestra (marca todas las filas visibles de la pestaña; estado indeterminado si hay algunas; desmarcarla vacía la selección). Cifras alineadas a la derecha.

### 7.4 Fila (≥1024px)
Fondo `--surface`, alto mínimo `--row-h` (60px), borde inferior 1px `--border`, rejilla:

```
[casilla 44px] [nombre 1fr, mínimo 240px] [col A 104px] [col B 96px] [col C 96px] [col D 88px] [acciones]
```
Separación entre columnas 12px, padding derecho 8px. Contenedor de lista con `--r-lg`, borde 1px `--border` y `overflow: hidden`.

Celda nombre, dos líneas con 6px entre ellas:
- Línea 1: icono de estado 16px (7.6) + 8px + nombre 14px peso 500 `--text`, una línea con `text-overflow: ellipsis` y `title` con el nombre completo.
- Línea 2 según pestaña (ver tabla), 13px `--text-2`.

Columnas por pestaña (cifras en `.num`, alineadas a la derecha, 14px `--text`; un 0 o nulo se muestra `—` en `--text-2`):

| Pestaña | Línea 2 de la celda nombre | A | B | C | D | Acciones fijas visibles |
|---|---|---|---|---|---|---|
| Descargando | barra de progreso (ancho 100% menos 64px) + porcentaje 13px 600 `--text` en 56px a la derecha | Tamaño: `done / size` (`1,2 / 4,5 GB`) | ↓ en `--accent` | ↑ | ETA | — |
| Descargado | según `process_stage` y `process_error` (tabla siguiente) | Tamaño | ↑ en `--up` | Ratio | Tiempo sembrando | botón **Procesar** (7.11) |
| Compartiendo | etiqueta de estado + " · " + `seeds`/`peers` ("3 semillas · 12 pares") | Tamaño | ↑ en `--up` | Ratio | Subido total (`uploaded`) | — |
| Errores | `i-alert` o `i-shield` 16px + motivo en `--danger` (error) o `--warning` (guardia), una línea con elipsis | Tamaño | Progreso `%` | — (vacía) | Añadido (relativo) | botón **Reanudar** si `state == "error"` (no si es guardia) |

Línea 2 de Descargado (13px/18px; el primer caso que se cumpla):

| Caso | Línea 2 | Barra | Altura de la fila |
|---|---|---|---|
| `process_stage` `subs`, `sync` o `moving` | fila de progreso: barra (ancho 100% menos 120px) + hueco de 112px a la derecha; debajo, línea de estado `--text-2` reservada desde el principio: `subs` → "Buscando subtítulos…", `sync` → "Sincronizando subtítulos…", `moving` sin `process_progress` → "Procesando…", con `process_progress` → "Copiando al NAS · 12,3 de 45,6 GB · quedan 3 min" y el hueco de la derecha con el porcentaje entero ("27 %", `.num`) | indeterminada `--accent` en `subs`, `sync` y `moving` sin progreso; determinada `--accent` (`copied / total`) con `process_progress` | la misma en las tres etapas (la línea de estado está reservada: la fila no salta al pasar de una a otra) |
| `process_stage == "queued"` | "En cola · n.º " + `process_queue_pos` (`.num`), `--text-2`; nada más | — | la de reposo |
| `process_error != null` | `i-alert` 16px `--danger` + 4px + motivo literal en `--danger`, una línea con `text-overflow: ellipsis`, `title` "No se pudo procesar: <process_error>" | — | la de reposo |
| resto | etiqueta de estado de siembra + " · " + destino (`windows_path` o `content_path`, `--mono` 12px, recortado por la izquierda con `direction: rtl; text-align: left`) | — | la de reposo |

Ancho medido de la celda nombre en Descargado (Chromium sin ventana, 1/11): 160px a 768px, 254px a 1100px, 594px a 1440px. "Sincronizando subtítulos…" mide 150px y "En cola · n.º 12" 84px: caben enteros incluso en tableta; el motivo de error se corta con elipsis y se lee entero en `title` y en el panel.

Cabeceras de columna por pestaña: Descargando: "Tamaño, Bajada, Subida, Tiempo restante". Descargado: "Tamaño, Subida, Ratio, Sembrando". Compartiendo: "Tamaño, Subida, Ratio, Subido". Errores: "Tamaño, Progreso, , Añadido".

Botón **Procesar** en la fila (solo en Descargado y si `canProcess(t)`, 7.11; también con `process_error`, para reintentar; en cola o procesándose la celda queda vacía y la columna conserva su ancho): secundario, alto 36px (área 44px con `.hit`), `i-film` 16px en `--accent` + "Procesar", ancho 120px, siempre visible (no depende del puntero); `aria-label="Procesar película"` y `title` igual. Flujo completo en 7.11.

**Acciones al pasar el puntero** (columna `--actions-w`: 132px; en Descargado 304px, porque delante va el botón Procesar de 120px + 8px de margen y los iconos son cuatro con Abrir en el Explorador; la lista lleva `data-list-tab` con la pestaña activa): Pausar/Reanudar (`i-pause`/`i-play`, según `paused`), Copiar ruta de Windows (`i-copy`), Borrar (`i-trash`; puntero encima: icono `--danger`).
- Con `@media (hover: hover)`: opacidad 0; visibles (opacidad 1, transición `--t-fast`) con `:hover` o `:focus-within` de la fila, o si la fila está seleccionada. El espacio está siempre reservado: las columnas no se mueven.
- Con `@media (hover: none)`: se muestran Pausar/Reanudar y un botón `i-more` que abre un menú con Copiar ruta de Windows y Borrar.
- Copiar ruta: desactivado si `windows_path` es `null` (`title` "No hay ruta de Windows para esta carpeta"). Copia con `navigator.clipboard.writeText`; si no existe (HTTP no seguro), con un `<textarea>` oculto y `document.execCommand("copy")`. Toast `success` "Ruta copiada" con la ruta en `--mono` debajo.
- Pausar/Reanudar: optimista (cambia el icono y el estado al instante); si falla, se revierte y toast `error` con el mensaje.
- Borrar: abre la confirmación (7.9). Desactivado mientras `processing == true` (`process_stage` `subs`, `sync` o `moving`; `title` "No se puede borrar mientras se procesa"). Con `process_stage == "queued"` sigue activo: borrarla la saca de la cola.
- Reanudar con `process_stage != null`: desactivado, `title` "Está en la cola de procesado" (en cola) o "Se está procesando" (en curso). Mismo criterio para "Comprobar datos" del panel.

**Estados de la fila**: puntero encima: fondo `--surface-2`. Foco (navegación con teclado): `outline: 2px solid var(--accent); outline-offset: -2px`. Seleccionada: fondo `--accent-soft`, casilla marcada. Abierta en el panel: borde izquierdo 3px `--accent` (`box-shadow: inset 3px 0 0 var(--accent)`). Sin conexión: opacidad 0.6 en toda la lista.

Clic en cualquier punto de la fila que no sea un control → abre el panel de detalles. Clic en la casilla → selección (7.8). Semántica: `<ul role="list">` con un `<li>` por fila; dentro, un `<button class="row-open">` sin estilo propio que ocupa la celda nombre (recibe el foco y abre el panel). `aria-label` del botón: "<nombre>, <estado>, <porcentaje>".

### 7.5 Cabecera de grupo (Compartiendo)
Fila de 40px, fondo `--surface-2`, padding 0 12px, `i-chev-down` 16px (girado −90° si plegado) + nombre de subcarpeta 14px 600 + " · " 13px `--text-2` "12 torrents · 1,2 TB · ↑ 340 KB/s". Botón completo, `aria-expanded`. Pliegue guardado en `localStorage["orxata.collapsed"]` (lista de nombres). Pegajosa bajo la cabecera de columnas (`position: sticky; top: calc(var(--topbar-h) + <alto de las bandas visibles> + 32px)`). Torrents sin `share_sub`: grupo "(sin subcarpeta)" al final.

### 7.6 Estados del torrent

| Estado | Icono 16px y color | Etiqueta (línea 2 / panel) | Barra |
|---|---|---|---|
| `metadata` | `i-magnet` `--text-2` | "Obteniendo metadatos" | indeterminada, `--bar-color: var(--text-2)` |
| `checking` | `i-refresh` `--accent` | "Comprobando 45,2 %" | determinada `--accent` |
| `queued` | `i-clock` `--text-2` | "En cola" | determinada `--text-2` |
| `downloading` | `i-down` `--accent` | "Descargando" (en Descargando la línea 2 es la barra; la etiqueta va en `aria-label` y en el panel) | determinada `--accent` |
| `seeding` | `i-up` `--up` | "Sembrando"; en puntual sin parar: "Sembrando hasta ratio 2,00 o 48 h" (límites de Settings) | — (en Descargando no aparece) |
| `seeding` + `seeding_stopped` | `i-check` `--text-2` | "Siembra terminada" | — |
| `paused` | `i-pause` `--text-2` | "En pausa" | determinada `--text-2` |
| `moving` | `i-move` `--accent` | "Moviendo a <move_to>…" | indeterminada `--accent` |
| `process_stage == "queued"` | `i-clock` `--text-2` | "En cola · n.º 2" (`process_queue_pos`) | — |
| `process_stage == "subs"` | `i-film` `--accent` | "Buscando subtítulos…" | indeterminada `--accent` |
| `process_stage == "sync"` | `i-film` `--accent` | "Sincronizando subtítulos…" | indeterminada `--accent` |
| `process_stage == "moving"` | `i-film` `--accent` | "Procesando…"; con `process_progress`, en el panel "Copiando 27 %" | indeterminada `--accent`; determinada con `process_progress` |
| `error` | `i-alert` `--danger` | `error` literal | determinada `--danger` |
| guardia `mount` (cualquier estado con `guard`) | `i-shield` `--warning` | "En pausa: disco no montado" | determinada `--warning` |
| guardia `space` | `i-shield` `--warning` | "En pausa: poco espacio en disco" | determinada `--warning` |
| `process_error != null` (sin `process_stage`) | `i-alert` `--danger` | "No se pudo procesar" (etiqueta); el motivo, `process_error` literal, va en la línea 2 (7.4), la línea 3 (7.8) y el panel (8) | — |

Precedencia, de más a menos: `process_stage` (la película está en la cola o en curso) → guardia → `error` → `process_error` → estado. `process_error` va sobre el estado porque la película queda en `paused` tras el fallo y lo que importa es el motivo.

### 7.7 Fila en tableta (640–1023px)
Rejilla `[casilla 44px] [nombre 1fr] [col A 96px] [col D 88px] [acciones]`: se ocultan las columnas B y C (↓/↑ o ratio intermedio). En Descargando quedan Tamaño y ETA, y la velocidad ↓ pasa a la línea 2 tras el porcentaje: "45,2 % · ↓ 2,41 MB/s". En Descargado y Compartiendo quedan Tamaño y la última columna; el ratio pasa a la línea 2. Cabecera de columnas (7.3) también en tableta, con solo las celdas de las columnas visibles y la casilla maestra en la primera (antes iba en la fila de pestañas, que ya no existe).

### 7.8 Fila en móvil (<640px)
Tarjeta en lugar de rejilla: padding 12px, separación vertical 6px, borde inferior 1px `--border`, sin columnas ni cabecera:
- Línea 1: icono de estado 16px + nombre 14px 500 en hasta 2 líneas (`-webkit-line-clamp: 2`) + (Descargado, si `canProcess(t)`, 7.11) botón Procesar solo con icono `i-film` 20px, 44×44, `aria-label="Procesar película"`, a la derecha.
- Línea 2: barra de progreso a todo el ancho (Descargando, `moving`, `checking`, `metadata`, `process_stage` `subs`/`sync`/`moving`; no en `queued`).
- Línea 3, 13px `--text-2`, cifras `.num`, separadas por " · ":
  - Descargando: `45,2 % · ↓ 2,41 MB/s · 12 min` (ETA en `--text` peso 600).
  - Descargado, el primer caso que se cumpla: `subs` → "Buscando subtítulos…"; `sync` → "Sincronizando subtítulos…"; `moving` → "Procesando…" (con `process_progress`: "Copiando al NAS · 12,3 de 45,6 GB · 27 % · quedan 3 min" y barra determinada); `queued` → "En cola · n.º 2"; `process_error` → `i-alert` 16px + motivo en `--danger`, hasta 2 líneas (`-webkit-line-clamp: 2`; en táctil no hay `title`, el texto entero está en el panel); resto → `Ratio 1,45 · ↑ 120 KB/s · Sembrando hasta ratio 2,00`.
  - Compartiendo: `Ratio 3,10 · ↑ 340 KB/s · 4,5 GB`.
  - Errores: motivo en `--danger` / `--warning`.
- Sin acciones al pasar el puntero ni casilla: un toque abre el panel, donde están todas las acciones. Pulsación larga de 500 ms (o el botón "Seleccionar" del pie de la lista) entra en modo selección: aparece la casilla de 44px a la izquierda en todas las tarjetas y los toques marcan en lugar de abrir. Se sale con la ✕ de la barra de selección.

### 7.9 Selección múltiple y acciones en bloque
- Casilla por fila (≥640px) y casilla maestra. Clic en casilla: alterna. Mayús+clic: selecciona el rango desde la última casilla pulsada. Ctrl/Cmd+A con el foco en la lista: todas las de la pestaña. Esc: vacía. Cambiar de pestaña vacía la selección.
- Con 1 o más seleccionadas aparece la **barra de selección**: fija abajo, centrada, `bottom: 16px`, ancho `min(720px, 100% - 32px)`, alto 60px, fondo `--surface`, `--r-lg`, `--shadow-2`, padding 8px 8px 8px 16px, entrada con `transform: translateY(16px)` → 0 y opacidad en `--t-med`. Contenido: "3 seleccionados" 14px 600 `.num`, espaciador, botones secundarios con icono y texto, y al final botón de icono `i-x` "Quitar selección".
- Botones por pestaña: Descargando: Pausar, Reanudar, Borrar. Descargado: **Procesar**, Pausar, Reanudar, Borrar. Compartiendo: Pausar, Reanudar, Borrar. Errores: Reanudar, Borrar. Borrar con texto en `--danger`.
- **Procesar** (solo Descargado): primero de la fila de botones; secundario, `i-film` 16px en `--accent` + "Procesar" (medido: 112×44 px); `aria-label` y `title` "Procesar películas seleccionadas". Solo aparece si al menos una seleccionada cumple `canProcess(t)` (7.11); si ninguna, no se pinta (no se deja hueco). Su número se recalcula con cada `delta` del SSE (una seleccionada que entra en la cola deja de contar). Abre `dialog#process` en modo lote (7.11) con las seleccionadas que cumplen `canProcess`; si es exactamente una, en modo de una película (con Año editable). No usa `bulk`: va por `POST /api/process`.
- Botones solo con icono 44×44, con `aria-label` y `title` iguales al texto, en viewport `<720px` (`@media (max-width: 719px)`), no solo en `<640px`: con los cuatro de Descargado la barra necesita ~672px de viewport para quedar en una fila (medido: a 640px se parte en dos filas y mide 608×112; a 700px, 668×60). El contador y `i-x` no cambian.
- En `<640px`: barra a todo el ancho, `bottom: 0`, radio 0, contador a la izquierda; respeta `padding-bottom: env(safe-area-inset-bottom)`. Alto 60px más el área segura: los botones no se apilan.
- Acción (Pausar, Reanudar, Borrar): `POST /api/torrents/bulk`. Durante la petición, el botón pulsado en estado cargando y el resto desactivados. Resultado: toast `success` "3 pausados" (verbo en participio: pausados, reanudados, borrados); con fallos, toast `error` "2 de 3 pausados. Falló «<nombre>»: <message>" (máximo 3 fallos listados, luego "y N más"). La selección se vacía si todo fue bien; si hubo fallos, quedan seleccionados solo los fallidos.

**Confirmación de borrado** (`dialog#confirm`, ancho `--dialog-sm-w`): título "¿Borrar «<nombre>»?" o "¿Borrar 3 torrents?"; texto 14px `--text-2` "Se quitan de orxata. Los ficheros se conservan salvo que marques la casilla."; si alguna está con `process_stage == "queued"`, una frase más en el mismo estilo: "Sale también de la cola de procesado." (una) o "Las que están en la cola de procesado salen de ella." (varias); casilla "Borrar también los ficheros del disco" (desmarcada por defecto); botones Cancelar (secundario, con el foco inicial) y "Borrar" (peligro), que pasa a "Borrar con ficheros" si la casilla está marcada. Intro con el foco en Cancelar cancela. Usa `DELETE /api/torrents/{id}?files=0|1` o `bulk` con `remove`/`remove_files`.

### 7.10 Pie de la lista
`div.list-foot` bajo la última fila o tarjeta, en todos los tamaños: alto mínimo 44px, margen superior 8px, `display: flex; align-items: center; gap: 8px`. Con la pestaña vacía no se pinta (manda el estado vacío, 11).
- **Resumen** de la pestaña mostrada (antes a la derecha de la fila de pestañas, solo en ≥1024px; ahora aquí, en todos los anchos): `p.list-summary`, 12px/16px 400 `--text-2`, `.num`, a la izquierda, sin margen propio. Texto: "<N> torrents · <tamaño>" (N = filas de la pestaña; tamaño = suma de `size`, con `-1` contado como 0, formato 1.4); con una fila, "1 torrent · 4,5 GB". Ejemplos medidos: "12 torrents · 340 GB" 104,9px; "1234 torrents · 12,3 TB" (13px) 128,3px. Se recalcula en cada repintado de la lista. `aria-live="off"`.
- **Seleccionar** (solo `<640px`): botón fantasma "Seleccionar", 44px de alto, a la derecha (`margin-left: auto`) en la misma fila que el resumen (antes centrado solo). Entra en el modo selección (7.8).
- En todos los tamaños, la lista deja 96px libres abajo cuando la barra de selección está visible (`margin-bottom: 96px` en el pie), para que no tape la última fila ni el resumen.

### 7.11 Procesar película (pestaña Descargado)
Procesar ya no tiene paso de preparación: el diálogo se abre al momento, el usuario elige una carpeta de destino (y año) y el servidor mete el título en una cola que procesa uno detrás de otro en segundo plano (buscar subtítulo, sincronizarlo, mover). La web sigue usable mientras tanto; puede haber varios en cola a la vez y no hay bloqueo entre filas. Los destinos son carpetas propias del usuario (locales o Samba) que se gestionan dentro del mismo diálogo.

**Condición única** (`canProcess(t)` en `process.js`; la usan fila, panel, barra de selección y tecla `p`): `kind == "puntual"`, `finished_at != null`, `process_stage == null`, `state` distinto de `moving` y de `error`, `guard == null`. Una película con `process_error` la cumple (reintento).

Entradas:
- Una película: botón **Procesar** de la fila (7.4, 7.8), botón **Procesar película** del panel (8) y tecla `p` sobre la fila enfocada (18).
- Lote: botón **Procesar** de la barra de selección en Descargado (7.9) y tecla `p` con selección. Si de las seleccionadas solo una cumple `canProcess`, se abre en modo de una película.

**1. Diálogo** `<dialog id="process">`, modal con `showModal()`, `aria-labelledby` al h2. Ancho `min(560px, 100vw - 32px)`, alto máximo `100vh - 64px`, `--r-lg`, `--shadow-3`, fondo `--surface`, `::backdrop` `--scrim`; en `<640px` pantalla completa (`width: 100vw; height: 100dvh; max-height: 100dvh`), radio 0. Zonas como en 9: cabecera 56px (h2 16px 600 + botón de icono `i-x` "Cerrar"), cuerpo desplazable (padding 16px 24px; 16px en móvil; bloques separados 16px) y pie fijo (borde superior 1px `--border`, padding 12px 24px; 12px 16px en móvil). Medido el 1/11 en Chromium sin ventana con el diálogo actual: 560×537 centrado a 768, 1100 y 1440px (cabecera 56, cuerpo 412, pie 69); a 360px mide 326×557 en (17, 92), así que hoy no ocupa la pantalla en móvil como pide esta regla.

**1a. Modo de un título.** h2 "Procesar película" o "Procesar serie" (`movie.series == true`). Orden del cuerpo:
1. **Nombre**: `movie.folder`, 14px 500 `--text`, hasta 3 líneas (`-webkit-line-clamp: 3`, `overflow-wrap: anywhere`), `title` con el texto completo.
2. **Año**: etiqueta "Año"; campo `type="text" inputmode="numeric" maxlength="4" autocomplete="off"`, ancho 120px, `.num`, valor inicial `movie.year`. Si `movie.year == null`: vacío y ayuda 12px `--text-2` "No se encontró el año en el nombre: escríbelo." En series el bloque Año entero no se muestra y el año no se envía ni se valida. En películas es obligatorio, 4 cifras, 1900–2100. Se valida al perder el foco y al pulsar Procesar; errores (3.2): vacío en película → "Escribe el año de la película."; formato o rango → "El año debe tener 4 cifras, entre 1900 y 2100.".
3. **Destino**: etiqueta "Destino" (`id` enlazado con `aria-labelledby` del grupo) y, a su derecha, botón de texto pequeño `btn btn-ghost btn-sm` "Gestionar destinos". Control segmentado (3.3) con un botón `role="radio"` por destino devuelto por `GET /api/destinations` (texto = `label`, `title` = `shown`), **sin valor inicial** (los `aria-checked="false"`; el primero con `tabindex="0"`; clic, Espacio o flechas con foco itinerante eligen). Si no caben, el segmentado salta de línea (`flex-wrap: wrap`). Mientras llega la petición, en lugar del grupo, ayuda 12px `--text-2` "Cargando destinos…". Sin destinos: ayuda "Aún no hay carpetas de destino." y botón "Añadir destino" que abre la gestión en el formulario de alta.
4. **Ruta final**: etiqueta "Ruta final"; caja de solo lectura (fondo `--surface-2`, `--r-md`, alto mínimo 44px, padding 12px, `--mono` 12px `--text`, una línea recortada por la izquierda con `direction: rtl; text-align: left` como en 7.4, `title` con la ruta completa). Película: `<shown>\<año>\<movie.folder>`. Serie: `<shown>\<movie.title>\<movie.title> S01` (sin año). Se recalcula en cada `input` del año y cada cambio de destino. Sin destino: texto `--font` 13px `--text-2` "Elige un destino para ver la ruta."; año no válido en película: el tramo del año se escribe `????` en `--text-2`. `aria-live="polite"` en la caja.
5. **Avisos**: dos líneas 13px/18px `--text-2`, cada una con icono 16px delante a 8px y el texto en bloque (si salta de línea, se alinea con el texto, no bajo el icono; `align-items: flex-start` y el icono con `margin-top: 1px`); separadas 8px:
   - `i-clock`: película, "El subtítulo en español se busca y se sincroniza en segundo plano. Si no hay ninguno con sincronía fiable, la película se queda en Descargado, marcada con el motivo y sin moverse."; serie, "Se busca y sincroniza el subtítulo de cada episodio; en la carpeta de destino quedan los vídeos y sus .srt por temporadas."
   - `i-info`: "En la carpeta solo quedarán el vídeo y su .srt con el mismo nombre; el resto se borra."

Pie: a la derecha, "Cancelar" (secundario) y **"Procesar"** (primario, `i-film` 16px + texto), separados 8px. Procesar desactivado: en película, `title` "Elige el destino y escribe el año" hasta que haya destino y año válido; en serie, `title` "Elige el destino" hasta que haya destino. Intro dentro del diálogo pulsa Procesar si está activo.

Foco inicial: campo Año si es película y `movie.year == null`; si no, el primer segmento de Destino.

**1b. Modo lote.** Se abre con las seleccionadas que cumplen `canProcess`, en el orden de la lista (7.2). N = cuántas son; V = cuántas se envían (las series sin año también cuentan). h2 "Procesar N películas" o, en lote mixto o de series, "Procesar N" (N en `.num`). Sin campo Año. Orden del cuerpo:
1. **Títulos**: etiqueta "Películas (N)" o "Títulos (N)" (12px 500 `--text-2`, como las de campo). Lista `<ul>` con borde 1px `--border`, `--r-md`, alto máximo 240px con `overflow-y: auto` (unas 5 filas; el resto, desplazando). Fila: alto mínimo 44px, padding 8px 12px, borde inferior 1px `--border` (la última sin él), rejilla `[nombre 1fr] [año auto]` con 12px de separación y `align-items: center`:
   - Nombre: `movie.folder` 14px 500 `--text`, una línea con elipsis, `title` completo.
   - Con `movie.year`: el año 13px `--text-2` `.num`, alineado a la derecha.
   - Sin `movie.year` en una película: insignia de aviso (3.5: fondo `--warning-soft`, texto `--warning`, alto 20px, `--r-sm`, padding 0 6px, 12px 500, `white-space: nowrap`) "sin año: procésala sola". Esa película no se envía. Una serie sin año se envía igual y no lleva insignia.
   - En `<640px` la rejilla pasa a una columna: nombre en hasta 2 líneas (`-webkit-line-clamp: 2`) y debajo, a 4px, el año o la insignia.
   - Si había seleccionadas que no cumplen `canProcess` (en cola, procesándose, en error o con guardia), bajo la lista, a 4px, 12px `--text-2`: "No se incluye 1 seleccionada que no se puede procesar ahora." / "No se incluyen 2 seleccionadas que no se pueden procesar ahora.".
   - Si V = 0, bajo la lista, a 4px: `i-warning` 14px `--warning` + 12px `--warning` "Ninguna tiene año en el nombre: procésalas de una en una.".
2. **Destino**: igual que en 1a.
3. **Ruta final**: igual que en 1a pero genérica: `<shown>` en `--text` seguido de `\<año>\<carpeta>` en `--text-2` (mismo `--mono` 12px; los dos tramos dentro de la caja, recortada por la izquierda). Sin destino: "Elige un destino para ver la ruta.".
4. **Avisos**: los dos de 1a; el primero en plural: "Cada película busca y sincroniza su subtítulo en español en segundo plano, una detrás de otra. Si no hay subtítulo con sincronía fiable, esa película se queda en Descargado, marcada con el motivo y sin moverse."

Pie: "Cancelar" (secundario) y **"Procesar V"** (primario, `i-film` 16px + texto, V en `.num`). Desactivado sin destino (`title` "Elige el destino") o con V = 0 (`title` "Ninguna tiene año: procésalas de una en una"). Intro pulsa Procesar si está activo.

Foco inicial: el primer segmento de Destino. Tabulación: `i-x` → lista (una parada, solo si desborda: `tabindex="0"` y `aria-label="Películas que se van a procesar"`, para desplazarla con flechas) → Destino → Cancelar → Procesar.

En los dos modos, Esc, `i-x` o Cancelar cierran sin petición y devuelven el foco al control que abrió el diálogo (botón de la fila, del panel o de la barra de selección; con la tecla `p`, la fila enfocada).

**Gestión de destinos.** Dentro del mismo diálogo, "Gestionar destinos" sustituye el cuerpo de procesar (los campos se ocultan, no se destruyen), el título pasa a "Carpetas de destino" y aparece en la cabecera un `icon-btn` `i-back` "Volver" a la izquierda del título. Esc o Volver regresan a la vista de procesar con `GET /api/destinations` recargado y la elección conservada si sigue existiendo. La lista usa filas de motor (`plugin-row`, `plugin-info`, `plugin-name`, `plugin-url mono`): etiqueta, debajo `shown` en mono y, si es Samba, "Samba · usuario <u>" o "Samba · invitado"; a la derecha `i-edit` y `i-trash` (`danger-hover`). Quitar pide confirmación: "¿Quitar el destino «X»? No se borra nada del disco.". Bajo la lista, "Añadir destino" (`btn btn-secondary` con `i-plus`). El formulario de alta/edición sustituye a la lista: "Etiqueta" (máx. 40), "Tipo" segmentado "Carpeta local" / "Carpeta compartida (Samba)", "Ruta" con placeholder `/mnt/peliculas` o `//nas/recurso/carpeta` y ayuda ("Ruta en el servidor donde corre orxata." / "También vale \\nas\recurso\carpeta."), y solo con Samba "Usuario" (vacío = invitado) y "Contraseña" (`type=password`, `autocomplete=new-password`; en edición vacía con placeholder "Sin cambios" si `has_password`). Pie de la sección: "Cancelar" y "Guardar" (primario). Guardar hace POST o PUT; el botón pasa a "Comprobando…" deshabilitado; un 400 se lee en el `field-error` del formulario sin cerrar; al ir bien, vuelve a la lista recargada. Todo texto del servidor se escapa con `esc`.

**2. Enviar.** `POST /api/process` con `{"ids": [...], "destination": id, "years": {id: año}}`: en modo de un título, `ids: [id]` y `years: {id: <año del campo>}` (en series no hay entrada: el año se ignora); en lote, las V en el orden de la lista y `years` con su `movie.year` (las series no llevan entrada). Procesar en cargando (3.1: conserva el ancho, `i-spinner` 20px, `aria-busy="true"`) y todo el formulario desactivado; la respuesta es inmediata (solo encola).
- 400 o fallo de red: el diálogo sigue abierto y el formulario se reactiva; sobre el pie, bloque 13px `--danger` con `i-alert` 16px y el `error` del servidor literal, `role="alert"`. "Año no válido." va además bajo el campo Año (3.2) en modo de una película.
- 200, modo de un título: si `results[0].ok`, cierra el diálogo, foco a la fila (`row-open`) y toast `success` "«<movie.folder>» en cola". Si no, el diálogo sigue abierto con `results[0].message` en el bloque de error de arriba (y bajo el Año si habla del año).
- 200, modo lote: cierra el diálogo siempre. Todos `ok` → toast `success` "3 en cola" (V en `.num`). Con fallos → toast `error` "2 de 3 en cola. Falló «<movie.folder>»: <message>" (como 7.9: máximo 3 fallos listados, luego "y N más"). Selección: si todas las enviadas entraron y no había ninguna sin año, se vacía; si no, quedan seleccionadas solo las fallidas (`ok: false`) y las que se quedaron fuera por no tener año. Foco: al botón Procesar de la barra si sigue visible; si no, a la fila de la primera enviada.
- Cada título se encola por separado: un fallo no impide los demás.

**3. En la cola y en curso** (puede durar minutos por título; la sincronía lee el vídeo entero). La fila y el panel siguen `process_stage` (7.4, 7.6, 7.8, 8), que llega en cada `delta` del SSE. Con `process_episodes` (series), `subs` y `sync` añaden el episodio en curso: "Buscando subtítulos · episodio 1 de 8…" y "Sincronizando · episodio 3 de 8…".

| `process_stage` | Fila (≥640px, línea 2) | Tarjeta (<640px, línea 3) | Panel (insignia) | Botón Procesar | Borrar |
|---|---|---|---|---|---|
| `queued` | "En cola · n.º 2", sin barra; icono `i-clock` en la línea 1 | "En cola · n.º 2", sin barra | "En cola · n.º 2", fondo `--surface-2`, texto `--text-2` | no (celda vacía) | activo: la saca de la cola |
| `subs` | barra indeterminada + "Buscando subtítulos…"; en series, "Buscando subtítulos · episodio 1 de 8…" | barra + el mismo texto | el mismo texto, `--accent` sobre `--accent-soft` | no | desactivado |
| `sync` | barra indeterminada + "Sincronizando subtítulos…"; en series, "Sincronizando · episodio 3 de 8…" | barra + el mismo texto | el mismo texto, `--accent` sobre `--accent-soft` | no | desactivado |
| `moving` | barra (determinada con `process_progress`) + estado de copia | barra + estado de copia | "Procesando…" / "Copiando 27 %", `--accent` sobre `--accent-soft` | no | desactivado |

El número de la cola cambia solo con cada `delta`; sin animación. Con Borrar desactivado lo están también el `Borrar…` del menú del panel y la tecla `Supr` (7.4).

**Formato del progreso de copia** (`process_progress`): GB = bytes / 1e9 con un decimal y coma ("12,3 de 45,6 GB"); porcentaje = `floor(copied * 100 / total)` (0 si `total == 0`); tiempo restante con `eta`: null o `copied == 0` → "calculando…"; < 60 s → "quedan menos de 1 min"; < 3600 s → "quedan N min" (redondeo hacia arriba); si no, "quedan H h MM min". Se actualiza con cada `delta` del SSE; sin animación entre valores.

**3b. Mover igualmente.** Si `subsync` no da sincronía fiable («Subtítulo sin sincronía fiable»), el servidor guarda el vídeo, el subtítulo que quedó junto a él y el destino y el año elegidos, y la vista del torrent marca `process_unsynced`. Vale igual para películas y series. La condición `canForceMove(t)` (`process.js`) es `process_unsynced === true`, `process_stage == null`, `state` distinto de `moving` y de `error`, y `guard == null`. Mientras la cumpla:

- Fila de Descargado (escritorio y tarjeta móvil): tras el texto del error, botón secundario `i-film` 16px + "Mover igualmente", `data-action="force-move"`, `title` "El subtítulo ya está revisado: mover a `<movie.folder>`". El clic no abre el detalle de la fila.
- Panel de detalle: el mismo botón dentro del bloque del error (8) y "Mover igualmente" como primario en la barra de acciones, con "Procesar película" en secundario (sigue disponible para reprocesar desde cero).
- Barra de selección: si todas las seleccionadas cumplen `canForceMove`, botón "Mover igualmente" que envía todos los ids en una sola llamada.

Un clic envía `POST /api/process/force` con `{"ids": [...]}`, sin diálogo ni confirmación (ya se eligieron destino y año), y muestra un toast por resultado: éxito "Moviendo `<movie.title>` a la biblioteca"; fallo, el mensaje del servidor. El botón desaparece al entrar en la cola, al reprocesar desde cero, al reanudar o al borrar.

**4. Final.** El servidor emite un `event: notice` (10) por título: `success` (título y mensaje del servidor, con el destino y el origen del subtítulo) o `error` "No se pudo procesar" "<name>: <mensaje>". Si fue bien, la fila sale con `removed` del delta (desvanecida en `--t-med`) y, si el panel la mostraba, se cierra; el toast no lleva acción "Ver" si el torrent ya no existe. Si falló, la fila sigue en Descargado con `process_error`: icono `i-alert` `--danger`, motivo en la línea 2 (7.4) o 3 (7.8) y el botón **Procesar** otra vez disponible para reintentar (abre el diálogo de una película, con el año de `movie.year`); si el motivo es la sincronía, además aparece **Mover igualmente** (3b). El toast `error` lleva la acción "Ver" (abre el panel, donde el motivo se lee entero). Volver a encolarla borra `process_error`.

---

## 8. Panel de detalles

`aside#details`, `role="dialog"` con `aria-modal` según modo y `aria-labelledby` al título.

- `≥1280px`: acoplado a la derecha, ancho `--panel-w` (480px), alto `100vh - topbar - bandas`, `position: fixed`, borde izquierdo 1px `--border`, sin velo; `main` recibe `padding-right: 480px` y la lista se estrecha. `aria-modal="false"`.
- 640–1279px: superpuesto desde la derecha, ancho 480px, `--shadow-3`, velo `--scrim` detrás (clic en el velo cierra). `aria-modal="true"`, foco atrapado.
- `<640px`: pantalla completa (`inset: 0`), sin velo, entra desde abajo.
- Entrada: `transform: translateX(16px)` (o `translateY(16px)` en móvil) y opacidad 0 → 0 y 1 en `--t-med` `--ease`.
- Esc o `i-x` cierran y devuelven el foco al botón de la fila. Con el panel abierto, clic en otra fila cambia el contenido sin cerrar. ↑/↓ con el foco en la lista cambian también el torrent mostrado si el panel está abierto.

Estructura, de arriba abajo:
1. **Cabecera** (padding 16px, borde inferior 1px `--border`): nombre 16px 600 en hasta 3 líneas, botón `i-x` arriba a la derecha. Debajo, 8px: insignia de estado (color según 7.6) + "45,2 %" 14px 600 `.num` + barra de progreso de 6px a todo el ancho (si no está terminado).
   - Procesado (Descargado): con `process_stage`, la insignia es la de la tabla de 7.11 §3 ("En cola · n.º 2" neutra; "Buscando subtítulos…", "Sincronizando subtítulos…", "Procesando…" o "Copiando 27 %" en `--accent` sobre `--accent-soft`) y, en `subs`/`sync`/`moving`, barra de 6px a todo el ancho (indeterminada salvo con `process_progress`). Se actualiza con cada `delta`.
    - Con `process_error` (sin `process_stage`): insignia "No se pudo procesar" (`--danger` sobre `--danger-soft`) y, debajo a 8px, `i-alert` 16px + motivo literal 13px/18px `--danger`, completo, en varias líneas (`overflow-wrap: anywhere`, sin elipsis), icono alineado con la primera línea. Con `canForceMove(t)` (7.11 §3b) el bloque incluye también el botón **Mover igualmente** (secundario, `i-film` 16px). La fila General "Error" (abajo) no lo repite: es solo para `error` del torrent.
2. **Acciones** (padding 8px 16px, fila con separación 8px, ajusta en varias líneas): con `canForceMove(t)`, **Mover igualmente** (primario, `i-film` 16px) y **Procesar película** en secundario (sigue disponible para reprocesar desde cero); sin él, **Procesar película** (primario, `i-film` 16px; solo si `canProcess(t)`, 7.11, también con `process_error` para reintentar; abre el diálogo al momento, sin estado de carga), Pausar o Reanudar (secundario; Reanudar desactivado con `process_stage`, 7.4), Copiar ruta de Windows (secundario), menú `i-more` con "Comprobar datos" (`/recheck`; desactivado con `process_stage`), "Volver a anunciar" (`/reannounce`) y "Borrar…" en `--danger` (desactivado con `process_stage` `subs`, `sync` o `moving`; activo en `queued`).
3. **Pestañas internas**: General · Ficheros · Pares · Trackers (mismo estilo que 7.1, alto 44px, texto 13px). Contenido desplazable de forma independiente (`overflow-y: auto`), padding 16px.

Datos: General usa el `TorrentView` del flujo SSE. Ficheros, Pares y Trackers piden `GET /api/torrents/{id}` al abrir la pestaña y cada 2 s mientras esté visible (se para al cambiar de pestaña, cerrar o con la página oculta, `document.hidden`).

**General**: lista de pares clave–valor (`<dl>`), dos columnas: clave 13px `--text-2` en 140px, valor 14px `--text`; filas de 32px mínimo, separadas 4px. Orden: Estado · Progreso (`done / size`) · Bajada · Subida · Tiempo restante (solo si no ha terminado) · Ratio · Subido · Descargado · Tiempo sembrando · Semillas / pares · Tipo ("Compartir · <share_sub>" o "Puntual") · Mover al terminar a (`move_to` o "No"; si `moved`, "Movido a <move_to>") · Carpeta (`content_path`, `--mono`) · Ruta de Windows (`--mono` + botón de icono `i-copy`) · Añadido (absoluta) · Terminado (absoluta o "—") · Identificador (`id`, `--mono` 12px, partido con `word-break: break-all` + `i-copy`) · Error (si hay, en `--danger`). En `<640px` la clave va encima del valor.

**Ficheros**: cabecera con "N ficheros · tamaño" 13px `--text-2` y, a la derecha, selector "Prioridad de todos" (opciones: —, No descargar, Baja, Normal, Alta). Lista de filas de 52px: ruta relativa 13px (directorios en `--text-2`, nombre del fichero en `--text`, elipsis por la izquierda), debajo barra de 4px de alto y "45 % · 1,2 GB" 12px `--text-2`; a la derecha, `<select>` de 120px con No descargar (0) / Baja (1) / Normal (4) / Alta (7). Filas con prioridad 0 en opacidad 0.6. Cada cambio envía el vector completo con `POST /api/torrents/{id}/files`, agrupando cambios en 400 ms; toast solo si falla. Torrent sin metadatos: estado vacío "La lista de ficheros aparecerá cuando lleguen los metadatos."

**Pares**: tabla 13px `.num`: IP (`--mono`), Cliente, ↓, ↑, Progreso; cabecera 12px 500 `--text-2`; filas de 36px; orden por ↓ descendente. En `<640px`: dos líneas por par (IP y cliente; cifras). Vacío: "Sin pares conectados."

**Trackers**: una tarjeta por tracker (borde 1px `--border`, `--r-md`, padding 12px, separación 8px): URL `--mono` 12px con elipsis, insignia de estado (`working` → "Funciona" `--up`; `updating` → "Actualizando" `--accent`; `error` → "Error" `--danger`; `idle` → "Inactivo" `--text-2`), "Nivel 0 · 12 semillas · 40 pares" 12px `--text-2`, y `message` en 12px (`--danger` si error).

---

## 9. Diálogo de alta por lotes

`<dialog id="add">` modal con `showModal()`. Ancho `min(--dialog-w, 100vw - 32px)`, alto máximo `100vh - 64px`, `--r-lg`, `--shadow-3`, fondo `--surface`, `::backdrop` `--scrim`. En `<640px`: pantalla completa, radio 0. Tres zonas: cabecera fija (56px, título h2 "Añadir torrents" + `i-x`), cuerpo desplazable (padding 16px 24px; 16px en móvil) y pie fijo (borde superior 1px `--border`, padding 12px 24px).

Un único formulario con cuatro bloques en orden de uso, numerados visualmente con un círculo de 24px (`--surface-2`, 12px 600) delante de cada título de bloque (14px 600). Separación entre bloques 24px. No hay pasos en páginas distintas: todo se ve a la vez y basta un OK.

### Bloque 1 — "Qué añadir"
- **Zona de soltar**: alto 112px, borde 2px discontinuo `--ctrl-border`, `--r-lg`, fondo `--bg`, centrado: `i-drop` 24px `--text-2`, texto 14px "Suelta aquí ficheros .torrent o " + botón-enlace "elige ficheros" (abre `<input type="file" accept=".torrent,application/x-bittorrent" multiple>` oculto). Con arrastre encima: borde `--accent` continuo, fondo `--accent-soft`. Toda la zona es pulsable y enfocable (`role="button"`, Intro/Espacio abren el selector).
- **Magnets**: debajo, a 12px. `<textarea>` de 3 filas (alto 84px, crece hasta 8 filas), `--mono` 13px, marcador "Pega aquí uno o varios magnets, uno por línea", etiqueta "Magnets". Al pegar (`paste`) se leen al instante; si se escriben a mano, botón secundario "Leer magnets" a la derecha bajo el área (activo si hay texto). Las líneas reconocidas se quitan del área; las rechazadas se quedan y se marca el área en error con el mensaje del servidor.
- Cada lectura (ficheros o magnets) llama a `POST /api/inspect`. Mientras tanto, bajo el bloque, fila "Leyendo 3 elementos…" con `i-spinner` 16px. Errores (`errors[]`): lista en `--danger` 13px "«nombre»: mensaje", cada uno con `i-x` para descartarlo.

### Bloque 2 — "Elementos (N)"
Oculto con N = 0. Lista con borde 1px `--border` y `--r-md`; cada elemento, fila de 56px mínimo, padding 8px 12px, borde inferior 1px `--border`:
- Izquierda: `i-file` (fichero/url) o `i-magnet` (magnet) 20px `--text-2`.
- Centro: nombre 14px 500 con elipsis; debajo 12px `--text-2`: tamaño (o "Tamaño desconocido hasta recibir los metadatos" si `size == -1`) · "N ficheros".
- Insignia de duplicado si `duplicate`: fondo `--warning-soft`, texto `--warning`, "Ya existe: se añadirán sus trackers".
- Derecha: botón "Ficheros (12 de 14)" fantasma con `i-chev-down` (solo si hay más de 1 fichero) y botón de icono `i-x` "Quitar de la lista".
- Desplegable de ficheros (`aria-expanded`): lista sangrada 32px, alto máximo 240px con desplazamiento; cabecera con casilla "Todos" (tri-estado) y total seleccionado "3,4 de 4,5 GB"; una fila de 44px por fichero con casilla, ruta 13px y tamaño 12px `--text-2` a la derecha. Desmarcado → prioridad 0; marcado → 4. Si todos están marcados se envía `priorities: null`. No se puede desmarcar el último (la casilla queda desactivada con `title` "Debe quedar al menos un fichero").

### Bloque 3 — "Dónde"
- Control segmentado **Compartir | Puntual** a todo el ancho del bloque (máximo 320px), valor inicial `default_kind` de Settings. Debajo, 12px `--text-2`, una frase que explica la elección: Compartir → "Se queda sembrando para siempre en la subcarpeta elegida."; Puntual → "Se descarga en puntual y queda en Descargado; si eliges carpeta, se mueve allí al terminar y sale de la lista."
- **Si Compartir** — "Subcarpeta": chips (3.5) con cada subcarpeta de `GET /api/share-subs` ("peliculas 12"), seleccionado inicial `default_share_sub`, y un último chip "+ Nueva" que se convierte en un campo de texto de 200px con botón "Crear" (`POST /api/share-subs`; error bajo el campo). Obligatorio: si no hay ninguno elegido, OK desactivado y texto de ayuda "Elige una subcarpeta".
- **Si Puntual** — "Al terminar": dos radios: "Dejarlo en puntual" (por defecto) y "Moverlo a:"; con el segundo, campo de solo lectura con la ruta elegida (`--mono`, muestra `windows_path` si existe y `path` en `title`) + botón secundario "Elegir carpeta…" que despliega el **explorador** justo debajo (no abre otro diálogo).

**Explorador de carpetas** (bloque desplegado, borde 1px `--border`, `--r-md`, padding 12px):
- Fila "Favoritos": chips con `i-star` relleno 16px `--warning` y el último tramo de la ruta (ruta completa en `title`). Clic: elige esa carpeta y cierra el explorador.
- Fila "Recientes": chips con `i-clock` 16px, máximo 8 (`GET /api/dirs/places`). Si están vacías, la fila no aparece.
- Navegador: ruta actual como migas de pan (cada tramo es un botón-enlace 13px; separador `/` `--text-2`), botón de icono `i-chev-left` "Subir" (desactivado sin `parent`) y botón de icono `i-star` para marcar/desmarcar la carpeta actual como favorita (`POST /api/dirs/favorites`; relleno y `--warning` si lo es; `aria-pressed`). Debajo, lista de subcarpetas de alto fijo 240px con desplazamiento, filas de 44px con `i-folder` 20px `--text-2` + nombre 14px; clic o Intro entra en ella. Sin `path`, la lista muestra las raíces. Vacía: "No hay subcarpetas."
- Pie del explorador: botón fantasma `i-folder-plus` "Nueva carpeta" (campo en línea + "Crear", `POST /api/dirs/mkdir`, entra en la creada) y botón primario "Usar esta carpeta" (desactivado en la vista de raíces).
- Teclado: ↑/↓ recorren la lista, Intro entra, Retroceso sube, Esc cierra el explorador sin elegir.

### Bloque 4 — Pie del diálogo
Fila: casilla "Añadir en pausa" a la izquierda; a la derecha botones "Cancelar" (secundario) y **"Añadir N"** (primario, N = elementos; "Añadir" si N = 0, desactivado). Intro dentro del diálogo (fuera de un `<textarea>` o del explorador) y Ctrl+Intro en cualquier sitio pulsan el primario.

Envío: `POST /api/add`. Botón en cargando y todo el formulario desactivado. Resultado:
- Todo `added`/`merged`: cierra el diálogo y toast `success` "3 añadidos · 1 fusionado". Si el alta se lanzó desde RSS, se queda en el feed, con el mismo desplazamiento y los mismos filtros (no cambia la ruta); en cualquier otra pantalla pasa a la pestaña Descargando si no estaba ya en ella.
- Con algún `error`: el diálogo sigue abierto, se quitan de la lista los que entraron, los fallidos se marcan con borde izquierdo 3px `--danger` y su `message` en 12px `--danger` bajo el nombre; toast `error` "1 no se pudo añadir".

Cerrar con elementos en la lista (Esc, `i-x`, Cancelar): sin confirmación; la lista se conserva hasta recargar la página y se recupera al volver a abrir el diálogo (los `token` caducan en una hora: si al enviar alguno devuelve 404, se trata como error de ese elemento con "La vista previa caducó. Vuelve a añadirlo.").

### Entradas al diálogo desde cualquier sitio
- **Soltar en cualquier parte**: `dragenter` en `window` con `dataTransfer.types` que incluya `Files` muestra `#drop`: capa fija `inset: 0`, `--z-drop`, fondo `--accent-soft` con opacidad 0.92, borde 2px discontinuo `--accent` a 16px del borde (`inset: 16px`, `--r-lg`), centrado `i-drop` 48px `--accent` y "Suelta para añadir" 20px 600 `--accent`. Se oculta en `dragleave` hacia fuera de la ventana o en `drop`. Al soltar: abre el diálogo (o usa el abierto) e inspecciona los ficheros. Ficheros que no son `.torrent`: toast `warning` "Solo se aceptan ficheros .torrent: se ignoró «x.mkv»".
- **Pegar en cualquier parte**: `paste` en `document` fuera de campos de texto con texto que contiene `magnet:?` → abre el diálogo con esos magnets ya leídos.
- **Desde Buscar** (12.4) y **desde la extensión** (si la página se abre con `#add=<t1>,<t2>` —formato fijo de docs/API.md—, se pide `GET /api/inspect/{token}` por cada uno, se abre el diálogo con ellos y se limpia el hash con `history.replaceState`).

---

## 10. Toasts

Contenedor `#toasts`: fijo abajo a la derecha, `right: 16px; bottom: 16px`, ancho 360px, apilados de abajo arriba con 8px de separación, máximo 3 visibles (el más antiguo sale al llegar el cuarto). En `<640px`: `left: 8px; right: 8px; bottom: 8px`, ancho automático. Si la barra de selección está visible, suben 76px.

Toast: fondo `--surface`, `--r-lg`, `--shadow-2`, borde izquierdo 4px del color del nivel, padding 12px 12px 12px 16px, rejilla `[icono 20px] [texto 1fr] [acción] [i-x 44px]`. Título 14px 600 `--text`, mensaje 13px `--text-2` (hasta 4 líneas). Entrada: `translateY(8px)` y opacidad → 0 y 1 en `--t-med`.

| Nivel | Borde e icono | Duración |
|---|---|---|
| `info` | `--accent`, `i-info` | 4 s |
| `success` | `--up`, `i-check` | 4 s |
| `warning` | `--warning`, `i-shield` | 8 s |
| `error` | `--danger`, `i-alert` | fijo hasta cerrarlo |

El temporizador se detiene con el puntero encima o el foco dentro. Acción opcional: botón-enlace 13px 600 (p. ej. "Ver" en avisos con `torrent_id`, que abre el panel de ese torrent). Los `event: notice` del SSE se muestran como toast con su `level`, `title` y `message`. `#toasts` lleva `aria-live="polite"`; los de nivel `error` se insertan con `role="alert"`.

---

## 11. Estados vacíos, carga y errores de pantalla

**Estado vacío** (centrado en la zona de lista, padding 48px 16px): icono 40px `--text-2` (`stroke-width: 1.5`), título 16px 600, frase 14px `--text-2` con ancho máximo 360px, acción opcional a 16px.

| Lugar | Icono | Título | Frase | Acción |
|---|---|---|---|---|
| Descargando | `i-down` | Nada descargando | Suelta un .torrent o pega un magnet en cualquier parte de la página. | **Añadir torrent** (primario, `i-plus` 16px + texto; ancho 12 + 16 + 8 + 90 + 16 = 142px, texto medido 90,3px): abre `dialog#add` vacío y, al cerrarlo, el foco vuelve al botón. Es el único botón de añadir que se ve sin buscar: la barra ya no lo tiene (5) |
| Descargado | `i-film` | Nada descargado | Aquí aparecen las descargas puntuales terminadas. | — |
| Compartiendo | `i-up` | Aún no compartes nada | Añade un torrent de tipo Compartir para sembrarlo de forma permanente. | Añadir torrent (secundario, `i-plus` 16px + texto, mismo ancho 142px; abre `dialog#add` vacío) |
| Errores | `i-check` en `--up` | Todo en orden | No hay torrents con error ni en pausa por guardia. | — |
| Buscar sin resultados | `i-search` | Sin resultados | Prueba otra palabra, otra categoría o activa más motores. | — |
| Buscar sin motores | `i-search` | No hay motores de búsqueda | Instala un plugin de qBittorrent para buscar. | Gestionar motores (→ `#/ajustes/motores`) |
| RSS sin feeds | `i-rss` | Sin feeds | Añade la dirección de un feed RSS o Atom. | — (el formulario está encima) |
| RSS sin reglas | `i-rss` | Sin reglas | Una regla añade sola lo que coincide con su patrón. | Nueva regla |
| Catálogo YTS (vacío, sin resultados, página fuera de rango, errores) | — | ver 14.8.5 | | |
| Estadísticas sin datos | `i-stats` | Aún no hay datos | Las estadísticas empiezan a contar desde que orxata está en marcha. | — |

**Carga inicial** (hasta el primer `event: full`): contadores de la barra superior con "–" (5), 6 filas esqueleto con la misma rejilla: bloques de `--skeleton`, radio `--r-sm`, alto 12px (nombre: 60% del ancho; cifras: 48px), con animación `pulse` (opacidad 1 → 0.5 → 1, 1.4 s, infinita; desactivada con movimiento reducido). Velocidades de la barra superior: "—". Otras pantallas: mismo esqueleto con 4 filas o tarjetas. `aria-busy="true"` en `main` mientras tanto.

**Error al cargar una pantalla** (fallo de una petición GET): en el sitio del contenido, `i-alert` 40px `--danger`, título "No se pudo cargar", el mensaje del servidor o "El servidor no responde." en 14px `--text-2`, botón secundario `i-refresh` "Reintentar".

**Error de una acción** (POST/PUT/DELETE): toast `error` con el `error` de la respuesta; si no hay cuerpo JSON: "Falló la petición (código 500). Reintenta en unos segundos.".

---

## 12. Buscar

Ancho de contenido `--content-max`. De arriba abajo: cabecera, tira de pestañas, formulario (12.1) y el contenido de la pestaña activa: las búsquedas guardadas en «Nueva búsqueda» (12.2) o el estado y los resultados de una búsqueda (12.3). Cada pestaña es una búsqueda guardada en el servidor (`GET /api/search/tabs`); sustituyen al antiguo historial «Recientes», que desaparece.

### Cabecera y tira de pestañas

**Cabecera** (4): h1 "Buscar" y, a la derecha, separados 8px y en este orden:
- **Cerrar todas**: botón fantasma (3.1) `i-x` 16px + "Cerrar todas" (ancho 12 + 16 + 8 + 78 + 16 = 130px; texto medido 78,0px). Solo se pinta con 1 o más pestañas. Abre `dialog#confirm` (ancho `--dialog-sm-w`): título "¿Cerrar todas las búsquedas?"; texto 14px `--text-2` "Se cierran las <N> pestañas con sus resultados. Las búsquedas guardadas con la estrella se conservan."; botones Cancelar (secundario, foco inicial) y "Cerrar todas" (peligro). Al aceptar: el botón del diálogo en cargando (3.1), `DELETE /api/search/tabs` (el servidor cancela las que corren); bien → se cierra el diálogo, la tira queda solo con «Nueva búsqueda», activa (`history.replaceState` a `#/buscar/nueva`), y toast `success` "Búsquedas cerradas"; fallo → el diálogo se cierra, la tira no cambia y toast `error` con el mensaje del servidor.
- **Gestionar motores**: botón secundario (enlace a `#/ajustes/motores`), el de hoy (medido: 175×44).
- `<640px`: los dos, solo icono 44×44 (`i-x` y el icono actual de Gestionar motores), con `aria-label` y `title` = su texto, para que la cabecera quede en una fila de 56px: h1 58px + 2×44 + 2×8 = 162px de 336px. Medido hoy a 360px: la cabecera mide 336×96 porque «Gestionar motores» salta a una segunda línea.

**Tira de pestañas** (estilo `.tab` de 7.1): `div.search-tabs-bar`, fila de 48px, fondo `--bg`, borde inferior 1px `--border`, margen inferior 16px, `display: flex; align-items: stretch`. Contiene, en este orden:
1. `div.search-tabs` `role="tablist"` `aria-label="Búsquedas"`, `display: flex; flex: 0 1 auto; min-width: 0`, con:
   - `div.search-tabs-scroll` (genérico, sin rol): `display: flex; flex: 0 1 auto; min-width: 0; overflow-x: auto; overscroll-behavior-x: contain; scrollbar-width: none` (y `::-webkit-scrollbar { display: none }`), con una pestaña por búsqueda en el orden del listado (`at` ascendente: la más nueva a la derecha).
   - Pestaña **«Nueva búsqueda»**, fuera de la zona desplazable para que se vea siempre: `button.tab#search-tab-new` `role="tab"`, `i-plus` 16px + 8px + "Nueva búsqueda", padding 0 16px, ancho 16 + 16 + 8 + 107 + 16 = 163px (texto medido 106,8px). `<640px`: solo icono, 44px de ancho (padding 0 14px), `aria-label` y `title` "Nueva búsqueda".
2. **Todas las búsquedas**: botón de icono fantasma 44×44 `i-chev-down`, `align-self: center`, `margin-left: auto`, `aria-haspopup="menu"`, `aria-label` y `title` "Todas las búsquedas (<N>)". Solo visible cuando la zona desplazable desborda (`scrollWidth > clientWidth`, comprobado con `ResizeObserver` y tras cada repintado de la tira). Abre un menú (3.7) alineado a su borde derecho, ancho 320px (`<640px`: `min(320px, 100vw - 24px)`), alto máximo `min(480px, 100dvh - var(--topbar-h) - 120px)` con `overflow-y: auto`: un `menuitemradio` por pestaña en el orden de la tira, con `i-check` 16px delante en la activa (`aria-checked="true"`; en las demás, hueco de 16px), consulta 14px con elipsis (`1fr`) y, a la derecha, contador o `i-spinner` 16px; separador; "Nueva búsqueda" con `i-plus` 16px. Elegir uno activa esa pestaña y la trae a la vista. Flechas ↑ ↓, Esc y clic fuera como en 3.7.

**Pestaña de búsqueda** `div.search-tab` (`role="presentation"`, `display: flex; align-items: center; flex: none; position: relative`), alto 48px, borde inferior 2px transparente (activa: `--accent`; el `.tab` de dentro no lleva borde propio):
- `button.tab` `role="tab"`, `aria-selected`, `aria-controls` al panel de contenido, alto 48px, padding 0 0 0 16px (`<640px`: 0 0 0 12px), `gap: 8px`: consulta 14px 500 `--text-2` (activa: `--text` 600) en una línea con `max-width: 200px` (`<640px`: 120px), `overflow: hidden; text-overflow: ellipsis; white-space: nowrap`; detrás, contador (3.5) con `count` o, si `status == "running"`, `i-spinner` 16px `--text-2` girando (`.spinner`). `title`: la consulta completa y, si la categoría no es `all`, " · " + su nombre (12.1). `aria-label`: "<consulta>, <N> resultados" / "<consulta>, buscando" / "<consulta>, detenida, <N> resultados" (`status == "cancelled"`), que empieza por el texto visible (WCAG 2.5.3).
- `button.search-tab-close`: 28×28 visible, `i-x` 16px `--text-2`, radio `--r-sm`, a 8px del contador y con 8px de margen derecho; área de acierto 44×44 con `.hit::after { inset: -8px }` (cabe entera dentro de la pestaña). `tabindex="-1"` (con teclado se cierra con `Supr`), `aria-label` y `title` "Cerrar la búsqueda «<consulta>»". Estados: puntero encima, fondo `--surface-2` e icono `--text`; pulsado, fondo `--border`; foco (si se le da con el ratón y luego teclado), `--focus`.
- Puntero encima de la pestaña: fondo `--surface-2`, consulta `--text`. Foco del `button.tab`: `box-shadow: inset 0 0 0 2px var(--accent)` (no abarca la X).
- Ancho: 16 + consulta (hasta 200) + 8 + indicador (16 a 35) + 8 + 28 + 8; con una consulta de 80px y contador de 2 cifras, 174px; máximo 303px. En `<640px`: 170px y máximo 219px.

**Desbordamiento** (el servidor guarda 20 por defecto, 15.7). Medidas calculadas con el padding de `main` medido (16px en ≥640px, 12px en `<640px`): a 1440px quedan 1391 − 163 − 44 = 1184px para las pestañas (unas 6 de 174px a la vista); a 1024px, 975 − 207 = 768px (4); a 360px, 336 − 44 − 44 = 248px (1 y media). Con 20 pestañas la zona mide unos 3480px (3400px en móvil) y se recorre así:
- La pestaña activa se trae a la vista con `scrollIntoView({inline: "nearest", block: "nearest"})` al activarla, al crearla (aparece al final) y al montar la pantalla.
- Rueda vertical sobre la zona (evento `wheel` con `deltaX == 0`) cuando desborda: `scrollLeft += deltaY` y `preventDefault()`; sin desbordamiento la rueda desplaza la página.
- Táctil: deslizamiento horizontal nativo. Sin barra de desplazamiento visible: la pestaña cortada en el borde y el botón «Todas las búsquedas» indican que hay más.
- Teclado: foco itinerante del `tablist` (una sola parada de tabulación): ← → recorren las pestañas y «Nueva búsqueda» y las activan; Inicio/Fin, la primera y «Nueva búsqueda»; `Supr` cierra la pestaña de búsqueda enfocada.

**Cerrar una pestaña** (X o `Supr`): sin confirmación. Optimista: desaparece al instante y se manda `DELETE /api/search/tabs/{id}` (el servidor cancela la búsqueda si corre); 404 = ya no estaba, sin aviso; otro fallo: la pestaña vuelve a su sitio y toast `error` con el mensaje. Si era la activa, se activa la de su derecha, si no la de su izquierda, si no «Nueva búsqueda», con `history.replaceState` a su ruta; el foco pasa a esa pestaña. Su estado en memoria (12.3) se descarta.

**Cambiar de pestaña** (clic, flechas, menú): `history.replaceState` a `#/buscar/<id>` o `#/buscar/nueva` (como RSS, 14.1: Atrás sale de Buscar) y se guarda en memoria como «última pestaña activa» para `#/buscar` (4). El contenido se sustituye al instante; si los resultados de esa pestaña aún no están en memoria, esqueleto de 4 filas (11) hasta que llega `GET /api/search/tabs/{id}`.

**Al montar la pantalla**: `GET /api/search/tabs`; mientras llega, la tira muestra solo «Nueva búsqueda» y el contenido, el esqueleto. Si falla: error de pantalla (11) en el contenido, con «Reintentar». Mientras alguna pestaña esté `running`, `GET /api/search/tabs` cada 3000 ms (solo con la pantalla montada y la página visible, `document.hidden == false`) para refrescar contadores y spinners y reflejar altas y bajas: la tira muestra lo que devuelva el listado (si el servidor borró las más antiguas al pasar de `search_tabs_max`, desaparecen; si la activa ya no está, toast `info` "Esa búsqueda ya no está" y `#/buscar`).

### 12.1 Formulario (una fila en ≥1024px; apilado en móvil)
Siempre visible bajo la tira, en todas las pestañas, y **siempre crea una pestaña nueva**. `[consulta 1fr] [categoría 180px] [Motores (5 de 7) 168px] [Buscar 112px] [estrella 44px]`, separación 8px.
- Consulta: campo 44px con `i-search`. Foco al entrar en `#/buscar/nueva` (también con la tecla `/` y al activar «Nueva búsqueda»).
- Categoría: `<select>` con Todas (`all`), Anime, Libros, Juegos, Películas, Música, Imágenes, Software, Series (`anime, books, games, movies, music, pictures, software, tv`).
- Motores: botón secundario con `i-chev-down` que abre una ventana emergente de 280px con una casilla por plugin habilitado (`display_name`, y en 12px `--text-2` sus categorías); arriba "Todos" / "Ninguno". Por defecto, todos los habilitados (`plugins: null`). Los que no admiten la categoría elegida salen desactivados con `title` "No tiene la categoría <x>".
- **Buscar**: primario, siempre "Buscar" (ya no se convierte en «Detener»: eso va en la fila de estado, 12.3). Desactivado con la consulta vacía (`title` "Escribe qué buscar") o sin motores. Intro en la consulta pulsa Buscar. Al pulsar: cargando (3.1) y `POST /api/search`; bien → `{job, tab}`: la pestaña nueva aparece al final de la tira con `i-spinner`, activa (`history.replaceState` a `#/buscar/<id>`) y a la vista; el formulario conserva lo escrito y el foco sigue donde estaba; `aria-live="polite"` anuncia "Buscando «<consulta>»". 400 o fallo de red: error bajo la consulta (3.2) con el mensaje del servidor literal; no se crea pestaña.
- Estrella (botón de icono `i-star`, tras Buscar): guarda o quita la búsqueda del formulario (`/api/search/saved`); `aria-pressed`; rellena `--warning` si está guardada.
- En una pestaña de búsqueda, el formulario muestra su consulta, categoría y motores (`plugins`; `null` = todos) para refinar; cambiarlos no toca la pestaña: solo Buscar crea otra. En «Nueva búsqueda», vacío (categoría `all`, todos los motores).
- `<1024px`: como hoy (medido a 360px: consulta 336×44 a todo el ancho; debajo, categoría 180×44 y Motores 119×44; debajo, Buscar y estrella).

### 12.2 Nueva búsqueda
Bajo el formulario, a 16px, el grupo **Guardadas**: etiqueta "Guardadas" 12px 500 `--text-2` y, a 8px, chips (3.5) con `i-star` relleno 16px `--warning` + la consulta (y, si la categoría no es `all`, " · <categoría>" en `--text-2`), `flex-wrap: wrap`, separados 8px. Clic en un chip: rellena el formulario y lanza la búsqueda (crea pestaña, 12.1). Sin guardadas: en lugar de los chips, frase 13px `--text-2` "Pulsa la estrella junto a Buscar para guardar una búsqueda y lanzarla desde aquí.". No hay «Recientes» ni «Borrar historial». Sin motores habilitados: el estado vacío "No hay motores de búsqueda" (11) en lugar de las guardadas.

### 12.3 Progreso y resultados
Contenido de una pestaña de búsqueda. Cada pestaña conserva en memoria, mientras la página esté abierta, su filtro local, «Solo con semillas», orden y selección; al volver a ella se restauran.
- **Fila de estado** (bajo el formulario, 8px): `display: flex; align-items: flex-start; gap: 8px`. A la izquierda, `flex: 1; flex-wrap: wrap`, un chip por motor con su estado: `running` → `i-spinner` 16px + nombre; `done` → `i-check` `--up` + "nombre 23" (resultados de ese motor); `timeout` → `i-clock` `--warning` + "nombre: sin respuesta"; `cancelled` → `i-x` 16px `--text-2` + "nombre: detenido"; `error: …` → `i-alert` `--danger` + nombre, mensaje en `title`. A la derecha, solo con `status == "running"`: botón secundario **Detener** (`i-x` 16px + "Detener", ancho mínimo 112px) → `DELETE /api/search/jobs/{id}`; cargando (3.1) hasta que responde; la pestaña queda `cancelled` con lo que tuviera. `aria-live="polite"` resume al terminar: "Búsqueda terminada: 64 resultados de 5 motores"; al detenerse: "Búsqueda detenida: 23 resultados".
- Sondeo: `GET /api/search/tabs/{id}` cada 1000 ms mientras sea la activa y `status == "running"`; se para al cambiar de pestaña o de pantalla (la búsqueda sigue en el servidor). 404: toast `info` "Esa búsqueda ya no está", se quita de la tira y `#/buscar`.
- **Filtro local**: campo 44px "Filtrar resultados" (ancho 280px) + casilla "Solo con semillas" encima de la tabla, a la derecha "64 resultados".
- **Tabla** (≥1024px), filas de 52px, borde inferior 1px `--border`, rejilla `[casilla 44px] [nombre 1fr] [tamaño 96px] [semillas 80px] [pares 80px] [fecha 104px] [acciones 96px]`:
  - Nombre 14px con elipsis y, debajo, 12px `--text-2` los motores que lo dan (`sources`, unidos por " · "; si son 2 o más, insignia "×N" `--accent` delante: resultado fusionado).
  - Semillas en `--up` 600 si > 0; `-1` → `—`. Fecha relativa de `pub_date`.
  - Cabeceras de Tamaño, Semillas, Pares y Fecha pulsables para ordenar (`aria-sort`); orden inicial semillas descendente; segundo clic invierte; indicador `i-chev-down`/`-up` 16px junto al texto.
  - Acciones: botón de icono `i-external` "Abrir ficha" (`desc_link`, nueva pestaña) y botón de icono `i-plus` "Añadir" (en `--accent`).
- Tableta: se ocultan Pares y Fecha. Móvil: tarjeta de 3 líneas (nombre en 2 líneas; "4,5 GB · 120 semillas · 3 pares · hace 2 d"; motores) con casilla a la izquierda y `i-plus` a la derecha.

### 12.4 Añadir resultados al diálogo de lote
- `i-plus` de una fila o, con varias marcadas en la pestaña activa, el botón primario "Añadir N al lote" de la barra de selección (misma barra que 7.9, con "N seleccionados", "Añadir N al lote" y `i-x`). La barra muestra la selección de la pestaña activa: al cambiar de pestaña, cambia con ella.
- Por cada resultado, `POST /api/search/fetch {"plugin": <primer source>, "link"}`, como mucho 3 a la vez. Se abre el diálogo de alta en cuanto llega el primer `Preview` y los demás se van sumando; en el bloque 1 se ve "Obteniendo 2 de 5 de la búsqueda…" con `i-spinner`. Los fallos aparecen como errores del bloque 1 con el nombre del resultado. Tras abrir el diálogo la selección de esa pestaña se vacía.

---

## 13. Estadísticas

Ancho `--content-max`. Cabecera con h1 "Estadísticas" y, a la derecha, 13px `--text-2` "Datos desde 03/03/2026" (`since`).

### 13.1 Tarjetas resumen
Rejilla `repeat(auto-fit, minmax(200px, 1fr))`, separación 16px. Tarjeta: fondo `--surface`, borde 1px `--border`, `--r-lg`, padding 16px, alto mínimo 112px. Etiqueta 12px 500 `--text-2` arriba; cifra 28px 600 `.num`; detalle 13px `--text-2` debajo.

| Tarjeta | Cifra | Detalle |
|---|---|---|
| Subido en total | `all_time.up` en `--up` | "Ratio global 2,31" |
| Bajado en total | `all_time.down` en `--accent` | — |
| Hoy | `↑ today.up` | `↓ today.down` |
| Este mes | `↑ month.up` | `↓ month.down` |
| Torrents | `torrents.active` "activos" | "12 sembrando · 340 en total" |

### 13.2 Gráfico de tráfico
Tarjeta a todo el ancho, padding 16px. Cabecera: título h2 "Tráfico" + control segmentado "48 horas | 30 días | 12 meses" (`granularity` hour/day/month con su `count` por defecto) + leyenda (cuadrado 10×10 `--up` "Subida", cuadrado `--accent` "Bajada", 12px).

Dibujo (SVG generado en JS, `js/chart.js`, sin librerías):
- Contenedor `div.chart` de ancho 100% y alto 240px (180px en `<640px`). `W = div.clientWidth`, `H` = alto. `<svg viewBox="0 0 W H" width="W" height="H" role="img" aria-label="…">`. Se redibuja con `ResizeObserver` agrupando 150 ms.
- Márgenes: izquierda 64, derecha 8, arriba 8, abajo 24. Zona útil `pw = W - 72`, `ph = H - 32`. Eje central `y0 = 8 + ph / 2`.
- **Barras espejo**: subida hacia arriba del eje, bajada hacia abajo. `n = points.length`, `slot = pw / n`, ancho de barra `bw = max(1, slot * 0.7)`, desplazamiento `(slot - bw) / 2`.
- Escala: `m = max(max(up), max(down))`; unidad `u = 1024^k` con `k` tal que `m / u < 1024` (unidades B, KB, MB, GB, TB); `v = m / u`; `p = 10^floor(log10 v)`; `f = v / p`; `nf = f ≤ 1 ? 1 : f ≤ 2 ? 2 : f ≤ 5 ? 5 : 10`; `top = nf * p * u`. Si `m == 0`, `top = 1024` (y se muestra el estado vacío encima del gráfico en gris).
- Barra de subida del punto `i`: `<rect x = 64 + i*slot + (slot-bw)/2, y = y0 - h, width = bw, height = h, rx = min(2, bw/2)>`, `h = up / top * ph / 2`; bajada: `y = y0`, `h = down / top * ph / 2`. Si el valor > 0 y `h < 1`, `h = 1`. Relleno `var(--up)` y `var(--accent)` (con `fill="currentColor"` en grupos con `style="color: var(--up)"`).
- Rejilla: líneas horizontales en `y0 - ph/2`, `y0 - ph/4`, `y0`, `y0 + ph/4`, `y0 + ph/2`; `stroke="var(--border)"`, `stroke-width="1"`, la del eje `y0` en `var(--ctrl-border)`. Etiquetas a la izquierda (`x = 56`, `text-anchor="end"`, `dominant-baseline="middle"`, 12px `fill="var(--text-2)"`): `top`, `top/2`, `0`, `top/2`, `top` (con su unidad; las de abajo sin signo).
- Eje X: etiquetas 12px `--text-2` centradas bajo el slot (`y = H - 6`), una de cada `k = ceil(n / floor(pw / 56))` empezando por el último punto hacia atrás. Formato: hora → `14 h` (y `07/10` cuando la hora es 0); día → `7` (y `oct` el día 1); mes → `oct` (y `2026` en enero). Meses abreviados: ene feb mar abr may jun jul ago sep oct nov dic.
- Interacción: un `<rect>` transparente por slot de alto completo captura el puntero; con el puntero encima, el slot se resalta con un `<rect>` de fondo `var(--surface-2)` detrás de las barras y aparece un tooltip (`div` absoluto, fondo `--text`, texto `--bg`, 12px, `--r-md`, padding 6px 8px, `--shadow-2`, `--z-tooltip`) a 8px por encima del cursor, con el rango ("mar 07/10 14:00–15:00", "mar 07/10", "octubre 2026") y "↑ 1,2 GB · ↓ 300 MB". El SVG es enfocable (`tabindex="0"`); ← → mueven el slot resaltado (empieza en el último) y el texto del tooltip se copia a una región `aria-live="polite"` oculta visualmente.
- Accesibilidad: `aria-label` del SVG: "Tráfico de las últimas 48 horas: subido 3,4 GB, bajado 12 GB". Debajo, `<table class="sr-only">` con fecha, subida y bajada de cada punto.

### 13.3 Top torrents
Tarjeta a todo el ancho. Cabecera: h2 "Torrents destacados" + control segmentado "Más subido | Mejor ratio | Más tiempo sembrando" (`order` uploaded / ratio / seeding_time, `limit=20`). Tabla, filas de 48px: posición 12px `--text-2` (32px), punto de 8px `--up` si `active` (gris `--ctrl-border` si no; `aria-label` "activo"/"inactivo"), nombre con elipsis (clic abre el panel si el torrent sigue en la lista), Subido, Bajado, Ratio, Sembrando (cifras a la derecha, 96px cada una). La columna del orden elegido en 600 y, bajo su cifra, una barra de 4px `--up` proporcional al máximo de la lista. Móvil: nombre + una línea con las cuatro cifras.

Actualización: al entrar en la pantalla y cada 60 s mientras esté visible.

---

## 14. RSS

Ancho `--content-max` (la tabla de novedades necesita el ancho de la lista); el formulario de alta y la pestaña Reglas van dentro a `--form-max`. Sin cabecera visible (h1 "RSS" en `.sr-only`; el nombre ya está en la barra superior). La fila de pestañas (14.1) va en `.rss-bar`, fija bajo la barra superior (`position: sticky; top: var(--topbar-h)`, sin barra de desplazamiento visible), con el botón fantasma `i-refresh` "Actualizar todos" a la derecha (solo icono, 44px, por debajo de 640px; tarea 24) (`POST /api/rss/refresh`; mientras, `i-spinner` y desactivado; toast "Feeds actualizados: 2 añadidos" o "Feeds actualizados"; después se recargan los feeds y las novedades de la pestaña abierta).

### 14.1 Pestañas: una por feed
Fila de pestañas con el estilo de 7.1 (48px, `role="tablist"`, flechas ← → e Inicio/Fin). Si no caben, la fila se desplaza en horizontal (`overflow-x: auto`) y la pestaña activa se trae a la vista con `scrollIntoView({inline: "nearest"})`.
- Una pestaña por feed, en el orden de `GET /api/rss/feeds`: nombre + contador (3.5) con `history_count` (el histórico completo; en YTS, películas). Feed con `last_error`: `i-alert` 16px `--danger` delante del nombre. Feed desactivado: nombre en `--text-2`.
- Después, pestaña `i-plus` "Añadir feed" (solo icono en `<640px`, con `aria-label`). Su contenido, a `--form-max`: formulario de alta en una fila (apilado en móvil): URL (1fr, `type="url"`), Nombre (200px) y botón primario "Añadir feed"; errores bajo el campo; ayuda 13px `--text-2`: "Pega la dirección RSS de tu tracker (suele estar en tu perfil). Al añadirlo no se descarga nada: solo lo nuevo que encaje con una regla." Al añadirlo se abre su pestaña.
- Al final, separadas por 16px y una raya vertical de 1×24px `--border`, las dos pestañas fijas, en este orden: **YTS** (`i-film` 16px + 8px + texto "YTS", sin contador; nombre accesible "Catálogo YTS" mediante `<span class="sr-only">Catálogo </span>` delante del texto; contenido en 14.8) y **Reglas** con su contador. En `<640px` la pestaña YTS conserva icono y texto (es corta).
- Rutas: `#/rss/feed/<id>`, `#/rss/nuevo`, `#/rss/yts` (con su query, 14.8.1) y `#/rss/reglas`. `#/rss` abre el primer feed, o "Añadir feed" si no hay ninguno. Cambiar de pestaña actualiza el hash con `history.replaceState`; al volver a la pestaña YTS en la misma visita a RSS se recuperan sus últimos filtros y página.
- "Actualizar todos" (barra de pestañas de 14) solo afecta a los feeds: no recarga el catálogo.
- **Reordenar las pestañas**: solo las pestañas de feed son arrastrables (`draggable="true"`); "Añadir feed", "YTS" y "Reglas" no se mueven ni aceptan caídas. Con HTML5 drag and drop, la pestaña arrastrada baja a `opacity: .5` (`is-dragging`) y, sobre la pestaña destino, aparece una raya vertical de 2px `--accent` en el lado por el que caerá (`drop-before` en la mitad izquierda, `drop-after` en la derecha). Al soltar se reordena `feeds` en memoria, se repintan las pestañas al momento y se manda `POST /api/rss/feeds/order`; si falla, toast con el mensaje y se recargan los feeds del servidor. Con una pestaña de feed enfocada, `Alt+←`/`Alt+→` la mueve una posición (mismo guardado) y mantiene el foco en ella. Un arrastre no activa la pestaña (no hay clic) ni rompe el desplazamiento horizontal de la fila. Función pura `moveId(ids, fromId, toId, after)` en `rsscard.js`.

### 14.2 Pestaña de un feed
**Barra del feed** (alto 56px, borde inferior 1px `--border`; se envuelve en móvil). Izquierda: nombre 16px 600 (`--text-2` si está desactivado) y, en la misma línea, solo el **host** del feed en `--mono` 12px `--text-2` (p. ej. `xbytesv2.li`: la ruta lleva la clave del tracker y no se muestra en ningún sitio). Si el feed tiene `quick_puntual: true`, detrás del host y a 8px, la **insignia «Descarga rápida»**: `span.rss-quick-badge`, alto 20px, padding 0 6px, `--r-sm`, fondo `--accent-soft`, texto `--accent` 12px/16px 500, `i-bolt` 12×12 delante (`stroke-width: 2.5`, `aria-hidden`) a 4px del texto, `align-self: center`, `title="Descargar añade el torrent al momento como puntual, sin abrir el diálogo. Se cambia en Ajustes del feed."`. No es un control (sin foco ni clic); la línea del nombre pasa a `flex-wrap: wrap; row-gap: 4px` para que en 360px la insignia baje bajo el nombre en lugar de recortarlo. A su lado, la **insignia de no leídas**: `span.rss-unread-badge` con `N sin leer` (12px/16px 600, `--accent` sobre `--accent-soft`) o `Todo leído` (500, `--text-2` sobre `--surface-2`). La pestaña del feed (14.1) no lleva indicador: la insignia de la barra basta y la fila de pestañas sigue limpia. Debajo, 12px `--text-2`, `i-clock` 12px: "Actualizado hace 2 h · siguiente en 22 h · cada 24 h · 200 por página" (desactivado: "Actualizado hace 2 h · desactivado"; nunca leído: "Sin leer todavía"). Derecha:
- Botón secundario `i-check` "Marcar todas como leídas" (`POST /api/rss/feeds/{id}/read {"all":true}`), desactivado si no queda ninguna; mientras, `i-spinner` y "Marcando…". Al ir bien, todo el histórico queda leído, las filas cargadas pierden el punto, la insignia pasa a "Todo leído" y toast `success` "Todas marcadas como leídas".
- Botón secundario `i-refresh` "Actualizar ahora" (`POST /api/rss/feeds/{id}/refresh`). Mientras: `i-spinner` girando, texto "Actualizando…", desactivado (YTS tarda unos segundos: 4 páginas). Al acabar: se recargan el feed y sus novedades conservando filtros, orden y filas abiertas; toast solo si hubo añadidos por regla ("2 añadidos por reglas") o error (el `last_error`). En móvil, solo icono 44×44 con `aria-label`.
- Botón de icono 36×36 `i-settings` "Ajustes del feed" → diálogo 14.2.1.
Si `last_error`: debajo, banda 13px con fondo `--danger-soft`, texto `--danger`, `i-alert` 16px, padding 8px 12px y `--r-md`.

#### 14.2.1 Diálogo «Ajustes del feed»
`<dialog>` de 440px (pantalla completa en `<640px`), título "Ajustes de <nombre>". Campos en una columna, separados 16px, cada uno con su etiqueta 13px 500 y ayuda 12px `--text-2`:
- **Nombre** (texto, obligatorio).
- **Novedades por página**: `<input type="number" min="10" max="500" step="10">` de 120px + sufijo "por página". Ayuda: "El histórico se conserva; se cargan de esta cifra en cifra con «Cargar anteriores»." (YTS añade: "YTS se lee de 50 en 50 por su API.")
- **Comprobar cada**: `<select>` con 15 min, 30 min, 1 hora, 3 horas, 6 horas, 12 horas, 24 horas, 2 días, 1 semana (valores en minutos). Si el valor guardado no está en la lista, se añade como opción ("90 min"). Ayuda: "Las reglas de autodescarga actúan en cada comprobación."
- **Activo**: interruptor. Ayuda: "Desactivado no se comprueba ni descarga nada."
- **Descarga rápida puntual**: interruptor (3.3), justo debajo de «Activo», con su misma forma: etiqueta encima, interruptor, ayuda debajo. `button#feed-settings-quick.switch`, `role="switch"`, `aria-checked` con `feed.quick_puntual`, `aria-labelledby` a la etiqueta y `aria-describedby="feed-settings-quick-help"`. Ayuda (`#feed-settings-quick-help`): "Al pulsar Descargar se añade al momento como puntual, sin abrir el diálogo de alta: todos los ficheros, sin mover al terminar y sin pausar." Error del servidor `quick_puntual: …` → bajo este campo (`#feed-settings-quick-error`). Funciona también con el feed desactivado (afecta solo al botón Descargar, no a las reglas).
- Fila inferior separada por un borde 1px `--border` y 16px: a la izquierda botón fantasma de peligro `i-trash` "Borrar feed" (confirmación 7.9 sin casilla de ficheros; al borrar se cierra el diálogo y se abre la primera pestaña); a la derecha Cancelar / Guardar (primario). Guardar: `POST /api/rss/feeds/{id}` con los campos cambiados (`quick_puntual` incluido, como booleano); error 400 → mensaje bajo el campo nombrado (o encima del pie si no se sabe cuál); éxito → cierra, recarga la barra y, si cambió `max_items`, lanza "Actualizar ahora".
- El renombrado en línea y el interruptor de la barra desaparecen: todo va en este diálogo.

**Barra de filtros** (alto mínimo 52px, separación 8px, se envuelve):
- Campo de búsqueda `i-search` "Filtrar por título…" (ancho 280px; 100% en móvil). Filtra en el navegador, sin distinguir mayúsculas ni tildes, sobre el título y `imdb_title`.
- Justo a la derecha, **Nota ≥**: `<label class="rss-filter-rating"><span class="field-label">Nota ≥</span><input type="text" inputmode="decimal" id="rss-min-rating" placeholder="0" aria-label="Nota mínima" size="4"></label>`, campo de 64px de ancho y el alto del campo de búsqueda; en móvil va en la misma fila que la búsqueda si cabe (`flex-wrap`). Admite coma o punto («6,5» = 6.5); vacío o no numérico = sin filtro; fuera de 0–10 se recorta. Con un valor, solo se ven los elementos con `meta.rating` finito y `>= minRating`; sin nota quedan fuera. Se aplica al teclear (evento `input`) sin perder el foco ni el cursor; vive en `view.minRating`, cuenta en `hasFilters` y «Quitar filtros» lo vacía. Función pura `parseMinRating(text)` en `rsscard.js`.
- Debajo de esa primera línea, `div.rss-facets` (`flex-basis: 100%`, `display: grid; row-gap: var(--sp-2)`) con hasta tres filas `div.rss-facet-row` en este orden: **Género** (feeds YTS) o **Categoría** (feeds RSS), **Resolución** e **Idioma**. Cada fila: `display: grid; grid-template-columns: 88px 1fr; column-gap: var(--sp-3); align-items: start`; etiqueta `span.field-label.rss-facet-label` (12px `--text-2`, `line-height: 32px`) y `div.rss-chips`. Una fila con menos de 2 valores no se pinta; la de Idioma se pinta también si hay ocultos. Sin filas no hay `div.rss-facets`. En `<640px` la fila pasa a una columna (`grid-template-columns: 1fr; row-gap: var(--sp-1)`), etiqueta encima.
- Chips de filtro (`aria-pressed`, estilo de chips de la sección 3): **Categoría** (uno por valor de `meta.category` presente, con su número: "TV 12"), **Género** en feeds YTS (8 primeros y «Más…», `view.moreGenres`) y **Calidad** (los de `2160p`, `1080p`, `720p` y `480p` presentes). Dentro de un grupo, varios chips = O; entre grupos = Y. Ninguno pulsado = todos. Un grupo con un solo valor no se muestra.
- **Idioma**: un chip por token presente, «Turco 18» o «India 20» (`title` = nombres de las lenguas indias presentes en minúscula separados por coma). 8 primeros y «Más…» (`view.moreLanguages`). Pulsar = filtro (`aria-pressed`, `view.languages`); un elemento sin idioma no pasa si hay alguno pulsado. Cada chip va dentro de `span.chip-pair` junto a su botón **Ocultar siempre** (`button.chip-hide`, `i-eye-off` 14px, `aria-label="Ocultar siempre turco"`, `title="Ocultar siempre en todos los feeds"`): al pulsarlo se añade el token a `rss_hidden_languages`, se quita de `view.languages`, se repinta al momento y se manda `PUT /api/settings`; toast info «Turco oculto en todos los feeds» con acción «Deshacer» (otro `PUT` con la lista anterior). Si el `PUT` falla: se restaura la lista, se repinta y toast error «No se pudo guardar» con el mensaje.
- Al final de la fila Idioma, si hay ocultos: chip `button.chip.chip-muted` `i-eye-off` «Ocultos 2» (`aria-expanded`, estado en `view.showHidden`) que despliega un chip atenuado por token oculto (`border-style: dashed; color: var(--text-2)`, no pulsable como filtro) con su botón `button.chip-hide` en `i-eye` (`aria-label="Mostrar de nuevo turco"`) que lo devuelve a la lista con el mismo guardado optimista y toast «Turco visible de nuevo», sin Deshacer. La lista es global (todos los feeds y pestañas), vive en memoria en `rss.js` y se carga con `GET /api/settings` al abrir la pantalla RSS; si falla, lista vacía y toast error.
- El recuento «23 de 32» cuenta sobre los no ocultos y añade « · 18 ocultas por idioma» si hay (en YTS, con el texto de `moviesCounter` y el mismo añadido). Los ocultos no cuentan en `hasFilters`; «Quitar filtros» no los muestra (sí vacía `view.languages`).
- A la derecha, 12px `--text-2`: "23 de 50" (filtradas de total) y, si hay algún filtro, botón fantasma "Quitar filtros".
- Filtros y orden se recuerdan por feed **entre visitas**: se guardan en `localStorage["orxata.rss.view.<id>"]` al cambiar (texto, nota, chips, «Más…», ocultos y orden) y se restauran al abrir el feed. Si el navegador no permite almacenamiento, valen para la visita. La vista por defecto es texto vacío, sin chips, sin nota mínima y orden Añadido descendente.

**Novedades e histórico.** El servidor guarda todo lo leído, no solo la última ventana: la pantalla carga el histórico por páginas de `max_items` (ajuste «Novedades por página») con `GET /api/rss/feeds/{id}/history?offset=&limit=`. La primera página se pide al abrir el feed; `Cargar anteriores` pide la siguiente y las añade al final, conservando filtros, orden y desplazamiento. Al pie de la tabla: "100 de 350" y el botón, o "No hay más novedades" cuando ya está todo cargado.
- Cada elemento del histórico trae `read`; si es `false`, la ficha lleva la clase `is-unread` (raya izquierda `--accent` de 3px y punto de 8px antes del título en escritorio), `data-unread-guids` con los guids pendientes (uno o varios en un grupo) y un texto `.sr-only` "Sin leer.".
- Al asomar una entrada a la pantalla (IntersectionObserver, mitad visible; los grupos más altos que la ventana al asomar), se marca leída en el navegador y se envía `POST /api/rss/feeds/{id}/read {"guids":[...]}` agrupando cambios. La insignia baja al momento; si la petición falla, toast `error` y se recargan los contadores. Las entradas leídas **siguen en la lista** y se pueden volver a ver al subir.
- `Marcar todas como leídas` usa `{"all":true}` y afecta también a las páginas que no se han cargado.

### 14.3 Tabla de novedades (≥1024px)
Contenedor con `--r-lg`, borde 1px `--border`, `overflow: clip` (no `hidden`: `hidden` crea un contenedor de desplazamiento, la cabecera pegajosa se descuadra 60px y tapa la primera fila) y fondo `--surface`. Todas las filas usan la misma rejilla, así cada dato está siempre en la misma posición:

```
≥1280px    [póster 140px] [Título: línea de datos 1fr, mín. 250px] [Calidad 96px] [Tamaño 88px] [Semillas 72px] [Pares 64px] [Añadido 96px] [acciones 164px]
1024–1279  [póster 140px] [Título: línea de datos 1fr, mín. 160px] [Calidad 80px] [Tamaño 64px] [Semillas 56px] [Añadido 88px] [acciones 164px]   (Pares oculto)
```
En CSS: la cabecera y el esqueleto usan `grid-template-columns: var(--rss-poster-w) var(--rss-line-cols)`; la ficha, `var(--rss-poster-w) minmax(0, 1fr)`; las líneas, solo `var(--rss-line-cols)`. Valores de `--rss-line-cols`:
- `≥1280px`: `minmax(250px, 1fr) 96px 88px 72px 64px 96px 164px` (valor por defecto de 1.3).
- `1024–1279px`: `minmax(160px, 1fr) 80px 64px 56px 88px 164px`, con `.rss-line-leechers { display: none; }` en líneas y cabecera.

Cuentas (ancho útil = ventana − 17px de barra de desplazamiento de Windows − 32px de márgenes − 2px de borde): en 1280px quedan 1229px y la rejilla mínima mide 1226px; en 1024px quedan 973px y mide 972px. Así ninguna columna se recorta por `overflow: clip`.

Separación 12px, padding 0 12px (cabecera) y 12px (ficha). Celda sin dato: `—` en `--text-2`. Cifras con `tabular-nums` y alineadas a la derecha (Tamaño, Semillas, Pares). Añadido en una línea con elipsis (`white-space: nowrap; overflow: hidden; text-overflow: ellipsis`) y el texto entero en `title`.

**Carátula** (una sola, de tamaño fijo por punto de ruptura; nunca depende del contenido): `var(--rss-poster-w)` × `var(--rss-poster-h)` = **140×210** (≥1024px), **112×168** (640–1023px) y **96×144** (<640px), con imagen o sin ella. `object-fit: cover; object-position: center top`, `--r-sm`, fondo `--surface-2`, `<img loading="lazy" decoding="async" referrerpolicy="no-referrer" alt="">` (`alt` vacío porque el nombre va al lado). Sin imagen o si falla la carga (`error`): el mismo bloque con `i-film` **32×32** `--text-2` (`stroke-width: 1.5`). Con `meta.imdb` válido la carátula lleva `film-trigger` y `data-imdb`, igual que el nombre (14.7.1); no es enfocable (el teclado entra por el título). Clic en ella = clic en la fila (despliega el detalle); en táctil se comporta como el título.

**Cabecera** (alto 36px, 12px 500 `--text-2`, fondo `--surface-2`, borde inferior 1px `--border`, pegajosa bajo la barra de la app): "Título · Calidad · Tamaño · Semillas · Pares · Añadido". Título, Tamaño, Semillas y Añadido son **botones de orden** (`aria-sort` en la celda): el primer clic ordena descendente (Título: ascendente) y el segundo invierte; la columna activa va en `--text` con `i-chev-down`/`i-chev-up` 12px. Orden inicial: Añadido descendente (la clave de orden `added` usa `added` y, si falta, `published`). Los valores que faltan van siempre al final. La nota no tiene columna: se ordena con el desplegable de orden (Nota mayor / menor) y va en la línea del título.

**Ficha** (alto mínimo = carátula, 210px; crece si las líneas de torrent no caben; padding 12px; a la izquierda la carátula y a su derecha la cabecera arriba, el hueco de sinopsis en medio y las líneas de torrent al pie, la última a ras del pie de la carátula; borde inferior 1px `--border`; puntero encima: `--surface-2`):
- **Carátula**: la misma de arriba (140×210, `--r-sm`, fondo `--surface-2`, `i-film` 32×32 si falta la imagen); con `film-trigger` y `data-imdb` si hay `meta.imdb` (14.7.1). Clic en ella = clic en la fila (despliega el detalle); en táctil se comporta como el título.
- **Título y línea de datos**, separados 4px: (1) nombre limpio 21px/28px 500 `--text`, **en una sola línea recortada con elipsis** (`white-space: nowrap; overflow: hidden; text-overflow: ellipsis; min-width: 0; flex: 0 1 auto`, con el texto completo en `title`; con ficha no hay `title`, 14.7.1), + año 20px/26px `--text-2` + nota 20px/26px + (si `matched_rule`) insignia `--up-soft`/`--up` "Regla: <nombre>"; la línea va con `flex-wrap: nowrap` y `align-items: baseline`, y año y nota con `flex: none` para que se alineen con el nombre y nunca se recorten; (2) línea de datos 13px/18px `--text-2`, una línea con elipsis: categoría (feeds RSS) · géneros (como mucho 3) · duración · idioma, sin partes vacías. Nombre y año salen de `splitTitle(title)` (14.5). `title` de la celda: el título original completo (salvo con ficha, 14.7.1).
- **Sinopsis**: `p.rss-synopsis` dentro de `.rss-synopsis-slot`, absoluta para no aportar alto; 14px/20px `--text-2`, `max-width: 75ch`, recortada a líneas enteras con «…». `rss.js` fija `--rss-syn-lines` con un `ResizeObserver` según el alto del hueco (`synopsisLines` en `rsscard.js`); con 0 líneas se oculta (`hidden`).
- **Calidad**: `meta.resolution` 13px 600 y debajo `meta.type` 12px `--text-2`.
- **Tamaño**: formato de tamaños de la lista. **Semillas**: número en `--up` (0 en `--text-2`). **Pares**: número. **Nota**: "★ 6,4" (★ en `--warning`).
- **Añadido**: la fecha de alta (`added`; si falta, `published`), siempre absoluta, "dd/mm hh:mm" si es del año en curso y "dd/mm/aaaa" si no; `title` = "Añadido: <fecha> · Publicado: <fecha>" (cada parte solo si existe). Las líneas de versión de los bloques YTS siguen mostrando su `published`. En móvil la fecha que se ve es la de alta, mismo formato.
- **Acciones** (separación 8px, alineadas a la derecha): botón secundario "Descargar" de **120×36** fijo (`width: 120px; padding: 0 12px`, icono 16px + 8px + texto; el ancho fijo evita saltos al cambiar de estado: quedan 120 − 2 de borde − 24 de padding − 16 − 8 = 70px de texto, y "Descargar", "Añadido", "Ya estaba" y "Reintentar" miden 58–66px en 14px 500 con Segoe UI o Arial; por si una fuente de sistema es más ancha, el texto lleva `white-space: nowrap; overflow: hidden; text-overflow: ellipsis`) + botón de icono 36×36 `i-chev-down` "Más datos" (`aria-expanded`; gira 180° abierto). 120 + 8 + 36 = 164px, el ancho de la columna.
  - **Feed sin `quick_puntual`** (como hasta ahora): icono `i-down`, `aria-label="Descargar <nombre>"`, `title="Descargar"`. Flujo: `POST /api/rss/feeds/{id}/fetch` → `openAddDialog([preview])`; mientras, `i-spinner` 16px + "Descargando…" y desactivado; si falla, toast `error` "No se pudo descargar" con el mensaje del servidor.
  - **Feed con `quick_puntual`**: icono `i-bolt` y descarga directa sin diálogo (14.3.1).
- Clic en la fila fuera de un control (carátula incluida) = "Más datos". Cada fila es un `<li>`; el título va dentro de un `<button class="row-open">` que recibe el foco (Intro o Espacio despliega).

**Grupos de torrents (feeds que no son YTS)**: los torrents de la misma serie o película —misma clave de IMDb; si falta, mismo nombre y año— se pintan en un solo bloque con la estructura y el CSS de 14.5b. Cabecera una vez: carátula del primer elemento que tenga imagen (con `film-trigger` como en las filas sueltas) y línea de título con el nombre (`imdb_title` si lo hay), año y nota, que ocupa todo el ancho de la rejilla; debajo, categoría · géneros · duración. La cabecera no lleva tamaño ni semillas. Debajo, una línea `.rss-line` por torrent: a la izquierda «T5 E06» en negrita si `episodeTag` da algo y, detrás, las etiquetas propias sin temporada/episodio ni año (`title` con el texto completo, recortadas con elipsis); después tamaño, semillas, pares, añadido y los botones Descargar (o descarga rápida, 14.3.1) y «Más datos», que despliega el detalle de ese torrent. El estado abierto/cerrado sigue siendo por `guid` de torrent. La regla que encaja se marca en la línea del torrent, no en la cabecera. Un grupo con un solo torrent se pinta como fila normal. Funciones puras en `rsscard.js`: `groupKey`, `episodeTag`, `seasonEpisode` y `groupItems`; dentro del grupo el orden es temporada y episodio descendentes, con la temporada completa antes que sus episodios.

**Detalle desplegado** (debajo de la fila; fondo `--surface-2`, borde inferior 1px `--border`, padding `12px 12px 16px calc(var(--rss-poster-w) + var(--sp-3) + var(--rss-poster-gap))` = **168px** en ≥1024px y 136px en 640–1023px, así el texto arranca en la vertical del título; puede haber varias filas abiertas): rejilla de dos columnas (1fr | 280px; una columna en `<1024px`):
- Izquierda: título original completo en `--mono` 12px `--text-2`, seleccionable; si hay `imdb_title`, "<imdb_title> (<imdb_year>)" 14px 500; `meta.note` 13px en cursiva; `meta.synopsis` 14px, entera, `max-width: 72ch`.
- Derecha: pares clave–valor 13px (clave en `--text-2`): Tipo, Género, Duración, Completados, Subido por (solo los que haya); y los enlaces de texto con `i-external` 12px: Página, IMDb, TMDB y TVDB (nueva pestaña, `rel="noopener noreferrer"`).

**Estados**: cargando → 6 filas esqueleto de 234px con la rejilla de la ficha (bloque `--track` de 140×210 y `--r-sm` para la carátula; dos barras de título de 14px y 12px de alto, 70 % y 45 % de ancho, separadas 8px; una barra de 12px al 60 % por celda; sin animación con `prefers-reduced-motion`). Feed sin novedades → estado vacío `i-rss` "Sin novedades" "Pulsa «Actualizar ahora» para leer el feed." + botón "Actualizar ahora". Filtro sin resultados → "Nada coincide con el filtro" + botón "Quitar filtros".

#### 14.3.1 Descarga rápida puntual (feed con `quick_puntual: true`)
Todo botón Descargar del feed (filas de 14.3, tarjetas de 14.4 y versiones de 14.5b) baja el torrent directamente: sin diálogo, sin cambiar de página y sin mover el foco. Sin la opción, todo sigue como en 14.3 (diálogo Añadir).

**Flujo**: `POST /api/rss/feeds/{id}/fetch {"guid"}` → Preview; después `POST /api/add {"items":[{"token":preview.token,"priorities":null}],"kind":"puntual","share_sub":null,"move_to":null,"paused":false}` → `results[0]` (AddResult). Las dos peticiones van bajo un único estado «cargando». Cada botón es independiente: se pueden lanzar varias descargas a la vez.

**Estado por botón**: vive en un `Map` del módulo con clave `"<feedId>:<guid>"` (`{phase: "loading"|"added"|"merged"|"error", until}`), no en el DOM, para que sobreviva a los repintados (filtros, orden, «Actualizar ahora», cambio de pestaña y vuelta). Constantes con nombre: `QUICK_DONE_MS = 3000` (añadido y ya estaba) y `QUICK_ERROR_MS = 8000` (error). Al vencer, la entrada se borra y el botón vuelve a reposo. Si el usuario sale de la pantalla RSS a mitad, la petición sigue y el toast sale igual (los toasts son globales); solo se deja de tocar el botón.

| Estado | Aspecto (escritorio: 120×36 con texto; versión YTS: 112×32 con padding 0 8px, 70px de texto; tableta y móvil: solo icono 44×44) | Nombre accesible (`aria-label`; `title` igual salvo indicación) | Interacción |
|---|---|---|---|
| Reposo | Variante de siempre (secundario; primario en la versión recomendada de YTS), icono **`i-bolt`** 16px en lugar de `i-down`, texto "Descargar" | "Descargar ya como puntual: <nombre>" (YTS: "… <nombre> <calidad> <fuente>"); `title="Descarga rápida: se añade como puntual sin abrir el diálogo"` | Puntero encima, pulsado y foco: los de su variante (3.1) |
| Cargando | Misma variante y ancho; `i-spinner` 16px centrado, sin texto (3.1); opacidad 1; `cursor: progress` | "Añadiendo <nombre>…"; `aria-busy="true"` | `aria-disabled="true"` en lugar de `disabled`, para no perder el foco del teclado; los clics se ignoran |
| Añadido | Fondo `--surface`, borde 1px `--up`, `i-check` 16px en `--up` (`stroke-width: 2.5`), texto "Añadido" 14px 500 `--text`; misma forma para la versión recomendada (deja de ser primario esos 3 s). Puntero encima: sin cambio; `cursor: default` | "Añadido como puntual: <nombre>" | `aria-disabled="true"`, clics ignorados; dura `QUICK_DONE_MS` (3 s), luego reposo |
| Ya estaba (`merged`) | Fondo `--surface`, borde 1px `--ctrl-border`, `i-check` 16px en `--text-2`, texto "Ya estaba" `--text` | "Ya estaba en la lista: <nombre>" | Como Añadido, 3 s |
| Error (`status: "error"`, o falla `fetch` o `add`) | Fondo `--surface`, borde 1px `--danger`, `i-alert` 16px en `--danger`, texto "Reintentar" `--text`; puntero encima: fondo `--danger-soft` | "Reintentar descarga de <nombre>" | Pulsable: repite el flujo completo; dura `QUICK_ERROR_MS` (8 s), luego reposo |

El foco, si estaba en el botón, se queda en él en todos los cambios (el botón no se sustituye: se cambian su clase, su contenido y sus atributos; si un repintado lo recrea, se devuelve el foco al nuevo botón con la misma clave).

**Toasts** (10; el título dice qué pasó, el mensaje a qué):

| Caso | Nivel | Título | Mensaje |
|---|---|---|---|
| `status: "added"` | `success` (4 s) | Añadido como puntual | `<name>` (de AddResult; si viene vacío, el de Preview) |
| `status: "merged"` | `info` (4 s) | Ya estaba en la lista | `<name>`: se le añadieron los trackers nuevos. |
| `status: "error"` | `error` (fijo) | No se pudo añadir | `<name>`: `<message>` (literal del servidor) |
| Falla `fetch` (404, 502, red) | `error` (fijo) | No se pudo descargar | el `error` del servidor, o el de 11 si no hay cuerpo JSON |
| Falla `POST /api/add` (HTTP) | `error` (fijo) | No se pudo añadir | el `error` del servidor, o el de 11 |

Sin acción "Ver" en los toasts: abrir el panel no forma parte de la petición y el torrent puede no haber llegado aún por SSE.

**Versiones YTS** (14.5b): cada botón de versión sigue esta misma tabla con el `guid` de su versión; descargar una no cambia las demás. La versión recomendada conserva el primario en reposo y cargando.

**Al cambiar la opción** en Ajustes del feed (14.2.1), el repintado tras Guardar cambia a la vez la insignia de la barra y el icono y el comportamiento de todos los botones del feed.

### 14.4 Tableta y móvil
Carátula única: **140×210** en ≥1024px, **112×168** en 640–1023px y **96×144** en `<640px`, con imagen o sin ella. Fallo de imagen: `i-film` 32×32.

- **640–1023px**: rejilla `var(--rss-poster-w) var(--rss-cols)` con `--rss-cols: minmax(80px, 1fr) 56px 56px 48px 80px 44px` = `[carátula 112] [título 1fr] [Calidad 56] [Tamaño 56] [Semillas 48] [Añadido 80] [acciones 44]`; Pares y Nota se ocultan (siguen en el detalle) y la categoría va en la línea de datos. Ficha: padding 12px; alto mínimo 192px (168 de carátula + 24 de relleno). Nombre en una línea recortada con elipsis, sin envolver año ni nota; línea de datos en 1 línea con elipsis. Acciones: solo "Descargar" como **botón de icono 44×44** (`i-down`, o `i-bolt` con descarga rápida; tableta suele ser táctil y 36px no llega al mínimo de acierto); el botón "Más datos" **se oculta**: la fila entera y el `row-open` (con Intro o Espacio) ya despliegan, igual que en móvil, y así el título gana 44px frente a la columna de acciones de 88px anterior. Cuentas: rejilla fija 508px; en 640px con barra de desplazamiento quedan 589px → título de 81px; en 768px táctil (sin barra) → 228px; en 1023px → 483px. La cabecera muestra solo las columnas visibles. Detalle: una columna, padding izquierdo 136px.
- **<640px**: sin cabecera; para ordenar, un `<select>` "Ordenar por" en la barra de filtros. Cada fila es una **tarjeta** (padding 12px; alto mínimo 168px): cabecera `display: flex; align-items: flex-start; gap: 12px` con carátula 96×144 | contenido (`flex: 1; min-width: 0; min-height: 144px`) | **columna de acciones** de 44px: el botón «Ficha» 44×44 si lo hay (14.7.1). Contenido: nombre 21px/28px 500 en su propia línea (`flex-basis: 100%`), recortado con elipsis; año, nota e insignia de regla 13px/18px en la línea siguiente, sin envolver; línea de datos 13px/18px `--text-2` (categoría · géneros · duración · idioma) y hueco de sinopsis que ocupa el resto. Debajo, a todo el ancho de la tarjeta, una línea de 44px por torrent (etiquetas, calidad, tamaño, `↑` semillas, fecha, Descargar y «Más datos»). Cuenta en 360px: 360 − 24 de márgenes − 24 de padding − 96 − 12 − 12 − 44 = **148px** de texto; el nombre se recorta con elipsis y año y nota quedan visibles. Tocar la tarjeta fuera de los controles despliega el detalle (una columna, padding 12px).
- **Grupos de torrents**: en ≥640px siguen la estructura del bloque de 14.5b con las columnas de 14.3. En 640–1023px la línea del grupo reserva 96px para acciones (Descargar 44×44 + 8px + «Más» 44×44), restados del título y las etiquetas, y el clic en la línea fuera de un control abre el detalle de ese `data-guid`. Cuentas de la línea: 425px de contenido en 640px − 336px de columnas fijas (56 + 56 + 48 + 80 + 96) − 60px de cinco huecos de 12px → título de 29px; en 768px táctil (sin barra) → 176px; en 1023px → 431px. En `<640px`, tarjeta con la cabecera del grupo (carátula 96×144, nombre, año, nota y categoría · géneros · duración) y, debajo, una fila de 44px por torrent: «T5 E06» en negrita, la insignia de regla si la hay, etiquetas propias, tamaño y `↑` semillas, con los botones Descargar (44×44, o `i-bolt` con descarga rápida) y «Más datos» (44×44); el detalle de cada torrent se abre bajo su fila.
- Esqueleto en `<1024px`: filas de `calc(var(--rss-poster-h) + 2 * var(--sp-3))` (234px en escritorio, 192px en tableta y 168px en `<640px`) con el bloque de la carátula; en `<640px`, rejilla `var(--rss-poster-w) minmax(0, 1fr)` sin celdas de cifras.

### 14.5 `splitTitle(title)` (función pura en `rsscard.js`)
Devuelve `{name, year, tags}`:
- Si el título tiene la forma `Nombre (A/B/C…)`, con un paréntesis que contiene `/` (lo que vaya detrás, como `[Txv2]`, es una etiqueta más): `name` = lo que va antes del paréntesis; dentro, un trozo de 4 cifras entre 1900 y 2099 es `year`; el resto son `tags`, en su orden.
- Si tiene la forma `Nombre (2024) [720p] [BluRay] [YTS.GG-YTS.BZ]`: `name`, `year` y una etiqueta por corchete, quitando las de grupo de publicación que empiecen por `YTS`.
- Si no encaja: `name` = el título entero, sin año ni etiquetas.
- `name` sin espacios sobrantes. Nunca lanza.
- Ejemplos: «Ciclos (2026/S05E06/MHD/1080P/X265/10BIT/ESP/EAC3 5.1/ING/EAC3+ATMOS 5.1/SUB)» → `{name: "Ciclos", year: 2026, tags: ["S05E06","MHD","1080P","X265","10BIT","ESP","EAC3 5.1","ING","EAC3+ATMOS 5.1","SUB"]}`; «El partido (2020/WEB-DL/1080p/ESP/ING/EAC3 2.0/SUB) [Txv2]» → `{name: "El partido", year: 2020, tags: ["WEB-DL","1080p","ESP","ING","EAC3 2.0","SUB","Txv2"]}`; «Casanova '70 (1965) [720p] [BluRay] [YTS.GG-YTS.BZ]» → `{name: "Casanova '70", year: 1965, tags: ["720p","BluRay"]}`.

### 14.5b Feeds agrupados (YTS: elementos con `versions`)
Una película = **una ficha** con la carátula a la izquierda y, a su derecha, la cabecera arriba (título y línea de datos), el hueco de sinopsis en medio y una línea por versión al pie; el detalle, si está abierto, va al final. Las columnas de datos son las mismas de 14.3, así cada dato de versión cae bajo su cabecera.

**Estructura de la ficha (≥640px)**:
```
li.rss-row.rss-entry        display: grid; grid-template-columns: var(--rss-poster-w) minmax(0, 1fr);
│                           column-gap: var(--rss-poster-gap); padding: 12px; align-items: start
├─ div.rss-entry-mobile     (solo <640px; display: none aquí, no cuenta como celda)
├─ span.rss-poster          columna 1; grid-row: 1 / -1; align-self: start; var(--rss-poster-w) × var(--rss-poster-h)
├─ div.rss-entry-main       columna 2; grid-template-rows: auto minmax(0, 1fr) auto; min-height: var(--rss-poster-h)
│  ├─ div.rss-entry-head    título + acciones; línea de datos debajo
│  ├─ div.rss-synopsis-slot hueco de sinopsis (p absoluto dentro)
│  └─ div.rss-lines         una div.rss-line por versión
└─ div.rss-detail           (si está abierto) grid-column: 1 / -1
```
Cuadre con la cabecera: las dos usan 12px de padding, la columna de carátula y el mismo hueco (`--rss-poster-gap`), así la segunda columna arranca en `12 + 140 + 16 = 168px` en ≥1024px y en `12 + 112 + 12 = 136px` en 640–1023px. Por la derecha, las dos acaban a 12px del borde. Las columnas de en medio coinciden porque la rejilla de las líneas (`--rss-line-cols`) y su separación son las mismas.

Alto de la ficha: el mayor entre `calc(var(--rss-poster-h) + 2 * var(--sp-3))` y la suma de sus líneas (cabecera + sinopsis + una línea por versión + detalle). La sinopsis (`p.rss-synopsis`) ocupa el hueco entre la cabecera y las líneas: 14px/20px, `max-width: 75ch`, con `--rss-syn-lines` que fija `rss.js` con un `ResizeObserver` (líneas enteras; 0 = oculta). Las líneas de versión van en `.rss-lines` al pie; la última acaba a ras del pie de la carátula cuando caben y, si no, la ficha crece hacia abajo.

Puntero encima de una línea: fondo `--surface-2` solo en `rss-entry-main` (de la carátula a la derecha); la columna de la carátula queda en `--surface`.

| columna | línea de película | línea de versión |
|---|---|---|
| carátula | 140×210 en escritorio y 112×168 en tableta (96×144 en móvil), fuera de las líneas: ocupa la columna izquierda de la ficha, alineada arriba con 12px de relleno | — |
| título | nombre 21px/28px 500 + año 20px/26px; debajo 13px/18px `--text-2` "Acción, Drama · 1 h 25 min · Inglés" | `--mono` 12px `--text-2`: fuente · códec · "10 bit" · audio · insignia "REPACK" |
| Calidad | — | insignia de calidad |
| Tamaño | — | tamaño de la versión |
| Semillas / Pares | — | cifras de la versión |
| Nota | ★ 7,4 | — |
| Añadido | fecha de alta del elemento (si falta, `published`) | fecha de publicación de la versión |
| acciones | "Más datos" | "Descargar" |

- La cabecera YTS mantiene la celda **Género**, pero se oculta: la categoría/género va en la línea de datos de la ficha.
- **Cabecera de la ficha** (título y línea de datos; con la carátula a 12px del borde superior, el nombre queda en la parte alta de la carátula; nombre en una línea recortada con elipsis como 14.3, sin envolver año ni nota): el nombre sale de `title` ("Nombre (año)" → nombre y año separados; sin etiquetas). Segunda línea: género, duración `X h YY min`, idioma con `Intl.DisplayNames(["es"], {type: "language"})`; solo lo que haya. Nota y Añadido como 14.3 (la fecha de alta del elemento; las versiones conservan su `published`). Acciones: solo el botón "Más datos".
- **Líneas de versión** (alto mínimo 32px cada una en ≥1024px y 44px en 640–1023px, separador superior 1px punteado `--border`; puntero encima: `--surface-2`). Calidad: insignia 12px 600, 56px de ancho, centrada, borde 1px y texto del mismo color: 2160p `--accent`, 1080p `--up`, 720p y resto `--text-2`. "REPACK": insignia `--warning-soft`/`--warning`. Las insignias de la celda Calidad se envuelven si no caben (`flex-wrap: wrap; row-gap: 4px`) en lugar de invadir Tamaño. Semillas en `--up` (0 en `--text-2`). Acciones: botón pequeño de **112×32** fijo (padding 0 8px) "Descargar", secundario; icono `i-down` y `aria-label="Descargar <nombre> <calidad> <fuente>"`, o `i-bolt` con descarga rápida (14.3.1); usa el `guid` de la versión con el flujo de 14.3 o de 14.3.1. En 640–1023px, botón de icono 44×44. Versión con `matched_rule`: insignia "Regla" junto a la calidad.
- **Versión recomendada**: la de más semillas entre las de mayor calidad que no pase de 1080p (si no hay ninguna ≤ 1080p, la de más semillas). Su botón va en primario en lugar de secundario. Solo una por película.
- El bloque entero (película + versiones) es un `<li>`; el borde inferior 1px `--border` va al final del bloque.
- **Detalle** ("Más datos", clic en la línea de película o clic en la carátula): se abre al final de la ficha, bajo las líneas, con el estilo de 14.3: sinopsis; Género, Duración, Idioma, Clasificación (`mpa_rating`); enlaces Página, IMDb y **Tráiler** (`trailer`).
- **Orden**: Tamaño y Semillas usan el máximo de sus versiones; Añadido (`added`; si falta, `published`), el de la película. **Filtros**: el grupo Categoría pasa a ser **Género** (un chip por género presente en `meta.genres`, ordenados por número; los 8 con más y un chip "Más…" que despliega el resto); el grupo **Idioma** usa `meta.language` con los tokens de 14.2 (O dentro del grupo, Y con los demás) y los ocultos se quitan antes de contar y pintar. Calidad filtra versiones: una película se ve si alguna versión encaja y solo se pintan las versiones que encajan. El texto busca en el título.
- Contador: "23 de 200 películas · 61 versiones".
- **1024–1279px**: misma estructura con el `--rss-cols` de ese rango (Pares y Nota ocultos).
- **Tableta (640–1023px)**: misma estructura con carátula 112×168 y las columnas de 14.4 (la columna Género queda oculta; Pares y Nota ocultos; sin botón "Más datos": la celda de acciones de la línea de película queda vacía y la línea entera despliega). Alto mínimo de la ficha: 192px.
- **Móvil (<640px)**: tarjeta de película (padding 12px, gap 12px: carátula 96×144 | nombre en su propia línea con elipsis y, debajo, año y nota 13px/18px; línea de datos 13px/18px `--text-2` (géneros · duración · idioma) y hueco de sinopsis | botón «Ficha» 44×44 arriba si lo hay) y debajo, a todo el ancho de la tarjeta, las versiones como filas de 44px: insignia de calidad · fuente · tamaño · `↑` semillas | botón de icono 44×44 (`i-down`, o `i-bolt` con descarga rápida).

### 14.6 Reglas
- Botón primario `i-plus` "Nueva regla" arriba a la derecha.
- Lista de reglas: fila de 60px: nombre 14px 500; debajo 12px `--text-2` "Todos los feeds · incluye /x265/ · Compartir → series"; interruptor de activa; botón de icono "Editar" (abre el editor) y `i-trash`.
- **Editor de regla** (`<dialog>`, ancho 560px; pantalla completa en móvil). Campos en orden: Nombre; Feed (`<select>`: "Todos los feeds" + cada feed); Incluye (expresión regular, `--mono`, obligatorio); Excluye (`--mono`, opcional); Tipo (segmentado Compartir | Puntual) con Subcarpeta (chips, igual que 9 bloque 3) o Mover al terminar a (igual que 9, con el mismo explorador); interruptor Activa. Debajo, **Vista previa**: "Coincidirían 3 de 40 elementos leídos" y la lista de títulos que coinciden (máximo 10), calculada en el navegador con `new RegExp(include, "i")` y `exclude` sobre los elementos de los feeds afectados; nota 12px `--text-2` "Aproximada: el servidor usa expresiones regulares de Python." Expresión inválida en JS: error bajo el campo "Expresión no válida: <mensaje>" (no impide guardar; el servidor decide). Pie: Cancelar / Guardar (primario).

### 14.7 Ficha de película

Ficha con los datos de IMDb (`GET /api/film/{imdb}`, forma en docs/modulos/film.md) que sale al detenerse sobre el nombre o la carátula de una película. Con ratón es una **ficha flotante** que se puede recorrer; en táctil o en `<640px`, un botón «Ficha» la abre como **hoja inferior**. Un único elemento de ficha en la página (`#film-card` para la flotante, `dialog#film-sheet` para la hoja); abrir otra sustituye el contenido.

Tokens nuevos (en 1.3): `--film-w`, `--film-max-h`, `--film-poster-w`, `--film-poster-w-sm`, `--film-tint-opacity`. Icono nuevo (en 2): `i-card`. Capa: `--z-menu`.

#### 14.7.1 Disparador
- Lleva ficha toda novedad con `meta.imdb` que case con `^tt\d{7,9}$`: la línea de película YTS (14.5b) y las filas de 14.3. Sin código válido no hay disparador, ni subrayado, ni botón.
- Marcado: el `span.rss-name` de dentro del `button.row-open` y el `span.rss-poster` de la fila llevan `class="film-trigger" data-imdb="tt0111161"`. La carátula es un `span` fuera de `row-open`, no enfocable: el foco de teclado sigue recibiendo `row-open`, y el ratón reacciona sobre el nombre y sobre la carátula. No se anida ningún otro control dentro de `row-open` (HTML no lo permite). Clic en la carátula = clic en la fila (despliega el detalle); en táctil se comporta como el título, sin abrir la ficha flotante. Con el nombre en una línea (14.3), el ancla es el rectángulo del nombre; la ficha flotante sale a la derecha del nombre. Con la carátula como ancla, la ficha se coloca a su derecha o izquierda según el hueco.
- Señal (solo en modo ratón, ver 14.7.3): `text-decoration: underline dotted 1px; text-decoration-color: var(--ctrl-border); text-underline-offset: 3px;`. Con el puntero encima, o mientras su ficha está abierta (clase `.is-open`): `color: var(--accent); text-decoration-style: solid; text-decoration-color: var(--accent);`. Esa clase `.is-open` sustituye a la flecha: la ficha no lleva flecha, el nombre resaltado basta para unirla a su fila.
- El `button.row-open` que contiene un disparador pierde su atributo `title` (el globo nativo taparía la ficha; el título completo del torrent sigue en el detalle desplegado) y gana `aria-describedby="film-hint"`. El `span.rss-name` con `film-trigger` tampoco lleva `title`: el nombre completo ya lo muestra la ficha. `#film-hint` es un único `<span class="sr-only">` en la página: "Tiene ficha de película: se abre al detenerse en el título. Tab entra en ella y Escape la cierra." Su `aria-expanded` sigue siendo el del detalle de 14.3; la ficha no lo usa.
- **Botón «Ficha»** (solo en modo táctil): botón de icono 44×44 `i-card` 20px `--text-2`, `aria-label="Ficha de <nombre>"`, `title="Ficha"`, `aria-haspopup="dialog"`, `aria-expanded` (true con la hoja abierta). Va **fuera** de `row-open`, como hermano a su derecha: la celda de título pasa a ser `display: flex; align-items: center; gap: 4px` con `[row-open 1fr][botón 44px]`. En móvil (14.4, tarjeta sin YTS) los dos botones van apilados en la columna de acciones: `carátula | contenido | [Descargar 44 / Ficha 44]`, Descargar arriba, 4px entre ellos (en el DOM, Descargar antes que «Ficha»: el orden de tabulación sigue al visual); en la tarjeta de película YTS de móvil, `carátula | contenido | Ficha 44`, arriba. Tocar el botón no despliega el detalle (es un control); tocar el resto de la fila sigue haciendo lo de 14.3 y 14.5b.

La sinopsis de una ficha no es un control enfocable: es un atajo de ratón (`cursor: pointer`) que despliega el detalle, igual que el título; el teclado sigue entrando por `button.row-open`.

#### 14.7.2 Datos y formatos
Ficha (`film`) y respaldo (`meta` de la fila, ya en la página). Cada dato sale de la ficha y, si es `null`/`[]` o la ficha no llegó, del respaldo; si tampoco hay, el elemento no se pinta (nunca `—` ni etiquetas vacías).

| Elemento | Ficha | Respaldo | Formato |
|---|---|---|---|
| Póster | `poster` | `meta.image` | imagen 2:3 |
| Título | `title` | `meta.imdb_title`, si no `splitTitle(title).name` | texto |
| Título original | `original_title` (ya es `null` si coincide) | — | texto |
| Año | `year` | `meta.year`, `meta.imdb_year`, `splitTitle(title).year` | `1994` |
| Calificación por edades | `certificate` | `meta.mpa_rating` | insignia, texto tal cual: `13`, `PG-13` |
| Duración | `runtime_min` | `meta.runtime` | `runtimeText` de rsscard: `2 h 22 min`, `2 h 05 min`, `45 min` |
| Países | `countries` (máx. 3) | — | `Estados Unidos, Reino Unido`; más de 3 → los 3 primeros + ` +2`, con `title` que los lista todos |
| Idioma | — | `meta.language` | `languageText` de rsscard; solo en respaldo, tras la duración |
| Géneros | `genres` (máx. 4) | `meta.genres`, si no `meta.genre` partido por `,` | chips |
| Nota | `rating` | `meta.rating` | `★ 9,3` con 1 decimal siempre (`8,0`), `Intl.NumberFormat("es-ES", {minimumFractionDigits: 1, maximumFractionDigits: 1})` |
| Votos | `votes` | — | `formatVotes(n)` (abajo) |
| Metascore | `metascore` | — | insignia con color por tramo |
| Dirección | `directors` | — | nombres unidos por `, ` |
| Guion | `writers` | — | nombres unidos por `, ` |
| Sinopsis | `plot` | `meta.synopsis` | texto |
| Reparto | `cast` (máx. 8) | — | rejilla |
| Enlace IMDb | `url` | `imdbUrl(meta.imdb)` | `i-external` |
| Enlace Tráiler | — | `safeUrl(meta.trailer)` | `i-external` |

Funciones puras (en `js/format.js`, con pruebas):
- `formatVotes(n)`: `null`/`0` → `""`; `1` → `1 voto`; `2–9.999` → número con punto de millar siempre (`useGrouping: "always"`; `es-ES` por defecto no agrupa 4 cifras): `812 votos`, `5.287 votos`; `10.000–999.499` → `Math.round(n/1000)` + ` mil votos`: `45 mil votos`, `312 mil votos`; desde `999.500` → millones con 1 decimal y coma, sin `,0`: `1 M votos`, `3,2 M votos`, `12,4 M votos`. Espacio fino no separable entre cifra y `mil`/`M` (1.4). El `title` del elemento lleva la cifra exacta: `3.250.750 votos`.
- `metascoreTone(score)`: `≥61` → `"hi"`, `40–60` → `"mid"`, `≤39` → `"lo"`, `null` → `null`.
- `initials(name)`: primera letra de la primera y de la última palabra, en mayúsculas (`Morgan Freeman` → `MF`, `Zendaya` → `Z`); nombre vacío → `?`.
- `placeFilmCard(anchor, size, viewport)` (en el módulo de la ficha, pura): ver 14.7.4.

#### 14.7.3 Modos: ratón o táctil
- **Modo ratón**: `matchMedia("(hover: hover) and (pointer: fine) and (min-width: 640px)")`. Subrayado punteado, ficha flotante, sin botón «Ficha».
- **Modo táctil**: cualquier otro caso. Sin subrayado (`text-decoration: none`), sin ficha flotante, botón «Ficha» visible, hoja o diálogo.
- Se escucha el `change` de esa consulta: al cambiar de modo se cierra lo que esté abierto.
- CSS: `.film-btn { display: none; }` y `@media (hover: none), (pointer: coarse), (max-width: 639px) { .film-btn { display: inline-flex; } .film-trigger { text-decoration: none; } }`.

#### 14.7.4 Ficha flotante (modo ratón, ≥640px)

**Tiempos** (constantes con nombre en el módulo de la ficha):

| Constante | Valor | Uso |
|---|---|---|
| `OPEN_DELAY_MS` | 800 | puntero quieto o foco sobre el disparador hasta abrir |
| `CLOSE_DELAY_MS` | 250 | margen al salir del disparador o de la ficha antes de cerrar |
| `SWITCH_DELAY_MS` | 200 | con una ficha abierta (modo caliente), pasar a otro título; evita que cruzar en diagonal el nombre de otra fila de camino a la ficha la cambie |
| `WARM_MS` | 500 | tras cerrar por salida del puntero, el modo caliente dura este tiempo |
| `FETCH_TIMEOUT_MS` | 10000 | `AbortController` de la petición; vencido = «IMDb no responde» |

**Ratón**
- `pointerenter` en `.film-trigger`: lanza ya la petición (precarga; se guarda la promesa en un `Map` por código) y arranca `OPEN_DELAY_MS` (o `SWITCH_DELAY_MS` en modo caliente). `pointerleave` antes de cumplirse lo cancela.
- `pointerleave` del disparador o de la ficha: arranca `CLOSE_DELAY_MS`; `pointerenter` en la ficha o en el mismo disparador lo cancela. La separación de 12px entre nombre y ficha se cruza holgadamente en 250 ms.
- Modo caliente: ficha abierta, o cerrada por salida del puntero hace menos de `WARM_MS`. Al cambiar de ficha en caliente, el contenido y la posición se sustituyen sin animación de entrada.
- `pointerdown` en el disparador (el clic que despliega el detalle): cierra la ficha y cancela temporizadores; no vuelve a abrirse hasta que el puntero salga y vuelva a entrar.
- Cierre inmediato: Escape; `pointerdown` fuera de la ficha y del disparador; `scroll` de la página o de cualquier contenedor (escucha en `document` con `capture: true`, ignorando el desplazamiento dentro de la propia ficha); `resize`; `blur` de la ventana; cambio de ruta o de pestaña de feed; apertura de cualquier `<dialog>`.
- La ficha se puede recorrer con el ratón, seleccionar texto y pulsar sus enlaces y «Ver más».

**Teclado**
- `focus` en un `row-open` con disparador, si `matches(":focus-visible")`: arranca `OPEN_DELAY_MS` y abre anclada al `span.film-trigger`. Tab rápido por la lista no abre nada.
- Con la ficha abierta por teclado: **Tab** desde el `row-open` lleva el foco al primer enfocable de la ficha («Ver más» o el enlace IMDb); **Mayús+Tab** desde el primero vuelve al `row-open`; **Tab** desde el último cierra la ficha y lleva el foco al siguiente enfocable tras el `row-open` en el documento. La ficha va al final de `<body>`, así que este recorrido se hace a mano (`keydown` de Tab).
- **Escape** con el foco en el `row-open` o dentro de la ficha: cierra, devuelve el foco al `row-open` y detiene la propagación (no vacía la selección ni cierra otras cosas, 18).
- El foco que sale de ficha y disparador a otro sitio cierra tras `CLOSE_DELAY_MS`. Una ficha abierta por teclado no se cierra por mover el ratón fuera mientras conserve el foco.

**Posición** (`placeFilmCard`, función pura; `position: fixed`; se mide la ficha con `visibility: hidden` antes de colocarla):
- Ancla = rectángulo del `span.film-trigger`. Margen al borde de la ventana `M = 16px`. Separación lateral 12px, vertical 8px. Ancho `w = min(var(--film-w), 100vw - 32px)`; alto `h` = medido, con tope `min(var(--film-max-h), 100vh - 32px)`.
1. **Derecha**, si `anchor.right + 12 + w ≤ innerWidth - M`: `left = anchor.right + 12`.
2. Si no, **izquierda**, si `anchor.left - 12 - w ≥ M`: `left = anchor.left - 12 - w`.
3. En 1 y 2: `top = clamp(anchor.top - 24, M, innerHeight - M - h)` (el borde superior de la ficha queda 24px por encima del nombre, el póster a la altura del título).
4. Si no cabe a ningún lado, **debajo**: `left = clamp(anchor.left, M, innerWidth - M - w)`, `top = anchor.bottom + 8`, `max-height = innerHeight - M - top`; si ese hueco es menor de 320px y encima hay más sitio, **encima**: `top = max(M, anchor.top - 8 - h)`, `max-height = anchor.top - 8 - M`.
- Devuelve `{left, top, side: "right"|"left"|"below"|"above", maxHeight}`; `data-side` en la ficha decide el sentido del desplazamiento de entrada.

**Entrada y salida**: entrada `opacity 0 → 1` y `transform: translateX(-4px) → none` (lado izquierdo: `4px`; debajo: `translateY(-4px)`; encima: `translateY(4px)`) en `var(--t-fast) var(--ease)`. Salida sin animación (se quita al momento). Con `prefers-reduced-motion`, sin entrada (los tokens ya valen 0).

**Caja**: `width: min(var(--film-w), 100vw - 32px)`, `max-height: min(var(--film-max-h), 100vh - 32px)`, fondo `--surface`, `--r-lg`, `--shadow-3`, sin borde, `overflow: clip`, `display: flex; flex-direction: column`. Dentro: zona desplazable (`flex: 1; overflow-y: auto; overscroll-behavior: contain; scrollbar-width: thin`) y pie fijo.

```
 nombre de la fila ┄┄┄ (resaltado .is-open)  ← 12px →  ┌─────────────────────────────────────────── 640px ──┐
                                                         │░░░ tinte del póster (12 %, difuminado 40px) ░░░░░░│ ↑ 24
                                                         │ ┌──────────┐  Cadena perpetua             20/28 600│
                                                         │ │          │  The Shawshank Redemption · 1994  13 │
                                                         │ │          │  [13] · 2 h 22 min · Estados Unidos  │
                                                         │ │  póster  │  (Drama) (Crimen)        chips 24px  │
                                                         │ │ 200×300  │  ★ 9,3 /10 · 3,2 M votos  [82] Metascore
                                                         │ │          │                                      │
                                                         │ │          │  Dirección  Frank Darabont           │
                                                         │ │          │  Guion      Stephen King,            │
                                                         │ └──────────┘             Frank Darabont           │
                                                         │                                            ↕ 24   │
                                                         │ Andy Dufresne es encarcelado por el asesinato de  │
                                                         │ su esposa y el amante de esta. Durante sus años   │
                                                         │ en la prisión de Shawshank traba amistad con Red, │
                                                         │ un recluso que consigue de todo para quien pa…    │
                                                         │ Ver más                                    ↕ 24   │
                                                         │ Reparto                                           │
                                                         │ (TR) Tim Robbins    (MF) Morgan Freeman  (BG) Bob │
                                                         │      Andy Dufresne       Ellis Boyd 'R…      Warden│
                                                         │ (WS) William Sadler (CB) Clancy Brown    (GG) Gil │
                                                         │      Heywood             Capitán Hadley      Tommy│
                                                         │ (JW) James Whitmore (MR) Mark Rolston             │
                                                         │      Brooks Hatlen       Bogs Diamond      ↓ 24   │
                                                         ├───────────────────────────────────────────────────┤
                                                         │ IMDb ↗   Tráiler ↗                (i) Sin ficha…  │ 52
                                                         └───────────────────────────────────────────────────┘
```

**Medidas del contenido (escritorio y diálogo táctil ≥640px)**
- Zona desplazable: padding 24px.
- **Encabezado** (`.film-head`, `position: relative; isolation: isolate`): rejilla `var(--film-poster-w) 1fr` (200px | resto), separación 24px, `align-items: start`.
- **Tinte** (solo si hay póster): `<img class="film-tint" src="<póster mostrado>" alt="" aria-hidden="true">` absoluto, `inset: -24px -24px auto -24px; height: calc(100% + 48px); width: calc(100% + 48px)` (cubre el encabezado de borde a borde de la ficha), `object-fit: cover; object-position: center 25%; filter: blur(40px) saturate(1.2); transform: scale(1.2); opacity: var(--film-tint-opacity); z-index: -1; pointer-events: none;` y `mask-image: linear-gradient(to bottom, #000 55%, transparent 100%)`. El 12 % está calculado para que, aun con un póster negro (claro) o blanco (oscuro), todo texto del encabezado siga en AA (20.1). Sin póster, sin tinte.
- **Póster**: 200×300, `object-fit: cover`, `--r-md`, fondo `--surface-2`, `box-shadow: var(--shadow-1)`, `<img referrerpolicy="no-referrer" decoding="async" alt="Póster de <título>">`. Sin póster: el mismo bloque `--surface-2` con `i-film` 40×40 `--text-2` centrado (`aria-hidden`).
- **Columna de datos**, de arriba abajo:
  - Título `h2#film-card-title`: 20px/28px 600, -0.01em, `--text`, máximo 2 líneas (`-webkit-line-clamp: 2`), `title` con el título entero.
  - 2px. Título original + año: 13px/18px `--text-2`, separados por ` · `; sin original, solo el año.
  - 8px. Línea de datos 13px/18px `--text-2`, partes separadas por ` · `: insignia de edad (alto 20px, padding 0 6px, `--r-sm`, borde 1px `--ctrl-border`, 12px 600 `--text-2`, precedida de `<span class="sr-only">Calificación por edades: </span>`), duración, países (o idioma en respaldo).
  - 12px. Géneros: chips no pulsables de 24px de alto, padding 0 10px, `--r-pill`, fondo `--surface-2`, 12px/16px 500 `--text`, separación 6px, se envuelven.
  - 12px. Fila de nota (alto 28px, `align-items: center`, separación 8px): `i-star` 16px relleno (`fill: currentColor`) en `--warning` + nota 16px/24px 600 `--text` `.num` + `/10` 13px `--text-2` + ` · 3,2 M votos` 13px `--text-2`; después, a 16px, la insignia Metascore y la palabra «Metascore» 12px `--text-2`. Sin nota no hay estrella; sin Metascore, ni insignia ni palabra.
  - **Insignia Metascore**: `min-width: 28px; height: 24px; padding: 0 6px; border-radius: var(--r-sm);` 13px/24px 700 `.num` centrado, texto `--on-accent`, fondo por tramo: `hi` → `--up`, `mid` → `--warning`, `lo` → `--danger`. `title="Metascore 82 de 100"`. El número y la palabra son la señal; el color solo refuerza.
  - 16px. Créditos `<dl>`: rejilla `72px 1fr`, separación de filas 4px y de columnas 8px; `dt` 12px/18px 500 `--text-2` 0.02em («Dirección», «Guion»); `dd` 13px/18px `--text`, máximo 2 líneas con `title` completo. Fila sin datos: no se pinta; las dos sin datos: no hay `<dl>`.
- 24px. **Sinopsis** (`p#film-plot`): 14px/20px `--text`, `max-width: 72ch`, máximo 4 líneas (`-webkit-line-clamp: 4`). Si al pintarla `scrollHeight > clientHeight`, debajo (4px) va el botón de texto **«Ver más»**: 13px/18px 500 `--accent`, sin fondo, alto 32px + `.hit` (44px de acierto), `aria-expanded="false"`, `aria-controls="film-plot"`; pulsado quita el límite, pasa a «Ver menos» y `aria-expanded="true"`; con puntero encima o foco, subrayado (3.4). Cada ficha nueva empieza recogida.
- 24px. **Reparto**: etiqueta «Reparto» 12px/16px 500 `--text-2` 0.02em (es un `h3`), 8px; rejilla `repeat(3, minmax(0, 1fr))`, separación 12px en filas y columnas. Celda: `display: grid; grid-template-columns: 40px 1fr; column-gap: 8px; align-items: center`, `title="Tim Robbins como Andy Dufresne"` (sin personaje: solo el nombre).
  - Foto 40×40, `border-radius: 50%`, `object-fit: cover; object-position: center 20%`, fondo `--surface-2`, `<img loading="lazy" referrerpolicy="no-referrer" decoding="async" alt="">` (el nombre va al lado). Sin foto o si falla: círculo `--surface-2` con `initials(name)` 13px/40px 600 `--text-2` centrado (`aria-hidden="true"`).
  - Nombre 13px/18px 500 `--text`; personaje 12px/16px `--text-2`; los dos en una línea con elipsis.
  - Sin reparto: no hay bloque.
- **Pie** (`.film-foot`): alto 52px, padding 0 16px, borde superior 1px `--border`, fondo `--surface`, `display: flex; align-items: center; gap: 8px`. Enlaces de texto (3.4) «IMDb» y «Tráiler» con `i-external` 16px detrás, 14px/20px 500, `display: inline-flex; align-items: center; gap: 4px; height: 44px; padding: 0 8px`, `target="_blank" rel="noopener noreferrer"`. A la derecha (`margin-left: auto`), la línea de estado si la hay (14.7.6): `i-info` 16px + texto 12px/16px `--text-2`; con 502 o tiempo vencido, detrás un botón de texto «Reintentar» 12px 500 `--accent` (alto 32px + `.hit`) que repite la petición y vuelve al estado de carga. Sin enlaces ni estado: no hay pie.
- **Imágenes al llegar**: póster y fotos empiezan con `opacity: 0` y al `load` pasan a 1 en `var(--t-med) var(--ease)`; con movimiento reducido, sin fundido. Póster progresivo: si hay `meta.image`, se muestra al momento; al llegar la ficha se precarga `film.poster` (`new Image()` + `decode()`) y, cargada, se superpone con el fundido; si falla, se queda `meta.image`. El tinte usa la misma imagen que esté a la vista.

#### 14.7.5 Hoja inferior y diálogo (modo táctil)
`<dialog id="film-sheet" aria-labelledby="film-sheet-title">` abierto con `showModal()` (atrapa el foco). Mismo contenido que la flotante, con estas diferencias:
- **Barra superior** pegajosa (`position: sticky; top: 0`), alto mínimo 56px, padding 6px 6px 6px 16px, fondo `--surface`, `z-index: 1`: `h2#film-sheet-title` con el título 16px/24px 600, máximo 2 líneas, y a la derecha botón de icono 44×44 `i-x` «Cerrar». Borde inferior 1px `--border` solo cuando el cuerpo está desplazado (clase `.scrolled` al pasar de 0 px). El título grande del encabezado se oculta en este modo (`#film-sheet .film-title { display: none; }`): el de la barra lo sustituye.
- **Pie** pegajoso (`position: sticky; bottom: 0`), borde superior 1px `--border`, fondo `--surface`, padding `8px 16px calc(8px + env(safe-area-inset-bottom))`: «IMDb» y «Tráiler» como **botones secundarios** de 44px (3.1) con `i-external` 20px, `flex: 1` cada uno, separación 8px. La línea de estado va encima de los botones, 12px `--text-2`, alineada a la izquierda, 8px por encima.
- Velo: `::backdrop { background: var(--scrim); }`. Tocar el velo, «Cerrar» o Escape (evento `cancel`) cierran. Mientras está abierta: `body { overflow: hidden; }`. Al abrir, foco en «Cerrar»; al cerrar, vuelve al botón «Ficha» que la abrió. El desplazamiento de la página no la cierra.

**`<640px` — hoja inferior**: `position: fixed; inset: auto 0 0 0; margin: 0; width: 100%; max-width: 100%; max-height: calc(100dvh - 32px); border-radius: var(--r-lg) var(--r-lg) 0 0; padding: 0; overflow-y: auto; overscroll-behavior: contain;` fondo `--surface`, `--shadow-3`. Entrada `transform: translateY(100%) → none` en `var(--t-med) var(--ease)`; con movimiento reducido, sin desplazamiento. Sin asa de arrastre (no se arrastra; cerrar es el botón, el velo o atrás).
- Cuerpo: padding 16px. Encabezado: rejilla `var(--film-poster-w-sm) 1fr` (120px | resto), separación 16px; póster 120×180. Columna: título original + año, línea de datos (se envuelve), fila de nota (la insignia Metascore pasa a la línea siguiente si no cabe: `flex-wrap: wrap; row-gap: 4px`).
- Debajo del encabezado, a todo el ancho y en este orden, separados 16px: géneros, créditos (`<dl>` `72px 1fr`), sinopsis (máximo **6 líneas** + «Ver más»), reparto en **2 columnas** (`repeat(2, minmax(0, 1fr))`).
- Tinte: igual que en escritorio, cubre el encabezado (no la barra).

**`≥640px` en táctil — diálogo centrado**: `width: min(var(--film-w), 100% - 32px); max-height: calc(100dvh - 64px); border-radius: var(--r-lg);` centrado (posición por defecto de `<dialog>`), con barra y pie como la hoja y el cuerpo con las medidas de escritorio (14.7.4: póster 200×300, reparto en 3 columnas, sinopsis 4 líneas). Entrada: `opacity 0 → 1` en `var(--t-fast)`.

```
┌────────────────────────────────────┐ ← 32px de velo arriba
│ Cadena perpetua               [ × ]│ 56, pegajosa
├────────────────────────────────────┤
│░┌────────┐ The Shawshank Redem…  ░░│ ← tinte
│░│ póster │ Redemption · 1994       │
│░│120×180 │ [13] · 2 h 22 min ·     │
│ │        │ Estados Unidos          │
│ │        │ ★ 9,3 /10 · 3,2 M votos │
│ └────────┘ [82] Metascore          │
│ (Drama) (Crimen)                   │
│ Dirección  Frank Darabont          │
│ Guion      Stephen King, Frank D…  │
│ Andy Dufresne es encarcelado por   │
│ … (6 líneas)                       │
│ Ver más                            │
│ Reparto                            │
│ (TR) Tim Robbins  (MF) Morgan Fre… │
│      Andy Dufresne     Ellis Boyd… │
│ … 4 filas                          │  ↕ desplazable
├────────────────────────────────────┤
│ (i) Sin ficha de IMDb              │
│ [   IMDb ↗    ] [   Tráiler ↗   ]  │ pegajoso + zona segura
└────────────────────────────────────┘
```

#### 14.7.6 Estados

| Estado | Cuándo | Qué se ve |
|---|---|---|
| Cargando | petición en curso (ni en el `Map` ni resuelta) | Póster: `meta.image` si existe (con tinte), si no bloque esqueleto 200×300. Título y año: los de respaldo, ya reales. Resto en esqueleto con la forma final (abajo). Caja con `aria-busy="true"`. Pie con IMDb y Tráiler de respaldo ya activos. |
| Cargado | 200 | Todo según 14.7.2; los textos sustituyen al esqueleto sin animación, las imágenes con fundido. `aria-busy` fuera. Sin línea de estado. |
| Sin ficha | 404 | Respaldo completo (lo que haya de 14.7.2) sin Dirección, Guion, Reparto, votos ni Metascore; estado «Sin ficha de IMDb». Se recuerda en el `Map` toda la sesión (no se repide). |
| IMDb no responde | 502, error de red o `FETCH_TIMEOUT_MS` | Como «Sin ficha», con estado «IMDb no responde» + «Reintentar». No se recuerda: la siguiente apertura lo vuelve a pedir. |
| No disponible | 400 o 503 | Como «Sin ficha», con estado «Ficha no disponible». Se recuerda en la sesión. |
| Sin respaldo | error y la fila no tiene póster, sinopsis ni géneros | Mínimo digno: bloque de póster vacío con `i-film`, título y año, línea de datos si hay algo, y en lugar de la sinopsis «No hay más datos de esta película.» 14px `--text-2`; pie con IMDb (siempre hay código) y el estado. La caja encoge a su contenido (sin alto mínimo salvo el del póster). |
| Imagen fallida | `error` de un `<img>` | Póster: se queda el de respaldo o el bloque con `i-film`; foto: iniciales; tinte: se quita. |

**Esqueleto** (`.film-skel`: `background: var(--skeleton); border-radius: var(--r-sm); animation: pulse 1.4s ease-in-out infinite;` la misma `@keyframes pulse` de la lista; `aria-hidden="true"`): línea de datos 60 % × 12px; tres chips 64×24 `--r-pill`; fila de nota 160×20; dos filas de créditos 72×12 + 55 % × 12; sinopsis 4 barras de 12px a 100 %, 100 %, 100 % y 60 % con 8px entre ellas (6 en la hoja); reparto 6 celdas en 3 columnas (4 celdas en 2 columnas en la hoja) con círculo 40×40 y dos barras 70 % × 12 y 50 % × 10. Las medidas coinciden con el contenido final para que nada salte al cargar. Con movimiento reducido, sin pulso.

#### 14.7.7 Accesibilidad
- Ficha flotante: `<div id="film-card" role="dialog" aria-modal="false" aria-labelledby="film-card-title">`. Hoja: `<dialog>` modal con `aria-labelledby="film-sheet-title"`. Póster con `alt="Póster de <título>"`; tinte y fotos con `alt=""`; iconos con `aria-hidden="true"`; la estrella acompañada de `<span class="sr-only">Nota IMDb </span>`.
- Orden de lectura y de tabulación dentro de la ficha: título → datos → nota → créditos → sinopsis → «Ver más» → reparto → IMDb → Tráiler → «Reintentar». En la hoja, «Cerrar» va primero.
- Foco visible: `--focus` en «Ver más», enlaces, «Reintentar», «Cerrar» y botón «Ficha»; el `row-open` conserva su contorno de 14.3.
- Acierto: todo lo pulsable de la ficha mide 44px de alto (enlaces del pie 44px; «Ver más» y «Reintentar» con `.hit`; botones 44×44).
- Contrastes: 20.1 (filas «Ficha de película»).
- El color no es la única señal: el Metascore lleva número y la palabra «Metascore»; la nota, número y estrella; los estados, texto.

### 14.8 Catálogo YTS

Pestaña fija «YTS» de la pantalla RSS (14.1) para explorar el catálogo entero de YTS: `GET /api/yts/movies` con búsqueda, calidad, género, nota mínima, orden y paginación de 20 en 20. Cada película se pinta con la **ficha agrupada de 14.5b** (carátula 140×210, línea de datos arriba y una línea por versión con su Descargar) y lleva la **ficha de película de 14.7** si tiene `meta.imdb`. Ancho `--content-max`, como las novedades de un feed. Ningún token nuevo: todo sale de 1.1–1.3 y de los componentes de 3.

```
≥1280px, 1280×720 sin desplazar
┌ barra superior 60 ──────────────────────────────────────────────────────────────────────────────┐
│ ‹ Lista   RSS                                                              [⟳ Actualizar todos]  │ 56 + 16
│ Feed 1 (50)  Feed 2 (200)  [+]  │  [🎞 YTS]  Reglas (3)                                          │ 48
│ [🔍 Título, actor, director o código IMDb      ] [Todas|720p|1080p|2160p|3D] [Género▾] [Nota▾] [Orden▾] │ 44
│ 1.234 películas · página 2 de 62   Quitar filtros        ⚡ Descarga rápida puntual (o)  [‹] 2 / 62 [›] │ 44
│ ┌ Título ─────────────── Género  Calidad  Tamaño  Semillas  Pares  Nota  Publicado ───────────┐ │ 36
│ │ ┌carátula┐ Nombre (2024)                     Acción  —   —   —   —  ★ 7,4  hace 3 d [Tráiler↗][⌄] │
│ │ │ 140×210│ [PG-13] Acción, Drama · 1 h 52 min · Inglés                                     │ │
│ │ │        │ ┄ BluRay · x264 · 2.0          [720p]   1,1 GB   312   20      hace 3 d  [↓ Descargar] │
│ │ └────────┘ ┄ BluRay · x265 · 10 bit · 5.1 [1080p]  2,0 GB   540   41      hace 3 d  [↓ Descargar] │
```

#### 14.8.1 Ruta, historial y estado
- Ruta: `#/rss/yts` con los filtros en la query del hash, con los mismos nombres y valores que la API: `q`, `quality`, `genre`, `min_rating`, `sort`, `page`. Solo se escriben los que no son el valor por defecto (`q` vacío, `quality=all`, `genre=all`, `min_rating=0`, `sort=date_added`, `page=1`), en ese orden, con `URLSearchParams`. Ejemplo: `#/rss/yts?q=matrix&quality=1080p&sort=rating&page=2`. La query del hash se manda tal cual a `GET /api/yts/movies`.
- Al leer el hash, el navegador corrige sin avisar lo que no valga (calidad, género u orden fuera de su lista, `min_rating` fuera de 0–9, `page` fuera de 1–500 o no entero, `q` de más de 100 caracteres → recortado) con `history.replaceState` antes de pedir nada. Constantes del módulo, copia de las del servidor: `QUALITIES`, `GENRES`, `SORTS`, `MAX_QUERY_LEN = 100`, `MAX_PAGE = 500`.
- Cada cambio de filtro, orden o página escribe el hash con `history.pushState` (una entrada de historial por cambio; así Atrás deshace el último). Excepción, la búsqueda escrita: la primera búsqueda lanzada desde que el campo recibe el foco crea entrada; las siguientes mientras conserve el foco la sustituyen (`replaceState`), para que Atrás no recorra letra a letra.
- Atrás y Adelante: el enrutador llama a `update(params)` (4); el catálogo vuelve a leer la query, repinta los controles con esos valores y pide la página, sin desmontar la pantalla ni recargar los feeds.
- Cambiar cualquier filtro o el orden vuelve a la página 1.
- Una sola petición viva: la nueva cancela la anterior (`AbortController`) y solo se pinta la respuesta de la última. Tiempo máximo `CATALOG_TIMEOUT_MS = 20000`.
- Sin caché: cada página se pide al volver a ella (los `guid` de versión caducan en el servidor, 2000 entradas).

#### 14.8.2 Barra de filtros
`<form role="search" aria-label="Buscar en el catálogo YTS">`, separación 8px entre controles y entre líneas, 16px por encima (bajo las pestañas) y 8px por debajo. Todos los controles a 44px de alto (3.2, 3.3). Sin etiquetas visibles: cada control dice lo que es por su texto y lleva `aria-label`.

| Control | Forma | Valores | Comportamiento |
|---|---|---|---|
| Búsqueda | `<input type="search" maxlength="100" autocomplete="off" enterkeyhint="search">` con `i-search` 20px dentro a la izquierda (padding izquierdo 40px), marcador "Título, actor, director o código IMDb", `aria-label="Buscar en YTS"` | `q`, recortado | Intro: busca al momento (cancela la espera). Al escribir: busca tras `SEARCH_DEBOUNCE_MS = 400` sin teclear. No busca si el texto recortado es igual al vigente. Escape con texto: vacía el campo y busca sin texto; con el campo vacío, Escape no hace nada. No se enfoca solo al entrar en la pestaña (el usuario puede venir a hojear). |
| Calidad | Control segmentado (3.3), `role="radiogroup" aria-label="Calidad"`, segmentos de 40px con padding 0 16px y `min-width: 48px`; ancho natural ≈ 340px | Todas (`all`) · 720p · 1080p · 2160p · 3D | Pulsar o flechas ← → = cambio inmediato |
| Género | `<select aria-label="Género">`, 168px | "Todos los géneros" (`all`) y los 22 de `GENRES` con su nombre en castellano, ordenados con `localeCompare(…, "es")`: Action Acción, Adventure Aventura, Animation Animación, Biography Biografía, Comedy Comedia, Crime Crimen, Documentary Documental, Drama Drama, Family Familiar, Fantasy Fantasía, Film-Noir Cine negro, History Historia, Horror Terror, Music Música, Musical Musical, Mystery Misterio, Romance Romance, Sci-Fi Ciencia ficción, Sport Deporte, Thriller Suspense, War Bélica, Western Western. El `value` es siempre el nombre inglés | `change` = cambio inmediato |
| Nota mínima | `<select aria-label="Nota mínima">`, 136px | "Cualquier nota" (0), "Nota 1 o más" … "Nota 9 o más" | `change` = cambio inmediato |
| Orden | `<select aria-label="Ordenar por">`, 176px | "Más recientes" (`date_added`), "Mejor nota" (`rating`), "Más semillas" (`seeds`), "Por año" (`year`, de más nueva a más antigua), "Por título" (`title`, A–Z) | `change` = cambio inmediato |

Mientras carga, los controles siguen activos: otro cambio cancela la petición en curso.

**Línea de resultados** (bajo los filtros, alto mínimo 44px, `display: flex; align-items: center; flex-wrap: wrap; column-gap: 16px; row-gap: 4px`, 8px por debajo antes de la tabla):
- **Resumen** `p#yts-summary` (`role="status"`, `aria-live="polite"`, `tabindex="-1"`, `scroll-margin-top: calc(var(--topbar-h) + 8px)`): 13px/18px `--text-2`, cifras `.num` en `--text` 600: "**1.234** películas · página **2** de **62**". Una sola: "1 película". Cargando: `i-spinner` 16px + "Buscando en YTS…". Sin resultados, fuera de rango o error: vacío (el estado lo dice, 14.8.5). Tope: si `movie_count > 10000`, M = 500 y detrás va " · se llega hasta la página 500". Si la página trae películas con idioma oculto (14.2), se quitan de la lista pintada y el resumen añade « · 3 ocultas por idioma»; la paginación del servidor no cambia.
- **Quitar filtros**: botón fantasma 44px, solo si `q`, `quality`, `genre` o `min_rating` no son los de por defecto. Los devuelve a por defecto (conserva el orden), página 1, `pushState`, y lleva el foco al campo de búsqueda (el botón desaparece).
- **Descarga rápida puntual** (`margin-left: auto`): línea de interruptor (3.3) de 44px: `i-bolt` 16px (`aria-hidden`; `--text-2` apagado, `--accent` encendido) + 8px + etiqueta `span#yts-quick-label` 13px/18px 500 `--text` "Descarga rápida puntual" + 8px + `button#yts-quick.switch` (`role="switch"`, `aria-checked`, `aria-labelledby="yts-quick-label"`, `aria-describedby="yts-quick-help"`). Toda la línea es pulsable (la etiqueta es un `<label>` del botón). Ayuda `#yts-quick-help` en `.sr-only` y como `title` de la línea: "Al pulsar Descargar se añade al momento como puntual, sin abrir el diálogo de alta: todos los ficheros, sin mover al terminar y sin pausar. Se guarda en este navegador." Se guarda en `localStorage["orxata.ytsQuick"]` (`"1"` encendido; sin clave, apagado: valor por defecto). Si `localStorage` falla (navegación privada), vale para la visita y no se avisa. Cambiarlo repinta al momento icono, nombre accesible y flujo de todos los Descargar del catálogo (14.3.1); no toca los feeds.
- **Paginador corto** (`nav aria-label="Paginación, arriba"`): botón de icono 44×44 `i-chev-left` "Página anterior", texto "2 / 62" 13px `.num` `--text-2` (`aria-hidden="true"`: el resumen ya lo dice) con 4px a cada lado, botón de icono 44×44 `i-chev-right` "Página siguiente". En la página 1, anterior `disabled`; en la M, siguiente `disabled`. Pulsarlo deja el foco donde está.

#### 14.8.3 Lista de películas
- Contenedor, cabecera pegajosa y fichas: los de 14.3 y 14.5b, con `--rss-cols` según el ancho (14.3, 14.4). Cabecera: "Título · Calidad · Tamaño · Semillas · Pares · Nota · Publicado"; la celda «Género» existe en el marcado pero se oculta porque la categoría va en la línea de datos. Las películas con idioma oculto se quitan de la página pintada; la paginación del servidor no cambia y el resumen lo dice (14.8.2).
- La cabecera **no ordena** (el orden lo da el servidor y el selector; ordenar 20 películas en el navegador engañaría). Sus celdas son texto, sin botón; la columna del orden vigente va en `--text` con `i-chev-down` 12px (con `sort=title`, `i-chev-up`) y `aria-sort` (`descending`; `ascending` en `title`): Publicado (`date_added`), Nota (`rating`), Semillas (`seeds`), Título (`title`). Con `year` ninguna (el año va junto al nombre).
- **Línea de película**, sobre lo de 14.5b:
  - Segunda línea del título: delante, la **insignia de clasificación** (`meta.mpa_rating`) con la forma de la insignia de edad de 14.7.4 (alto 20px, padding 0 6px, `--r-sm`, borde 1px `--ctrl-border`, 12px/16px 600 `--text-2`, precedida de `<span class="sr-only">Clasificación: </span>`) y 6px de separación; después "Acción, Drama · 1 h 52 min · Inglés" como en 14.5b (géneros en castellano con la tabla de 14.8.2; idioma con `Intl.DisplayNames`). No se pinta la insignia si `mpa_rating` está vacío o es `NR`, `Not Rated` o `Unrated`. La línea de datos va bajo el título (13px/18px, una línea con elipsis); el alto mínimo de la ficha lo pone la carátula (210px), así que nada crece.
  - **Tráiler** en la celda de acciones (164px), a la izquierda de "Más datos" y a 8px: `<a class="btn btn-secondary">` de **120×36** (padding 0 12px): `i-play` 16px + 8px + "Tráiler" 14px 500 + 4px + `i-external` 12px, `href` = `safeUrl(meta.trailer)`, `target="_blank" rel="noopener noreferrer"`, `aria-label="Tráiler de <nombre> en YouTube (se abre en otra pestaña)"`, `title="Ver el tráiler en YouTube"`. Área de acierto ampliada en vertical a 44px (`::after { inset: -4px 0 }`). Estados: los del secundario (3.1); no tiene cargando ni desactivado. Sin tráiler válido: no hay botón y "Más datos" sigue alineado a la derecha.
  - Clic en la línea fuera de un control y "Más datos": despliegan el detalle de 14.5b (sinopsis; Género, Duración, Idioma, Clasificación; Página, IMDb, Tráiler).
- **Versiones**: en orden 720p, 1080p, 2160p, 3D y, en la misma calidad, de más a menos semillas. Con un filtro de calidad, solo se pintan las versiones de esa calidad (como 14.5b). Columnas, insignias, versión recomendada (primario) y `matched_rule` ("Regla") como 14.5b. Cada línea dice códec, bits y audio (`--mono` 12px: "BluRay · x265 · 10 bit · 5.1"), y en sus celdas Calidad, Tamaño, Semillas, Pares y Publicado.
- **Descargar** de una versión, mismo botón y estados que en un feed (14.5b, 14.3.1), con el `guid` de la versión:
  - Interruptor apagado: `POST /api/yts/fetch {"guid"}` → `openAddDialog([preview])`; mientras, `i-spinner` 16px + "Descargando…" y desactivado; error → toast `error` "No se pudo descargar" con el mensaje del servidor.
  - Interruptor encendido: icono `i-bolt` y flujo de 14.3.1 con `POST /api/yts/fetch` en lugar del fetch del feed; clave del `Map` de estados: `"yts:<guid>"` (el mismo `Map` que los feeds, así el estado sobrevive a cambiar de pestaña y volver).
  - 404 («Esa versión ya no está en la lista; vuelve a buscar.»), en los dos modos: el toast `error` lleva la acción "Volver a buscar" (botón-enlace 13px 600, 10), que repite la petición de la página vigente.
- **Ficha de película** (14.7): igual que en un feed; se cierra al cambiar de página o de filtros (es un cambio de ruta).

#### 14.8.4 Paginación inferior
`nav aria-label="Paginación"` tras la lista, centrado, 24px por encima y 32px por debajo, `display: flex; align-items: center; justify-content: center; gap: 12px`:
- Botón secundario (3.1) `i-chev-left` + "Anterior"; texto "Página **2** de **62** · 1.234 películas" 14px/20px `.num` `--text-2` (cifras en `--text` 600); botón secundario "Siguiente" + `i-chev-right` (icono detrás). Con `aria-label` "Página anterior" / "Página siguiente". Límites como el paginador corto (`disabled`).
- Si M quedó topado en 500: debajo, 12px/16px `--text-2`, centrado: "Se llega hasta la página 500. Afina la búsqueda para ver el resto."
- Al pulsar Anterior o Siguiente aquí: la vista salta sin animación al resumen (`#yts-summary.scrollIntoView({block: "start"})`, que respeta la barra superior por su `scroll-margin-top`) y el foco pasa al resumen, que anuncia la página nueva al cargar. Así el teclado y el lector empiezan la página por arriba.
- Solo se muestra con al menos 1 resultado y M ≥ 2. Con una sola página no hay paginadores (ni el corto).

#### 14.8.5 Estados
Los estados vacíos y de error ocupan el sitio de la lista con el formato de 11 (icono 40px, título 16px 600, frase 14px `--text-2` de 360px como máximo, acción a 16px). Los filtros y el interruptor siguen visibles y activos en todos.

| Estado | Cuándo | Qué se ve |
|---|---|---|
| Cargando | petición en curso | Resumen "Buscando en YTS…" con `i-spinner`. Lista: 6 fichas esqueleto de 234px (14.3; 192px en 640–1023px y 168px en `<640px`) con `aria-busy="true"` en la región. Paginadores: con la página pedida y la M anterior, activos. |
| Cargado | 200 con `items` | Resumen, paginadores y bloques. `aria-busy` fuera. |
| Vacío | 200, `movie_count == 0` y todos los filtros por defecto | `i-film` "YTS no devuelve películas" — "La API respondió sin ninguna película. Puede que YTS haya cambiado de dirección (opción `yts_url` de la configuración)." — botón secundario `i-refresh` "Reintentar". |
| Sin resultados | 200, `movie_count == 0` con algún filtro | `i-search` "Ninguna película coincide" — "Prueba otra búsqueda, baja la nota mínima o elige otra calidad o género." — botón secundario "Quitar filtros" (14.8.2). |
| Página fuera de rango | 200, `items` vacío, `movie_count > 0` y `page > M` | `i-info` "Esa página no existe" — "Con estos filtros hay 62 páginas (1.234 películas)." — botón primario "Ir a la página 62" y, a 8px, secundario "Ir a la primera". Los dos corrigen el hash con `replaceState` (Atrás no vuelve a la página vacía). Sin paginadores. |
| Error de datos | 400 | 11 "No se pudo cargar" con el mensaje literal (p. ej. "genre: …") y botón secundario "Restablecer filtros" (lleva a `#/rss/yts` con `replaceState`). |
| YTS falla | 502 o `CATALOG_TIMEOUT_MS` vencido | 11 "No se pudo cargar" con "No se pudo consultar YTS." (502, literal) o "YTS no responde. Prueba de nuevo en un rato." (tiempo), botón `i-refresh` "Reintentar". |
| RSS no disponible | 503 | 11 "No se pudo cargar" con el mensaje literal ("RSS no disponible"), sin botón. |
| Servidor caído | error de red | 11 "No se pudo cargar" "El servidor no responde." + "Reintentar". |
| Imagen fallida | `error` de una carátula | Bloque `--track` con `i-film` (14.3). |

En los estados sin lista, el resumen queda vacío y no hay paginadores. El foco no se mueve al entrar en un estado; si estaba en un control que desaparece (paginador), pasa al resumen.

#### 14.8.6 Anchos
| Rango | Barra de filtros | Línea de resultados | Lista |
|---|---|---|---|
| `≥1280px` | Una línea: `display: grid; grid-template-columns: minmax(240px, 1fr) auto 168px 136px 176px` (búsqueda, calidad, género, nota, orden). En 1280px: 1213px útiles, fijo 820 + 32 de separación → búsqueda de 361px. | Una línea: resumen, Quitar filtros, interruptor, paginador corto | 14.3/14.5b, columnas de `≥1280px`; acciones de película: Tráiler 120×36 + Más datos 36×36 |
| `1024–1279px` | Dos líneas: búsqueda a todo el ancho; debajo calidad (≈340) + género 168 + nota 136 + orden 176 = 844px con separaciones, alineados a la izquierda (957px útiles en 1024) | Una línea | Columnas de `1024–1279px` (Pares y Nota ocultos); acciones como `≥1280px` |
| `640–1023px` | Tres líneas: búsqueda a todo el ancho; calidad a todo el ancho (segmentos `flex: 1 1 0`); género, nota y orden en `grid-template-columns: 1fr 1fr 1fr` (191px cada uno en 640px) | Dos líneas por `flex-wrap`: resumen + Quitar filtros + paginador corto (a la derecha); interruptor debajo, a la izquierda | Columnas de 14.4 (la columna Género queda oculta; Pares y Nota ocultos); celda de acciones de la película (44px): **Tráiler como botón de icono 44×44** `i-play` (mismo `aria-label`; antes vacía); Descargar de versión 44×44 |
| `<640px` | Línea 1: `[búsqueda 1fr][botón Filtros]`; el botón es secundario de 44px, `i-settings` 20px + "Filtros" + contador (3.5) con el número de filtros distintos del valor por defecto (calidad, género, nota y orden; sin contador si es 0), `aria-expanded`, `aria-controls="yts-more"`. `#yts-more` está **recogido** por defecto y al abrirlo muestra: calidad a todo el ancho (segmentos `flex: 1 1 0` con padding 0 4px: 64px cada uno en 360px), género a todo el ancho, nota y orden en `1fr 1fr`. Abierto o cerrado se recuerda en la visita. Campos a 16px (1.2). | Línea 1: resumen (se envuelve). Línea 2: interruptor a la izquierda con la etiqueta visible "Descarga rápida" (" puntual" sigue en el nombre accesible dentro de un `span.sr-only`) y paginador corto a la derecha: 168 + 8 + 136 = 312 ≤ 336px | Tarjeta de 14.5b móvil; columna de acciones de la película: «Ficha» 44×44 arriba y **Tráiler** 44×44 `i-play` debajo, 4px entre ellos (92 ≤ 144 de la carátula); sin ficha, Tráiler arriba. Insignia de clasificación al principio de la línea de géneros. Paginación inferior: "Anterior" y "Siguiente" solo icono 44×44 (con `aria-label`) y el texto "Página 2 de 62" en medio; "1.234 películas" pasa debajo, 12px. |

Sin desplazar, en 1280×720 se ve: cabecera, pestañas, filtros, resumen, cabecera de tabla y los dos primeros bloques; en 360×640 con los filtros recogidos: barra superior (108), cabecera, pestañas, búsqueda, resumen y la primera tarjeta.

#### 14.8.7 Accesibilidad
- Jerarquía y lectura: búsqueda → filtros → resumen (cuántas y qué página) → películas → paginación. El `h2` de la región es "Catálogo YTS" (`.sr-only`: la pestaña ya lo muestra).
- Orden de tabulación: pestañas (una parada) → búsqueda → Filtros (`<640px`) → calidad (una parada, flechas dentro) → género → nota → orden → Quitar filtros → interruptor → página anterior → página siguiente → por bloque: `row-open` de la película, «Ficha» (táctil), Tráiler, Más datos, enlaces del detalle si está abierto, Descargar de cada versión → paginación inferior. El orden del DOM sigue al visual en todos los anchos.
- Regiones: la lista es `<section aria-labelledby="yts-h2" aria-busy>`; el resumen es la única región viva (`polite`), así cada carga anuncia "1.234 películas, página 2 de 62" o "Buscando en YTS…". Los estados de 14.8.5 entran en la región sin `role="alert"` (no son urgentes); los toasts de Descargar, como en 14.3.1.
- Nombres: Descargar "Descargar <nombre> <calidad> <fuente>" (o el de 14.3.1); Tráiler y paginadores, arriba. Carátulas `alt=""` (el nombre va al lado); iconos `aria-hidden`.
- Acierto: todo lo pulsable mide 44px salvo los de 36 y 32px de escritorio heredados de 14.3/14.5b (Más datos 36×36, Descargar de versión 112×32) y el Tráiler 120×36, que amplía su área a 44px en vertical.
- Contrastes: todas las parejas son de 20.1 (fila «Catálogo YTS»). El color nunca es la única señal: calidad con texto, interruptor con posición del pomo y `aria-checked`, columna ordenada con flecha.

---

## 15. Ajustes

Ancho total `--form-max` + índice. En `≥1024px`: índice lateral pegajoso de 200px a la izquierda (`top: barra + 16px`) con un enlace por sección (alto 36px + `.hit`, 14px `--text-2`; la sección visible —detectada con `IntersectionObserver`— en `--text` 600 con borde izquierdo 2px `--accent`), y a su derecha las secciones en una columna de 760px máximo, separadas 32px. En `<1024px`: sin índice; secciones una tras otra.

Cada sección: tarjeta `--surface`, borde 1px `--border`, `--r-lg`, padding 24px (16px en móvil), título h2 y una frase 13px `--text-2` debajo. Campos en una columna, separados 16px; los pares relacionados (bajada/subida, desde/hasta) en dos columnas de igual ancho con 16px de separación (una columna en `<640px`).

**Guardado**: automático por campo. Al evento `change` (o al perder el foco en campos de texto) se envía `PUT /api/settings` con solo ese campo. Durante la petición, `i-spinner` 16px junto a la etiqueta; al terminar bien, `i-check` 16px `--up` + "Guardado" 12px durante 1,5 s; con 400, error bajo el campo y el valor se queda como lo escribió el usuario. No hay botón Guardar salvo en contraseña.

Controles según tipo de campo: booleano → interruptor; número con unidad de velocidad → campo + unidad (KB/s, MB/s; 0 o vacío = "Sin límite" como marcador; se envía en bytes/s); tamaño → campo + unidad (MB, GB); horas o días → número con sufijo fijo; enumeración ≤ 3 valores → segmentado, más → `<select>`; ruta → texto `--mono` + "Elegir…" con el explorador de 9; lista de días → 7 chips conmutables.

Los nombres de campo entre corchetes son los de `Settings` en `docs/modulos/config.md`. Las velocidades se guardan en KiB/s (`*_kib`): la UI muestra KB/s o MB/s y convierte (1 MB/s = 1024 KiB/s).

### 15.1 Velocidad (primera y destacada)
Tarjeta `--surface` con el borde normal. Título "Velocidad" y descripción "Límites de bajada y subida.".
1. **Límites**: Bajada [`down_limit_kib`] y Subida [`up_limit_kib`].

### 15.2 Puntuales
Tipo por defecto al añadir [`default_kind`, segmentado]; Subcarpeta de compartir por defecto [`default_share_sub`, select con las de `/api/share-subs`]; Sembrar hasta ratio [`temp_seed_ratio`, 0 = sin criterio]; o durante [`temp_seed_hours`, horas, 0 = sin criterio] (ayuda: «Se para al cumplir lo primero; con los dos a 0, no siembra»); Retirar tras [`temp_autoremove_days`, días, 0 = nunca]; Descargas activas a la vez [`max_active_downloads`].

### 15.3 Disco
Estado (solo lectura, 14px): "Libres en /datos: 1,23 TB" (de `global.free_bytes`) y "Disco montado" con `i-check` `--up` o "Disco no montado" con `i-shield` `--warning`. Espacio libre mínimo [`min_free_gb`, GB, admite decimales]: ayuda "Por debajo de esta cifra se pausan las descargas.".

### 15.4 Red
Bloque de estado de `GET /api/net` (rejilla de 2 columnas de pares clave–valor como en 8): Puerto de escucha · Escuchando (Sí/No) · UPnP/NAT-PMP (insignia: ok `--up`, pending `--accent`, error `--danger`, off `--text-2`) · Conexiones entrantes (Sí/No) · Nodos DHT. Debajo, interruptor UPnP/NAT-PMP [`upnp`]. El puerto y el límite de conexiones son de la configuración de arranque y se muestran solo como lectura.

### 15.5 Lista de bloqueo
URL [`blocklist_url`], interruptor activa [`blocklist_enabled`]; estado "152 340 rangos · actualizada hace 2 d" (`/api/net`) y botón secundario `i-refresh` "Actualizar ahora" (`POST /api/blocklist/refresh`, cargando hasta que responde; toast con los rangos).

### 15.6 Avisos
Interruptores «Avisar al terminar una descarga» [`notify_finished`] y «Avisar de errores» [`notify_errors`]. La URL de ntfy es de la configuración de arranque (`ntfy_url` en config.toml): se indica con una línea de ayuda. El intervalo de cada feed se ajusta en la pantalla RSS (14.2.1), no aquí.

### 15.7 Motores de búsqueda (`#/ajustes/motores`)
- **Pestañas de búsqueda guardadas** [`search_tabs_max`] (primera fila de la sección): etiqueta "Pestañas de búsqueda guardadas"; campo `type="number" min="1" max="100" step="1" inputmode="numeric"`, ancho 120px, `.num`, por defecto 20; ayuda 12px `--text-2` debajo: "Cuántas búsquedas se conservan como pestañas en Buscar (1 a 100). Al pasar de esta cifra se cierran las más antiguas.". Guardado automático como los demás (15: `PUT /api/settings` al `change`, `i-spinner` y luego "Guardado"); fuera de rango, el 400 del servidor se muestra literal bajo el campo (3.2) y el valor se queda como lo escribió el usuario. Bajar la cifra cierra las sobrantes en el siguiente listado de Buscar (lo hace el servidor). Separación con la fila siguiente: 24px (grupo distinto).
- **Añadir**: campo URL (1fr) + "Instalar desde URL" (secundario); botón "Subir fichero .py" (secundario, `<input type="file" accept=".py">` oculto); "Pegar código…" abre el diálogo de edición vacío con campo "Nombre de fichero" (marcador `mi_motor.py`); y "Actualizar todos" (`i-refresh`).
- **Lista de motores**: fila de 60px con nombre 14px 500, "v1.2 · películas, series" 12px `--text-2`, URL `--mono` 12px; a la derecha interruptor de habilitado, botón de icono `i-edit` "Editar" y botón de icono `i-trash` (confirmación simple "¿Quitar el motor «x»?"). Si el plugin trae `error`, su mensaje va bajo la URL en `--danger` 12px.
- **Diálogo de edición** (`<dialog id="engine-editor">`, ancho `min(760px, 100vw - 32px)`): título "Editar <nombre>" o "Nuevo motor"; "URL de origen" (opcional, `type="url"`), "Código" (`textarea` `--mono` 13px, 18 filas, `spellcheck=false`, Tab inserta 4 espacios) y botones "Cancelar" y "Guardar". Guardar hace `PUT /api/search/plugins/{name}` (editar) o `POST /api/search/plugins` con `{filename, source}` (nuevo); en éxito cierra, toast `success` "Motor guardado" y recarga la lista; en error deja el diálogo abierto y muestra el mensaje del servidor bajo el código. Esc o Cancelar cierran sin guardar.
- **Sin motores**: `i-search` "No hay motores de búsqueda" / "Añade un plugin de qBittorrent para buscar.".
- Resultado de actualizar: toast con "Actualizados: a, b" y errores. A 375px, el diálogo y el textarea caben sin scroll horizontal.

### 15.8 Acceso
- Contraseña: "Nueva contraseña" y "Repítela" (`type="password"`, `autocomplete="new-password"`, mínimo 8) + botón secundario "Cambiar contraseña" (activo cuando las dos coinciden y tienen 8 o más caracteres; si no coinciden, error "Las contraseñas no coinciden" en el segundo campo al perder el foco). Toast `success` "Contraseña cambiada". Si la respuesta trae `relogin: true` (siempre, también desde la red de confianza), el toast añade "Se han cerrado todas las sesiones. Entra con la nueva." y se abre la pantalla de inicio de sesión (al entrar, recarga); las demás pestañas y navegadores pierden el SSE y caen también en ella.
- Token de API: campo de solo lectura `--mono` con el token oculto (`••••••••••••••••`), botones de icono `i-eye` "Mostrar" (`aria-pressed`) y `i-copy` "Copiar", y botón secundario "Generar otro" (confirmación: "El token actual dejará de valer. La extensión y el manejador de Windows tendrán que usar el nuevo.").
- Extensión de Brave: texto de ayuda 13px `--text-2`: «En Brave: brave://extensions → Modo desarrollador → Cargar descomprimida → `F:\code\github\orxata\clients\extension`. Luego pega el token en sus opciones.» y la ruta en `--mono` con botón `i-copy`.
- Botón secundario `i-logout` "Cerrar sesión" (oculto en red de confianza sin contraseña definida).

---

## 16. Login

Se muestra si cualquier `/api/*` devuelve 401 (o `GET /api/session` da `authenticated: false` y `trusted: false`). Ocupa toda la página, sin barra superior, fondo `--bg`. Tarjeta centrada vertical y horizontalmente, ancho `min(360px, 100% - 32px)`, `--surface`, borde 1px `--border`, `--r-lg`, `--shadow-1`, padding 32px (24px en móvil):
- `i-logo` 40px `--accent` y "orxata" 20px 700, centrados, 24px de margen inferior.
- Campo "Contraseña" (`type="password"`, `autocomplete="current-password"`, autofocus).
- Botón primario "Entrar" a todo el ancho, 16px por debajo.
- Errores bajo el campo: 401 → "Contraseña incorrecta."; 409 → el mensaje del servidor (sin contraseña definida; el campo y el botón se desactivan); red → "No hay conexión con el servidor.".
- Éxito: carga la aplicación sin recargar la página y vuelve a la ruta que se pedía.

---

## 17. Conexión en tiempo real (SSE)

- Al cargar: `GET /api/session`; si hace falta, login; si no, `new EventSource("/api/events")`.
- `event: full` reemplaza todo el estado; `event: delta` aplica `upsert`, `removed` y `global`; `event: notice` → toast. El repintado se agrupa en un `requestAnimationFrame` y solo toca las filas cambiadas (clave `data-id`); la fila con el foco nunca se recrea (se actualizan sus nodos internos) para no perder el foco.
- Estados de conexión:
  - **Conectado**: nada visible.
  - **Reconectando** (evento `error` del `EventSource`): si dura más de 3 s, banda `#conn`: fondo `--surface-2`, borde inferior 1px `--border`, `i-spinner` 20px `--text-2`, "Sin conexión con el servidor. Reintentando…" 14px y botón secundario "Reintentar ahora". La lista pasa a opacidad 0.6, las acciones de fila y en bloque se desactivan (`title` "Sin conexión"), y las velocidades muestran "—".
  - **Cerrado** (`readyState == CLOSED`): se comprueba `GET /api/session`; si no autenticado → login. Si no, nuevo `EventSource` con espera creciente 1, 2, 5, 10 y 30 s (y 30 s en adelante); la banda pasa a fondo `--danger-soft`, borde `--danger`, `i-alert` `--danger`, "No se puede conectar con orxata. Siguiente intento en 10 s." (cuenta atrás) + "Reintentar ahora".
  - Al reconectar: la banda desaparece y toast `success` "Conexión recuperada" solo si estuvo fuera más de 10 s.
- Con la pestaña del navegador oculta se mantiene la conexión (el `document.title` sigue mostrando las velocidades).

---

## 18. Atajos de teclado

Activos solo si el foco no está en `input`, `textarea`, `select` o `[contenteditable]` y no hay un `<dialog>` modal abierto (salvo los marcados como globales). Teclas sin modificadores salvo que se indique.

| Tecla | Acción |
|---|---|
| `a` | Abrir el diálogo Añadir vacío, desde cualquier pantalla (la barra ya no tiene botón Añadir: es la entrada por teclado) |
| `/` | Ir a `#/buscar/nueva` con el foco en la consulta, desde cualquier pantalla y en todos los anchos |
| `1` `2` `3` `4` | Ir a `#/lista/descargando` / `descargado` / `compartiendo` / `errores` desde cualquier pantalla (igual que su enlace de la barra; cambiar de pestaña vacía la selección, 7.1) |
| `j` o `↓`, `k` o `↑` | Fila siguiente / anterior (mueve el foco; con el panel abierto, cambia su contenido) |
| `Intro` | Abrir el panel de la fila enfocada |
| `Espacio` | Marcar/desmarcar la fila enfocada |
| `x` | Igual que Espacio |
| `Ctrl/Cmd + A` | Seleccionar todas las filas de la pestaña |
| `p` | En Descargado: con selección que tenga al menos una película que cumpla `canProcess`, igual que el botón Procesar de la barra de selección (modo lote, 7.11); sin ella, Procesar película sobre la fila enfocada (modo de una película; sin efecto si no cumple `canProcess`). En las demás pestañas: pausar o reanudar la selección o, sin selección, la fila enfocada |
| `Supr` | Borrar la selección o la fila enfocada (abre la confirmación). En la tira de Buscar, con una pestaña de búsqueda enfocada, la cierra (12) |
| `c` | Copiar la ruta de Windows de la fila enfocada |
| `g` luego `e` / `r` / `j` / `b` | Ir a Estadísticas / RSS / Ajustes / Buscar (`#/buscar`: la última pestaña activa, 4) (la segunda tecla en 1 s) |
| `?` | Abrir la ayuda de atajos |
| `Esc` (global) | Cerrar menú, diálogo o panel (el de más arriba); si no hay, vaciar la selección |
| `Ctrl/Cmd + Intro` (global, en el diálogo Añadir) | Añadir |

**Ayuda de atajos** (`dialog#keys`, ancho 560px): tabla de dos columnas; cada tecla en `<kbd>`: fondo `--surface-2`, borde 1px `--border`, borde inferior 2px, `--r-sm`, `--mono` 12px, padding 2px 6px.

---

## 19. Responsive

Base móvil. Anchura mínima soportada: 360px, sin desplazamiento horizontal. Puntos de ruptura (`min-width`) del contenido: 640, 1024 y 1280px. La barra superior tiene además los suyos (800, 1440 y 1600px), porque su anchura depende de los contadores y no del contenido; su forma exacta y la comprobación de anchos están en 5.

| Rango | Cambios |
|---|---|
| `<640px` (móvil) | Márgenes laterales 12px. Barra superior en dos filas (`--topbar-h: 108px`, 5): fila 1 de 60px con marca solo `i-logo`, velocidades apiladas (`↓ 2,41 MB/s` encima de `↑ 312 KB/s`, 12px/16px 600, ancho 84px) y Estadísticas, RSS y Ajustes solo icono, pegados (Atajos y Cerrar sesión ocultos; Cerrar sesión, en Ajustes › Acceso); fila 2 de 48px con la navegación principal apilada: Descargando, Descargado, Compartiendo, Errores, separador y Buscar en 5 columnas a todo el ancho, contador (o lupa) encima y etiqueta 12px debajo. Lista sin fila de pestañas: tarjetas (7.8) desde 12px bajo la barra; pie con el resumen y «Seleccionar» (7.10). Buscar: cabecera en una fila con Cerrar todas y Gestionar motores solo icono; tira de pestañas con consulta de 120px como máximo, «Nueva búsqueda» solo icono y «Todas las búsquedas» si desborda (12). Panel de detalles, diálogos, editor de regla: pantalla completa. Barra de selección y toasts a todo el ancho. Formularios en una columna. Tablas de Buscar, Estadísticas y Pares como tarjetas. Campos de texto a 16px. |
| `640–1023px` (tableta) | Márgenes 16px. Barra superior en dos filas (108px): fila 1 con marca con texto, velocidades (apiladas en 640–799px, en fila desde 800px) y navegación secundaria solo icono 44×44 con Atajos y Cerrar sesión; fila 2 con la navegación principal apilada en 640–799px y en línea, a la izquierda, desde 800px (5). Fila de 5 columnas con cabecera de columnas y casilla maestra (7.7). Panel superpuesto de 480px con velo. Diálogos centrados. Buscar sin Pares ni Fecha; «Nueva búsqueda» con texto. |
| `1024–1279px` (escritorio) | Márgenes 24px. Barra superior en dos filas (108px), separación 12px; principal en línea en la fila 2. Rejilla completa de la fila con cabecera de columnas (7.4). Resumen en el pie de la lista (7.10). Panel superpuesto de 480px con velo. Índice lateral en Ajustes. Formulario de Buscar en una fila. |
| `≥1280px` (ancho) | Panel de detalles acoplado: la lista se estrecha 480px; si el ancho restante de la lista baja de 720px, se ocultan las columnas B y C como en tableta (clase `.narrow` en `main` mientras el panel esté abierto y `innerWidth < 1480`). Barra superior: dos filas hasta 1439px; **una fila de 60px desde 1440px** (marca, principal en línea, velocidades en fila y secundaria solo icono); desde 1600px, Estadísticas, RSS y Ajustes con icono y texto (Atajos y Cerrar sesión siguen solo icono). |

Además, por tipo de puntero: `@media (hover: none)` cambia las acciones de fila a "Pausar + más" (7.4) y desactiva los tooltips del gráfico por puntero (siguen por toque: toque en un slot muestra su tooltip). `@media (pointer: coarse)` no cambia medidas: todo ya es de 44px (también la X de las pestañas de Buscar, con `.hit`).

---

## 20. Accesibilidad

### 20.1 Contrastes (WCAG 2.x, calculados)
Texto normal ≥ 4,5:1; texto grande y elementos gráficos ≥ 3:1.

| Pareja | Claro | Oscuro |
|---|---|---|
| `--text` sobre `--surface` / `--bg` / `--surface-2` | 16,56 / 15,31 / 14,51 | 14,08 / 15,29 / 12,39 |
| `--text-2` sobre `--surface` / `--bg` / `--surface-2` | 6,39 / 5,91 / 5,60 | 6,76 / 7,34 / 5,95 |
| `--accent` (texto, enlaces) sobre `--surface` / `--bg` / `--surface-2` | 5,77 / 5,33 / 5,05 | 6,23 / 6,77 / 5,49 |
| `--on-accent` sobre `--accent` (botón primario) | 5,77 | 6,75 |
| `--on-accent` sobre `--accent-hover` | 7,32 | 8,28 |
| `--on-accent` sobre `--danger` / `--danger-hover` | 5,90 / 7,54 | 7,43 / 8,86 |
| `--up` sobre `--surface` / `--bg` / `--surface-2` | 5,08 / 4,70 / **4,45** | 6,80 / 7,39 / 5,99 |
| `--danger` sobre `--surface` / `--danger-soft` | 5,90 / 5,16 | 6,85 / 6,21 |
| Motivo de `process_error` (7.4), `--danger` sobre `--surface-2` (puntero) / `--accent-soft` (seleccionada) | 5,17 / 5,12 | 6,03 / 6,07 |
| Insignias de procesado: `--text-2` sobre `--surface-2` (en cola) / `--accent` sobre `--accent-soft` / `--danger` sobre `--danger-soft` | 5,60 / 5,00 / 5,16 | 5,95 / 5,52 / 6,21 |
| `--warning` sobre `--surface` / `--warning-soft` | 5,93 / 5,36 | 8,88 / 7,44 |
| `--text` sobre `--warning-soft` (banda de guardia) | 14,98 | 11,79 |
| `--accent` sobre `--accent-soft` (velo de soltar, chip elegido, navegación activa de la barra) | 5,00 | 5,52 |
| `--text` sobre `--border` (botón fantasma pulsado, navegación incluida) | 11,69 | 9,52 |
| `--text-2` sobre `--accent-soft` (fila seleccionada) | 5,54 | 5,99 |
| `--ctrl-border` sobre `--surface` / `--bg` (bordes de campo) | 3,73 / 3,45 | 3,80 / 4,13 |
| Relleno de barra sobre `--track`: `--accent` / `--up` / `--text-2` / `--danger` / `--warning` | 4,52 / 3,98 / 5,01 / 4,63 / 4,65 | 4,73 / 5,16 / 5,13 / 5,20 / 6,74 |
| Anillo de foco `--accent` sobre `--bg` | 5,33 | 6,77 |
| Ficha de película: `--text` / `--text-2` sobre el encabezado con tinte en el peor caso (póster negro en claro → `#e0e0e0`; blanco en oscuro → `#34363a`) | 12,78 / 4,93 | 9,83 / 4,72 |
| Ficha de película: estrella `--warning` sobre el encabezado con tinte (peor caso, gráfico) | 4,58 | 6,20 |
| Ficha de película: `--on-accent` sobre Metascore `--up` / `--warning` / `--danger` | 5,08 / 5,93 / 5,90 | 7,37 / 9,62 / 7,43 |
| Ficha de película: iniciales `--text-2` sobre `--surface-2`; «Ver más» `--accent` sobre `--surface` | 5,60; 5,77 | 5,95; 6,23 |
| Ficha de película: nombre activo `--accent` sobre `--surface-2` (fila con puntero); subrayado punteado `--ctrl-border` sobre `--surface-2` | 5,05; 3,27 | 5,49; 3,34 |
| RSS: insignia «Descarga rápida» `--accent` sobre `--accent-soft` (12px 500) | 5,00 | 5,52 |
| RSS, botón Descargar rápido «Añadido»: icono y borde `--up` sobre `--surface`; texto `--text` sobre `--surface` | 5,08; 16,56 | 6,80; 14,08 |
| RSS, «Ya estaba»: borde `--ctrl-border` / icono `--text-2` sobre `--surface` | 3,73 / 6,39 | 3,80 / 6,76 |
| RSS, «Reintentar»: icono y borde `--danger` sobre `--surface`; con puntero, texto `--text` / icono `--danger` sobre `--danger-soft` | 5,90; 14,46 / 5,16 | 6,85; 12,75 / 6,21 |
| RSS: `i-film` de carátula sin imagen, `--text-2` sobre `--track` | 5,01 | 5,13 |
| Catálogo YTS: segmento sin elegir `--text-2` sobre `--surface-2`; elegido `--text` sobre `--surface` | 5,60; 16,56 | 5,95; 14,08 |
| Catálogo YTS: insignia de clasificación `--text-2` sobre `--surface` / `--surface-2` (línea con puntero) | 6,39 / 5,60 | 6,76 / 5,95 |
| Catálogo YTS: resumen `--text-2` / cifras `--text` sobre `--bg` | 5,91 / 15,31 | 7,34 / 15,29 |
| Catálogo YTS: `i-bolt` encendido `--accent` sobre `--bg`; pista apagada `--ctrl-border` sobre `--bg` (gráficos) | 5,33; 3,45 | 6,77; 4,13 |
| Catálogo YTS: Tráiler `--text` sobre `--surface` / `--surface-2` (puntero) | 16,56 / 14,51 | 14,08 / 12,39 |
| Barra única: activo `--accent` sobre `--accent-soft` (texto 14px y 12px 600; raya inferior de 2px, gráfico) | 5,00 | 5,52 |
| Barra única: reposo `--text-2` sobre `--surface`; contador neutro `--text-2` sobre `--surface-2`; Errores `--on-accent` sobre `--danger` | 6,39; 5,60; 5,90 | 6,76; 5,95; 7,43 |
| Barra única: fondo activo `--accent-soft` frente a `--surface` (no es la única señal: color del texto, peso 600 y raya de 2px) | 1,15 | 1,13 |
| Buscar: X y spinner de pestaña `--text-2` sobre `--bg` / `--surface-2` (puntero); estrella de guardadas `--warning` sobre `--bg` | 5,91 / 5,60; 5,48 | 7,34 / 5,95; 9,65 |
| Pie de la lista: resumen `--text-2` sobre `--bg` | 5,91 | 7,34 |

Al límite: `--up` en claro sobre `--surface-2` (4,45:1) no llega a 4,5. Por eso el texto en `--up` nunca va sobre `--surface-2`: en filas con el puntero encima, las cifras de subida pasan a `--text` (regla `.row:hover .c-up { color: var(--text) }`). `--border` (1,42:1) es solo decorativo; ningún control depende de él para verse. Por lo mismo, el estado «Añadido» del botón de descarga rápida (14.3.1) no usa fondo `--up-soft`: `--up` sobre `--up-soft` da 4,47:1 en claro; va sobre `--surface` con borde e icono `--up`.

El color nunca es la única señal: cada estado lleva icono y texto; ↓/↑ llevan flecha; el contador de Errores lleva número.

### 20.2 Foco y orden de tabulación
- Anillo `--focus` (2px de separación en `--bg` + 2px `--accent`) en todo control con `:focus-visible`.
- Primer elemento del documento: enlace "Saltar al contenido" (lleva a `main#view`; `.sr-only` que se hace visible al enfocarlo, arriba a la izquierda, botón primario).
- Orden: saltar → barra superior (marca, Descargando, Descargado, Compartiendo, Errores, Buscar, Estadísticas, RSS, Ajustes, Atajos de teclado si se ve, Cerrar sesión si se ve; el mismo orden en todos los anchos: en dos filas, la navegación principal de la fila 2 va justo tras la marca, 5) → bandas (sus botones) → contenido. En la Lista: casilla maestra → filas (cada fila: botón de abrir, casilla, Procesar/Reanudar si existen, acciones) → barra de selección → toasts.
- Diálogos y panel superpuesto: foco atrapado; al abrir, foco en el primer campo (Añadir: la zona de soltar; confirmación: Cancelar; procesar: Año si está vacío, si no Categoría; procesar en lote: Categoría; editor de regla: Nombre); al cerrar, vuelve al control que los abrió. `<dialog>` nativo con `showModal()` da el atrapado; el panel lo implementa a mano (Tab/Mayús+Tab ciclan entre su primer y último elemento enfocable).

### 20.3 ARIA y textos alternativos
- Iconos decorativos: `aria-hidden="true"`. Botones solo de icono: `aria-label` + `title` iguales.
- Navegación principal de la barra: enlaces con `aria-current="page"` en el activo (uno solo en toda la barra, 5); el contador va dentro del nombre accesible: "Errores 3".
- Pestañas (panel, RSS, Buscar): `role="tablist"`, `tab`, `tabpanel`, `aria-selected`, `aria-controls`; en Buscar, la X de cada pestaña fuera del orden de tabulación (`tabindex="-1"`, `Supr` la sustituye, 12).
- Barra de progreso: 3.6. Gráfico: 13.2. Interruptores: `role="switch"`. Segmentados: `role="radiogroup"`.
- Regiones vivas: `#toasts` (`polite`; errores `role="alert"`), banda de guardia (`role="alert"`), banda de conexión (`role="status"`), estado de búsqueda (`polite`), "Guardado" en Ajustes (`polite`, región única oculta).
- Las cifras que cambian cada segundo (velocidades, %) no están en regiones vivas.
- `<html lang="es">`. Títulos: un `h1` por pantalla ("Torrents" oculto visualmente en la Lista), `h2` por sección.
- Movimiento reducido: 1.3.

---

## 21. Resumen de interacción de las funciones principales

| Función | Dónde | Pasos |
|---|---|---|
| Añadir | soltar o pegar en cualquier parte; tecla `a`; «Añadir torrent» en Descargando vacío; desde Buscar y RSS | 1 gesto + OK |
| Cambiar de pestaña de la lista | enlaces con contador en la barra superior, en todas las pantallas; teclas `1`–`4` | 1 clic |
| Buscar | destino Buscar de la barra; tecla `/` (nueva búsqueda); cada búsqueda queda como pestaña | escribir + Intro |
| Procesar película | botón visible en cada fila de Descargado; panel (primario); barra de selección en Descargado (lote); tecla `p` en Descargado | 1 clic + elegir ESP/NONESP (y el año si falta, solo de una en una) + Procesar; lo demás, en segundo plano y en cola |
| Pausa / reanudar | icono en la fila (al pasar el puntero); panel; barra de selección; tecla `p` | 1 clic |
| Progreso, velocidad, ETA / ratio | columnas fijas de la fila, cifras tabulares; velocidad total siempre arriba | lectura directa |
| Guardia | banda bajo la barra superior + pestaña Errores con contador rojo | lectura directa |
| Descarga rápida puntual (RSS) | se activa por feed en Ajustes del feed, y en el catálogo YTS con su interruptor (guardado en el navegador); botón Descargar con `i-bolt` en cada novedad o versión | 1 clic (sin diálogo; toast con el resultado) |
| Catálogo YTS | pestaña fija «YTS» de RSS (`#/rss/yts`, filtros en el hash, enlazable) | escribir o elegir filtros (búsqueda a los 400 ms o con Intro) → Descargar en la versión (1 clic + diálogo, o 1 clic con descarga rápida) |

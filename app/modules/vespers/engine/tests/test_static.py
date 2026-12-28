"""Comprueba que la UI estática está completa y sin referencias rotas.

- Cada `src`, `href` e `import` relativo de index.html y de los .js apunta a un
  fichero existente.
- Los `id` de la estructura de docs/UI.md §4 están en index.html.
- Los ficheros de uiextra (search.js, stats.js, rss.js, chart.js) aún no existen:
  router.js los carga con import() y debe tolerarlo.
"""

import re
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parent.parent
STATIC = ROOT / "orxata" / "static"
JS_DIR = STATIC / "js"

INDEX_IDS = ["conn", "guard", "view", "details", "selbar", "toasts", "drop", "add", "confirm", "keys"]

CORE_JS = [
    "api.js",
    "format.js",
    "state.js",
    "router.js",
    "app.js",
    "topbar.js",
    "list.js",
    "details.js",
    "add.js",
    "settings.js",
    "toast.js",
    "keys.js",
    "login.js",
]

LAZY_ALLOWED = {"search.js", "stats.js", "rss.js"}

URL_ATTR = re.compile(r'(?:src|href)\s*=\s*"([^"]+)"')
STATIC_IMPORT = re.compile(r'\bimport\s+(?:[^"\']*?\bfrom\s*)?["\']([^"\']+)["\']')
EXPORT_FROM = re.compile(r'\bexport\s+[^;]*?\bfrom\s*["\']([^"\']+)["\']')
DYNAMIC_IMPORT = re.compile(r'\bimport\s*\(\s*["\']([^"\']+)["\']\s*\)')


def is_external(url):
    return url.startswith(("data:", "http:", "https:", "//", "#", "mailto:", "tel:"))


def local_path(url):
    """Traduce una URL relativa static/... de index.html a una ruta del sistema de ficheros."""
    if url.startswith("static/"):
        return STATIC / url[len("static/"):]
    if url.startswith("/"):
        pytest.fail(f"URL absoluta no esperada: {url}")
    return STATIC / url


def test_index_references_exist():
    html = (STATIC / "index.html").read_text(encoding="utf-8")
    assert URL_ATTR.findall(html), "index.html no referencia ningún recurso"
    for url in URL_ATTR.findall(html):
        if is_external(url):
            continue
        assert local_path(url).is_file(), f"referencia rota en index.html: {url}"


def test_index_has_structure_ids():
    html = (STATIC / "index.html").read_text(encoding="utf-8")
    for element_id in INDEX_IDS:
        assert re.search(rf'id="{re.escape(element_id)}"', html), f"falta el id «{element_id}»"


def test_core_js_files_exist():
    for name in CORE_JS:
        assert (JS_DIR / name).is_file(), f"falta {name}"


# Nombres que son clases CSS, no símbolos del sprite.
ICON_CLASSES = {"i-sm", "i-lg"}


def test_js_icons_exist_in_sprite():
    html = (STATIC / "index.html").read_text(encoding="utf-8")
    sprite = set(re.findall(r'<symbol id="(i-[a-z0-9-]+)"', html))
    assert sprite, "el sprite de index.html no tiene símbolos"
    used = set()
    for js_file in sorted(JS_DIR.glob("*.js")):
        source = js_file.read_text(encoding="utf-8")
        used.update(re.findall(r'"(i-[a-z0-9-]+)"', source))
        used.update(re.findall(r"#(i-[a-z0-9-]+)", source))
    missing = (used - ICON_CLASSES) - sprite
    assert not missing, f"iconos usados en JS que no están en el sprite: {sorted(missing)}"


def test_style_has_hidden_rule():
    css = (STATIC / "style.css").read_text(encoding="utf-8")
    assert re.search(r"\[hidden\]\s*\{[^}]*display:\s*none", css), "falta la regla [hidden]"


def test_js_imports_resolve():
    for js_file in sorted(JS_DIR.glob("*.js")):
        source = js_file.read_text(encoding="utf-8")
        specifiers = []
        for pattern in (STATIC_IMPORT, EXPORT_FROM):
            specifiers.extend(pattern.findall(source))
        for spec in specifiers:
            target = (js_file.parent / spec).resolve()
            assert target.is_file(), f"{js_file.name}: import relativo roto «{spec}»"
        for spec in DYNAMIC_IMPORT.findall(source):
            target = js_file.parent / spec
            if target.is_file():
                continue
            assert Path(spec).name in LAZY_ALLOWED, f"{js_file.name}: import() roto «{spec}»"


# --- top bar navigation (docs/UI.md §5.7) ---------------------------------
#
# ≥1280 icon + text; 640–1279 icon only 44×44; <640 second bar row with
# --topbar-h: 108px. No dropdown. The compact bar applies below 1024px.

TOPBAR_JS = JS_DIR / "topbar.js"

# (accessible label, icon, has text in .topnav-label)
TOPNAV_ITEMS = [
    ("Estadísticas", "i-stats", True),
    ("RSS", "i-rss", True),
    ("Ajustes", "i-settings", True),
    ("Atajos de teclado", "i-keyboard", False),
    ("Cerrar sesión", "i-logout", True),
]


def topnav_block():
    html = (STATIC / "index.html").read_text(encoding="utf-8")
    match = re.search(r'<nav class="topnav"[^>]*>(.*?)</nav>', html, re.S)
    assert match, "index.html no tiene <nav class=\"topnav\">"
    return match.group(0)


def css_media_block(css, query):
    """Contenido de `@media <query> { ... }`, con las llaves equilibradas."""
    start = css.index("@media " + query)
    opening = css.index("{", start)
    depth = 0
    for index in range(opening, len(css)):
        if css[index] == "{":
            depth += 1
        elif css[index] == "}":
            depth -= 1
            if depth == 0:
                return css[opening + 1 : index]
    raise AssertionError(f"el bloque @media {query} no cierra")


def test_topnav_structure():
    nav = topnav_block()
    assert 'aria-label="Secciones"' in nav, "el nav no tiene aria-label «Secciones»"
    for href in ("#/estadisticas", "#/rss", "#/ajustes"):
        assert f'href="{href}"' in nav, f"falta el enlace {href}"
    assert 'aria-haspopup="menu"' not in nav, "la navegación no debe abrir un menú"


def test_topnav_items():
    nav = topnav_block()
    for label, icon_id, visible in TOPNAV_ITEMS:
        assert f'aria-label="{label}"' in nav, f"falta el elemento «{label}»"
        match = re.search(rf'<(?:a|button)[^>]*aria-label="{re.escape(label)}"[^>]*>(.*?)</(?:a|button)>', nav, re.S)
        assert match, f"no se pudo leer el elemento «{label}»"
        block = match.group(0)
        assert f'title="{label}"' in block, f"«{label}» no lleva title"
        assert f'href="#{icon_id}"' in block, f"«{label}» no usa el icono {icon_id}"
        assert 'aria-hidden="true"' in block, f"el icono de «{label}» no es decorativo"
        has_label = 'class="topnav-label"' in block
        assert has_label == visible, f"texto visible inesperado en «{label}»"


def test_topnav_without_dropdown():
    html = (STATIC / "index.html").read_text(encoding="utf-8")
    assert 'id="btn-menu"' not in html, "sigue el botón #btn-menu"
    assert 'id="menu-pop"' not in html, "sigue el desplegable #menu-pop"
    assert 'id="i-menu"' not in html, "sigue el símbolo #i-menu"
    for js_file in sorted(JS_DIR.glob("*.js")):
        source = js_file.read_text(encoding="utf-8")
        for dead in ("btn-menu", "menu-pop", "renderMenu", "onMenuAction", "i-menu"):
            assert dead not in source, f"{js_file.name} conserva código muerto: {dead}"


def test_topbar_js_navigation():
    source = TOPBAR_JS.read_text(encoding="utf-8")
    assert "aria-current" in source, "topbar.js no marca el destino activo"
    assert "activeNav(" in source, "topbar.js no calcula el activo con activeNav"
    assert re.search(r'addEventListener\("hashchange", syncActiveNav\)', source), \
        "topbar.js no recalcula la navegación en hashchange"
    assert re.search(r'addEventListener\("orxata:route", syncActiveNav\)', source), \
        "topbar.js no recalcula la navegación tras montar la pantalla"
    assert '$("nav-logout").hidden = !api.canLogout(session)' in source, \
        "setSession no oculta Cerrar sesión según canLogout"
    assert '"/api/logout"' in source, "topbar.js no cierra sesión con POST /api/logout"
    assert "location.reload" in source, "topbar.js no recarga tras cerrar sesión"
    assert '$("keys").showModal()' in source, "topbar.js no abre dialog#keys"
    assert re.search(r'\$\("keys-close"\)\.addEventListener\("click", \(\) => \$\("keys"\)\.close\(\)\)', source), \
        "topbar.js no cierra dialog#keys desde la X"


def test_keys_slash_goes_to_new_search():
    keys = (JS_DIR / "keys.js").read_text(encoding="utf-8")
    assert re.search(r'key === "/"[^}]*topbar\.focusSearch\(\)', keys), \
        "keys.js no delega la tecla / en topbar.focusSearch()"
    topbar = TOPBAR_JS.read_text(encoding="utf-8")
    assert 'location.hash = "#/buscar/nueva"' in topbar, \
        "focusSearch no navega a #/buscar/nueva"
    assert 'location.hash === "#/buscar/nueva"' in topbar, \
        "focusSearch no enfoca la consulta si ya está en Nueva búsqueda"


def test_css_topnav_base():
    css = (STATIC / "style.css").read_text(encoding="utf-8")
    assert ".topnav {" in css, "falta el bloque .topnav"
    assert ".topnav-label { display: none; }" in css, ".topnav-label debe ocultarse por defecto"
    wide = css_media_block(css, "(min-width: 1600px)")
    assert ".topnav a .topnav-label { display: inline; }" in wide, "las etiquetas deben verse a ≥1600px"


def test_css_topbar_two_rows_until_1440():
    css = (STATIC / "style.css").read_text(encoding="utf-8")
    block = css_media_block(css, "(max-width: 1439px)")
    assert "--topbar-h: 108px;" in block, "falta --topbar-h: 108px en <1440px"
    base = css[css.index(".topbar {"):css.index(".brand {")]
    assert "grid-template-rows: 60px 48px" in base, "la barra base no tiene dos filas"
    assert 'grid-template-areas: "brand . speeds nav" "main main main main"' in base, \
        "la navegación principal no ocupa la fila 2"
    one = css_media_block(css, "(min-width: 1440px)")
    assert "display: flex;" in one, "la barra no pasa a una fila desde 1440px"


def test_css_mainnav_stacked_below_800():
    css = (STATIC / "style.css").read_text(encoding="utf-8")
    block = css_media_block(css, "(max-width: 799px)")
    assert ".mainnav {" in block, "la navegación principal no se apila <800px"
    assert "flex-direction: column;" in block, "los enlaces no van en columna"
    assert ".mainnav .counter, .mainnav a[data-nav=\"buscar\"] .i { order: -1; }" in block, \
        "el contador y la lupa deben ir encima de la etiqueta"


def test_css_topnav_mobile():
    css = (STATIC / "style.css").read_text(encoding="utf-8")
    block = css_media_block(css, "(max-width: 639px)")
    assert "--topbar-h: 108px;" in block, "falta --topbar-h: 108px en móvil"
    assert ".brand-text { display: none; }" in block, "la marca debe ser solo icono en móvil"
    assert "#nav-keys, #nav-logout { display: none; }" in block, \
        "Atajos de teclado y Cerrar sesión deben ocultarse en móvil"
    assert ".topnav { display: flex; gap: 0;" in block, "la secundaria va pegada en móvil"


# --- RSS: carátula, rejilla y descarga rápida (docs/UI.md §14.2–§14.5b) -----

RSS_JS = JS_DIR / "rss.js"
RSSCARD_JS = JS_DIR / "rsscard.js"


def test_sprite_has_bolt_icon():
    html = (STATIC / "index.html").read_text(encoding="utf-8")
    assert re.search(
        r'<symbol id="i-bolt"[^>]*><path d="M13 2\.5L5 13\.5h6l-1 8 8-11h-6z"/></symbol>', html
    ), "falta el símbolo i-bolt con el rayo de 14.3.1"


def test_css_rss_ficha_tokens():
    css = (STATIC / "style.css").read_text(encoding="utf-8")
    for token in (
        "--rss-poster-w: 140px; --rss-poster-h: 210px;",
        "--rss-line-h: 32px;",
        "--rss-poster-icon: 32px;",
        "--rss-line-cols: minmax(250px, 1fr) 96px 88px 72px 64px 96px 164px;",
    ):
        assert token in css, f"falta el token {token}"
    assert "--rss-poster-w: 112px; --rss-poster-h: 168px;" in css, \
        "la carátula de 640–1023px no mide 112×168"
    assert "--rss-line-h: 44px;" in css, \
        "la línea de torrent de tableta y móvil no mide 44px"
    assert ":root { --rss-poster-w: 96px; --rss-poster-h: 144px; }" in css, \
        "la carátula móvil no mide 96×144"
    assert "--rss-poster-w-l:" not in css and "--rss-poster-w-m:" not in css, \
        "siguen los tokens de los escalones de carátula"
    assert "--rss-skel-w:" not in css and "--rss-row2-h:" not in css, \
        "siguen los tokens retirados del esqueleto y de la fila de datos"
    assert "rss-pt-" not in css, "ninguna regla debe usar las clases rss-pt-"
    assert "rss-n-" not in css, "ninguna regla debe usar las clases rss-n-"


def test_css_rss_ficha_grid():
    css = (STATIC / "style.css").read_text(encoding="utf-8")
    assert (
        ".rss-entry { display: grid; grid-template-columns: var(--rss-poster-w) minmax(0, 1fr); "
        "column-gap: var(--rss-poster-gap); padding: var(--sp-3); align-items: start; }" in css
    ), "la ficha no usa la carátula fija y la columna de texto"
    assert (
        "grid-template-columns: calc(var(--rss-poster-w) + var(--rss-poster-gap) - var(--sp-3)) "
        "var(--rss-line-cols);" in css
    ), "la cabecera y el esqueleto no comparten la rejilla de las líneas"
    assert (
        ".rss-entry-main { display: grid; grid-template-rows: auto minmax(0, 1fr) auto; "
        "min-height: var(--rss-poster-h); min-width: 0; }" in css
    ), "la ficha no deja el hueco de sinopsis entre cabecera y líneas"
    assert (
        ".rss-line { display: grid; grid-template-columns: var(--rss-line-cols); "
        "column-gap: var(--sp-3); align-items: center; min-height: var(--rss-line-h);" in css
    ), "la línea de torrent no usa la rejilla común"
    assert ".rss-entry-data { grid-column: 1 / -1; min-width: 0; color: var(--text-2); font-size: var(--fs-sm); line-height: var(--lh-sm);" in css, \
        "la línea de datos no va en --fs-sm/--lh-sm bajo el título"
    assert "background: var(--surface-2); overflow: hidden; }" in css, \
        "la carátula sin imagen no usa --surface-2"
    assert ".rss-skeleton { min-height: calc(var(--rss-poster-h) + 2 * var(--sp-3));" in css, \
        "el esqueleto no mide como una ficha"
    assert ".rss-skel-poster { width: var(--rss-poster-w); height: var(--rss-poster-h); }" in css, \
        "el esqueleto no usa la carátula del punto de ruptura"


def test_css_rss_table_head_aligns_with_lines():
    css = (STATIC / "style.css").read_text(encoding="utf-8")
    head = re.search(r"\.rss-table-head,\s*\.rss-skeleton\s*\{([^}]*)\}", css)
    assert head, "falta la rejilla común de la cabecera y el esqueleto"
    block = head.group(1)
    assert (
        "grid-template-columns: calc(var(--rss-poster-w) + var(--rss-poster-gap) - var(--sp-3)) "
        "var(--rss-line-cols);" in block
    ), "la primera columna de la cabecera no empieza donde la columna de texto de la ficha"
    assert "column-gap: var(--sp-3);" in block, \
        "la cabecera debe usar el mismo gap que las líneas"
    line = re.search(r"\.rss-line\s*\{([^}]*)\}", css)
    assert line and "column-gap: var(--sp-3);" in line.group(1), \
        "la línea de torrent cambió su gap y la cabecera deja de cuadrar"


def test_css_rss_synopsis_slot():
    css = (STATIC / "style.css").read_text(encoding="utf-8")
    assert ".rss-synopsis-slot { position: relative; margin-top: var(--sp-2); min-width: 0; }" in css, \
        "el hueco de sinopsis no es el contenedor posicionado"
    assert "position: absolute; inset: 0; margin: 0; max-width: 75ch;" in css, \
        "la sinopsis no es absoluta dentro del hueco, con 75ch"
    assert "-webkit-line-clamp: var(--rss-syn-lines, 0);" in css, \
        "la sinopsis no se recorta con las líneas que fija rss.js"
    assert "font-size: var(--fs-md); line-height: var(--lh-md);" in css, \
        "la sinopsis no va en --fs-md/--lh-md"
    assert ".rss-entry:hover { background: var(--surface-2); }" in css, \
        "la ficha no comparte el fondo al pasar el puntero"
    assert ".rss-group .rss-synopsis { cursor: default; }" in css, \
        "la sinopsis de un grupo no debe fingir que despliega algo"


def test_css_rss_line_hover_and_mobile():
    css = (STATIC / "style.css").read_text(encoding="utf-8")
    assert "--surface-3: color-mix(in srgb, var(--surface-2) 96%, var(--text));" in css, \
        "falta --surface-3 derivado de --surface-2"
    assert ".rss-line:hover { background: var(--surface-3); }" in css, \
        "la línea señalada no se distingue del resto de la ficha"
    assert ".rss-entry > .rss-poster { grid-row: 1 / -1; }" in css, \
        "la carátula no ocupa el alto de la ficha"
    assert ".rss-entry-mobile { display: none; }" in css, \
        "el marcado móvil debe ocultarse en escritorio"
    assert ".rss-entry-mobile { display: block; padding: var(--sp-3); cursor: pointer; }" in css, \
        "la tarjeta móvil no se pinta a todo el ancho"
    assert ".rss-entry-mobile-body { display: flex; flex-direction: column; gap: 2px; flex: 1; min-width: 0; min-height: var(--rss-poster-h); }" in css, \
        "el cuerpo móvil no reserva el alto de la carátula"
    assert ".rss-version-mobile { display: flex; align-items: center; gap: var(--sp-2); min-height: var(--rss-line-h);" in css, \
        "la línea móvil no mide el alto del punto de ruptura"


def test_rss_js_synopsis_observer():
    source = RSS_JS.read_text(encoding="utf-8")
    assert "synopsisLines" in source, "rss.js no usa la función pura de líneas"
    assert "ResizeObserver" in source, "rss.js no observa el hueco de sinopsis"
    assert 'style.setProperty("--rss-syn-lines"' in source, \
        "rss.js no fija --rss-syn-lines en cada párrafo"
    assert "paragraph.hidden = lines < 1;" in source, \
        "con 0 líneas el párrafo de sinopsis debe ocultarse"


def test_rsscard_js_quick_and_poster():
    source = RSSCARD_JS.read_text(encoding="utf-8")
    assert "i-bolt" in source, "el botón rápido no usa i-bolt"
    assert "aria-disabled" in source, "los estados del botón rápido no usan aria-disabled"
    assert 'film-trigger" data-imdb=' in source, "la carátula no es disparador de la ficha"
    assert "export function synopsisLines" in source, "rsscard.js no exporta synopsisLines"
    assert "export function dataLineText" in source, "rsscard.js no compone la línea de datos"
    assert "function entryHtml(" in source, "falta el único punto de pintado entryHtml"
    assert "posterFit" not in source, "sigue posterFit en rsscard.js"
    assert "rss-pt-" not in source, "siguen las clases rss-pt- en rsscard.js"
    assert 'width="180" height="270"' not in source, "la carátula aún reserva los 180×270 retirados"


def test_rss_js_quick_download_flow():
    source = RSS_JS.read_text(encoding="utf-8")
    assert 'id="feed-settings-quick"' in source, "falta el interruptor «Descarga rápida puntual»"
    assert "feed-settings-quick-error" in source, "falta el hueco de error del interruptor"
    assert "quick_puntual" in source, "el diálogo no envía ni lee quick_puntual"
    assert '"/api/add"' in source, "la descarga rápida no llama a /api/add"
    assert 'kind: "puntual"' in source, "el alta rápida no es puntual"
    assert "rss-quick-badge" in source, "la barra del feed no pinta la insignia «Descarga rápida»"


def test_css_rss_quick_states():
    css = (STATIC / "style.css").read_text(encoding="utf-8")
    assert ".rss-quick-badge {" in css, "falta la insignia «Descarga rápida»"
    for state in (".rss-quick.is-loading", ".rss-quick.is-added", ".rss-quick.is-merged", ".rss-quick.is-error"):
        assert state in css, f"falta el estado {state} del botón de descarga rápida"


def test_rss_history_unread_and_view_storage():
    source = RSS_JS.read_text(encoding="utf-8")
    for token in (
        "/history?offset=",
        "/read",
        "IntersectionObserver",
        "data-mark-all-read",
        "data-load-older",
        "VIEW_STORAGE_PREFIX",
        "parseStoredRssView",
        "serializeRssView",
    ):
        assert token in source, f"rss.js no usa {token}"
    card = RSSCARD_JS.read_text(encoding="utf-8")
    for name in ("defaultRssView", "normalizeRssView", "parseStoredRssView", "serializeRssView"):
        assert f"export function {name}" in card, f"rsscard.js no exporta {name}"
    assert "is-unread" in card and "data-unread-guids" in card, \
        "rsscard.js no marca las entradas sin leer"
    assert "addDestination" in (JS_DIR / "add.js").read_text(encoding="utf-8"), \
        "add.js no decide el destino tras añadir con routes.js"


def test_css_rss_history_and_unread():
    css = (STATIC / "style.css").read_text(encoding="utf-8")
    for selector in (".rss-unread-badge {", ".rss-entry.is-unread {", ".rss-history-foot {"):
        assert selector in css, f"falta {selector}"


# --- Catálogo YTS (docs/UI.md §14.8) ---------------------------------------

YTSCAT_JS = JS_DIR / "ytscat.js"


def test_ytscat_js_exists_and_exports():
    assert YTSCAT_JS.is_file(), "falta ytscat.js"
    source = YTSCAT_JS.read_text(encoding="utf-8")
    for name in (
        "QUALITIES",
        "GENRES",
        "SORTS",
        "MAX_QUERY_LEN",
        "MAX_PAGE",
        "MAX_RATING",
        "SKELETON_BLOCKS",
        "SEARCH_DEBOUNCE_MS",
        "CATALOG_TIMEOUT_MS",
    ):
        assert re.search(rf"export const {name}\b", source), f"ytscat.js no exporta {name}"


def test_rss_js_yts_catalog_flow():
    source = RSS_JS.read_text(encoding="utf-8")
    assert "/api/yts/movies" in source, "el catálogo no pide /api/yts/movies"
    assert "/api/yts/fetch" in source, "la descarga no llama a /api/yts/fetch"
    assert "CATALOG_TIMEOUT_MS" in source, "falta el tiempo máximo del catálogo"
    assert "AbortController" in source, "el catálogo no cancela la petición anterior"
    assert 'data-rss-tab="yts"' in source, "falta la pestaña YTS"
    assert "Catálogo " in source, "la pestaña YTS no lleva el nombre accesible «Catálogo »"
    assert "orxata.ytsQuick" in source, "la descarga rápida no se guarda en localStorage"
    assert "export function update" in source, "rss.js no exporta update(params)"
    assert "rssSectionOf(params)" in source, "rss.js no resuelve la sección con routes.js"


def test_router_uses_routes():
    assert (JS_DIR / "routes.js").is_file(), "falta routes.js"
    router = (JS_DIR / "router.js").read_text(encoding="utf-8")
    assert 'from "./routes.js"' in router, "router.js no importa routes.js"
    assert "routeAction(current, module)" in router, "el enrutador no decide con routeAction"
    assert 'parts[1] === "yts"' in router, "el enrutador no reconoce #/rss/yts"


def test_css_yts_catalog():
    css = (STATIC / "style.css").read_text(encoding="utf-8")
    assert ".yts-filters {" in css, "falta el bloque .yts-filters"
    assert "grid-template-columns: minmax(240px, 1fr) auto 168px 136px 176px;" in css, \
        "faltan las columnas de la barra de filtros en ≥1280px"
    assert ".rss-trailer {" in css, "falta el botón Tráiler"
    assert ".rss-mpa {" in css, "falta la insignia de clasificación"
    assert ".yts-quick-line.is-on .yts-quick-icon { color: var(--accent); }" in css, \
        "el rayo encendido no usa --accent"


# --- Lista: casilla maestra y cabecera de columnas (docs/UI.md §7.3, §7.9) --

LIST_JS = JS_DIR / "list.js"


def test_list_master_checkbox_clears_selection():
    source = LIST_JS.read_text(encoding="utf-8")
    assert re.search(
        r'input\.matches\?\.\("\.row-check, #master-check"\)\).*?'
        r"if \(input\.checked\) selectVisible\(\);\s*else clearSelection\(\);",
        source,
        re.S,
    ), "la casilla maestra debe marcar las visibles y desmarcar con clearSelection"


def test_list_master_checkbox_ignores_collapsed_groups():
    source = LIST_JS.read_text(encoding="utf-8")
    assert re.search(r"function visibleIds\(\) \{.*?!collapsed\.has", source, re.S), \
        "visibleIds debe excluir las filas de los grupos plegados"
    assert re.search(r"masterCheckState\(visibleIds\(\), selection\)", source), \
        "syncMaster debe calcular el estado con visibleIds()"
    assert re.search(r"function selectAll\(\) \{\s*addSelection\(state\.byTab\(activeTab\)\.map", source), \
        "Ctrl+A debe seguir seleccionando todas las filas de la pestaña"
    assert re.search(r"function selectVisible\(\) \{\s*addSelection\(visibleIds\(\)\)", source), \
        "la casilla maestra debe añadir solo las visibles"


def test_list_render_syncs_master_checkbox():
    source = LIST_JS.read_text(encoding="utf-8")
    assert re.search(r"function render\(\) \{.*?\n  syncMaster\(\);", source, re.S), \
        "render() no llama a syncMaster"
    assert re.search(
        r'function syncMaster\(\) \{.*?const box = document\.getElementById\("master-check"\)',
        source,
        re.S,
    ), "syncMaster no actualiza la casilla maestra"


def test_css_list_head_check_fits_header():
    css = (STATIC / "style.css").read_text(encoding="utf-8")
    assert ".list-head .check { height: 100%; }" in css, \
        "falta .list-head .check { height: 100%; } para que la casilla quepa en los 32px"

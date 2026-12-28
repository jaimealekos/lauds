"""Pruebas del módulo config."""

import json

import pytest

from orxata import __version__
from orxata.config import (
    DEFAULT_CONFIG_PATH,
    KINDS,
    MARKER_NAME,
    Config,
    ConfigError,
    PathMap,
    Settings,
    load_config,
    settings_from_dict,
    settings_to_dict,
)


def _write(path, text):
    path.write_text(text, encoding="utf-8")
    return str(path)


def test_constantes():
    assert DEFAULT_CONFIG_PATH == "/volume1/apps/bibliotecario/descargas/config.toml"
    assert KINDS == ("compartir", "puntual")
    assert MARKER_NAME == ".orxata"
    assert __version__ == "0.1.0"


def test_config_por_defecto_y_propiedades():
    cfg = Config()
    assert cfg.share_root == "/volume1/media/.bibliotecario/descargas/compartir"
    assert cfg.temp_root == "/volume1/media/.bibliotecario/descargas/puntual"
    assert cfg.marker_path == "/volume1/media/.bibliotecario/descargas/.orxata"
    assert cfg.db_path == "/volume1/apps/bibliotecario/descargas/estado/orxata.db"
    assert cfg.resume_dir == "/volume1/apps/bibliotecario/descargas/estado/resume"
    assert cfg.plugins_dir == "/volume1/apps/bibliotecario/descargas/estado/plugins"
    assert cfg.session_path == "/volume1/apps/bibliotecario/descargas/estado/session.dat"


def test_load_config_ruta_inexistente_devuelve_por_defecto(tmp_path):
    cfg = load_config(str(tmp_path / "no-existe.toml"))
    assert cfg == Config()
    assert cfg.share_root == "/volume1/media/.bibliotecario/descargas/compartir"


def test_load_config_escalares_y_path_maps(tmp_path):
    toml = _write(
        tmp_path / "config.toml",
        "\n".join(
            [
                'web_port = 9000',
                '[[path_map]]',
                'linux = "/datos"',
                'windows = "F:\\\\"',
                '[[path_map]]',
                'linux = "/mnt/otro"',
                'windows = "G:\\\\"',
                '',
            ]
        ),
    )
    cfg = load_config(toml)
    assert cfg.web_port == 9000
    assert cfg.path_maps == (
        PathMap("/datos", "F:\\"),
        PathMap("/mnt/otro", "G:\\"),
    )
    assert isinstance(cfg.path_maps, tuple)


def test_load_config_usa_variable_de_entorno(tmp_path, monkeypatch):
    toml = _write(tmp_path / "custom.toml", "web_port = 9001\n")
    monkeypatch.setenv("ORXATA_CONFIG", toml)
    assert load_config().web_port == 9001


def test_load_config_las_listas_son_tuplas(tmp_path):
    toml = _write(
        tmp_path / "config.toml",
        'browse_roots = ["/datos", "/mnt/x"]\n'
        'trusted_networks = ["10.0.0.0/8"]\n',
    )
    cfg = load_config(toml)
    assert cfg.browse_roots == ("/datos", "/mnt/x")
    assert cfg.trusted_networks == ("10.0.0.0/8",)
    assert isinstance(cfg.browse_roots, tuple)
    assert isinstance(cfg.trusted_networks, tuple)


def test_load_config_rutas_sin_barra_final(tmp_path):
    toml = _write(
        tmp_path / "config.toml",
        'data_root = "/x/y/"\n'
        'state_dir = "/srv/state/"\n'
        'browse_roots = ["/a/b/"]\n',
    )
    cfg = load_config(toml)
    assert cfg.data_root == "/x/y"
    assert cfg.state_dir == "/srv/state"
    assert cfg.browse_roots == ("/a/b",)


def test_load_config_clave_desconocida(tmp_path):
    toml = _write(tmp_path / "config.toml", "web_prot = 1\n")
    with pytest.raises(ConfigError):
        load_config(toml)


def test_load_config_puerto_fuera_de_rango(tmp_path):
    for value in ("web_port = 70000", "bt_port = 0"):
        toml = _write(tmp_path / "config.toml", value + "\n")
        with pytest.raises(ConfigError):
            load_config(toml)


def test_load_config_red_invalida(tmp_path):
    toml = _write(tmp_path / "config.toml", 'trusted_networks = ["999.0.0.0/8"]\n')
    with pytest.raises(ConfigError):
        load_config(toml)


def test_load_config_ruta_relativa(tmp_path):
    for value in (
        'data_root = "relativo"',
        'browse_roots = ["relativo"]',
    ):
        toml = _write(tmp_path / "config.toml", value + "\n")
        with pytest.raises(ConfigError):
            load_config(toml)


def test_load_config_ruta_vacia(tmp_path):
    for value in ('data_root = ""', 'data_root = "//"'):
        toml = _write(tmp_path / "config.toml", value + "\n")
        with pytest.raises(ConfigError):
            load_config(toml)


def test_load_config_tipo_incorrecto(tmp_path):
    toml = _write(tmp_path / "config.toml", 'web_port = "x"\n')
    with pytest.raises(ConfigError):
        load_config(toml)


def test_load_config_path_map_linux_relativo(tmp_path):
    toml = _write(
        tmp_path / "config.toml",
        '[[path_map]]\nlinux = "relativo"\nwindows = "F:\\\\"\n',
    )
    with pytest.raises(ConfigError):
        load_config(toml)


def test_load_config_toml_mal_formado_menciona_ruta(tmp_path):
    ruta = _write(tmp_path / "config.toml", "web_port = \n")
    with pytest.raises(ConfigError) as exc:
        load_config(ruta)
    assert ruta in str(exc.value)


def test_load_config_log_level_invalido(tmp_path):
    toml = _write(tmp_path / "config.toml", 'log_level = "TRACE"\n')
    with pytest.raises(ConfigError):
        load_config(toml)


def test_load_config_tls_incompleto(tmp_path):
    for value in ('tls_cert = "/x/cert.pem"', 'tls_key = "/x/key.pem"'):
        toml = _write(tmp_path / "config.toml", value + "\n")
        with pytest.raises(ConfigError):
            load_config(toml)


def test_config_por_defecto_subs():
    cfg = Config()
    assert cfg.subs_url == "https://yts-subs.com"
    assert cfg.subs_timeout_s == 20
    assert cfg.subs_sources == ("yts-subs", "opensubtitles", "subdl")
    assert cfg.subs_min_coverage == 0.8
    assert cfg.subs_max_candidates == 5
    assert cfg.path_maps == (
        PathMap("/volume1/media", "\\\\nas\\media"),
        PathMap("/volume2/media2", "\\\\nas\\media2"),
    )


def test_config_por_defecto_yts_url():
    assert Config().yts_url == "https://yts.gg"


def test_config_por_defecto_solo_raiz_escribible():
    assert Config().browse_roots == ("/volume1/media",)


def test_load_config_yts_url_valido(tmp_path):
    toml = _write(tmp_path / "config.toml", 'yts_url = "https://yts.mx/"\n')
    assert load_config(toml).yts_url == "https://yts.mx"


@pytest.mark.parametrize("value", ['yts_url = "ftp://x"', 'yts_url = "yts.gg"'])
def test_load_config_yts_url_invalido(tmp_path, value):
    toml = _write(tmp_path / "config.toml", value + "\n")
    with pytest.raises(ConfigError):
        load_config(toml)


def test_load_config_subs_sources_valido(tmp_path):
    toml = _write(tmp_path / "config.toml", 'subs_sources = ["subdl"]\n')
    cfg = load_config(toml)
    assert cfg.subs_sources == ("subdl",)


@pytest.mark.parametrize(
    "value",
    [
        "subs_sources = []",
        'subs_sources = ["subdl", "subdl"]',
        'subs_sources = ["x"]',
    ],
)
def test_load_config_subs_sources_invalido(tmp_path, value):
    toml = _write(tmp_path / "config.toml", value + "\n")
    with pytest.raises(ConfigError):
        load_config(toml)


@pytest.mark.parametrize(
    "value",
    [
        "subs_min_coverage = 0",
        "subs_min_coverage = 1.5",
        "subs_min_coverage = -0.1",
        "subs_min_coverage = 5",
        "subs_min_coverage = true",
        "subs_max_candidates = 0",
        "subs_max_candidates = -1",
        "subs_max_candidates = true",
    ],
)
def test_load_config_subs_cobertura_y_candidatos_invalidos(tmp_path, value):
    toml = _write(tmp_path / "config.toml", value + "\n")
    with pytest.raises(ConfigError):
        load_config(toml)


@pytest.mark.parametrize(
    "value, coverage, candidates",
    [
        ("subs_min_coverage = 1\n", 1.0, 5),
        ("subs_min_coverage = 0.5\n", 0.5, 5),
        ("subs_max_candidates = 1\n", 0.8, 1),
    ],
)
def test_load_config_subs_cobertura_y_candidatos_validos(
    tmp_path, value, coverage, candidates
):
    toml = _write(tmp_path / "config.toml", value + "\n")
    cfg = load_config(toml)
    assert cfg.subs_min_coverage == coverage
    assert cfg.subs_max_candidates == candidates


def test_load_config_subs_validos(tmp_path):
    toml = _write(
        tmp_path / "config.toml",
        'subs_url = "https://a.b/"\n'
        "subs_timeout_s = 5\n",
    )
    cfg = load_config(toml)
    assert cfg.subs_url == "https://a.b"
    assert cfg.subs_timeout_s == 5


@pytest.mark.parametrize(
    "value",
    [
        'subs_url = "ftp://x"',
        "subs_timeout_s = 0",
    ],
)
def test_load_config_subs_invalidos(tmp_path, value):
    toml = _write(tmp_path / "config.toml", value + "\n")
    with pytest.raises(ConfigError):
        load_config(toml)


@pytest.mark.parametrize(
    "value",
    [
        'movies_esp_root = "/mnt/pelis/ESP"',
        'movies_nonesp_root = "/mnt/pelis/NONESP"',
    ],
)
def test_load_config_rechaza_las_raices_viejas_de_peliculas(tmp_path, value):
    toml = _write(tmp_path / "config.toml", value + "\n")
    with pytest.raises(ConfigError, match="clave desconocida"):
        load_config(toml)


def test_settings_from_dict_solo_cambia_lo_presente():
    base = Settings(up_limit_kib=50, rss_hidden_languages=["tr"])
    nuevo = settings_from_dict({"up_limit_kib": 100}, base)
    assert nuevo.up_limit_kib == 100
    assert nuevo.down_limit_kib == base.down_limit_kib
    assert nuevo.rss_hidden_languages == ["tr"]
    assert nuevo.rss_hidden_languages is not base.rss_hidden_languages
    assert base.up_limit_kib == 50
    assert base.rss_hidden_languages == ["tr"]


def test_settings_from_dict_acepta_int_donde_espera_float():
    nuevo = settings_from_dict({"temp_seed_ratio": 2})
    assert nuevo.temp_seed_ratio == 2.0
    assert isinstance(nuevo.temp_seed_ratio, float)


@pytest.mark.parametrize(
    "data",
    [
        {"default_kind": "x"},
        {"upnp": 1},
        {"down_limit_kib": True},
        {"down_limit_kib": -1},
        {"max_active_downloads": 0},
        {"rss_hidden_languages": ["tr", "tr"]},
        {"clave_rara": 1},
    ],
)
def test_settings_from_dict_valores_invalidos(data):
    with pytest.raises(ValueError):
        settings_from_dict(data)


def test_settings_search_tabs_max_por_defecto():
    assert Settings().search_tabs_max == 20
    assert settings_to_dict(Settings())["search_tabs_max"] == 20


@pytest.mark.parametrize("value", [1, 100])
def test_settings_search_tabs_max_limites_validos(value):
    assert settings_from_dict({"search_tabs_max": value}).search_tabs_max == value


@pytest.mark.parametrize("value", [0, 101, -1, True, "20"])
def test_settings_search_tabs_max_fuera_de_rango(value):
    with pytest.raises(ValueError, match="search_tabs_max"):
        settings_from_dict({"search_tabs_max": value})


def test_settings_ignora_clave_antigua_rss_interval_min():
    nuevo = settings_from_dict({"rss_interval_min": 4, "up_limit_kib": 7})
    assert nuevo.up_limit_kib == 7
    assert not hasattr(nuevo, "rss_interval_min")
    assert "rss_interval_min" not in settings_to_dict(nuevo)


def test_settings_ida_y_vuelta():
    data = {
        "down_limit_kib": 10,
        "temp_seed_ratio": 2.5,
        "rss_hidden_languages": ["tr", "@india"],
        "default_kind": "compartir",
        "min_free_gb": 5,
    }
    ajustes = settings_from_dict(data)
    salida = settings_to_dict(ajustes)
    assert salida["down_limit_kib"] == 10
    assert salida["temp_seed_ratio"] == 2.5
    assert salida["rss_hidden_languages"] == ["tr", "@india"]
    assert salida["default_kind"] == "compartir"
    assert salida["min_free_gb"] == 5
    assert salida["upnp"] is True
    assert settings_from_dict(salida) == ajustes


def test_settings_to_dict_es_json_serializable():
    texto = json.dumps(settings_to_dict(Settings()))
    assert "down_limit_kib" in texto


def test_settings_rss_hidden_languages_por_defecto_vacio():
    assert Settings().rss_hidden_languages == []
    assert settings_to_dict(Settings())["rss_hidden_languages"] == []


def test_settings_rss_hidden_languages_valido_y_normalizado():
    nuevo = settings_from_dict({"rss_hidden_languages": [" TR ", "@India", "hi"]})
    assert nuevo.rss_hidden_languages == ["tr", "@india", "hi"]


@pytest.mark.parametrize(
    "value",
    [
        "tr",
        {"tr": True},
        ["español"],
        ["e"],
        ["abcd"],
        ["@otro"],
        ["tr", "TR"],
        [f"a{chr(97 + i // 26)}{chr(97 + i % 26)}" for i in range(65)],
    ],
)
def test_settings_rss_hidden_languages_invalidos(value):
    with pytest.raises(ValueError, match="rss_hidden_languages"):
        settings_from_dict({"rss_hidden_languages": value})


def test_settings_from_dict_copia_la_lista_de_idiomas():
    base = Settings(rss_hidden_languages=["tr"])
    nuevo = settings_from_dict({"up_limit_kib": 7}, base)
    assert nuevo.rss_hidden_languages == ["tr"]
    assert nuevo.rss_hidden_languages is not base.rss_hidden_languages

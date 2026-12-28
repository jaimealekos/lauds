"""Pruebas del módulo paths."""

import os

import pytest

from orxata.config import Config, PathMap
from orxata.paths import MAX_NAME_LEN, PathError, Paths


@pytest.fixture
def paths(tmp_path):
    cfg = Config(data_root=str(tmp_path), browse_roots=(str(tmp_path),))
    return Paths(cfg)


def test_max_name_len():
    assert MAX_NAME_LEN == 100


def test_share_path(paths, tmp_path):
    assert paths.share_path("Música") == f"{tmp_path}/compartir/Música"


@pytest.mark.parametrize("sub", ["../x", "", "   ", ".oculta", "a/b", "a\\b", ".", "..", "x" * 101])
def test_share_path_nombres_invalidos(paths, sub):
    with pytest.raises(PathError):
        paths.share_path(sub)


def test_share_path_nombre_limite(paths, tmp_path):
    nombre = "x" * MAX_NAME_LEN
    assert paths.share_path(nombre) == f"{tmp_path}/compartir/{nombre}"


def test_list_share_subs(paths, tmp_path):
    root = tmp_path / "compartir"
    root.mkdir()
    (root / "zeta").mkdir()
    (root / "Alfa").mkdir()
    (root / "beta").mkdir()
    (root / ".oculta").mkdir()
    (root / "nota.txt").write_text("x", encoding="utf-8")
    assert paths.list_share_subs() == ["Alfa", "beta", "zeta"]


def test_list_share_subs_sin_raiz(paths):
    assert paths.list_share_subs() == []


def test_list_share_subs_sin_permiso(paths, tmp_path, monkeypatch):
    (tmp_path / "compartir").mkdir()

    def denegado(_):
        raise PermissionError("denegado")

    monkeypatch.setattr(os, "listdir", denegado)
    with pytest.raises(PathError):
        paths.list_share_subs()


def test_ensure_share_sub(paths, tmp_path):
    primera = paths.ensure_share_sub("Nueva")
    assert primera == f"{tmp_path}/compartir/Nueva"
    assert os.path.isdir(primera)
    assert paths.ensure_share_sub("Nueva") == primera


def test_ensure_share_sub_nombre_invalido(paths):
    with pytest.raises(PathError):
        paths.ensure_share_sub("a/b")


def test_validate_dest_dentro(paths, tmp_path):
    destino = tmp_path / "sub" / "x"
    destino.mkdir(parents=True)
    assert paths.validate_dest(str(destino)) == os.path.realpath(str(destino))


def test_validate_dest_no_existe_dentro(paths, tmp_path):
    destino = tmp_path / "todavia-no"
    assert paths.validate_dest(str(destino)) == os.path.realpath(str(destino))


def test_validate_dest_fuera(paths):
    with pytest.raises(PathError):
        paths.validate_dest("/etc")


def test_validate_dest_raiz_sin_permiso_de_escritura(paths, tmp_path, monkeypatch):
    real_access = os.access

    def access(path, mode):
        if mode == os.W_OK and os.path.realpath(path) == os.path.realpath(tmp_path):
            return False
        return real_access(path, mode)

    monkeypatch.setattr("orxata.paths.os.access", access)
    with pytest.raises(PathError, match="permiso para escribir"):
        paths.validate_dest(str(tmp_path / "nueva"))


def test_validate_dest_symlink_fuera(paths, tmp_path):
    enlace = tmp_path / "enlace"
    os.symlink("/etc", enlace)
    with pytest.raises(PathError):
        paths.validate_dest(str(enlace))


def test_is_under(paths, tmp_path):
    root = str(tmp_path)
    assert Paths.is_under(root, root)
    assert Paths.is_under(str(tmp_path / "a"), root)
    assert not Paths.is_under("/etc", root)
    assert not Paths.is_under(root + "x", root)


def test_list_dir_none(paths, tmp_path):
    assert paths.list_dir(None) == {
        "path": None,
        "windows_path": None,
        "parent": None,
        "dirs": [{"name": str(tmp_path), "path": str(tmp_path)}],
    }


def test_list_dir_none_raiz_inexistente(tmp_path):
    cfg = Config(data_root=str(tmp_path), browse_roots=(str(tmp_path / "no-existe"),))
    assert Paths(cfg).list_dir(None)["dirs"] == []


def test_list_dir_raiz_parent_none(paths, tmp_path):
    (tmp_path / "b").mkdir()
    (tmp_path / "A").mkdir()
    (tmp_path / ".oculta").mkdir()
    (tmp_path / "nota.txt").write_text("x", encoding="utf-8")
    real = os.path.realpath(str(tmp_path))
    info = paths.list_dir(str(tmp_path))
    assert info["path"] == real
    assert info["parent"] is None
    assert info["dirs"] == [
        {"name": "A", "path": os.path.join(real, "A")},
        {"name": "b", "path": os.path.join(real, "b")},
    ]


def test_list_dir_subdirectorio_parent(paths, tmp_path):
    sub = tmp_path / "sub"
    sub.mkdir()
    info = paths.list_dir(str(sub))
    assert info["parent"] == os.path.realpath(str(tmp_path))


def test_list_dir_no_existe(paths, tmp_path):
    with pytest.raises(PathError):
        paths.list_dir(str(tmp_path / "no-existe"))


def test_list_dir_sin_permiso(paths, tmp_path, monkeypatch):
    def denegado(_):
        raise PermissionError("denegado")

    monkeypatch.setattr(os, "listdir", denegado)
    with pytest.raises(PathError):
        paths.list_dir(str(tmp_path))


def test_make_dir(paths, tmp_path):
    creada = paths.make_dir(str(tmp_path), "Nueva")
    assert creada == os.path.join(os.path.realpath(str(tmp_path)), "Nueva")
    assert os.path.isdir(creada)


def test_make_dir_nombre_invalido(paths, tmp_path):
    with pytest.raises(PathError):
        paths.make_dir(str(tmp_path), "a/b")


def test_make_dir_parent_fuera(paths):
    with pytest.raises(PathError):
        paths.make_dir("/etc", "x")


def test_to_windows_mapa_mas_largo():
    cfg = Config(
        data_root="/datos/orxata",
        browse_roots=("/datos",),
        path_maps=(PathMap("/datos", "F:\\"), PathMap("/datos/orxata", "O:\\")),
    )
    paths = Paths(cfg)
    assert paths.to_windows("/datos/orxata/a b") == "O:\\a b"
    assert paths.to_windows("/datos/otro") == "F:\\otro"


def test_to_windows_raiz_exacta():
    cfg = Config(
        data_root="/datos/orxata",
        browse_roots=("/datos",),
        path_maps=(PathMap("/datos", "F:\\"),),
    )
    assert Paths(cfg).to_windows("/datos") == "F:\\"


def test_to_windows_por_componentes():
    cfg = Config(data_root="/datos/orxata", browse_roots=("/datos",))
    assert Paths(cfg).to_windows("/datos0/x") is None

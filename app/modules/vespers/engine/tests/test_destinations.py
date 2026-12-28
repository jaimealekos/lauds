"""Pruebas del módulo destinations."""

import errno
import os
import stat

import pytest

from orxata import destinations
from orxata.destinations import (
    Destination,
    DestinationError,
    LocalTarget,
    SmbTarget,
    check,
    open_target,
    shown,
    validate,
)


def _smbc_stat(mode, size):
    """Tupla como la de smbc.Context.stat (orden de os.stat)."""
    return (mode, 0, 0, 1, 0, 0, size, 0, 0, 0)


class FakePaths:
    """Paths falso: solo la traducción a Windows."""

    def __init__(self, mapped=None):
        self.mapped = mapped or {}

    def to_windows(self, path):
        return self.mapped.get(path)


class FakeFile:
    """Fichero en memoria devuelto por el Context falso."""

    def __init__(self, module, url):
        self.module = module
        self.url = url
        self.closed = False

    def write(self, data):
        self.module.writes += 1
        if (
            self.module.write_error is not None
            and self.module.writes >= self.module.write_error
        ):
            raise OSError("fallo samba")
        self.module.files[self.url].extend(data)

    def close(self):
        self.closed = True


class FakeSmbc:
    """Módulo smbc falso: Context con stat, open, mkdir, unlink y rmdir."""

    def __init__(self):
        self.contexts = []
        self.existing = set()
        self.files = {}
        self.stat_error = None
        self.write_error = None
        self.writes = 0
        self.mkdirs = []
        self.unlinks = []
        self.rmdirs = []
        self.renames = []
        outer = self

        class Context:
            def __init__(self, auth_fn):
                self.auth_fn = auth_fn
                self.timeout = None
                outer.contexts.append(self)

            def stat(self, url):
                if outer.stat_error is not None:
                    raise outer.stat_error
                if url in outer.files:
                    return _smbc_stat(stat.S_IFREG | 0o644, len(outer.files[url]))
                if url in outer.existing:
                    return _smbc_stat(stat.S_IFDIR | 0o755, 0)
                raise OSError(errno.ENOENT, "no existe")

            def mkdir(self, url):
                if url in outer.existing:
                    raise OSError(errno.EEXIST, "ya existe")
                outer.mkdirs.append(url)
                outer.existing.add(url)

            def open(self, url, flags, mode):
                outer.existing.add(url)
                outer.files[url] = bytearray()
                return FakeFile(outer, url)

            def unlink(self, url):
                outer.unlinks.append(url)
                outer.existing.discard(url)
                outer.files.pop(url, None)

            def rmdir(self, url):
                outer.rmdirs.append(url)
                outer.existing.discard(url)

            def rename(self, old_url, new_url):
                if old_url not in outer.files:
                    raise OSError(errno.ENOENT, "no existe")
                outer.renames.append((old_url, new_url))
                outer.files[new_url] = outer.files.pop(old_url)

        self.Context = Context


def _dest(kind="local", path="/mnt/pelis", label="Pelis", username="", password=""):
    return Destination(1, label, kind, path, username, password)


@pytest.mark.parametrize(
    "path, expected",
    [
        ("\\\\h\\s\\d", "//h/s/d"),
        ("smb://h/s/d", "//h/s/d"),
        ("//h/s/d/", "//h/s/d"),
    ],
)
def test_validate_normaliza_las_tres_formas_smb(path, expected):
    assert validate("Pelis", "smb", path, "") == ("Pelis", "smb", expected, "")


def test_validate_normaliza_local_y_el_usuario():
    assert validate("  Pelis  ", "local", "/mnt/pelis/ESP/", " usuario ") == (
        "Pelis",
        "local",
        "/mnt/pelis/ESP",
        "usuario",
    )


@pytest.mark.parametrize(
    "label, kind, path, message",
    [
        ("", "local", "/mnt/pelis", "La etiqueta no puede estar vacía."),
        ("x" * 41, "local", "/mnt/pelis", "40"),
        ("Pelis", "ftp", "/mnt/pelis", "tipo de destino"),
        ("Pelis", "local", "pelis", "absoluta"),
        ("Pelis", "smb", "//h", "//servidor/recurso/carpeta"),
        ("Pelis", "smb", "h/s", "//servidor/recurso/carpeta"),
        ("Pelis", "smb", "/mnt/x", "//servidor/recurso/carpeta"),
    ],
)
def test_validate_rechaza_lo_invalido(label, kind, path, message):
    with pytest.raises(DestinationError, match=message):
        validate(label, kind, path, "")


def test_shown_local_usa_el_path_map_y_smb_usa_barras_windows():
    local = _dest()
    assert shown(local, FakePaths({"/mnt/pelis": "\\\\nas\\Pelis"})) == (
        "\\\\nas\\Pelis"
    )
    assert shown(local, FakePaths()) == "/mnt/pelis"

    smb = _dest("smb", "//nas/series/TV")
    assert shown(smb, FakePaths()) == "\\\\nas\\series\\TV"


def test_open_target_local():
    assert isinstance(open_target(_dest()), LocalTarget)


def test_open_target_sin_smbc(monkeypatch):
    def raiser(name):
        raise ImportError("no está")

    monkeypatch.setattr(destinations.importlib, "import_module", raiser)

    with pytest.raises(DestinationError, match="python3-smbc"):
        open_target(_dest("smb", "//h/s"))


def test_localtarget_operaciones(tmp_path, monkeypatch):
    root = tmp_path / "nas"
    root.mkdir()
    target = LocalTarget(str(root))

    assert target.shown == str(root)
    assert target.root_exists() is True
    assert target.exists("2026") is False

    target.makedirs("2026/Peli")
    assert target.exists("2026/Peli") is True

    src = tmp_path / "origen.bin"
    src.write_bytes(b"x" * 10)
    monkeypatch.setattr("orxata.movie.COPY_CHUNK", 4)
    calls = []
    done = target.copy_in(
        str(src), "2026/Peli/origen.bin", 0, 10, lambda d, t: calls.append((d, t))
    )

    assert done == 10
    assert target.size("2026/Peli/origen.bin") == 10
    assert calls[-1] == (10, 10)
    assert (root / "2026" / "Peli" / "origen.bin").read_bytes() == b"x" * 10
    assert not (root / "2026" / "Peli" / "origen.bin.part").exists()

    target.rmtree("2026/Peli")
    assert target.exists("2026/Peli") is False


def test_localtarget_copy_in_escribe_part_y_renombra(tmp_path, monkeypatch):
    root = tmp_path / "nas"
    root.mkdir()
    target = LocalTarget(str(root))
    src = tmp_path / "Peli.mkv"
    src.write_bytes(b"x" * 10)
    seen = []
    real_copy = destinations._copy_file

    def spy(src_path, dst_path, done, total, progress):
        seen.append(dst_path)
        return real_copy(src_path, dst_path, done, total, progress)

    monkeypatch.setattr(destinations, "_copy_file", spy)
    target.copy_in(str(src), "2026/Peli.mkv", 0, 10, None)

    assert seen == [str(root / "2026" / "Peli.mkv.part")]
    assert (root / "2026" / "Peli.mkv").read_bytes() == b"x" * 10
    assert not (root / "2026" / "Peli.mkv.part").exists()


def test_localtarget_try_rename_en_el_mismo_disco(tmp_path):
    root = tmp_path / "nas"
    root.mkdir()
    target = LocalTarget(str(root))
    target.makedirs("2026")
    src = tmp_path / "Peli.mkv"
    src.write_bytes(b"v")

    assert target.try_rename(str(src), "2026/Peli.mkv") is True
    assert (root / "2026" / "Peli.mkv").read_bytes() == b"v"
    assert not src.exists()


def test_localtarget_try_rename_devuelve_false_con_exdev(tmp_path, monkeypatch):
    root = tmp_path / "nas"
    root.mkdir()
    target = LocalTarget(str(root))
    target.makedirs("2026")
    src = tmp_path / "Peli.mkv"
    src.write_bytes(b"v")

    def exdev(source, dest):
        raise OSError(errno.EXDEV, "cross-device")

    monkeypatch.setattr(destinations.os, "rename", exdev)
    assert target.try_rename(str(src), "2026/Peli.mkv") is False


def test_localtarget_try_rename_propaga_otros_errores(tmp_path, monkeypatch):
    root = tmp_path / "nas"
    root.mkdir()
    target = LocalTarget(str(root))
    target.makedirs("2026")
    src = tmp_path / "Peli.mkv"
    src.write_bytes(b"v")

    def lleno(source, dest):
        raise OSError(errno.ENOSPC, "disco lleno")

    monkeypatch.setattr(destinations.os, "rename", lleno)
    with pytest.raises(OSError, match="disco lleno"):
        target.try_rename(str(src), "2026/Peli.mkv")


def test_smbtarget_escribe_urls_codificadas_y_usa_auth(tmp_path, monkeypatch):
    smbc = FakeSmbc()
    smbc.existing.add("smb://nas/series/TV")
    dest = _dest("smb", "//nas/series/TV", username="usuario", password="secreto")
    target = SmbTarget(dest, smbc)
    ctx = smbc.contexts[0]

    assert isinstance(target, SmbTarget)
    assert target.shown == "\\\\nas\\series\\TV"
    assert ctx.timeout == destinations.SMB_TIMEOUT_MS
    assert ctx.auth_fn("nas", "series", "WORK", "x", "y") == (
        "WORK",
        "usuario",
        "secreto",
    )
    assert target.root_exists() is True

    target.makedirs("2026/Peli (2026)")
    assert smbc.mkdirs == [
        "smb://nas/series/TV/2026",
        "smb://nas/series/TV/2026/Peli%20%282026%29",
    ]

    src = tmp_path / "Peli.mkv"
    src.write_bytes(b"x" * 10)
    monkeypatch.setattr("orxata.movie.COPY_CHUNK", 4)
    calls = []
    done = target.copy_in(
        str(src),
        "2026/Peli (2026)/Peli.mkv",
        0,
        10,
        lambda d, t: calls.append((d, t)),
    )

    url = "smb://nas/series/TV/2026/Peli%20%282026%29/Peli.mkv"
    part = url + ".part"
    assert done == 10
    assert calls[-1] == (10, 10)
    assert bytes(smbc.files[url]) == b"x" * 10
    assert part not in smbc.files
    assert smbc.renames == [(part, url)]
    assert target.size("2026/Peli (2026)/Peli.mkv") == 10
    assert "secreto" not in url and "secreto" not in target.shown

    assert target.try_rename(str(src), "2026/Peli (2026)/Peli.mkv") is False
    target.rmtree("2026/Peli (2026)")
    assert smbc.unlinks == [url]
    assert smbc.rmdirs == ["smb://nas/series/TV/2026/Peli%20%282026%29"]


def test_smbtarget_root_inexistente():
    smbc = FakeSmbc()
    target = SmbTarget(_dest("smb", "//nas/series"), smbc)

    assert target.root_exists() is False


def test_smbtarget_anota_el_fichero_antes_de_escribir(tmp_path, monkeypatch):
    smbc = FakeSmbc()
    smbc.existing.add("smb://nas/series")
    target = SmbTarget(_dest("smb", "//nas/series"), smbc)
    src = tmp_path / "Peli.mkv"
    src.write_bytes(b"x" * 10)
    monkeypatch.setattr("orxata.movie.COPY_CHUNK", 4)
    smbc.write_error = 2

    with pytest.raises(OSError, match="fallo samba"):
        target.copy_in(str(src), "2026/Peli/Peli.mkv", 0, 10, None)

    target.rmtree("2026/Peli")

    assert "smb://nas/series/2026/Peli/Peli.mkv.part" in smbc.unlinks


def test_check_local(tmp_path):
    root = tmp_path / "pelis"
    root.mkdir()
    assert check(_dest(path=str(root))) is None

    with pytest.raises(DestinationError, match="No se encuentra"):
        check(_dest(path=str(tmp_path / "no-existe")))


def test_check_local_sin_permiso_de_escritura(tmp_path, monkeypatch):
    root = tmp_path / "pelis"
    root.mkdir()
    real_access = os.access

    def access(path, mode):
        if mode == os.W_OK and os.path.realpath(path) == os.path.realpath(root):
            return False
        return real_access(path, mode)

    monkeypatch.setattr("orxata.destinations.os.access", access)
    with pytest.raises(DestinationError, match="permiso para escribir"):
        check(_dest(path=str(root)))


@pytest.mark.parametrize(
    "error_number, message",
    [
        (errno.EACCES, "Sin permiso"),
        (errno.ECONNREFUSED, "No se puede conectar"),
    ],
)
def test_check_smb_traduce_los_errores(error_number, message):
    smbc = FakeSmbc()
    smbc.stat_error = OSError(error_number, "fallo")

    with pytest.raises(DestinationError, match=message):
        check(_dest("smb", "//nas/series"), smbc)

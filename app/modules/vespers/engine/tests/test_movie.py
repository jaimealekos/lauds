"""Pruebas del módulo movie."""

import errno
import os

import pytest

from orxata.destinations import LocalTarget
from orxata.movie import (
    COPY_CHUNK,
    FLUSH_EVERY,
    VIDEO_EXTS,
    MovieError,
    finalize,
    find_video,
    parse_title_year,
    target_name,
    transfer,
)


def _write(path, data=b"", size=None):
    """Crea el fichero (y sus carpetas) con los bytes o el tamaño pedidos."""
    path.parent.mkdir(parents=True, exist_ok=True)
    if size is not None:
        data = b"x" * size
    path.write_bytes(data)
    return path


def _yts_folder(root):
    """Carpeta de descarga típica de YTS."""
    folder = root / "Peli"
    _write(folder / "Peli.mp4", size=50 * 1024)
    _write(folder / "Peli.srt", data=b"ENGLISH")
    _write(folder / "Subs" / "spa.srt", data=b"SPANISH")
    _write(folder / "Subs" / "English.srt", data=b"ENGLISH2")
    _write(folder / "YTS.jpg", size=100)
    _write(folder / "YTS.txt", data=b"info")
    return folder


def _target(tmp_path, name="nas"):
    root = tmp_path / name
    root.mkdir()
    return root, LocalTarget(str(root))


@pytest.mark.parametrize(
    "name, expected",
    [
        (
            "Tony (2026) [1080p] [WEBRip] [x265] [10bit] [5.1] [YTS.GG - YTS.BZ]",
            ("Tony", 2026),
        ),
        ("Coyote Vs. Acme (2026) [1080p]", ("Coyote Vs. Acme", 2026)),
        (
            "Este.Maldito.Fútbol.Fantasy.2025.WEB-DL.1080P.X265",
            ("Este Maldito Fútbol Fantasy", 2025),
        ),
        ("1917 (2019) [1080p]", ("1917", 2019)),
        ("2001 A Space Odyssey (1968)", ("2001 A Space Odyssey", 1968)),
        ("Película sin año [1080p].mkv", ("Película sin año", None)),
    ],
)
def test_parse_title_year_casos_del_contrato(name, expected):
    assert parse_title_year(name) == expected


def test_parse_title_year_ignora_el_ano_en_la_posicion_cero():
    assert parse_title_year("2001 A Space Odyssey 1968 1080p") == (
        "2001 A Space Odyssey",
        1968,
    )


def test_parse_title_year_sin_parentesis_toma_el_ano_separado():
    assert parse_title_year("Some Movie 1999 1080p") == ("Some Movie", 1999)


def test_parse_title_year_sin_ano_quita_los_bloques():
    assert parse_title_year("Otra Película (1080p) [YTS]") == ("Otra Película", None)


def test_video_exts_son_las_del_contrato():
    assert VIDEO_EXTS == frozenset(
        {".mp4", ".mkv", ".avi", ".m4v", ".mov", ".wmv", ".mpg", ".ts"}
    )


def test_copy_chunk_y_flush_every_son_los_del_contrato():
    assert COPY_CHUNK == 8 * 1024 * 1024
    assert FLUSH_EVERY == 64 * 1024 * 1024


def test_find_video_carpeta_ignora_sample(tmp_path):
    folder = tmp_path / "Peli"
    _write(folder / "Peli.mp4", size=10 * 1024)
    _write(folder / "Sample" / "peli-sample.mp4", size=20 * 1024)
    _write(folder / "cartel.jpg", size=100)
    assert find_video(str(folder)) == str(folder / "Peli.mp4")


def test_find_video_carpeta_toma_el_mas_grande(tmp_path):
    folder = tmp_path / "Peli"
    _write(folder / "a.mkv", size=5 * 1024)
    _write(folder / "b.mkv", size=9 * 1024)
    assert find_video(str(folder)) == str(folder / "b.mkv")


def test_find_video_carpeta_sin_video(tmp_path):
    folder = tmp_path / "Peli"
    _write(folder / "cartel.jpg", size=100)
    with pytest.raises(MovieError, match="No hay ningún vídeo"):
        find_video(str(folder))


def test_find_video_ignora_enlace_roto(tmp_path):
    folder = tmp_path / "Peli"
    folder.mkdir()
    os.symlink(folder / "no-existe.mkv", folder / "Peli.mkv")

    with pytest.raises(MovieError, match="No hay ningún vídeo"):
        find_video(str(folder))


def test_find_video_fichero_valido(tmp_path):
    path = _write(tmp_path / "Peli.mp4", size=10)
    assert find_video(str(path)) == str(path)


def test_find_video_fichero_no_video(tmp_path):
    path = _write(tmp_path / "notas.txt", data=b"hola")
    with pytest.raises(MovieError, match="no es un vídeo"):
        find_video(str(path))


def test_target_name_carpeta_y_fichero(tmp_path):
    folder = tmp_path / "Peli"
    folder.mkdir()
    assert target_name(str(folder), str(folder / "x.mp4")) == "Peli"
    video = tmp_path / "Película.mkv"
    assert target_name(str(video), str(video)) == "Película"


def test_finalize_carpeta_yts(tmp_path):
    folder = _yts_folder(tmp_path / "origen")
    sub = str(folder / "Subs" / "spa.srt")
    root, target = _target(tmp_path)

    dest_rel = finalize(str(folder), str(folder / "Peli.mp4"), sub, target, 2026)

    assert dest_rel == "2026/Peli"
    dest_dir = root / "2026" / "Peli"
    assert sorted(os.listdir(dest_dir)) == ["Peli.mp4", "Peli.srt"]
    with open(os.path.join(dest_dir, "Peli.srt"), "rb") as handle:
        assert handle.read() == b"SPANISH"
    assert not folder.exists()
    assert (root / "2026").is_dir()


def test_finalize_video_en_subcarpeta(tmp_path):
    folder = tmp_path / "origen" / "Peli"
    _write(folder / "Video" / "Peli.mkv", size=30 * 1024)
    sub = _write(tmp_path / "subs" / "spa.srt", data=b"SPA")
    root, target = _target(tmp_path)

    dest_rel = finalize(
        str(folder), str(folder / "Video" / "Peli.mkv"), str(sub), target, 2026
    )

    assert dest_rel == "2026/Peli"
    assert sorted(os.listdir(root / "2026" / "Peli")) == ["Peli.mkv", "Peli.srt"]
    assert not (root / "2026" / "Peli" / "Video").exists()


def test_finalize_fichero_suelto(tmp_path):
    video = _write(tmp_path / "origen" / "Peli.mkv", size=20 * 1024)
    sub = _write(tmp_path / "subs" / "spa.srt", data=b"SPA")
    root, target = _target(tmp_path)

    dest_rel = finalize(str(video), str(video), str(sub), target, 2026)

    assert dest_rel == "2026/Peli"
    assert sorted(os.listdir(root / "2026" / "Peli")) == ["Peli.mkv", "Peli.srt"]
    with open(root / "2026" / "Peli" / "Peli.srt", "rb") as handle:
        assert handle.read() == b"SPA"
    assert not video.exists()


def test_finalize_raiz_inexistente_no_toca_origen(tmp_path):
    folder = _yts_folder(tmp_path / "origen")
    before = sorted(os.listdir(folder))
    target = LocalTarget(str(tmp_path / "no_existe"))

    with pytest.raises(MovieError, match="encendido el NAS"):
        finalize(
            str(folder),
            str(folder / "Peli.mp4"),
            str(folder / "Subs" / "spa.srt"),
            target,
            2026,
        )

    assert sorted(os.listdir(folder)) == before
    assert not (tmp_path / "no_existe").exists()


def test_finalize_destino_existente_no_toca_origen(tmp_path):
    folder = _yts_folder(tmp_path / "origen")
    before = sorted(os.listdir(folder))
    root, target = _target(tmp_path)
    (root / "2026" / "Peli").mkdir(parents=True)

    with pytest.raises(MovieError, match="no se ha tocado nada"):
        finalize(
            str(folder),
            str(folder / "Peli.mp4"),
            str(folder / "Subs" / "spa.srt"),
            target,
            2026,
        )

    assert sorted(os.listdir(folder)) == before


def test_finalize_sin_subtitulo_no_toca_origen(tmp_path):
    folder = _yts_folder(tmp_path / "origen")
    before = sorted(os.listdir(folder))
    _, target = _target(tmp_path)

    with pytest.raises(MovieError, match="No se encuentra el subtítulo"):
        finalize(
            str(folder),
            str(folder / "Peli.mp4"),
            str(tmp_path / "nada.srt"),
            target,
            2026,
        )

    assert sorted(os.listdir(folder)) == before
    assert not (tmp_path / "nas" / "2026").exists()


def _rename_falla(exc):
    def rename(source, dest):
        raise exc

    return rename


def _rename_exdev(source, dest):
    raise OSError(errno.EXDEV, "cross-device")


def test_finalize_fallo_de_movimiento_en_carpeta(tmp_path, monkeypatch):
    folder = _yts_folder(tmp_path / "origen")
    root, target = _target(tmp_path)

    monkeypatch.setattr(os, "rename", _rename_falla(OSError("disco lleno")))
    with pytest.raises(MovieError, match="No se pudo mover"):
        finalize(
            str(folder),
            str(folder / "Peli.mp4"),
            str(folder / "Subs" / "spa.srt"),
            target,
            2026,
        )

    assert folder.exists()
    assert (folder / "Peli.mp4").exists()
    assert not (root / "2026" / "Peli").exists()


def test_finalize_fallo_de_movimiento_en_fichero(tmp_path, monkeypatch):
    video = _write(tmp_path / "origen" / "Peli.mkv", size=20 * 1024)
    sub = _write(tmp_path / "subs" / "spa.srt", data=b"SPA")
    root, target = _target(tmp_path)

    monkeypatch.setattr(os, "rename", _rename_falla(OSError("disco lleno")))
    with pytest.raises(MovieError, match="No se pudo mover"):
        finalize(str(video), str(video), str(sub), target, 2026)

    assert video.exists()
    assert not (root / "2026" / "Peli").exists()


def test_finalize_movimiento_completo_en_carpeta_conserva_destino(
    tmp_path, monkeypatch
):
    folder = _yts_folder(tmp_path / "origen")
    root, target = _target(tmp_path)
    dest_dir = root / "2026" / "Peli"

    def falla(_path):
        raise OSError("no se pudo borrar el resto")

    monkeypatch.setattr("orxata.movie._remove_origin", falla)
    with pytest.raises(MovieError, match="Copiado a"):
        finalize(
            str(folder),
            str(folder / "Peli.mp4"),
            str(folder / "Subs" / "spa.srt"),
            target,
            2026,
        )

    assert dest_dir.exists()
    assert (dest_dir / "Peli.mp4").exists()


def test_finalize_movimiento_completo_en_fichero_conserva_destino(
    tmp_path, monkeypatch
):
    video = _write(tmp_path / "origen" / "Peli.mkv", size=20 * 1024)
    sub = _write(tmp_path / "subs" / "spa.srt", data=b"SPA")
    root, target = _target(tmp_path)
    dest_dir = root / "2026" / "Peli"

    def falla(_path):
        raise OSError("no se pudo borrar el origen")

    monkeypatch.setattr("orxata.movie._remove_origin", falla)
    with pytest.raises(MovieError, match="Copiado a"):
        finalize(str(video), str(video), str(sub), target, 2026)

    assert dest_dir.exists()
    assert (dest_dir / "Peli.mkv").exists()


def test_finalize_entre_discos_carpeta_copia_por_trozos(tmp_path, monkeypatch):
    folder = tmp_path / "origen"
    video = _write(folder / "Peli.mp4", data=b"v" * (10 * 1024))
    _write(folder / "Peli.srt", data=b"ENGLISH")
    sub = _write(folder / "Subs" / "spa.srt", data=b"s" * 10)
    root, target = _target(tmp_path)

    monkeypatch.setattr(os, "rename", _rename_exdev)
    monkeypatch.setattr("orxata.movie.COPY_CHUNK", 1024)
    calls = []
    dest_rel = finalize(
        str(folder),
        str(video),
        str(sub),
        target,
        2026,
        progress=lambda copied, total: calls.append((copied, total)),
    )

    dest_dir = root / "2026" / "origen"
    assert dest_rel == "2026/origen"
    assert sorted(os.listdir(dest_dir)) == ["Peli.mp4", "Peli.srt"]
    with open(os.path.join(dest_dir, "Peli.srt"), "rb") as handle:
        assert handle.read() == b"s" * 10
    assert not folder.exists()
    total = 10 * 1024 + 10
    assert len(calls) >= 10
    assert calls == sorted(calls)
    assert calls[-1] == (total, total)


def test_finalize_entre_discos_fichero_suelto(tmp_path, monkeypatch):
    video = _write(tmp_path / "origen" / "Peli.mkv", size=10 * 1024)
    sub = _write(tmp_path / "subs" / "spa.srt", data=b"SPA")
    root, target = _target(tmp_path)

    monkeypatch.setattr(os, "rename", _rename_exdev)
    calls = []
    dest_rel = finalize(
        str(video),
        str(video),
        str(sub),
        target,
        2026,
        progress=lambda copied, total: calls.append((copied, total)),
    )

    assert dest_rel == "2026/Peli"
    assert sorted(os.listdir(root / "2026" / "Peli")) == ["Peli.mkv", "Peli.srt"]
    assert not video.exists()
    assert calls[-1][0] == calls[-1][1]


def test_finalize_mismo_disco_no_avisa(tmp_path):
    folder = _yts_folder(tmp_path / "origen")
    _, target = _target(tmp_path)
    calls = []

    finalize(
        str(folder),
        str(folder / "Peli.mp4"),
        str(folder / "Subs" / "spa.srt"),
        target,
        2026,
        progress=lambda copied, total: calls.append((copied, total)),
    )

    assert calls == []


def test_finalize_entre_discos_fallo_de_copia_deshace(tmp_path, monkeypatch):
    folder = _yts_folder(tmp_path / "origen")
    root, target = _target(tmp_path)
    dest_dir = root / "2026" / "Peli"

    monkeypatch.setattr(os, "rename", _rename_exdev)

    def falla(src, dst, done, total, progress):
        raise OSError("copia rota")

    monkeypatch.setattr("orxata.destinations._copy_file", falla)
    with pytest.raises(MovieError, match="No se pudo mover"):
        finalize(
            str(folder),
            str(folder / "Peli.mp4"),
            str(folder / "Subs" / "spa.srt"),
            target,
            2026,
        )

    assert folder.exists()
    assert (folder / "Peli.mp4").exists()
    assert not dest_dir.exists()


def test_finalize_entre_discos_verifica_el_tamano(tmp_path, monkeypatch):
    folder = _yts_folder(tmp_path / "origen")
    root, target = _target(tmp_path)
    dest_dir = root / "2026" / "Peli"

    monkeypatch.setattr(os, "rename", _rename_exdev)

    def copia_truncada(src, dst, done, total, progress):
        # Copia menos bytes de los que pesa el origen, sin lanzar.
        with open(dst, "wb") as handle:
            handle.write(b"x")
        return done + 1

    monkeypatch.setattr("orxata.destinations._copy_file", copia_truncada)
    with pytest.raises(MovieError, match="No se pudo mover"):
        finalize(
            str(folder),
            str(folder / "Peli.mp4"),
            str(folder / "Subs" / "spa.srt"),
            target,
            2026,
        )

    assert folder.exists()
    assert (folder / "Peli.mp4").exists()
    assert not dest_dir.exists()


def test_finalize_entre_discos_fallo_al_borrar_conserva_destino(tmp_path, monkeypatch):
    folder = _yts_folder(tmp_path / "origen")
    root, target = _target(tmp_path)
    dest_dir = root / "2026" / "Peli"

    monkeypatch.setattr(os, "rename", _rename_exdev)

    def falla(_path):
        raise OSError("no se pudo borrar el resto")

    monkeypatch.setattr("orxata.movie._remove_origin", falla)
    with pytest.raises(MovieError, match="Copiado a"):
        finalize(
            str(folder),
            str(folder / "Peli.mp4"),
            str(folder / "Subs" / "spa.srt"),
            target,
            2026,
        )

    assert (dest_dir / "Peli.mp4").exists()
    assert (dest_dir / "Peli.srt").exists()
    assert folder.exists()


def test_transfer_rename_en_el_mismo_disco(tmp_path):
    folder = tmp_path / "origen" / "Peli"
    video = _write(folder / "Peli.mkv", size=10)
    sub = _write(folder / "Peli.srt", data=b"SPA")
    root, target = _target(tmp_path)

    transfer(
        str(folder),
        [(str(video), "Peli.mkv"), (str(sub), "Peli.srt")],
        target,
        "2026/Peli",
    )

    assert sorted(os.listdir(root / "2026" / "Peli")) == ["Peli.mkv", "Peli.srt"]
    assert not folder.exists()


class CopyTarget(LocalTarget):
    """Target local que nunca renombra: obliga a copiar."""

    def __init__(self, path, calls=None):
        super().__init__(path)
        self.calls = calls if calls is not None else []

    def try_rename(self, src, rel):
        return False

    def copy_in(self, src, rel, done, total, progress):
        self.calls.append((os.path.basename(src), total))
        return super().copy_in(src, rel, done, total, progress)


def test_transfer_copia_por_trozos_y_borra_el_origen(tmp_path, monkeypatch):
    folder = tmp_path / "origen" / "Peli"
    video = _write(folder / "Peli.mkv", size=10)
    sub = _write(folder / "Peli.srt", data=b"SPA")
    root = tmp_path / "nas"
    root.mkdir()
    calls = []
    target = CopyTarget(str(root), calls)
    progress = []
    monkeypatch.setattr("orxata.movie.COPY_CHUNK", 4)

    transfer(
        str(folder),
        [(str(video), "Peli.mkv"), (str(sub), "Peli.srt")],
        target,
        "2026/Peli",
        progress=lambda done, total: progress.append((done, total)),
    )

    assert sorted(os.listdir(root / "2026" / "Peli")) == ["Peli.mkv", "Peli.srt"]
    assert not folder.exists()
    assert [name for name, _total in calls] == ["Peli.mkv", "Peli.srt"]
    assert progress[-1] == (13, 13)


def test_transfer_fallo_a_media_copia_deja_el_origen(tmp_path, monkeypatch):
    folder = tmp_path / "origen" / "Peli"
    video = _write(folder / "Peli.mkv", size=10)
    sub = _write(folder / "Peli.srt", data=b"SPA")
    root = tmp_path / "nas"
    root.mkdir()
    target = CopyTarget(str(root))

    def falla(src, dst, done, total, progress):
        raise OSError("copia rota")

    monkeypatch.setattr("orxata.destinations._copy_file", falla)
    with pytest.raises(MovieError, match="No se pudo mover"):
        transfer(
            str(folder),
            [(str(video), "Peli.mkv"), (str(sub), "Peli.srt")],
            target,
            "2026/Peli",
        )

    assert (folder / "Peli.mkv").exists()
    assert (folder / "Peli.srt").exists()
    assert not (root / "2026" / "Peli").exists()


def test_transfer_destino_existente_no_toca_nada(tmp_path):
    folder = tmp_path / "origen" / "Peli"
    video = _write(folder / "Peli.mkv", size=10)
    root, target = _target(tmp_path)
    (root / "2026" / "Peli").mkdir(parents=True)

    with pytest.raises(MovieError, match="no se ha tocado nada"):
        transfer(str(folder), [(str(video), "Peli.mkv")], target, "2026/Peli")

    assert video.exists()


def test_transfer_raiz_inexistente(tmp_path):
    video = _write(tmp_path / "Peli.mkv", size=10)
    target = LocalTarget(str(tmp_path / "no_existe"))

    with pytest.raises(MovieError, match="encendido el NAS"):
        transfer(str(video), [(str(video), "Peli.mkv")], target, "2026/Peli")


class FailingRenameTarget(LocalTarget):
    """Renombra el primer fichero y falla con el segundo."""

    def __init__(self, path):
        super().__init__(path)
        self.calls = 0

    def try_rename(self, src, rel):
        self.calls += 1
        if self.calls == 2:
            raise OSError("disco lleno")
        return super().try_rename(src, rel)


def test_transfer_deshace_los_renombrados_si_falla_uno(tmp_path):
    folder = tmp_path / "origen" / "Peli"
    video = _write(folder / "Peli.mkv", size=10)
    sub = _write(folder / "Peli.srt", data=b"SPA")
    root = tmp_path / "nas"
    root.mkdir()
    target = FailingRenameTarget(str(root))

    with pytest.raises(MovieError, match="Sigue en"):
        transfer(
            str(folder),
            [(str(video), "Peli.mkv"), (str(sub), "Peli.srt")],
            target,
            "2026/Peli",
        )

    assert video.exists()
    assert sub.exists()
    assert not (root / "2026" / "Peli").exists()


class LateExdevTarget(LocalTarget):
    """Renombra el primer fichero y dice EXDEV en el siguiente."""

    def __init__(self, path):
        super().__init__(path)
        self.calls = 0

    def try_rename(self, src, rel):
        self.calls += 1
        if self.calls == 2:
            return False
        return super().try_rename(src, rel)


def test_transfer_posterior_exdev_deshace_antes_de_copiar(tmp_path, monkeypatch):
    folder = tmp_path / "origen" / "Peli"
    video = _write(folder / "Peli.mkv", size=10)
    sub = _write(folder / "Peli.srt", data=b"SPA")
    root = tmp_path / "nas"
    root.mkdir()
    target = LateExdevTarget(str(root))

    def falla(src, dst, done, total, progress):
        raise OSError("copia rota")

    monkeypatch.setattr("orxata.destinations._copy_file", falla)
    with pytest.raises(MovieError, match="No se pudo mover"):
        transfer(
            str(folder),
            [(str(video), "Peli.mkv"), (str(sub), "Peli.srt")],
            target,
            "2026/Peli",
        )

    # El vídeo ya renombrado vuelve al origen antes de copiar: no se pierde.
    assert video.exists()
    assert sub.exists()
    assert not (root / "2026" / "Peli").exists()


def test_transfer_posterior_exdev_copia_todo(tmp_path):
    folder = tmp_path / "origen" / "Peli"
    video = _write(folder / "Peli.mkv", size=10)
    sub = _write(folder / "Peli.srt", data=b"SPA")
    root = tmp_path / "nas"
    root.mkdir()
    target = LateExdevTarget(str(root))

    transfer(
        str(folder),
        [(str(video), "Peli.mkv"), (str(sub), "Peli.srt")],
        target,
        "2026/Peli",
    )

    assert sorted(os.listdir(root / "2026" / "Peli")) == ["Peli.mkv", "Peli.srt"]
    assert not folder.exists()


class StuckUndoTarget(LocalTarget):
    """Renombra el primero, falla con el segundo y no puede deshacer."""

    def __init__(self, path):
        super().__init__(path)
        self.calls = 0

    def try_rename(self, src, rel):
        self.calls += 1
        if self.calls == 2:
            raise OSError("disco lleno")
        return super().try_rename(src, rel)

    def undo_rename(self, rel, src):
        raise OSError("sin permiso")


def test_transfer_avisa_donde_quedan_si_no_puede_deshacer(tmp_path):
    folder = tmp_path / "origen" / "Peli"
    video = _write(folder / "Peli.mkv", size=10)
    sub = _write(folder / "Peli.srt", data=b"SPA")
    root = tmp_path / "nas"
    root.mkdir()
    target = StuckUndoTarget(str(root))

    with pytest.raises(MovieError) as info:
        transfer(
            str(folder),
            [(str(video), "Peli.mkv"), (str(sub), "Peli.srt")],
            target,
            "2026/Peli",
        )

    message = str(info.value)
    assert "Quedaron en" in message
    assert str(root / "2026" / "Peli") in message
    assert f"Sigue en {folder}" not in message
    assert not video.exists()
    assert (root / "2026" / "Peli" / "Peli.mkv").exists()
    assert sub.exists()


class NoCleanTarget(LocalTarget):
    """No puede borrar la copia a medias."""

    def rmtree(self, rel):
        raise OSError("no se pudo borrar")


def test_transfer_avisa_de_restos_si_no_puede_limpiar(tmp_path, monkeypatch):
    folder = tmp_path / "origen" / "Peli"
    video = _write(folder / "Peli.mkv", size=10)
    root = tmp_path / "nas"
    root.mkdir()
    target = NoCleanTarget(str(root))

    monkeypatch.setattr(os, "rename", _rename_falla(OSError("disco lleno")))
    with pytest.raises(MovieError, match="Quedan restos en"):
        transfer(str(folder), [(str(video), "Peli.mkv")], target, "2026/Peli")


class NoMakedirsTarget(LocalTarget):
    """No puede crear las carpetas del destino."""

    def makedirs(self, rel):
        raise OSError("sin permiso")


def test_transfer_fallo_al_crear_carpetas_es_movieerror(tmp_path):
    folder = tmp_path / "origen" / "Peli"
    video = _write(folder / "Peli.mkv", size=10)
    root = tmp_path / "nas"
    root.mkdir()
    target = NoMakedirsTarget(str(root))

    with pytest.raises(MovieError, match="No se pudo mover"):
        transfer(str(folder), [(str(video), "Peli.mkv")], target, "2026/Peli")


def test_transfer_fallo_al_medir_el_origen_limpia_el_destino(tmp_path, monkeypatch):
    folder = tmp_path / "origen" / "Peli"
    video = _write(folder / "Peli.mkv", size=10)
    root = tmp_path / "nas"
    root.mkdir()
    target = CopyTarget(str(root))
    real_getsize = os.path.getsize

    def getsize(path):
        if path == str(video):
            raise OSError("medida rota")
        return real_getsize(path)

    monkeypatch.setattr("orxata.movie.os.path.getsize", getsize)
    with pytest.raises(MovieError, match="No se pudo mover"):
        transfer(str(folder), [(str(video), "Peli.mkv")], target, "2026/Peli")

    assert video.exists()
    assert not (root / "2026" / "Peli").exists()


# --- allow_existing (segunda temporada de una serie) ----------------------


def test_transfer_allow_existing_conserva_la_temporada_anterior(tmp_path):
    folder = tmp_path / "origen"
    video = _write(folder / "Serie - S02E01.mkv", size=10)
    root, target = _target(tmp_path)
    _write(root / "Serie (2026)" / "Season 01" / "Serie - S01E01.mkv", data=b"vieja")

    transfer(
        str(folder),
        [(str(video), "Season 02/Serie - S02E01.mkv")],
        target,
        "Serie (2026)",
        allow_existing=True,
    )

    assert (root / "Serie (2026)" / "Season 01" / "Serie - S01E01.mkv").read_bytes() == b"vieja"
    assert (root / "Serie (2026)" / "Season 02" / "Serie - S02E01.mkv").exists()
    assert not folder.exists()


def test_transfer_allow_existing_rechaza_un_fichero_final_existente(tmp_path):
    folder = tmp_path / "origen"
    video = _write(folder / "Serie - S01E01.mkv", size=10)
    root, target = _target(tmp_path)
    _write(root / "Serie (2026)" / "Season 01" / "Serie - S01E01.mkv", data=b"otra")

    with pytest.raises(MovieError, match="Ya existe") as info:
        transfer(
            str(folder),
            [(str(video), "Season 01/Serie - S01E01.mkv")],
            target,
            "Serie (2026)",
            allow_existing=True,
        )

    assert "Season 01/Serie - S01E01.mkv" in str(info.value)
    assert video.exists()


def test_transfer_allow_existing_fallo_borra_solo_lo_creado(tmp_path, monkeypatch):
    folder = tmp_path / "origen"
    video = _write(folder / "Serie - S02E01.mkv", size=10)
    root = tmp_path / "nas"
    root.mkdir()
    target = CopyTarget(str(root))
    previa = _write(
        root / "Serie (2026)" / "Season 01" / "Serie - S01E01.mkv", data=b"vieja"
    )

    def falla(src, dst, done, total, progress):
        _write(Path(dst), data=b"a medias")
        raise OSError("copia rota")

    monkeypatch.setattr("orxata.destinations._copy_file", falla)
    with pytest.raises(MovieError, match="No se pudo mover"):
        transfer(
            str(folder),
            [(str(video), "Season 02/Serie - S02E01.mkv")],
            target,
            "Serie (2026)",
            allow_existing=True,
        )

    assert previa.read_bytes() == b"vieja"
    assert not (root / "Serie (2026)" / "Season 02").exists()
    assert video.exists()

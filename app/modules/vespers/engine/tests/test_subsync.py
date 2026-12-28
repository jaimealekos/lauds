"""Pruebas del módulo subsync (sin ffmpeg real salvo la última sección)."""

from __future__ import annotations

import io
import shutil
import subprocess
from pathlib import Path

import numpy as np
import pytest

from orxata import subsync
from orxata.subsync import (
    FRAME_RATE,
    MIN_CONFIDENCE,
    SCALES,
    SyncError,
    align,
    best_offset,
    default_speech,
    parse_srt,
    render_srt,
    subtitle_signal,
    sync,
)

FFMPEG = shutil.which("ffmpeg")


def _random_segments(length: int, seed: int):
    """Señal de voz 0/1 con tramos aleatorios y las entradas correspondientes."""
    rng = np.random.default_rng(seed)
    signal = np.zeros(length, dtype=np.float32)
    cues: list[tuple[float, float, str]] = []
    position = 0
    while position < length:
        position += int(rng.integers(10, 200))
        if position >= length:
            break
        end = min(length, position + int(rng.integers(20, 300)))
        signal[position:end] = 1.0
        cues.append((position / FRAME_RATE, end / FRAME_RATE, f"linea {len(cues)}"))
        position = end
    return signal, cues


def _write_srt(path: Path, cues) -> None:
    path.write_bytes(render_srt(cues))


# --- parse_srt -------------------------------------------------------------


def test_parse_srt_bom_crlf_punto_y_bloque_roto():
    data = (
        "\ufeff1\r\n00:00:01,000 --> 00:00:02.500\r\nHola\r\nMundo\r\n\r\n"
        "2\r\n01:02:03,000 --> 01:02:02,000\r\nroto\r\n\r\n"
        "3\r\n99:00:00,000 --> 99:00:01,000\r\nválido\r\n"
    ).encode("utf-8")

    assert parse_srt(data) == [
        (1.0, 2.5, "Hola\nMundo"),
        (356400.0, 356401.0, "válido"),
    ]


def test_parse_srt_cp1252_con_enie():
    data = "1\r\n00:00:01,000 --> 00:00:02,000\r\nmañana\r\n".encode("cp1252")

    assert parse_srt(data) == [(1.0, 2.0, "mañana")]


def test_parse_srt_bytes_cp1252_indefinidos_no_lanza():
    data = b"1\r\n00:00:01,000 --> 00:00:02,000\r\n\x81\x8d\r\n"

    cues = parse_srt(data)

    assert len(cues) == 1
    assert cues[0][:2] == (1.0, 2.0)


def test_parse_srt_horas_de_una_cifra():
    data = b"1\r\n0:00:01,000 --> 0:00:02,000\r\nx\r\n"

    assert parse_srt(data) == [(1.0, 2.0, "x")]


def test_parse_srt_sin_linea_de_tiempos():
    assert parse_srt(b"1\r\nno hay tiempos\r\n\r\n2\r\nmas texto\r\n") == []


# --- render_srt ------------------------------------------------------------


def test_render_srt_roundtrip():
    data = (
        "1\r\n00:00:01,000 --> 00:00:02,500\r\nHola\r\nMundo\r\n\r\n"
        "2\r\n00:00:03,000 --> 00:00:04,000\r\nAdiós\r\n"
    ).encode("utf-8")
    cues = parse_srt(data)
    out = render_srt(cues)

    assert parse_srt(out) == cues
    assert out.endswith(b"\r\n")
    assert not out.startswith(b"\xef\xbb\xbf")


def test_render_srt_numera_recorta_y_omite():
    cues = [
        (-1.0, 0.5, "a"),
        (1.0, 1.0, "b"),
        (2.0, 3.0, "c"),
    ]

    out = render_srt(cues).decode("utf-8")

    assert "1\r\n00:00:00,000 --> 00:00:00,500\r\na" in out
    assert "2\r\n00:00:02,000 --> 00:00:03,000\r\nc" in out
    assert "b" not in out


def test_render_srt_vacio():
    assert render_srt([]) == b""


# --- subtitle_signal -------------------------------------------------------


def test_subtitle_signal_marca_y_recorta():
    signal = subtitle_signal([(0.5, 1.0, "x"), (2.0, 5.0, "y")], 300, 1.0)

    assert signal.dtype == np.float32
    assert signal[50:100].all()
    assert signal[:50].sum() == 0
    assert signal[200:300].all()
    assert signal.sum() == 150


def test_subtitle_signal_escala():
    signal = subtitle_signal([(1.0, 2.0, "x")], 400, 2.0)

    assert signal[200:400].all()
    assert signal[:200].sum() == 0


# --- best_offset -----------------------------------------------------------


def test_best_offset_identico():
    rng = np.random.default_rng(7)
    speech = (rng.random(4000) < 0.3).astype(np.float32)

    offset, z = best_offset(speech, speech)

    assert offset == 0.0
    assert z > MIN_CONFIDENCE


def test_best_offset_retraso():
    rng = np.random.default_rng(7)
    speech = (rng.random(4000) < 0.3).astype(np.float32)
    sub = np.roll(speech, 30)

    offset, z = best_offset(speech, sub)

    assert offset == pytest.approx(-0.30, abs=0.01)
    assert z > MIN_CONFIDENCE


def test_best_offset_desviacion_cero():
    single = np.array([1.0], dtype=np.float32)

    assert best_offset(single, single) == (0.0, 0.0)


# --- align -----------------------------------------------------------------


def test_align_elige_la_velocidad():
    speech, cues = _random_segments(200 * FRAME_RATE, seed=3)
    stretched = [
        (start * 25 / 23.976 + 1.0, end * 25 / 23.976 + 1.0, text)
        for start, end, text in cues
    ]

    offset, scale, z = align(speech, stretched)

    assert scale == pytest.approx(23.976 / 25)
    assert z > MIN_CONFIDENCE
    assert offset == pytest.approx(-23.976 / 25, abs=0.02)


def test_align_sin_cues_no_falla():
    speech = np.zeros(1000, dtype=np.float32)

    offset, scale, _z = align(speech, [])

    assert offset == 0.0
    assert scale == SCALES[0]


# --- sync ------------------------------------------------------------------


def test_sync_corrige_desfase(tmp_path):
    speech, cues = _random_segments(90 * 60 * FRAME_RATE, seed=11)
    shifted = [(start + 2.5, end + 2.5, text) for start, end, text in cues]
    sub = tmp_path / "pelicula.srt"
    dest = tmp_path / "pelicula.es.srt"
    _write_srt(sub, shifted)

    result = sync("video.mkv", str(sub), str(dest), lambda _: speech)

    assert result.status == "fixed"
    assert result.path == str(dest)
    assert result.offset == pytest.approx(-2.5, abs=0.02)
    assert result.scale == 1.0
    fixed = parse_srt(dest.read_bytes())
    assert fixed[0][0] == pytest.approx(cues[0][0], abs=0.03)


def test_sync_ok_sin_desfase(tmp_path):
    speech, cues = _random_segments(120 * FRAME_RATE, seed=21)
    sub = tmp_path / "a.srt"
    dest = tmp_path / "b.srt"
    _write_srt(sub, cues)

    result = sync("v.mkv", str(sub), str(dest), lambda _: speech)

    assert result.status == "ok"
    assert not dest.exists()


def test_sync_ok_dentro_de_tolerancia(tmp_path):
    speech, cues = _random_segments(120 * FRAME_RATE, seed=22)
    shifted = [(start + 0.2, end + 0.2, text) for start, end, text in cues]
    sub = tmp_path / "a.srt"
    dest = tmp_path / "b.srt"
    _write_srt(sub, shifted)

    result = sync("v.mkv", str(sub), str(dest), lambda _: speech)

    assert result.status == "ok"
    assert not dest.exists()


def test_sync_corrige_velocidad(tmp_path):
    speech, cues = _random_segments(120 * FRAME_RATE, seed=31)
    stretched = [
        (start * 25 / 23.976 + 0.5, end * 25 / 23.976 + 0.5, text)
        for start, end, text in cues
    ]
    sub = tmp_path / "a.srt"
    dest = tmp_path / "b.srt"
    _write_srt(sub, stretched)

    result = sync("v.mkv", str(sub), str(dest), lambda _: speech)

    assert result.status == "fixed"
    assert result.scale == pytest.approx(23.976 / 25)
    assert "25→23,976 fps" in result.message


def test_sync_unsure_sin_relacion(tmp_path):
    speech, _ = _random_segments(120 * FRAME_RATE, seed=41)
    _, cues = _random_segments(120 * FRAME_RATE, seed=42)
    sub = tmp_path / "a.srt"
    dest = tmp_path / "b.srt"
    _write_srt(sub, cues)

    result = sync("v.mkv", str(sub), str(dest), lambda _: speech)

    assert result.status == "unsure"
    assert not dest.exists()


def test_sync_failed_si_no_hay_voz(tmp_path):
    sub = tmp_path / "a.srt"
    dest = tmp_path / "b.srt"
    _write_srt(sub, [(1.0, 2.0, "x")])
    silence = np.zeros(1000, dtype=np.float32)

    result = sync("v.mkv", str(sub), str(dest), lambda _: silence)

    assert result.status == "failed"
    assert "no tiene voz detectable" in result.message


def test_sync_failed_si_speech_lanza(tmp_path):
    sub = tmp_path / "a.srt"
    dest = tmp_path / "b.srt"
    _write_srt(sub, [(1.0, 2.0, "x")])

    def broken(_):
        raise SyncError("sin audio")

    result = sync("v.mkv", str(sub), str(dest), broken)

    assert result.status == "failed"
    assert "sin audio" in result.message


def test_sync_unsure_srt_vacio(tmp_path):
    sub = tmp_path / "vacio.srt"
    dest = tmp_path / "b.srt"
    sub.write_bytes(b"")

    result = sync("v.mkv", str(sub), str(dest), lambda _: np.ones(100, np.float32))

    assert result.status == "unsure"
    assert "No se pudieron leer" in result.message


def test_sync_reemplaza_en_sitio(tmp_path):
    speech, cues = _random_segments(120 * FRAME_RATE, seed=51)
    shifted = [(start + 1.5, end + 1.5, text) for start, end, text in cues]
    sub = tmp_path / "a.srt"
    _write_srt(sub, shifted)

    result = sync("v.mkv", str(sub), str(sub), lambda _: speech)

    assert result.status == "fixed"
    assert result.path == str(sub)
    assert not (tmp_path / "a.srt.part").exists()
    assert parse_srt(sub.read_bytes())[0][0] == pytest.approx(cues[0][0], abs=0.03)


def test_sync_failed_si_falla_la_escritura(tmp_path, monkeypatch):
    speech, cues = _random_segments(120 * FRAME_RATE, seed=51)
    shifted = [(start + 1.5, end + 1.5, text) for start, end, text in cues]
    sub = tmp_path / "a.srt"
    dest = tmp_path / "b.srt"
    _write_srt(sub, shifted)

    def falla(_path, _data):
        raise OSError("disco lleno")

    monkeypatch.setattr(subsync, "_write_atomic", falla)

    result = sync("v.mkv", str(sub), str(dest), lambda _: speech)

    assert result.status == "failed"
    assert result.message == "No se pudo guardar el subtítulo corregido: disco lleno."
    assert not dest.exists()


# --- default_speech (ffmpeg real) ------------------------------------------


def _make_51_video(path: Path) -> None:
    expr = r"0|0|0.5*sin(2*PI*1000*t)*(between(t\,1\,2)+between(t\,3\,4))|0|0|0"
    subprocess.run(
        [
            "ffmpeg", "-y", "-v", "error",
            "-f", "lavfi", "-i", f"aevalsrc=exprs={expr}:s=48000:d=5:c=5.1",
            "-f", "lavfi", "-i", "color=c=black:s=32x32:d=5",
            "-shortest", "-c:v", "libx264", "-c:a", "aac",
            str(path),
        ],
        check=True,
    )


def _make_stereo_video(path: Path) -> None:
    subprocess.run(
        [
            "ffmpeg", "-y", "-v", "error",
            "-f", "lavfi", "-i", "sine=frequency=1000:sample_rate=48000:duration=3",
            "-f", "lavfi", "-i", "color=c=black:s=32x32:d=3",
            "-shortest", "-ac", "2", "-c:v", "libx264", "-c:a", "aac",
            str(path),
        ],
        check=True,
    )


@pytest.mark.skipif(FFMPEG is None, reason="ffmpeg no está disponible")
def test_default_speech_51_marca_los_tramos(tmp_path):
    video = tmp_path / "v51.mkv"
    _make_51_video(video)

    signal = default_speech(str(video))

    for start, end in ((1.0, 2.0), (3.0, 4.0)):
        block = signal[int(start * FRAME_RATE):int(end * FRAME_RATE)]
        assert block.mean() >= 0.9
    quiet = signal[: int(0.9 * FRAME_RATE)]
    assert quiet.mean() <= 0.1


@pytest.mark.skipif(FFMPEG is None, reason="ffmpeg no está disponible")
def test_default_speech_estereo_usa_el_segundo_intento(tmp_path, monkeypatch):
    video = tmp_path / "vst.mkv"
    _make_stereo_video(video)

    comandos = []
    original = subsync._ffmpeg_energy

    def espia(command):
        comandos.append(list(command))
        return original(command)

    monkeypatch.setattr(subsync, "_ffmpeg_energy", espia)

    signal = default_speech(str(video))

    filtros = [command[command.index("-af") + 1] for command in comandos]
    assert len(comandos) == 2
    assert "FC" in filtros[0]
    assert all("highpass=f=300,lowpass=f=3000" in filtro for filtro in filtros)
    assert "-ac" in comandos[1]
    assert signal.dtype == np.float32
    assert signal.sum() > 0


# --- default_speech (ffmpeg falso) -----------------------------------------


class _ProcesoQueNoTermina:
    """Popen falso que nunca termina, para probar el tiempo límite."""

    def __init__(self, *args, **kwargs):
        self.stdout = io.BytesIO(b"")
        self.returncode = None
        self._killed = False

    def wait(self, timeout=None):
        if not self._killed:
            raise subprocess.TimeoutExpired("ffmpeg", timeout)
        return self.returncode

    def poll(self):
        return self.returncode

    def kill(self):
        self._killed = True
        self.returncode = -9


def test_default_speech_timeout(monkeypatch):
    monkeypatch.setattr(subsync.subprocess, "Popen", _ProcesoQueNoTermina)

    with pytest.raises(SyncError, match="tardó demasiado"):
        default_speech("v.mkv")


def test_default_speech_ffmpeg_no_encontrado(monkeypatch):
    def no_existe(*args, **kwargs):
        raise FileNotFoundError("ffmpeg no está instalado")

    monkeypatch.setattr(subsync.subprocess, "Popen", no_existe)

    with pytest.raises(SyncError, match="no se pudo ejecutar ffmpeg"):
        default_speech("v.mkv")


def _fake_energy(energies: np.ndarray, monkeypatch) -> None:
    monkeypatch.setattr(
        subsync, "_ffmpeg_energy", lambda command: (energies, 0, "")
    )


def test_default_speech_umbral_local_marca_tramo_tranquilo(monkeypatch):
    block = subsync.SPEECH_BLOCK_S * FRAME_RATE
    energies = np.concatenate(
        [
            np.full(block, 10.0, dtype=np.float32),
            np.full(block, 10.0, dtype=np.float32),
            np.full(block, 10.0, dtype=np.float32),
            np.concatenate(
                [
                    np.full(200, 0.1, dtype=np.float32),
                    np.full(100, 0.5, dtype=np.float32),
                ]
            ),
        ]
    )
    _fake_energy(energies, monkeypatch)

    signal = default_speech("v.mkv")

    assert signal.dtype == np.float32
    # Con la mediana global (10,0) no se marcaría nada; con la local (0,1) sí.
    assert (energies > np.median(energies)).sum() == 0
    assert signal[3 * block : 3 * block + 200].sum() == 0
    assert signal[3 * block + 200 :].sum() == 100


def test_default_speech_resto_final_hereda_el_ultimo_bloque(monkeypatch):
    block = subsync.SPEECH_BLOCK_S * FRAME_RATE
    energies = np.concatenate(
        [
            np.full(block, 0.9, dtype=np.float32),
            np.full(block, 0.1, dtype=np.float32),
            np.concatenate(
                [
                    np.full(50, 0.5, dtype=np.float32),
                    np.full(100, 0.9, dtype=np.float32),
                ]
            ),
        ]
    )
    _fake_energy(energies, monkeypatch)

    signal = default_speech("v.mkv")

    # La mediana global (0,9) y la del propio resto (0,9) no marcarían el 0,5;
    # la del último bloque completo (0,1) sí.
    assert np.median(energies) == pytest.approx(0.9)
    assert signal[2 * block : 2 * block + 50].sum() == 50


def test_default_speech_mas_corta_que_un_bloque(monkeypatch):
    energies = np.concatenate(
        [
            np.full(90, 0.1, dtype=np.float32),
            np.full(10, 0.5, dtype=np.float32),
        ]
    )
    _fake_energy(energies, monkeypatch)

    signal = default_speech("v.mkv")

    # Sin ningún bloque completo se usa la mediana global.
    assert signal.sum() == 10
    assert signal[90:].all()

"""Comprueba y corrige la sincronía de un .srt contra la voz del vídeo.

Método de ffsubsync: se extrae la envolvente de voz del vídeo con ffmpeg y se
correlaciona con la señal del subtítulo para hallar desfase y velocidad.
"""

from __future__ import annotations

import math
import os
import re
import subprocess
import tempfile
import threading
from array import array
from collections.abc import Callable
from dataclasses import dataclass

import numpy as np

FRAME_RATE = 100  # muestras de la señal por segundo (tramos de 10 ms)
AUDIO_RATE = 8000  # Hz a los que ffmpeg remuestrea el audio
TOLERANCE_S = 0.3  # desfase por debajo del cual se da por sincronizado
# Medido con la señal de umbral local: pelis reales 10,9-26; subtítulos ajenos ≤6,1.
MIN_CONFIDENCE = 8.0
VOICE_LOW_HZ = 300  # banda de frecuencias de la voz que se analiza
VOICE_HIGH_HZ = 3000
SPEECH_BLOCK_S = 3  # segundos de cada bloque del umbral local de voz
SCALES = (1.0, 25 / 23.976, 23.976 / 25, 24 / 23.976, 23.976 / 24, 25 / 24, 24 / 25)
SPEECH_TIMEOUT_S = 1800  # tiempo límite de ffmpeg

Speech = Callable[[str], np.ndarray]

_TIME_LINE = re.compile(
    r"^\s*(\d{1,2}):(\d{2}):(\d{2})[,.](\d{1,3})\s*-->\s*"
    r"(\d{1,2}):(\d{2}):(\d{2})[,.](\d{1,3})\s*$"
)

# Etiqueta de fps de cada factor de SCALES (destino/origen = factor).
_FPS_PAIRS = (
    None,
    "23,976→25",
    "25→23,976",
    "23,976→24",
    "24→23,976",
    "24→25",
    "25→24",
)


class SyncError(Exception):
    """Error al extraer la voz del vídeo, con un mensaje para el usuario."""


@dataclass(frozen=True)
class SyncResult:
    status: str
    path: str
    offset: float | None
    scale: float | None
    message: str


def _seconds(parts: tuple[str, str, str, str]) -> float:
    hours, minutes, seconds, millis = (int(piece) for piece in parts)
    return hours * 3600 + minutes * 60 + seconds + millis / 1000


def parse_srt(data: bytes) -> list[tuple[float, float, str]]:
    """Devuelve (inicio_s, fin_s, texto) de cada bloque válido, en orden."""
    try:
        text = data.decode("utf-8-sig")
    except UnicodeDecodeError:
        text = data.decode("cp1252", errors="replace")
    text = text.replace("\r\n", "\n").replace("\r", "\n")

    cues: list[tuple[float, float, str]] = []
    for block in re.split(r"\n\s*\n", text):
        lines = block.split("\n")
        for index, line in enumerate(lines):
            match = _TIME_LINE.match(line)
            if match is None:
                continue
            start = _seconds(match.group(1, 2, 3, 4))
            end = _seconds(match.group(5, 6, 7, 8))
            if end > start:
                text_lines = lines[index + 1:]
                if text_lines and text_lines[-1] == "":
                    # El salto de línea final no es una línea de texto más.
                    text_lines.pop()
                cues.append((start, end, "\n".join(text_lines)))
            break
    return cues


def _stamp(milliseconds: int) -> str:
    hours, rest = divmod(milliseconds, 3_600_000)
    minutes, rest = divmod(rest, 60_000)
    seconds, millis = divmod(rest, 1000)
    return f"{hours:02d}:{minutes:02d}:{seconds:02d},{millis:03d}"


def render_srt(cues) -> bytes:
    """Serializa las entradas con finales CRLF y UTF-8 sin BOM."""
    blocks: list[str] = []
    number = 1
    for cue in cues:
        start = max(0, round(cue[0] * 1000))
        end = max(0, round(cue[1] * 1000))
        if end <= start:
            continue
        text = cue[2].replace("\n", "\r\n")
        blocks.append(f"{number}\r\n{_stamp(start)} --> {_stamp(end)}\r\n{text}")
        number += 1
    if not blocks:
        return b""
    return ("\r\n\r\n".join(blocks) + "\r\n").encode("utf-8")


def subtitle_signal(cues, length: int, scale: float) -> np.ndarray:
    """Señal 0/1 de longitud length con cada entrada marcada a 1."""
    signal = np.zeros(length, dtype=np.float32)
    for cue in cues:
        first = max(0, int(cue[0] * scale * FRAME_RATE))
        last = min(length, int(cue[1] * scale * FRAME_RATE))
        if first < last:
            signal[first:last] = 1.0
    return signal


def _speech_wave(speech: np.ndarray, size: int) -> np.ndarray:
    return np.fft.rfft(2.0 * speech - 1.0, size)


def _best_offset_from_wave(
    speech_wave: np.ndarray, sub: np.ndarray, size: int, n: int
) -> tuple[float, float]:
    """Igual que best_offset, pero con la FFT de la voz ya calculada."""
    sub_wave = np.fft.rfft(2.0 * sub - 1.0, size)
    correlation = np.fft.irfft(speech_wave * np.conj(sub_wave), size)
    if n == 1:
        lags = correlation[:1]
    else:
        # Desfases -(n-1)…n-1: primero los negativos, luego los no negativos.
        lags = np.concatenate([correlation[-(n - 1):], correlation[:n]])

    position = int(np.argmax(lags))
    deviation = float(lags.std())
    if deviation == 0.0:
        return 0.0, 0.0
    z = (float(lags[position]) - float(lags.mean())) / deviation
    return (position - (n - 1)) / FRAME_RATE, z


def best_offset(speech: np.ndarray, sub: np.ndarray) -> tuple[float, float]:
    """Desfase en segundos y puntuación z de la mejor correlación.

    Un desfase positivo significa que el subtítulo debe retrasarse.
    """
    n = len(speech)
    size = 1 << (2 * n - 1).bit_length()
    return _best_offset_from_wave(_speech_wave(speech, size), sub, size, n)


def align(speech: np.ndarray, cues) -> tuple[float, float, float]:
    """Mejor (offset, escala, z): los tiempos corregidos son t*scale + offset."""
    n = len(speech)
    size = 1 << (2 * n - 1).bit_length()
    speech_wave = _speech_wave(speech, size)
    best = (0.0, SCALES[0], -math.inf)
    for scale in SCALES:
        signal = subtitle_signal(cues, n, scale)
        offset, z = _best_offset_from_wave(speech_wave, signal, size, n)
        if z > best[2]:
            best = (offset, scale, z)
    return best


def _number(value: float) -> str:
    """Número con signo, un decimal y coma decimal."""
    return f"{value:+.1f}".replace(".", ",")


def _write_atomic(path: str, data: bytes) -> None:
    part = path + ".part"
    try:
        with open(part, "wb") as handle:
            handle.write(data)
        os.replace(part, path)
    except OSError:
        if os.path.exists(part):
            os.remove(part)
        raise


def _tail(text: str, lines: int = 5) -> str:
    return "\n".join(text.splitlines()[-lines:])


def _read_stderr(handle, limit: int = 4096) -> str:
    """Últimas líneas del stderr de ffmpeg sin volcar el fichero entero."""
    handle.seek(0, os.SEEK_END)
    size = handle.tell()
    handle.seek(max(0, size - limit))
    return handle.read().decode("utf-8", errors="replace").strip()


def _ffmpeg_energy(command: list[str]):
    """Energía log10 por tramo de 10 ms.

    Devuelve (energías, código, stderr), o (None, código, stderr) si ffmpeg
    sale con error. Lanza SyncError si agota SPEECH_TIMEOUT_S.
    """
    samples_per_frame = AUDIO_RATE // FRAME_RATE
    frame_bytes = samples_per_frame * 2
    read_size = 100 * frame_bytes  # 100 tramos por lectura
    stderr_file = tempfile.TemporaryFile()
    try:
        process = subprocess.Popen(
            command, stdout=subprocess.PIPE, stderr=stderr_file
        )
    except BaseException:
        stderr_file.close()
        raise

    energies = array("f")
    failures: list[BaseException] = []

    def read() -> None:
        leftover = b""
        try:
            while True:
                chunk = process.stdout.read(read_size)
                if not chunk:
                    return
                data = leftover + chunk
                usable = len(data) - (len(data) % frame_bytes)
                if usable:
                    samples = np.frombuffer(
                        data[:usable], dtype=np.int16
                    ).astype(np.float32)
                    frames = samples.reshape(-1, samples_per_frame)
                    energies.extend(np.log10((frames * frames).mean(axis=1) + 1.0))
                # Si la lectura no completa un tramo, se conserva para la siguiente.
                leftover = data[usable:]
        except BaseException as exc:  # noqa: BLE001 - se re-lanza en el hilo principal
            failures.append(exc)

    reader = threading.Thread(target=read, daemon=True)
    reader.start()
    timed_out = False
    try:
        process.wait(timeout=SPEECH_TIMEOUT_S)
    except subprocess.TimeoutExpired:
        timed_out = True
    finally:
        if process.poll() is None:
            process.kill()
            process.wait()
    reader.join()

    stderr = _read_stderr(stderr_file)
    stderr_file.close()
    if timed_out:
        raise SyncError("ffmpeg tardó demasiado")
    if failures:
        raise SyncError(f"error leyendo la salida de ffmpeg: {failures[0]}")
    if process.returncode != 0:
        return None, process.returncode, stderr
    return np.array(energies, dtype=np.float32), 0, stderr


def _speech_signal(energies: np.ndarray) -> np.ndarray:
    """Señal 0/1 con umbral local: cada bloque usa su propia mediana.

    El último bloque incompleto hereda la mediana del último bloque completo y,
    si no hay ninguno, la global. Un umbral único global confunde la música o
    los efectos de las escenas ruidosas con voz.
    """
    block = SPEECH_BLOCK_S * FRAME_RATE
    length = len(energies)
    if length == 0:
        return np.zeros(0, dtype=np.float32)
    complete = length // block
    if complete:
        medians = np.median(
            energies[: complete * block].reshape(complete, block), axis=1
        )
    if complete == 0:
        per_block = np.array([float(np.median(energies))])
    elif length % block:
        per_block = np.append(medians, medians[-1])
    else:
        per_block = medians
    threshold = np.repeat(per_block, block)[:length]
    return (energies > threshold).astype(np.float32)


def default_speech(video: str) -> np.ndarray:
    """Señal 0/1 de voz del vídeo (el diálogo suele ir en el canal central)."""
    band = f"highpass=f={VOICE_LOW_HZ},lowpass=f={VOICE_HIGH_HZ}"
    attempts = (
        (f"pan=mono|c0=FC,{band},aresample={AUDIO_RATE}", []),
        (f"{band},aresample={AUDIO_RATE}", ["-ac", "1"]),
    )
    energies: np.ndarray | None = None
    code = 0
    stderr = ""
    for index, (audio_filter, extra) in enumerate(attempts):
        command = [
            "ffmpeg", "-v", "error", "-i", video, "-vn",
            "-af", audio_filter, *extra, "-f", "s16le", "-",
        ]
        try:
            result, code, stderr = _ffmpeg_energy(command)
        except FileNotFoundError as exc:
            raise SyncError(f"no se pudo ejecutar ffmpeg: {exc}") from exc
        if result is None:
            if index == len(attempts) - 1 and energies is None:
                raise SyncError(f"ffmpeg no pudo leer el audio ({code}): {_tail(stderr)}")
            continue
        energies = result
        # ffmpeg 7 devuelve silencio (código 0) si no hay canal FC, así que
        # además del error se reintenta cuando el primer intento no tiene señal.
        if np.any(result > 0) or index == len(attempts) - 1:
            break

    if energies is None:
        raise SyncError(f"ffmpeg no pudo leer el audio ({code}): {_tail(stderr)}")
    return _speech_signal(energies)


def sync(
    video: str,
    sub_path: str,
    dest_path: str,
    speech: Speech = default_speech,
) -> SyncResult:
    """Comprueba la sincronía y, si procede, escribe el .srt corregido."""
    try:
        with open(sub_path, "rb") as handle:
            data = handle.read()
    except OSError as exc:
        return SyncResult(
            "failed", sub_path, None, None, f"No se pudo comprobar la sincronía: {exc}."
        )

    try:
        cues = parse_srt(data)
    except Exception as exc:
        return SyncResult(
            "failed", sub_path, None, None, f"No se pudo comprobar la sincronía: {exc}."
        )
    if not cues:
        return SyncResult(
            "unsure",
            sub_path,
            None,
            None,
            "No se pudieron leer los tiempos del subtítulo; revísalo.",
        )

    try:
        signal = speech(video)
    except (SyncError, OSError) as exc:
        return SyncResult(
            "failed", sub_path, None, None, f"No se pudo comprobar la sincronía: {exc}."
        )
    if float(signal.sum()) == 0.0:
        return SyncResult(
            "failed",
            sub_path,
            None,
            None,
            "No se pudo comprobar la sincronía: el vídeo no tiene voz detectable.",
        )

    try:
        offset, scale, z = align(signal, cues)
    except Exception as exc:
        return SyncResult(
            "failed", sub_path, None, None, f"No se pudo comprobar la sincronía: {exc}."
        )
    if z < MIN_CONFIDENCE:
        return SyncResult(
            "unsure",
            sub_path,
            offset,
            scale,
            "No se pudo confirmar la sincronía; revísalo en Plex.",
        )

    if scale == 1.0 and abs(offset) <= TOLERANCE_S:
        message = f"Sincronizados (desfase {_number(offset)} s)."
        return SyncResult("ok", sub_path, offset, scale, message)

    corrected = [(start * scale + offset, end * scale + offset, text)
                 for start, end, text in cues]
    try:
        _write_atomic(dest_path, render_srt(corrected))
    except OSError as exc:
        return SyncResult(
            "failed",
            sub_path,
            offset,
            scale,
            f"No se pudo guardar el subtítulo corregido: {exc}.",
        )

    message = f"Corregidos: {_number(offset)} s"
    pair = _FPS_PAIRS[SCALES.index(scale)]
    if pair is not None:
        message += f" y velocidad {pair} fps"
    message += "."
    return SyncResult("fixed", dest_path, offset, scale, message)

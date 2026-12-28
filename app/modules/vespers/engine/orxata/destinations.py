"""Carpetas de destino de «Procesar»: locales o compartidas por Samba."""

from __future__ import annotations

import errno
import importlib
import os
import shutil
import stat
import urllib.parse
from dataclasses import dataclass
from typing import Callable

from . import movie

LOCAL = "local"
SMB = "smb"
KINDS = (LOCAL, SMB)
MAX_LABEL_LEN = 40
SMB_TIMEOUT_MS = 20000

Progress = Callable[[int, int], None]

_SMB_PATH_ERROR = "Escribe la ruta como //servidor/recurso/carpeta."
_MISSING_SMBC = "Falta python3-smbc en el servidor: sudo apt install python3-smbc."


class DestinationError(Exception):
    """Destino no válido o inaccesible; el mensaje se muestra al usuario."""


@dataclass(frozen=True)
class Destination:
    """Carpeta de destino elegida por el usuario."""

    id: int
    label: str
    kind: str
    path: str
    username: str
    password: str


def validate(label: str, kind: str, path: str, username: str) -> tuple[str, str, str, str]:
    """Normaliza y valida un destino; lanza DestinationError con un mensaje claro."""
    if not isinstance(label, str):
        raise DestinationError("La etiqueta no puede estar vacía.")
    label = label.strip()
    if not label:
        raise DestinationError("La etiqueta no puede estar vacía.")
    if len(label) > MAX_LABEL_LEN:
        raise DestinationError("La etiqueta no puede pasar de 40 caracteres.")
    if kind not in KINDS:
        raise DestinationError("El tipo de destino no es válido.")
    if not isinstance(path, str):
        raise DestinationError("La ruta no es válida.")
    if not isinstance(username, str):
        raise DestinationError("El usuario no es válido.")
    username = username.strip()
    if kind == LOCAL:
        normalized = os.path.normpath(path.strip())
        if not os.path.isabs(normalized):
            raise DestinationError(
                "La ruta debe ser absoluta (por ejemplo /mnt/pelis/ESP)."
            )
        return label, kind, normalized, username
    return label, kind, _normalize_smb(path.strip()), username


def shown(dest: Destination, paths) -> str:
    """Ruta del destino lista para enseñar (Windows cuando hay correspondencia)."""
    if dest.kind == LOCAL:
        return paths.to_windows(dest.path) or dest.path
    return _smb_shown(dest.path)


def check(dest: Destination, smbc_module=None) -> None:
    """Comprueba que la raíz del destino existe y es una carpeta."""
    target = open_target(dest, smbc_module)
    try:
        exists = target.root_exists()
    except OSError as exc:
        raise DestinationError(_translate_smb_error(exc, target.shown)) from exc
    if not exists:
        raise DestinationError(f"No se encuentra {target.shown}.")
    if dest.kind == LOCAL and not os.access(dest.path, os.W_OK):
        raise DestinationError(f"No hay permiso para escribir en {target.shown}.")


def open_target(dest: Destination, smbc_module=None) -> LocalTarget | SmbTarget:
    """Devuelve el Target de escritura del destino."""
    if dest.kind == LOCAL:
        return LocalTarget(dest.path)
    module = smbc_module if smbc_module is not None else _import_smbc()
    return SmbTarget(dest, module)


class LocalTarget:
    """Target sobre una carpeta local del servidor."""

    def __init__(self, path: str):
        self.path = path

    @property
    def shown(self) -> str:
        return self.path

    def root_exists(self) -> bool:
        return os.path.isdir(self.path)

    def exists(self, rel: str) -> bool:
        return os.path.lexists(os.path.join(self.path, rel))

    def makedirs(self, rel: str) -> None:
        os.makedirs(os.path.join(self.path, rel), exist_ok=True)

    def try_rename(self, src: str, rel: str) -> bool:
        try:
            os.rename(src, os.path.join(self.path, rel))
        except OSError as exc:
            if exc.errno == errno.EXDEV:
                return False
            raise
        return True

    def undo_rename(self, rel: str, src: str) -> None:
        os.rename(os.path.join(self.path, rel), src)

    def copy_in(
        self, src: str, rel: str, done: int, total: int, progress: Progress | None
    ) -> int:
        dst = os.path.join(self.path, rel)
        os.makedirs(os.path.dirname(dst), exist_ok=True)
        part = dst + ".part"
        try:
            done = _copy_file(src, part, done, total, progress)
            os.replace(part, dst)
        except BaseException:
            try:
                os.remove(part)
            except OSError:
                pass
            raise
        return done

    def size(self, rel: str) -> int:
        return os.path.getsize(os.path.join(self.path, rel))

    def rmtree(self, rel: str) -> None:
        shutil.rmtree(os.path.join(self.path, rel))


class SmbTarget:
    """Target sobre una carpeta compartida por Samba, sin montarla."""

    def __init__(self, dest: Destination, smbc_module):
        self.destination = dest
        server, share, parts = _split_smb(dest.path)
        self._base = "smb://" + "/".join(
            _quote(part) for part in (server, share, *parts)
        )
        self._ctx = smbc_module.Context(
            auth_fn=lambda server, share, workgroup, user, pw: (
                workgroup,
                dest.username,
                dest.password,
            )
        )
        self._ctx.timeout = SMB_TIMEOUT_MS
        self._created_dirs: list[str] = []
        self._created_files: list[str] = []

    @property
    def shown(self) -> str:
        return _smb_shown(self.destination.path)

    def root_exists(self) -> bool:
        try:
            info = self._stat("")
        except OSError as exc:
            if exc.errno in (errno.ENOENT, errno.ENOTDIR):
                return False
            raise
        return stat.S_ISDIR(info.st_mode)

    def exists(self, rel: str) -> bool:
        try:
            self._stat(rel)
        except OSError as exc:
            if exc.errno in (errno.ENOENT, errno.ENOTDIR):
                return False
            raise
        return True

    def makedirs(self, rel: str) -> None:
        current: list[str] = []
        for part in rel.split("/"):
            if not part:
                continue
            current.append(part)
            name = "/".join(current)
            try:
                self._ctx.mkdir(self._url(name))
            except OSError as exc:
                if exc.errno != errno.EEXIST:
                    raise
            else:
                self._created_dirs.append(name)

    def try_rename(self, src: str, rel: str) -> bool:
        return False

    def undo_rename(self, rel: str, src: str) -> None:
        raise OSError("SMB no permite deshacer renombrados.")

    def copy_in(
        self, src: str, rel: str, done: int, total: int, progress: Progress | None
    ) -> int:
        self.makedirs(os.path.dirname(rel))
        part = rel + ".part"
        handle = self._ctx.open(
            self._url(part), os.O_CREAT | os.O_WRONLY | os.O_TRUNC, 0o644
        )
        self._created_files.append(part)
        try:
            with open(src, "rb") as source:
                while True:
                    chunk = source.read(movie.COPY_CHUNK)
                    if not chunk:
                        break
                    handle.write(chunk)
                    done += len(chunk)
                    if progress is not None:
                        progress(done, total)
        finally:
            handle.close()
        try:
            self._ctx.rename(self._url(part), self._url(rel))
        except OSError:
            try:
                self._ctx.unlink(self._url(part))
            except OSError:
                pass
            else:
                if part in self._created_files:
                    self._created_files.remove(part)
            raise
        self._created_files.remove(part)
        self._created_files.append(rel)
        return done

    def size(self, rel: str) -> int:
        return self._stat(rel).st_size

    def _stat(self, rel: str) -> os.stat_result:
        """pysmbc devuelve una tupla en el orden de os.stat; se envuelve."""
        return os.stat_result(self._ctx.stat(self._url(rel)))

    def rmtree(self, rel: str) -> None:
        prefix = rel.rstrip("/")

        def under(name: str) -> bool:
            return not prefix or name == prefix or name.startswith(prefix + "/")

        for name in [item for item in self._created_files if under(item)]:
            self._ctx.unlink(self._url(name))
            self._created_files.remove(name)
        for name in sorted(
            [item for item in self._created_dirs if under(item)],
            key=lambda item: item.count("/"),
            reverse=True,
        ):
            self._ctx.rmdir(self._url(name))
            self._created_dirs.remove(name)

    def _url(self, rel: str) -> str:
        if not rel:
            return self._base
        return self._base + "/" + "/".join(
            _quote(part) for part in rel.split("/") if part
        )


def _import_smbc():
    try:
        return importlib.import_module("smbc")
    except ImportError as exc:
        raise DestinationError(_MISSING_SMBC) from exc


def _normalize_smb(path: str) -> str:
    """Normaliza //servidor/recurso[/sub], \\\\servidor\\recurso o smb://servidor/recurso."""
    lowered = path.lower()
    if lowered.startswith("smb://"):
        value = path[len("smb://") :]
    elif path.startswith("\\\\") or path.startswith("//"):
        value = path[2:]
    else:
        raise DestinationError(_SMB_PATH_ERROR)
    value = value.replace("\\", "/")
    parts = [part for part in value.split("/") if part]
    if len(parts) < 2:
        raise DestinationError(_SMB_PATH_ERROR)
    return "//" + "/".join(parts)


def _split_smb(path: str) -> tuple[str, str, list[str]]:
    parts = [part for part in path.lstrip("/").split("/") if part]
    if len(parts) < 2:
        raise DestinationError(_SMB_PATH_ERROR)
    return parts[0], parts[1], parts[2:]


def _smb_shown(path: str) -> str:
    return "\\\\" + path.lstrip("/").replace("/", "\\")


def _quote(part: str) -> str:
    return urllib.parse.quote(part, safe="")


def _translate_smb_error(exc: OSError, shown_path: str) -> str:
    """Traduce los fallos habituales de Samba a un mensaje para el usuario."""
    if exc.errno in (errno.EACCES, errno.EPERM):
        return (
            f"Sin permiso para entrar en {shown_path}; "
            "revisa el usuario y la contraseña."
        )
    if exc.errno in (
        errno.ECONNREFUSED,
        errno.EHOSTUNREACH,
        errno.ETIMEDOUT,
        errno.ENETUNREACH,
    ):
        return (
            f"No se puede conectar con {shown_path}; "
            "comprueba que el servidor esté encendido y la red."
        )
    if exc.errno in (errno.ENOENT, errno.ENOTDIR):
        return f"No se encuentra {shown_path}."
    return f"No se puede comprobar {shown_path}: {exc}."


def _copy_file(
    src: str, dst: str, done: int, total: int, progress: Progress | None
) -> int:
    """Copia `src` en `dst` por trozos; devuelve los bytes copiados acumulados."""
    pending = 0
    with open(src, "rb") as source, open(dst, "wb") as target:
        while True:
            chunk = source.read(movie.COPY_CHUNK)
            if not chunk:
                break
            target.write(chunk)
            done += len(chunk)
            pending += len(chunk)
            if progress is not None:
                progress(done, total)
            if pending >= movie.FLUSH_EVERY:
                _drop_cache(source, target)
                pending = 0
        if pending:
            _drop_cache(source, target)
    return done


def _drop_cache(source, target) -> None:
    """Vuelca el trozo escrito a disco y descarta sus páginas de la caché.

    La caché de páginas sucias cuenta contra el límite de memoria del servicio
    (MemoryHigh/MemoryMax); al llenarlo, CIFS falla al escribir con EFAULT.
    Cada FLUSH_EVERY bytes se vuelca a disco y se descartan las páginas.
    """
    target.flush()
    os.fsync(target.fileno())
    os.posix_fadvise(target.fileno(), 0, 0, os.POSIX_FADV_DONTNEED)
    os.posix_fadvise(source.fileno(), 0, 0, os.POSIX_FADV_DONTNEED)

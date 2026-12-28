"""Resolución y validación de rutas: compartir, explorador y homologación a Windows."""

from __future__ import annotations

import os

from .config import Config

MAX_NAME_LEN = 100


class PathError(Exception):
    """Ruta o nombre de carpeta no válido o fuera de las carpetas permitidas."""


def _valid_name(name: str) -> str:
    """Valida un nombre de carpeta y devuelve su forma sin espacios extremos."""
    value = name.strip()
    if (
        not value
        or len(value) > MAX_NAME_LEN
        or "/" in value
        or "\\" in value
        or "\0" in value
        or value in (".", "..")
        or value.startswith(".")
    ):
        raise PathError(
            f"Nombre de carpeta no válido: {name}. No uses / \\ ni empieces por punto."
        )
    return value


class Paths:
    """Operaciones de rutas apoyadas en la configuración de arranque."""

    def __init__(self, config: Config):
        self.config = config

    def share_path(self, sub: str) -> str:
        """Ruta absoluta de una subcarpeta de compartir, tras validar el nombre."""
        return os.path.join(self.config.share_root, _valid_name(sub))

    def list_share_subs(self) -> list[str]:
        """Subdirectorios visibles de compartir en orden alfabético; [] si no existe."""
        root = self.config.share_root
        if not os.path.isdir(root):
            return []
        try:
            return self._list_subdirs(root)
        except PermissionError as exc:
            raise PathError(f"No hay permiso para leer {root}") from exc

    def ensure_share_sub(self, sub: str) -> str:
        """Crea la subcarpeta de compartir si falta y devuelve su ruta."""
        path = self.share_path(sub)
        os.makedirs(path, exist_ok=True)
        return path

    def validate_dest(self, path: str) -> str:
        """Ruta real absoluta dentro de algún browse_root; no exige que exista."""
        resolved = os.path.realpath(path)
        for root in self.config.browse_roots:
            if self.is_under(resolved, root):
                existing = resolved
                while not os.path.exists(existing):
                    parent = os.path.dirname(existing)
                    if parent == existing:
                        break
                    existing = parent
                if not os.access(existing, os.W_OK):
                    raise PathError(
                        f"No hay permiso para escribir en {existing}."
                    )
                return resolved
        roots = ", ".join(self.config.browse_roots)
        raise PathError(f"La ruta {path} está fuera de las carpetas permitidas ({roots}).")

    def list_dir(self, path: str | None) -> dict:
        """Contenido del explorador en la forma de GET /api/dirs."""
        if path is None:
            dirs = [
                {"name": root, "path": root}
                for root in self.config.browse_roots
                if os.path.isdir(root)
            ]
            return {"path": None, "windows_path": None, "parent": None, "dirs": dirs}
        folder = self.validate_dest(path)
        if not os.path.isdir(folder):
            raise PathError(f"La carpeta {path} no existe.")
        try:
            names = self._list_subdirs(folder)
        except PermissionError as exc:
            raise PathError(f"No hay permiso para leer {path}") from exc
        dirs = [{"name": name, "path": os.path.join(folder, name)} for name in names]
        return {
            "path": folder,
            "windows_path": self.to_windows(folder),
            "parent": self._parent(folder),
            "dirs": dirs,
        }

    def make_dir(self, parent: str, name: str) -> str:
        """Crea parent/name tras validar ambos y devuelve la ruta creada."""
        folder = self.validate_dest(parent)
        path = os.path.join(folder, _valid_name(name))
        os.makedirs(path, exist_ok=True)
        return path

    def to_windows(self, path: str) -> str | None:
        """Traduce una ruta Linux a Windows con el path_map de prefijo más largo."""
        normalized = os.path.normpath(path)
        matches = [
            mapping
            for mapping in self.config.path_maps
            if normalized == mapping.linux or normalized.startswith(mapping.linux + "/")
        ]
        if not matches:
            return None
        chosen = max(matches, key=lambda mapping: len(mapping.linux))
        rest = normalized[len(chosen.linux) :]
        if not rest:
            return chosen.windows
        return chosen.windows.rstrip("\\") + rest.replace("/", "\\")

    @staticmethod
    def is_under(path: str, root: str) -> bool:
        """True si path es root o cuelga de root, comparando rutas reales."""
        resolved = os.path.realpath(path)
        resolved_root = os.path.realpath(root)
        if resolved == resolved_root:
            return True
        return resolved.startswith(resolved_root.rstrip("/") + "/")

    @staticmethod
    def _list_subdirs(folder: str) -> list[str]:
        """Subdirectorios visibles, ordenados sin distinguir mayúsculas."""
        names = [
            entry
            for entry in os.listdir(folder)
            if not entry.startswith(".") and os.path.isdir(os.path.join(folder, entry))
        ]
        return sorted(names, key=str.lower)

    def _parent(self, folder: str) -> str | None:
        """Carpeta padre, o None si folder es una raíz permitida."""
        for root in self.config.browse_roots:
            if os.path.realpath(root) == folder:
                return None
        return os.path.dirname(folder)

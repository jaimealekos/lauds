"""Runner de plugins nova2; se ejecuta como subproceso del gestor."""

from __future__ import annotations

import importlib.util
import json
import os
import re
import sys
import urllib.parse

_USAGE = (
    "uso: python -m orxata.search.runner <plugins_dir> "
    "info <plugin> | search <plugin> <categoria> <consulta> | "
    "download <plugin> <enlace>"
)
_VERSION_LINES = 20


def _compat_dir() -> str:
    return os.path.join(os.path.dirname(os.path.abspath(__file__)), "compat")


def _prepare_path(plugins_dir: str) -> None:
    for entry in (_compat_dir(), plugins_dir):
        if entry not in sys.path:
            sys.path.insert(0, entry)


def _load(plugins_dir: str, name: str):
    path = os.path.join(plugins_dir, f"{name}.py")
    spec = importlib.util.spec_from_file_location(name, path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    cls = getattr(module, name, None)
    if cls is None:
        raise RuntimeError(f"El plugin {name} no define la clase {name}")
    return cls


def _version(path: str) -> str | None:
    try:
        with open(path, "r", encoding="utf-8", errors="replace") as fh:
            for _ in range(_VERSION_LINES):
                line = fh.readline()
                if not line:
                    break
                match = re.match(r"#\s*VERSION:\s*(\S+)", line)
                if match:
                    return match.group(1)
    except OSError:
        return None
    return None


def _info(plugins_dir: str, name: str) -> dict:
    cls = _load(plugins_dir, name)
    categories = list(getattr(cls, "supported_categories", {}) or {})
    path = os.path.join(plugins_dir, f"{name}.py")
    return {
        "name": name,
        "display_name": getattr(cls, "name", name),
        "url": getattr(cls, "url", ""),
        "categories": categories,
        "version": _version(path),
    }


def _search(plugins_dir: str, name: str, category: str, query: str) -> int:
    cls = _load(plugins_dir, name)
    supported = getattr(cls, "supported_categories", {}) or {}
    if category not in supported:
        return 0
    cls().search(urllib.parse.quote(query), category)
    return 0


def _download(plugins_dir: str, name: str, link: str) -> int:
    obj = _load(plugins_dir, name)()
    if hasattr(obj, "download_torrent"):
        obj.download_torrent(link)
    else:
        import helpers

        helpers.download_file(link)
    return 0


def main(argv: list[str]) -> int:
    plugins_dir = argv[0] if argv else ""
    action = argv[1] if len(argv) > 1 else ""
    _prepare_path(plugins_dir)
    try:
        if action == "info" and len(argv) == 3:
            print(json.dumps(_info(plugins_dir, argv[2]), ensure_ascii=False))
            return 0
        if action == "search" and len(argv) == 5:
            return _search(plugins_dir, argv[2], argv[3], argv[4])
        if action == "download" and len(argv) == 4:
            return _download(plugins_dir, argv[2], argv[3])
        print(_USAGE, file=sys.stderr)
        return 2
    except Exception as exc:  # el gestor lee el mensaje de stderr
        print(f"{type(exc).__name__}: {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))

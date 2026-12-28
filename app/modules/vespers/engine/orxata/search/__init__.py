"""Módulo de búsqueda: plugins nova2 de qBittorrent y búsquedas en paralelo."""

from orxata.search.manager import (
    CATEGORIES,
    JOB_TTL_S,
    MAX_PLUGIN_BYTES,
    MAX_RESULTS_PER_PLUGIN,
    JobNotFound,
    PluginManager,
    SearchError,
)

__all__ = [
    "CATEGORIES",
    "JOB_TTL_S",
    "MAX_PLUGIN_BYTES",
    "MAX_RESULTS_PER_PLUGIN",
    "JobNotFound",
    "PluginManager",
    "SearchError",
]

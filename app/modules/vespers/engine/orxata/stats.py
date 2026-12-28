"""Estadísticas: tráfico por horas, resúmenes, series y rankings."""

from __future__ import annotations

from datetime import datetime, timedelta, tzinfo

from orxata.store import Store

MAX_POINTS = 400
DEFAULT_COUNT = {"hour": 48, "day": 30, "month": 12}

_GIB = 1024**3
_HOUR = 3600
_GRANULARITIES = ("hour", "day", "month")
_ORDERS = ("uploaded", "ratio", "seeding_time")
_TOP_LIMIT = 100


def _local(now: int, tz: tzinfo | None) -> datetime:
    """Instante `now` en la zona `tz`; sin `tz`, la zona local real (con DST)."""
    if tz is None:
        return datetime.fromtimestamp(now).astimezone()
    return datetime.fromtimestamp(now, tz)


def _start_of_day(moment: datetime) -> datetime:
    """Medianoche local del día de `moment`."""
    return moment.replace(hour=0, minute=0, second=0, microsecond=0)


def _start_of_month(moment: datetime) -> datetime:
    """Primer día del mes local de `moment`."""
    return moment.replace(day=1, hour=0, minute=0, second=0, microsecond=0)


def _prev_month(moment: datetime) -> datetime:
    """Mismo día 1 a las 00:00 del mes anterior."""
    month = moment.month - 1
    year = moment.year
    if month == 0:
        month = 12
        year -= 1
    return moment.replace(year=year, month=month, day=1)


def _next_month(moment: datetime) -> datetime:
    """Mismo día 1 a las 00:00 del mes siguiente."""
    month = moment.month + 1
    year = moment.year
    if month == 13:
        month = 1
        year += 1
    return moment.replace(year=year, month=month, day=1)


class Stats:
    """Convierte los contadores de la sesión en tráfico y resúmenes."""

    def __init__(self, store: Store, tz: tzinfo | None = None):
        self._store = store
        self._tz = tz
        self._prev_up: int | None = None
        self._prev_down: int | None = None

    def sample(self, session_up: int, session_down: int, now: int) -> None:
        """Acumula el delta de bytes desde la muestra anterior en su hora."""
        if self._prev_up is None:
            self._prev_up = session_up
            self._prev_down = session_down
            return
        up = session_up - self._prev_up
        down = session_down - self._prev_down
        if up < 0:
            up = session_up
        if down < 0:
            down = session_down
        self._prev_up = session_up
        self._prev_down = session_down
        self._store.add_traffic(now - now % _HOUR, up, down)

    def summary(self, now: int, active: int, seeding: int) -> dict:
        """Resumen de tráfico total, de hoy y del mes, y estado de torrents."""
        up, down, first = self._store.traffic_totals()
        end = now - now % _HOUR + _HOUR
        today_start = int(_start_of_day(_local(now, self._tz)).timestamp())
        month_start = int(_start_of_month(_local(now, self._tz)).timestamp())
        today_up, today_down = self._sum_range(today_start, end)
        month_up, month_down = self._sum_range(month_start, end)
        ratio = round(up / down, 2) if down else 0.0
        return {
            "all_time": {"up": up, "down": down, "ratio": ratio},
            "today": {"up": today_up, "down": today_down},
            "month": {"up": month_up, "down": month_down},
            "torrents": {
                "active": active,
                "seeding": seeding,
                "total_ever": len(self._store.list_totals()),
            },
            "since": first,
        }

    def series(self, granularity: str, count: int | None, now: int) -> dict:
        """Serie de `count` cubos consecutivos que termina en el cubo de `now`."""
        if granularity not in _GRANULARITIES:
            raise ValueError(
                f"Granularidad no válida: {granularity}. Usa hour, day o month."
            )
        if count is None:
            count = DEFAULT_COUNT[granularity]
        count = max(1, min(int(count), MAX_POINTS))
        points = []
        for start, nxt in self._buckets(granularity, count, now):
            up, down = self._sum_range(start, nxt)
            points.append({"t": start, "up": up, "down": down})
        return {"granularity": granularity, "points": points}

    def top(self, limit: int, order: str, active_ids: set[str]) -> dict:
        """Ranking de torrents por uploaded, ratio o seeding_time."""
        if order not in _ORDERS:
            raise ValueError(
                f"Orden no válido: {order}. Usa uploaded, ratio o seeding_time."
            )
        limit = max(1, min(int(limit), _TOP_LIMIT))
        key = "seeding_seconds" if order == "seeding_time" else order
        items = []
        for tot in self._store.list_totals():
            if tot.downloaded:
                ratio = tot.uploaded / tot.downloaded
            else:
                ratio = tot.uploaded / _GIB
            items.append(
                {
                    "id": tot.id,
                    "name": tot.name,
                    "uploaded": tot.uploaded,
                    "downloaded": tot.downloaded,
                    "ratio": ratio,
                    "seeding_seconds": tot.seeding_seconds,
                    "active": tot.id in active_ids,
                }
            )
        items.sort(key=lambda item: item[key], reverse=True)
        return {"items": items[:limit]}

    def _buckets(self, granularity: str, count: int, now: int) -> list[tuple[int, int]]:
        """Pares (inicio, fin) en epoch de los `count` cubos hasta el de `now`."""
        if granularity == "hour":
            current = now - now % _HOUR
            starts = [current - (count - 1 - i) * _HOUR for i in range(count)]
            return [(start, start + _HOUR) for start in starts]
        if granularity == "day":
            current = _start_of_day(_local(now, self._tz))
            starts = [current - timedelta(days=count - 1 - i) for i in range(count)]
            return [
                (int(start.timestamp()), int((start + timedelta(days=1)).timestamp()))
                for start in starts
            ]
        current = _start_of_month(_local(now, self._tz))
        starts = [current]
        for _ in range(count - 1):
            starts.insert(0, _prev_month(starts[0]))
        return [
            (int(start.timestamp()), int(_next_month(start).timestamp()))
            for start in starts
        ]

    def _sum_range(self, start: int, end: int) -> tuple[int, int]:
        """Suma (up, down) de las filas de tráfico en [start, end)."""
        up = 0
        down = 0
        for _, row_up, row_down in self._store.traffic_range(start, end):
            up += row_up
            down += row_down
        return up, down

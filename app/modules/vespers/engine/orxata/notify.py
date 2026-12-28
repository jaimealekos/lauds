"""Avisos en memoria, suscripción de la web y envío a ntfy."""

from __future__ import annotations

import asyncio
import logging
import time
from collections import deque
from collections.abc import Awaitable, Callable
from dataclasses import asdict, dataclass

import aiohttp

RING_SIZE = 100
LEVELS = ("info", "success", "warning", "error")

# Niveles que se envían a ntfy.
_NTFY_LEVELS = ("success", "warning", "error")
_QUEUE_SIZE = 100
_TIMEOUT_SECONDS = 10
# Los ids parten del reloj en milisegundos: así crecen también entre arranques.
_ID_MS_FACTOR = 1000


@dataclass(frozen=True)
class Notice:
    id: int
    at: int
    level: str
    title: str
    message: str
    torrent_id: str | None

    def to_dict(self) -> dict:
        return asdict(self)


Sender = Callable[[str, str, str], Awaitable[None]]


class Notifier:
    def __init__(
        self,
        ntfy_url: str = "",
        sender: Sender | None = None,
        clock: Callable[[], float] = time.time,
    ) -> None:
        self._ntfy_url = ntfy_url
        self._sender = sender
        self._clock = clock
        self._ring: deque[Notice] = deque(maxlen=RING_SIZE)
        self._subscribers: set[asyncio.Queue[Notice]] = set()
        # El primer aviso usa el instante de arranque; antes de emitir,
        # last_id queda un paso por detrás para no perder ese primero.
        self._last_id = int(self._clock() * _ID_MS_FACTOR) - 1
        self._session: aiohttp.ClientSession | None = None
        self._tasks: set[asyncio.Task[None]] = set()

    @property
    def last_id(self) -> int:
        return self._last_id

    def emit(
        self,
        level: str,
        title: str,
        message: str,
        torrent_id: str | None = None,
    ) -> Notice:
        if level not in LEVELS:
            raise ValueError(
                f"nivel desconocido: {level!r}; válidos: {', '.join(LEVELS)}"
            )
        self._last_id += 1
        notice = Notice(
            id=self._last_id,
            at=int(self._clock()),
            level=level,
            title=title,
            message=message,
            torrent_id=torrent_id,
        )
        self._ring.append(notice)
        self._publish(notice)
        self._schedule_ntfy(notice)
        return notice

    def since(self, last_id: int) -> list[Notice]:
        return [notice for notice in self._ring if notice.id > last_id]

    def subscribe(self) -> asyncio.Queue[Notice]:
        queue: asyncio.Queue[Notice] = asyncio.Queue(maxsize=_QUEUE_SIZE)
        self._subscribers.add(queue)
        return queue

    def unsubscribe(self, q: asyncio.Queue) -> None:
        self._subscribers.discard(q)

    async def aclose(self) -> None:
        for task in list(self._tasks):
            task.cancel()
        if self._tasks:
            await asyncio.gather(*self._tasks, return_exceptions=True)
        if self._session is not None and not self._session.closed:
            await self._session.close()

    def _publish(self, notice: Notice) -> None:
        for queue in self._subscribers:
            try:
                queue.put_nowait(notice)
            except asyncio.QueueFull:
                # Cola llena: descarta el aviso más antiguo y reintenta.
                try:
                    queue.get_nowait()
                except asyncio.QueueEmpty:
                    pass
                queue.put_nowait(notice)

    def _schedule_ntfy(self, notice: Notice) -> None:
        if not self._ntfy_url or notice.level not in _NTFY_LEVELS:
            return
        try:
            loop = asyncio.get_running_loop()
        except RuntimeError:
            return
        task = loop.create_task(self._send(notice))
        self._tasks.add(task)
        task.add_done_callback(self._tasks.discard)

    async def _send(self, notice: Notice) -> None:
        sender = self._sender or self._default_sender
        try:
            await sender(self._ntfy_url, notice.title, notice.message)
        except Exception as exc:
            # Un fallo de ntfy no debe tumbar el servicio.
            logging.warning("No se pudo enviar el aviso a ntfy: %s", exc)

    async def _default_sender(self, url: str, title: str, message: str) -> None:
        if self._session is None or self._session.closed:
            self._session = aiohttp.ClientSession()
        timeout = aiohttp.ClientTimeout(total=_TIMEOUT_SECONDS)
        async with self._session.post(
            url,
            data=message.encode(),
            headers={"Title": title},
            timeout=timeout,
        ) as response:
            response.raise_for_status()

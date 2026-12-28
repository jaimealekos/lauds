"""Pruebas del módulo notify."""

import asyncio
import logging

import pytest

from orxata.notify import RING_SIZE, Notifier


def test_ids_crecientes_y_since():
    notifier = Notifier(clock=lambda: 1000.0)
    primero = notifier.emit("info", "uno", "m1")
    segundo = notifier.emit("info", "dos", "m2")
    tercero = notifier.emit("info", "tres", "m3")

    assert (primero.id, segundo.id, tercero.id) == (1000000, 1000001, 1000002)
    assert notifier.last_id == 1000002
    assert primero.at == 1000
    assert [n.id for n in notifier.since(1000000)] == [1000001, 1000002]


def test_ids_crecen_entre_arranques():
    anterior = Notifier(clock=lambda: 1000.0)
    ultimo = anterior.emit("info", "uno", "m1").id

    nuevo = Notifier(clock=lambda: 2000.0)

    assert nuevo.emit("info", "dos", "m2").id > ultimo


def test_since_antes_de_emitir_no_pierde_el_primero():
    notifier = Notifier(clock=lambda: 1000.0)
    antes = notifier.last_id

    aviso = notifier.emit("info", "uno", "m1")

    assert antes == 999999
    assert notifier.since(antes) == [aviso]


def test_anillo_guarda_los_ultimos():
    notifier = Notifier(clock=lambda: 0.0)
    for _ in range(150):
        notifier.emit("info", "t", "m")

    guardados = notifier.since(-1)
    assert len(guardados) == RING_SIZE
    assert guardados[0].id == 50
    assert guardados[-1].id == 149


def test_suscripcion_y_baja():
    notifier = Notifier()
    cola = notifier.subscribe()
    aviso = notifier.emit("info", "t", "m")
    assert cola.get_nowait() is aviso

    notifier.unsubscribe(cola)
    notifier.emit("info", "otro", "m")
    assert cola.empty()


def test_cola_llena_descarta_el_mas_antiguo():
    notifier = Notifier(clock=lambda: 0.0)
    cola = notifier.subscribe()
    for _ in range(101):
        notifier.emit("info", "t", "m")

    assert cola.qsize() == 100
    assert cola.get_nowait().id == 1


def test_to_dict_incluye_torrent_id():
    notifier = Notifier(clock=lambda: 5.0)
    aviso = notifier.emit("info", "t", "m", torrent_id="abc")

    assert aviso.to_dict() == {
        "id": 5000,
        "at": 5,
        "level": "info",
        "title": "t",
        "message": "m",
        "torrent_id": "abc",
    }


def test_sin_bucle_no_envia():
    enviados = []

    async def sender(url, title, message):
        enviados.append((url, title, message))

    notifier = Notifier(ntfy_url="http://ntfy.local/topico", sender=sender)
    # Sin bucle en marcha no se programa ninguna tarea.
    notifier.emit("error", "titulo", "cuerpo")

    assert enviados == []


async def test_envio_solo_en_niveles_altos():
    enviados = []
    listo = asyncio.Event()

    async def sender(url, title, message):
        enviados.append((url, title, message))
        listo.set()

    notifier = Notifier(ntfy_url="http://ntfy.local/topico", sender=sender)
    notifier.emit("success", "titulo", "cuerpo")
    await asyncio.wait_for(listo.wait(), timeout=2)
    notifier.emit("info", "titulo2", "cuerpo2")
    await notifier.aclose()

    assert enviados == [("http://ntfy.local/topico", "titulo", "cuerpo")]


async def test_envio_en_warning():
    enviados = []
    listo = asyncio.Event()

    async def sender(url, title, message):
        enviados.append((url, title, message))
        listo.set()

    notifier = Notifier(ntfy_url="http://ntfy.local/topico", sender=sender)
    notifier.emit("warning", "titulo", "cuerpo")
    await asyncio.wait_for(listo.wait(), timeout=2)
    await notifier.aclose()

    assert enviados == [("http://ntfy.local/topico", "titulo", "cuerpo")]


async def test_fallo_del_sender_no_propaga(caplog):
    intento = asyncio.Event()

    async def sender(url, title, message):
        intento.set()
        raise RuntimeError("ntfy caído")

    notifier = Notifier(ntfy_url="http://ntfy.local/topico", sender=sender)
    with caplog.at_level(logging.WARNING):
        notifier.emit("error", "titulo", "cuerpo")
        await asyncio.wait_for(intento.wait(), timeout=2)
    await notifier.aclose()

    assert "No se pudo enviar el aviso a ntfy" in caplog.text


def test_nivel_invalido():
    notifier = Notifier()
    with pytest.raises(ValueError):
        notifier.emit("x", "titulo", "cuerpo")

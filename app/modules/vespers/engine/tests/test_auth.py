"""Pruebas del módulo auth."""

import pytest

from orxata.auth import (
    MIN_PASSWORD_LEN,
    SESSION_DAYS,
    Auth,
    AuthError,
    _SECONDS_PER_DAY,
)
from orxata.store import Store

_NETWORKS = ("127.0.0.0/8", "::1/128", "100.64.0.0/10", "fd7a:115c:a1e0::/48")


@pytest.fixture
def store(tmp_path):
    s = Store(str(tmp_path / "orxata.db"))
    yield s
    s.close()


class _Clock:
    def __init__(self, now=1_000_000.0):
        self.now = now

    def __call__(self):
        return self.now


def _auth(store, networks=_NETWORKS):
    clock = _Clock()
    return Auth(store, networks, clock=clock), clock


def test_is_trusted_redes_por_defecto(store):
    auth, _ = _auth(store)
    assert auth.is_trusted("127.0.0.1") is True
    assert auth.is_trusted("100.101.1.2") is True
    assert auth.is_trusted("::ffff:127.0.0.1") is True
    assert auth.is_trusted("::1") is True
    assert auth.is_trusted("fd7a:115c:a1e0::1") is True
    assert auth.is_trusted("8.8.8.8") is False
    assert auth.is_trusted("basura") is False


def test_password_corta_falla(store):
    auth, _ = _auth(store)
    with pytest.raises(AuthError):
        auth.set_password("a" * (MIN_PASSWORD_LEN - 1))
    assert auth.password_set() is False


def test_password_set_y_check(store):
    auth, _ = _auth(store)
    assert auth.password_set() is False
    assert auth.check_password("cualquiera") is False
    auth.set_password("larga123")
    assert auth.password_set() is True
    assert auth.check_password("larga123") is True
    assert auth.check_password("otra_clave") is False


def test_new_session_formato(store):
    auth, clock = _auth(store)
    expires_text, signature = auth.new_session().split(".")
    assert int(expires_text) == int(clock.now) + SESSION_DAYS * _SECONDS_PER_DAY
    assert len(signature) == 64


def test_sesion_valida_caduca_y_alterada(store):
    auth, clock = _auth(store)
    cookie = auth.new_session()
    assert auth.valid_session(cookie) is True
    assert auth.valid_session(None) is False
    assert auth.valid_session("x") is False
    assert auth.valid_session("") is False
    assert auth.valid_session("123.é") is False
    expires_text, signature = cookie.split(".")
    alterada = signature[:-1] + ("0" if signature[-1] != "0" else "1")
    assert auth.valid_session(f"{expires_text}.{alterada}") is False
    assert auth.valid_session("12345.firma") is False
    clock.now += 31 * _SECONDS_PER_DAY
    assert auth.valid_session(cookie) is False


def test_sesion_justo_en_el_limite(store):
    auth, clock = _auth(store)
    cookie = auth.new_session()
    expires = int(cookie.split(".")[0])
    clock.now = expires - 1
    assert auth.valid_session(cookie) is True
    clock.now = expires
    assert auth.valid_session(cookie) is False


def test_secreto_persiste_entre_instancias(store):
    clock = _Clock()
    primera = Auth(store, _NETWORKS, clock=clock)
    segunda = Auth(store, _NETWORKS, clock=clock)
    cookie = primera.new_session()
    assert segunda.valid_session(cookie) is True


def test_cambiar_password_invalida_sesiones(store):
    auth, _ = _auth(store)
    auth.set_password("larga123")
    cookie = auth.new_session()
    assert auth.valid_session(cookie) is True
    auth.set_password("otra1234")
    assert auth.valid_session(cookie) is False


def test_token_estable_entre_instancias(store):
    auth, _ = _auth(store)
    token = auth.api_token()
    assert token == auth.api_token()
    otra = Auth(store, _NETWORKS)
    assert otra.api_token() == token


def test_check_token_y_rotate(store):
    auth, _ = _auth(store)
    token = auth.api_token()
    assert auth.check_token(token) is True
    assert auth.check_token("otro") is False
    assert auth.check_token(None) is False
    assert auth.check_token("tokén") is False
    nuevo = auth.rotate_token()
    assert nuevo != token
    assert auth.check_token(nuevo) is True
    assert auth.check_token(token) is False
    assert auth.api_token() == nuevo

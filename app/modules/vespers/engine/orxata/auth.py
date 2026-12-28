"""Autenticación: contraseña (scrypt), sesiones firmadas con HMAC, token de API y redes de confianza."""

from __future__ import annotations

import hashlib
import hmac
import ipaddress
import secrets
import time
from typing import Callable, Iterable

from orxata.store import Store

SESSION_DAYS = 30
MIN_PASSWORD_LEN = 8
SCRYPT = {"n": 2**14, "r": 8, "p": 1, "dklen": 32}

_PASSWORD_KEY = "auth.password"
_SECRET_KEY = "auth.secret"
_TOKEN_KEY = "auth.token"
_SALT_BYTES = 16
_SECRET_BYTES = 32
_TOKEN_BYTES = 24
_SECONDS_PER_DAY = 86400


class AuthError(Exception):
    """Error de autenticación o de datos de credenciales."""


class Auth:
    """Contraseña, sesiones, token de API y redes de confianza."""

    def __init__(
        self,
        store: Store,
        trusted_networks: Iterable[str],
        clock: Callable[[], float] = time.time,
    ):
        self._store = store
        self._networks = tuple(
            ipaddress.ip_network(network, strict=False) for network in trusted_networks
        )
        self._clock = clock

    def is_trusted(self, ip: str) -> bool:
        """Indica si la IP pertenece a alguna red de confianza."""
        try:
            addr = ipaddress.ip_address(ip)
        except ValueError:
            return False
        if isinstance(addr, ipaddress.IPv6Address) and addr.ipv4_mapped is not None:
            addr = addr.ipv4_mapped
        return any(addr in network for network in self._networks)

    def password_set(self) -> bool:
        """Indica si hay una contraseña definida."""
        return self._store.kv_get(_PASSWORD_KEY) is not None

    def set_password(self, password: str) -> None:
        """Define la contraseña y regenera el secreto de sesión."""
        if len(password) < MIN_PASSWORD_LEN:
            raise AuthError(
                f"La contraseña debe tener al menos {MIN_PASSWORD_LEN} caracteres."
            )
        salt = secrets.token_bytes(_SALT_BYTES)
        digest = hashlib.scrypt(
            password.encode(), salt=salt, n=SCRYPT["n"], r=SCRYPT["r"],
            p=SCRYPT["p"], dklen=SCRYPT["dklen"],
        )
        self._store.kv_set(_PASSWORD_KEY, {"salt": salt.hex(), "hash": digest.hex()})
        self._store.kv_set(_SECRET_KEY, secrets.token_hex(_SECRET_BYTES))

    def check_password(self, password: str) -> bool:
        """Comprueba la contraseña; sin contraseña definida devuelve False."""
        data = self._store.kv_get(_PASSWORD_KEY)
        if data is None:
            return False
        candidate = hashlib.scrypt(
            password.encode(), salt=bytes.fromhex(data["salt"]), n=SCRYPT["n"],
            r=SCRYPT["r"], p=SCRYPT["p"], dklen=SCRYPT["dklen"],
        )
        return hmac.compare_digest(candidate, bytes.fromhex(data["hash"]))

    def new_session(self) -> str:
        """Crea una cookie de sesión firmada."""
        expires = int(self._clock()) + SESSION_DAYS * _SECONDS_PER_DAY
        signature = hmac.new(
            self._secret().encode(), str(expires).encode(), hashlib.sha256
        ).hexdigest()
        return f"{expires}.{signature}"

    def valid_session(self, cookie: str | None) -> bool:
        """Valida el formato, la firma y la caducidad de una cookie."""
        if not cookie:
            return False
        try:
            expires_text, signature = cookie.split(".")
        except ValueError:
            return False
        if not expires_text.isascii() or not expires_text.isdigit():
            return False
        expected = hmac.new(
            self._secret().encode(), expires_text.encode(), hashlib.sha256
        ).hexdigest()
        if not hmac.compare_digest(signature.encode(), expected.encode()):
            return False
        return int(expires_text) > int(self._clock())

    def trust_mark(self) -> str:
        """Marca de la red de confianza: cambia con la contraseña (deriva del secreto de sesión)."""
        return hmac.new(self._secret().encode(), b"trust", hashlib.sha256).hexdigest()[:32]

    def api_token(self) -> str:
        """Devuelve el token de API, creándolo al primer uso."""
        token = self._store.kv_get(_TOKEN_KEY)
        if token is None:
            token = secrets.token_urlsafe(_TOKEN_BYTES)
            self._store.kv_set(_TOKEN_KEY, token)
        return token

    def check_token(self, token: str | None) -> bool:
        """Comprueba el token de API."""
        if not token:
            return False
        return hmac.compare_digest(token.encode(), self.api_token().encode())

    def rotate_token(self) -> str:
        """Genera un token nuevo; el anterior deja de valer."""
        token = secrets.token_urlsafe(_TOKEN_BYTES)
        self._store.kv_set(_TOKEN_KEY, token)
        return token

    def _secret(self) -> str:
        secret = self._store.kv_get(_SECRET_KEY)
        if secret is None:
            secret = secrets.token_hex(_SECRET_BYTES)
            self._store.kv_set(_SECRET_KEY, secret)
        return secret

"""Pruebas del módulo blocklist."""

import dataclasses
import gzip

import pytest

from orxata import blocklist
from orxata.blocklist import (
    MAX_BYTES,
    BlocklistError,
    ParseResult,
    parse_blocklist,
)


def test_p2p_basico():
    result = parse_blocklist(b"Algo:Nombre:1.2.3.0-1.2.3.255\n")
    assert result.ranges == [("1.2.3.0", "1.2.3.255")]
    assert result.invalid_lines == 0


def test_dat_normaliza_ceros_a_la_izquierda():
    data = b"001.002.003.004 - 001.002.003.010 , 000 , x\n"
    result = parse_blocklist(data)
    assert result.ranges == [("1.2.3.4", "1.2.3.10")]
    assert result.invalid_lines == 0


def test_dat_nivel_mayor_de_127_se_ignora_sin_contar():
    data = b"1.2.3.4 - 1.2.3.10 , 200 , x\n1.2.3.20 - 1.2.3.30 , 0 , y\n"
    result = parse_blocklist(data)
    assert result.ranges == [("1.2.3.20", "1.2.3.30")]
    assert result.invalid_lines == 0


def test_cidr_ipv4():
    result = parse_blocklist(b"10.0.0.0/8\n")
    assert result.ranges == [("10.0.0.0", "10.255.255.255")]
    assert result.invalid_lines == 0


def test_cidr_ipv6():
    result = parse_blocklist(b"2001:db8::/32\n")
    assert result.ranges == [
        ("2001:db8::", "2001:db8:ffff:ffff:ffff:ffff:ffff:ffff")
    ]
    assert result.invalid_lines == 0


def test_ip_suelta():
    result = parse_blocklist(b"1.2.3.4\n")
    assert result.ranges == [("1.2.3.4", "1.2.3.4")]
    assert result.invalid_lines == 0


def test_gzip_da_el_mismo_resultado():
    plain = b"Algo:Nombre:1.2.3.0-1.2.3.255\n10.0.0.0/8\n"
    compressed = gzip.compress(plain)
    assert parse_blocklist(compressed) == parse_blocklist(plain)


def test_comentarios_y_lineas_vacias_se_ignoran():
    data = b"# comentario\n// otro\n\n   \n1.2.3.4\n"
    result = parse_blocklist(data)
    assert result.ranges == [("1.2.3.4", "1.2.3.4")]
    assert result.invalid_lines == 0


def test_lineas_invalidas_se_cuentan():
    data = b"basura\n1.2.3.9-1.2.3.1\n1.2.3.4\n"
    result = parse_blocklist(data)
    assert result.ranges == [("1.2.3.4", "1.2.3.4")]
    assert result.invalid_lines == 2


def test_rango_con_familias_distintas_es_invalido():
    data = b"1.2.3.4 - 2001:db8::1 , 0 , x\n1.2.3.5\n"
    result = parse_blocklist(data)
    assert result.ranges == [("1.2.3.5", "1.2.3.5")]
    assert result.invalid_lines == 1


def test_p2p_con_ipv6_es_invalido():
    data = b"Algo:2001:db8::1-2001:db8::9\n1.2.3.4\n"
    result = parse_blocklist(data)
    assert result.ranges == [("1.2.3.4", "1.2.3.4")]
    assert result.invalid_lines == 1


def test_solo_basura_lanza_error():
    with pytest.raises(BlocklistError) as excinfo:
        parse_blocklist(b"basura\n # nada\n")
    assert excinfo.value.args[0] == (
        "La lista de bloqueo no contiene ningún rango válido "
        "(1 líneas inválidas). Revisa la URL."
    )


def test_gzip_corrupto_lanza_error():
    with pytest.raises(BlocklistError, match="Fichero gzip corrupto"):
        parse_blocklist(b"\x1f\x8b" + b"datos que no son gzip")


def test_dat_con_dos_puntos_y_guion_en_la_descripcion():
    data = b"1.2.3.4 - 1.2.3.10 , 0 , a:b-c\n"
    result = parse_blocklist(data)
    assert result.ranges == [("1.2.3.4", "1.2.3.10")]
    assert result.invalid_lines == 0


def test_entrada_vacia_lanza_error():
    with pytest.raises(BlocklistError) as excinfo:
        parse_blocklist(b"")
    assert excinfo.value.args[0] == (
        "La lista de bloqueo no contiene ningún rango válido "
        "(0 líneas inválidas). Revisa la URL."
    )


def test_bytes_no_utf8_no_revienta():
    data = b"1.2.3.4\n\xff\xfe\xfd\n"
    result = parse_blocklist(data)
    assert result.ranges == [("1.2.3.4", "1.2.3.4")]
    assert result.invalid_lines == 1


def test_max_bytes_es_200_mib():
    assert MAX_BYTES == 200 * 1024 * 1024


def test_max_bytes_corta_la_descompresion(monkeypatch):
    monkeypatch.setattr(blocklist, "MAX_BYTES", 50)
    plain = b"".join(f"1.2.3.{i}\n".encode() for i in range(20))
    result = blocklist.parse_blocklist(gzip.compress(plain))
    assert 0 < len(result.ranges) < 20


def test_parse_result_es_inmutable():
    result = ParseResult(ranges=[("1.2.3.4", "1.2.3.4")], invalid_lines=0)
    with pytest.raises(dataclasses.FrozenInstanceError):
        result.invalid_lines = 1

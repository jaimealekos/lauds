"""Pruebas del módulo inspect."""

import hashlib

import libtorrent as lt
import pytest

from orxata.inspect import (
    FileEntry,
    InspectError,
    parse_magnet,
    parse_magnet_lines,
    parse_torrent,
    torrent_id,
)

PIECE_LENGTH = 16384
FAKE_HASH = b"\x01" * 20
INFOHASH = "0123456789abcdef0123456789abcdef01234567"


def _build_torrent(files, trackers=()):
    """Genera los bytes de un .torrent a partir de (ruta, tamaño[, pad])."""
    storage = lt.file_storage()
    for entry in files:
        path, size = entry[0], entry[1]
        pad = entry[2] if len(entry) > 2 else False
        storage.add_file(path, size, lt.file_storage.flag_pad_file if pad else 0)
    creator = lt.create_torrent(storage, PIECE_LENGTH)
    for i in range(creator.num_pieces()):
        creator.set_hash(i, FAKE_HASH)
    for url in trackers:
        creator.add_tracker(url)
    return lt.bencode(creator.generate())


def _build_v2_torrent(name, content):
    """Genera los bytes de un .torrent solo v2 (sin capa v1)."""
    info = {
        b"name": name.encode(),
        b"piece length": PIECE_LENGTH,
        b"meta version": 2,
        b"file tree": {
            name.encode(): {
                b"": {b"length": len(content), b"pieces root": hashlib.sha256(content).digest()}
            }
        },
    }
    return lt.bencode({b"info": info})


def _magnet(infohash, query=""):
    return f"magnet:?xt=urn:btih:{infohash}{query}"


def test_torrent_de_un_fichero():
    data = _build_torrent([("solo.bin", 100)])
    result = parse_torrent(data)
    assert result.source == "file"
    assert result.data == data
    assert result.magnet is None
    assert len(result.id) == 40
    assert all(c in "0123456789abcdef" for c in result.id)
    assert result.name == "solo.bin"
    assert result.size == 100
    assert result.files == (FileEntry(0, "solo.bin", 100),)


def test_torrent_multifichero_excluye_relleno():
    data = _build_torrent([("carpeta/a.txt", 5), ("carpeta/b.txt", 7)])
    result = parse_torrent(data)
    assert [f.path for f in result.files] == ["carpeta/a.txt", "carpeta/b.txt"]
    assert [f.size for f in result.files] == [5, 7]
    assert result.size == 12


def test_index_no_se_renumera_tras_fichero_pad():
    data = _build_torrent(
        [
            ("carpeta/a.txt", 5),
            ("carpeta/.pad/1", 11, True),
            ("carpeta/b.txt", 7),
        ]
    )
    result = parse_torrent(data)
    assert [f.path for f in result.files] == ["carpeta/a.txt", "carpeta/b.txt"]
    assert [f.index for f in result.files] == [0, 2]


def test_torrent_solo_v2_id_de_64_hex():
    data = _build_v2_torrent("solo.bin", b"x" * 100)
    result = parse_torrent(data)
    assert result.source == "file"
    assert len(result.id) == 64
    assert all(c in "0123456789abcdef" for c in result.id)
    assert result.name == "solo.bin"
    assert result.size == 100
    assert result.files == (FileEntry(0, "solo.bin", 100),)


def test_magnet_con_dn_y_dos_trackers():
    uri = _magnet(INFOHASH, "&dn=hola&tr=http://a/announce&tr=udp://b:80/announce")
    result = parse_magnet(uri)
    assert result.source == "magnet"
    assert result.id == INFOHASH
    assert result.name == "hola"
    assert result.size == -1
    assert result.files == ()
    assert result.trackers == ("http://a/announce", "udp://b:80/announce")
    assert result.data is None
    assert result.magnet == uri


def test_magnet_sin_dn_usa_el_id():
    result = parse_magnet(_magnet(INFOHASH))
    assert result.name == INFOHASH


def test_torrent_id_coincide_con_el_del_magnet():
    torrent = parse_torrent(_build_torrent([("solo.bin", 100)]))
    magnet = parse_magnet(_magnet(torrent.id))
    assert torrent.id == magnet.id


def test_torrent_id_desde_info_hash():
    data = _build_torrent([("solo.bin", 100)])
    info = lt.torrent_info(lt.bdecode(data))
    assert torrent_id(info.info_hashes()) == parse_torrent(data).id


@pytest.mark.parametrize("bad", [b"", b"hola", b"\x00\x01\x02"])
def test_bytes_basura_o_vacios(bad):
    with pytest.raises(InspectError):
        parse_torrent(bad)


@pytest.mark.parametrize("uri", ["http://no", "magnet:?xt=urn:btih:zzz", ""])
def test_magnet_invalido(uri):
    with pytest.raises(InspectError):
        parse_magnet(uri)


def test_parse_magnet_lines_analiza_y_reporta():
    uri = _magnet(INFOHASH, "&dn=hola")
    parsed, errors = parse_magnet_lines(f"{uri}\n\n{uri}\nhola")
    assert len(parsed) == 1
    assert parsed[0].id == INFOHASH
    assert len(errors) == 1
    assert errors[0][0] == "hola"


def test_parse_magnet_lines_vacio():
    assert parse_magnet_lines("  \n\n") == ([], [])

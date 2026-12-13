import hashlib
import secrets
import uuid


def enc(value):
    if isinstance(value, str):
        value = value.encode()
    if isinstance(value, bytes):
        return str(len(value)).encode() + b":" + value
    if isinstance(value, int):
        return b"i" + str(value).encode() + b"e"
    if isinstance(value, dict):
        return b"d" + b"".join(enc(k) + enc(value[k]) for k in sorted(value)) + b"e"
    if isinstance(value, list):
        return b"l" + b"".join(map(enc, value)) + b"e"
    raise TypeError(type(value))


def make_torrent(tmp_path):
    info = {
        "files": [
            {"length": n, "path": [file]}
            for n, file in [(16384, "a.txt"), (32768, "b.txt")]
        ],
        "name": "synocli-" + uuid.uuid4().hex,
        "piece length": 16384,
        "private": 1,
        "pieces": b"".join(
            hashlib.sha1(secrets.token_bytes(16384)).digest() for _ in range(3)
        ),
    }
    path = tmp_path / "synthetic.torrent"
    path.write_bytes(
        enc({"announce": "https://example.invalid/announce", "info": info})
    )
    return str(path)

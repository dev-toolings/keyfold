#!/usr/bin/env python3
"""Ship encrypted Keyfold captures and check them from an independent host."""

import argparse
import datetime as dt
import getpass
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import sys
import tempfile
from urllib.parse import urlencode, quote
from xml.etree import ElementTree

PREFIX = "backup/"
CAPTURE = re.compile(r"keyfold-([0-9]{8}T[0-9]{6}Z)\.tar\.age")
RECEIPT = ".verified"
WINDOW = dt.timedelta(hours=26)
MAX_SKEW = dt.timedelta(minutes=5)
AGE = b"age-encryption.org/v1\n"


class RemoteError(Exception):
    """Keep the request credentials, response body and object names out of logs."""


class R2:
    """Use curl's S3 signer. Only the private config stream contains the credentials."""

    def __init__(self, config):
        if not isinstance(config, dict):
            raise ValueError("invalid R2 configuration")
        account = config.get("account_id", "")
        bucket = config.get("bucket", "")
        key = config.get("access_key_id", "")
        secret = config.get("secret_access_key", "")
        if not (re.fullmatch("[a-f0-9]{32}", account)
                and re.fullmatch("[a-z0-9][a-z0-9-]{1,61}[a-z0-9]", bucket)
                and re.fullmatch("[a-fA-F0-9]{32}", key)
                and re.fullmatch("[a-fA-F0-9]{64}", secret)):
            raise ValueError("invalid R2 configuration")
        self.base = f"https://{account}.r2.cloudflarestorage.com/{bucket}"
        self.auth = f'user = "{key}:{secret}"\n'.encode()

    def request(self, method, path, *, source=None, output=None, digest=None):
        args = ["curl", "-q", "--silent", "--proto", "=https", "--connect-timeout", "10",
                "--max-time", "300", "--aws-sigv4", "aws:amz:auto:s3", "--config", "-",
                "--write-out", "%{stderr}%{response_code}", "--request", method]
        if source is not None:
            args += ["--upload-file", str(source), "--header", "If-None-Match: *",
                     "--header", f"x-amz-content-sha256: {digest}"]
        result = subprocess.run(args + [self.base + path], input=self.auth,
                                stdout=output or subprocess.PIPE, stderr=subprocess.PIPE)
        if result.returncode or result.stderr not in (b"200", b"204"):
            raise RemoteError("R2 request failed")
        return result.stdout

    def inventory(self):
        cursor = ""
        objects = {}
        while True:
            params = {"list-type": "2", "prefix": PREFIX + "keyfold-"}
            if cursor:
                params["continuation-token"] = cursor
            xml = self.request("GET", "?" + urlencode(params, quote_via=quote))
            root = ElementTree.fromstring(xml)
            if root.tag.split("}")[-1] != "ListBucketResult":
                raise RemoteError("invalid R2 listing")
            for row in root.findall("{*}Contents"):
                key = row.findtext("{*}Key", "")
                if not key.startswith(PREFIX):
                    continue
                name = key[len(PREFIX):]
                if not CAPTURE.fullmatch(name.removesuffix(RECEIPT)):
                    continue
                objects[name] = (int(row.findtext("{*}Size", "-1")),
                                 row.findtext("{*}ETag", ""),
                                 dt.datetime.fromisoformat(row.findtext("{*}LastModified", "").replace("Z", "+00:00")))
            truncated = root.findtext("{*}IsTruncated")
            if truncated == "false":
                return objects
            token = root.findtext("{*}NextContinuationToken")
            if truncated != "true" or not token or token == cursor:
                raise RemoteError("incomplete R2 listing")
            cursor = token

    def get(self, name, output=None):
        return self.request("GET", "/" + PREFIX + name, output=output)

    def put(self, name, source, digest):
        self.request("PUT", "/" + PREFIX + name, source=source, digest=digest)

    def delete(self, name):
        self.request("DELETE", "/" + PREFIX + name)


def checksum(stream):
    stream.seek(0)
    if stream.read(len(AGE)) != AGE:
        raise ValueError("expected an encrypted capture")
    stream.seek(0)
    return hashlib.file_digest(stream, "sha256").hexdigest()


def read_receipt(remote, objects, name):
    size, etag, _ = objects[name]
    if size <= len(AGE) or not etag or objects[name + RECEIPT][0] <= 0:
        raise ValueError("empty capture or receipt")
    receipt = json.loads(remote.get(name + RECEIPT))
    if (receipt["size"] != size or receipt["etag"] != etag
            or not re.fullmatch("[0-9a-f]{64}", receipt["sha256"])):
        raise ValueError("unconfirmed generation")
    return receipt["sha256"]


def upload(remote, directory, keep):
    if keep < 1:
        raise ValueError("invalid retention")
    name = (directory / ".last-capture").read_text().strip()
    if not CAPTURE.fullmatch(name):
        raise ValueError("invalid capture name")
    source = directory / name
    if not source.is_file() or source.is_symlink():
        raise ValueError("invalid capture file")
    with source.open("rb") as stream:
        digest = checksum(stream)
    objects = remote.inventory()
    if name not in objects:
        remote.put(name, source, digest)
        objects = remote.inventory()
    size, etag, _ = objects[name]
    if not etag or size != source.stat().st_size:
        raise RemoteError("uploaded size mismatch")
    # Also covers a lost reply. Never overwrite an existing generation.
    with tempfile.TemporaryFile() as out:
        remote.get(name, output=out)
        if checksum(out) != digest:
            raise RemoteError("uploaded content mismatch")
    if name + RECEIPT not in objects:
        data = json.dumps(dict(size=size, etag=etag, sha256=digest)).encode()
        with tempfile.TemporaryDirectory() as work:
            receipt = Path(work) / "receipt"
            receipt.write_bytes(data)
            remote.put(name + RECEIPT, receipt, hashlib.sha256(data).hexdigest())
        objects = remote.inventory()
    if read_receipt(remote, objects, name) != digest:
        raise RemoteError("receipt mismatch")
    # Prune only this program's dated generations, after a verified readback.
    # Incomplete transfers must never take a retention slot away from a
    # verified generation. The just-confirmed capture always keeps its slot.
    others = sorted((n for n in objects if CAPTURE.fullmatch(n) and n != name),
                    key=lambda n: (n + RECEIPT in objects, objects[n][2]), reverse=True)
    for old in others[keep - 1:]:
        if old + RECEIPT in objects:
            remote.delete(old + RECEIPT)
        remote.delete(old)


def confirmed(remote, now):
    objects = remote.inventory()
    pairs = [n for n in objects if CAPTURE.fullmatch(n) and n + RECEIPT in objects]
    if not pairs:
        return "missing", None, None
    # Delayed transfers cannot make an old local archive fresh again. Both
    # the capture and the remote write must fall inside the freshness window.
    name = max(pairs, key=lambda n: objects[n][2])
    digest = read_receipt(remote, objects, name)
    capture = dt.datetime.strptime(name, "keyfold-%Y%m%dT%H%M%SZ.tar.age").replace(tzinfo=dt.timezone.utc)
    uploaded = objects[name][2]
    if max(capture, uploaded) > now + MAX_SKEW:
        raise ValueError("clock skew")
    return ("stale" if now - min(capture, uploaded) > WINDOW else "ok"), name, digest


def check(remote, now, state, emit):
    try:
        if remote is None:
            raise ValueError("missing configuration")
        status, _, _ = confirmed(remote, now)
    except (OSError, RemoteError, ValueError, KeyError, TypeError, ElementTree.ParseError):
        status = "unknown"
    previous = state.read_text().strip() if state.exists() else ""
    if status != previous:
        messages = {
            "missing": "no confirmed encrypted backup. Check the capture and upload services.",
            "stale": "last confirmed backup is over 26 hours old. Check the host and transfer.",
            "unknown": "cannot verify remote backup. Check access, remote storage and receipts.",
            "ok": "offsite backup has recovered.",
        }
        if status != "ok" or previous:
            emit("Keyfold: " + messages[status])
        tmp = state.with_suffix(".new")
        tmp.write_text(status + "\n")
        tmp.replace(state)
    return status


def download(remote, now, path, generation=None):
    if generation is None:
        status, name, digest = confirmed(remote, now)
        if name is None:
            raise RemoteError("no confirmed archive")
    else:
        if not CAPTURE.fullmatch(generation):
            raise ValueError("invalid generation")
        status, name = "selected by date", generation
        digest = read_receipt(remote, remote.inventory(), name)
    with tempfile.NamedTemporaryFile(dir=path.parent) as f:
        remote.get(name, output=f)
        if checksum(f) != digest:
            raise RemoteError("downloaded content mismatch")
        os.fsync(f.fileno())
        os.link(f.name, path)
    return status


def configure(path):
    if not sys.stdin.isatty() or path.exists():
        raise ValueError("use a terminal and a new path")
    data = {"account_id": getpass.getpass("Cloudflare account ID: ").strip(),
            "bucket": input("Private bucket [keyfold]: ").strip() or "keyfold",
            "access_key_id": getpass.getpass("Bucket access key ID: ").strip(),
            "secret_access_key": getpass.getpass("Bucket secret access key: ").strip()}
    R2(data).inventory()
    with path.open("x") as f:
        json.dump(data, f)
        f.flush()
        os.fsync(f.fileno())


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--config", type=Path, required=True)
    commands = parser.add_subparsers(dest="action", required=True)
    commands.add_parser("configure")
    commands.add_parser("probe")
    transfer = commands.add_parser("upload")
    transfer.add_argument("directory", type=Path)
    transfer.add_argument("--keep", type=int, default=14)
    commands.add_parser("check").add_argument("state", type=Path)
    fetch = commands.add_parser("download")
    fetch.add_argument("destination", type=Path)
    fetch.add_argument("--generation", help="a confirmed keyfold-YYYYMMDDTHHMMSSZ.tar.age")
    args = parser.parse_args()
    if args.action == "configure":
        configure(args.config)
        return 0
    now = dt.datetime.now(dt.timezone.utc)
    if args.action == "check":
        try:
            remote = load_remote(args.config)
        except (ValueError, KeyError, OSError, TypeError):
            remote = None
        return 0 if check(remote, now, args.state, lambda s: print(s, flush=True)) == "ok" else 3
    remote = load_remote(args.config)
    if args.action == "probe":
        remote.inventory()
        print("R2 inventory accessible.")
    elif args.action == "download":
        print("Verified archive downloaded. Freshness:", download(remote, now, args.destination, args.generation))
    else:
        upload(remote, args.directory, args.keep)
        print("Encrypted backup uploaded and verified by SHA-256.")
    return 0


def load_remote(path):
    info = path.lstat()
    # LoadCredential can grant the dynamic service user read access by ACL.
    # Its mask appears as group read on the root-owned, read-only mount.
    service_acl = (
        info.st_mode == stat.S_IFREG | 0o440
        and info.st_uid == info.st_gid == 0
        and path.name == "r2.json"
        and path.parent.parent == Path("/run/credentials")
        and path.parent.name.endswith(".service")
        and os.environ.get("CREDENTIALS_DIRECTORY") == str(path.parent)
        and os.statvfs(path).f_flag & os.ST_RDONLY
    )
    if not stat.S_ISREG(info.st_mode) or (info.st_mode & 0o077 and not service_acl):
        raise ValueError("configuration must be private")
    config = json.loads(path.read_text())
    if not isinstance(config, dict) or set(config) != {"account_id", "bucket", "access_key_id", "secret_access_key"}:
        raise ValueError("unexpected configuration")
    return R2(config)


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (OSError, RemoteError, ValueError, KeyError, TypeError, ElementTree.ParseError, EOFError):
        sys.exit("Keyfold offsite operation failed. Check private configuration, storage and transfer.")

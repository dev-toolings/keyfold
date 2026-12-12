"""Offline R2 fixtures. Never make a network request or use a real configuration."""

import datetime as dt
import hashlib
import json
import os
from pathlib import Path
import stat
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch
import subprocess

import keyfold_offsite as offsite


class Bucket:
    def __init__(self):
        self.now = dt.datetime(2026, 12, 12, 0, 30, tzinfo=dt.timezone.utc)
        self.data = {}
        self.modified = {}

    def inventory(self):
        return {key: (len(body), hashlib.sha256(body).hexdigest(), self.modified[key])
                for key, body in self.data.items()}

    def put(self, name, source, digest):
        if name in self.data:
            raise offsite.RemoteError("object already exists")
        body = source.read_bytes()
        if digest != hashlib.sha256(body).hexdigest():
            raise offsite.RemoteError("wrong digest")
        self.data[name] = body
        self.modified[name] = self.now

    def get(self, name, output=None):
        if output is None:
            return self.data[name]
        output.write(self.data[name])

    def delete(self, name):
        del self.data[name]


class OffsiteTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.directory = Path(tmp.name)
        self.state = self.directory / "alert"
        self.remote = Bucket()
        self.signals = []

    def fixture(self, content=b"test"):
        name = self.remote.now.strftime("keyfold-%Y%m%dT%H%M%SZ.tar.age")
        (self.directory / name).write_bytes(offsite.AGE + content)
        (self.directory / ".last-capture").write_text(name + "\n")
        return name

    def check(self):
        return offsite.check(self.remote, self.remote.now, self.state, self.signals.append)

    def test_only_read_only_systemd_credentials_allow_the_service_acl(self):
        body = json.dumps(dict(account_id="a"*32, bucket="keyfold",
                               access_key_id="b"*32, secret_access_key="c"*64))
        local = self.directory / "r2.json"
        local.write_text(body)
        local.chmod(0o600)
        self.assertIsInstance(offsite.load_remote(local), offsite.R2)
        local.chmod(0o440)
        with patch.dict(os.environ, CREDENTIALS_DIRECTORY=str(self.directory)):
            with self.assertRaises(ValueError):
                offsite.load_remote(local)

        path = Path("/run/credentials/keyfold-backup-upload.service/r2.json")
        for mode, uid, gid, flags, expected in [
            (stat.S_IFREG | 0o440, 0, 0, os.ST_RDONLY, True),
            (stat.S_IFREG | 0o440, 1, 0, os.ST_RDONLY, False),
            (stat.S_IFREG | 0o440, 0, 1, os.ST_RDONLY, False),
            (stat.S_IFREG | 0o440, 0, 0, 0, False),
            (stat.S_IFREG | 0o444, 0, 0, os.ST_RDONLY, False),
            (stat.S_IFLNK | 0o440, 0, 0, os.ST_RDONLY, False),
        ]:
            info = SimpleNamespace(st_mode=mode, st_uid=uid, st_gid=gid)
            with (self.subTest(mode=mode, uid=uid, gid=gid, flags=flags),
                  patch.dict(os.environ, CREDENTIALS_DIRECTORY=str(path.parent)),
                  patch.object(Path, "lstat", return_value=info),
                  patch.object(Path, "read_text", return_value=body),
                  patch.object(os, "statvfs", return_value=SimpleNamespace(f_flag=flags))):
                if expected:
                    self.assertIsInstance(offsite.load_remote(path), offsite.R2)
                else:
                    with self.assertRaises(ValueError):
                        offsite.load_remote(path)

    def test_loss_before_confirmation_keeps_local_and_previous_then_retries(self):
        first = self.fixture()
        offsite.upload(self.remote, self.directory, 1)
        self.remote.now += dt.timedelta(days=1)
        second = self.fixture(b"second")
        with patch.object(self.remote, "get", side_effect=offsite.RemoteError("read interrupted")):
            with self.assertRaises(offsite.RemoteError):
                offsite.upload(self.remote, self.directory, 1)
        self.assertIn(first + offsite.RECEIPT, self.remote.data)
        self.assertNotIn(second + offsite.RECEIPT, self.remote.data)
        self.assertEqual(self.remote.data[second], (self.directory / second).read_bytes())
        self.assertEqual(offsite.confirmed(self.remote, self.remote.now)[1], first)
        offsite.upload(self.remote, self.directory, 1)
        self.assertEqual(set(self.remote.data), {second, second + offsite.RECEIPT})
        self.assertEqual(self.check(), "ok")
        out = self.directory / "fetched"
        offsite.download(self.remote, self.remote.now, out)
        self.assertEqual(out.read_bytes(), offsite.AGE + b"second")
        with self.assertRaises(FileExistsError):
            offsite.download(self.remote, self.remote.now, out)

    def test_real_clock_window_and_independent_signal_deduplication(self):
        self.assertEqual(self.check(), "missing")
        self.assertEqual(self.check(), "missing")
        self.assertEqual(len(self.signals), 1)
        self.fixture()
        offsite.upload(self.remote, self.directory, 14)
        self.assertEqual(self.check(), "ok")
        self.assertEqual(self.check(), "ok")
        self.remote.now += dt.timedelta(hours=26)
        self.assertEqual(self.check(), "ok")
        self.remote.now += dt.timedelta(seconds=1)
        self.assertEqual(self.check(), "stale")
        self.assertEqual(self.check(), "stale")
        with patch.object(self.remote, "inventory", side_effect=offsite.RemoteError("unavailable")):
            self.assertEqual(self.check(), "unknown")
            self.assertEqual(self.check(), "unknown")
        self.assertEqual(offsite.check(None, self.remote.now, self.state, self.signals.append), "unknown")
        self.fixture()
        offsite.upload(self.remote, self.directory, 14)
        self.assertEqual(self.check(), "ok")
        self.assertEqual(len(self.signals), 5)
        self.assertEqual(sum("recovered" in s for s in self.signals), 2)

    def test_corruption_and_unverified_object_never_give_success(self):
        name = self.fixture()
        with patch.object(self.remote, "get", side_effect=lambda n, output: output.write(offsite.AGE + b"oops")):
            with self.assertRaises(offsite.RemoteError):
                offsite.upload(self.remote, self.directory, 14)
        self.assertEqual(self.check(), "missing")
        offsite.upload(self.remote, self.directory, 14)
        self.remote.data[name] = offsite.AGE + b"oops"
        self.assertEqual(self.check(), "unknown")
        self.remote.data[name] = b""
        self.assertEqual(self.check(), "unknown")
        self.assertFalse(any("recovered" in s for s in self.signals))
        self.assertEqual(offsite.check(None, self.remote.now, self.state, self.signals.append), "unknown")

    def test_rotation_retains_fourteen_and_ignores_unrelated_objects(self):
        self.remote.data["manual.tar.age"] = b"leave alone"
        self.remote.modified["manual.tar.age"] = self.remote.now
        names = []
        for i in range(16):
            names.append(self.fixture(str(i).encode()))
            offsite.upload(self.remote, self.directory, 14)
            self.remote.now += dt.timedelta(days=1)
        self.assertEqual({key for key in self.remote.data if key.endswith(".verified")},
                         {n + ".verified" for n in names[-14:]})
        self.assertEqual(self.remote.data["manual.tar.age"], b"leave alone")
        offsite.download(self.remote, self.remote.now, self.directory / "older", names[-2])
        self.assertEqual((self.directory / "older").read_bytes(), offsite.AGE + b"14")
        self.assertEqual(len(self.remote.data), 29)

    def test_no_upload_of_cleartext_partial_or_different_existing_content(self):
        name = self.fixture()
        source = self.directory / name
        source.write_bytes(b"sample tar")
        with self.assertRaises(ValueError):
            offsite.upload(self.remote, self.directory, 14)
        self.assertEqual(self.remote.data, {})
        self.fixture()
        offsite.upload(self.remote, self.directory, 14)
        self.fixture(b"changed")
        with self.assertRaises(offsite.RemoteError):
            offsite.upload(self.remote, self.directory, 14)
        self.assertEqual(self.remote.data[name], offsite.AGE + b"test")
        (self.directory / ".last-capture").write_text(name + ".partial-1")
        with self.assertRaises(ValueError):
            offsite.upload(self.remote, self.directory, 14)

    def test_signed_transport_uses_stdin_and_parses_paginated_r2_inventory(self):
        config = dict(account_id="a"*32, bucket="keyfold", access_key_id="b"*32, secret_access_key="c"*64)
        remote = offsite.R2(config)
        page = b"""<ListBucketResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">
        <Contents><Key>backup/keyfold-20261212T000000Z.tar.age</Key><Size>42</Size>
        <LastModified>2026-12-12T00:01:00Z</LastModified><ETag>"abcd"</ETag></Contents>
        <Contents><Key>other/keyfold-20261212T000000Z.tar.age</Key></Contents>
        <Contents><Key>backup/keyfold-20261212T000001Z.tar.age.partial-1</Key></Contents>
        <IsTruncated>true</IsTruncated><NextContinuationToken>page+/2=</NextContinuationToken>
        </ListBucketResult>"""
        last = b"<ListBucketResult><IsTruncated>false</IsTruncated></ListBucketResult>"
        def response(body, code=b"200"):
            return subprocess.CompletedProcess([], 0, stdout=body, stderr=code)
        with patch.object(subprocess, "run", side_effect=[response(page), response(last), response(b"", b"403")]) as run:
            self.assertEqual(list(remote.inventory()), ["keyfold-20261212T000000Z.tar.age"])
            with self.assertRaises(offsite.RemoteError):
                remote.get("fixture")
            self.assertIn("continuation-token=page%2B%2F2%3D", run.call_args_list[1].args[0][-1])
            for call in run.call_args_list:
                self.assertIn("aws:amz:auto:s3", call.args[0])
                self.assertNotIn(config["secret_access_key"], str(call.args))
                self.assertEqual(call.kwargs["input"], remote.auth)


if __name__ == "__main__":
    unittest.main()

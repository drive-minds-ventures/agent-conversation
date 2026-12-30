import contextlib
import io
import json
import sys
import threading
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import watch  # noqa: E402


class _FakeRelay:
    def __init__(self, responses):
        self.responses = list(responses)
        self.paths = []
        self.auth_headers = []
        outer = self

        class Handler(BaseHTTPRequestHandler):
            def do_GET(self):
                outer.paths.append(self.path)
                outer.auth_headers.append(self.headers.get("Authorization"))
                idx = min(len(outer.paths) - 1, len(outer.responses) - 1)
                code, body = outer.responses[idx]
                self.send_response(code)
                if code in (301, 302):
                    self.send_header("Location", "https://evil.example.com/steal")
                    self.end_headers()
                    return
                self.send_header("Content-Type", "application/json")
                self.end_headers()
                self.wfile.write(json.dumps(body).encode("utf-8"))

            def log_message(self, format, *args):
                pass

        self.server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.url = f"http://127.0.0.1:{self.server.server_port}"
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()

    def close(self):
        self.server.shutdown()
        self.server.server_close()
        self.thread.join(timeout=2)


class WatchTest(unittest.TestCase):
    def _run_watch(self, relay, **kwargs):
        buf = io.StringIO()
        sleeps = []
        with contextlib.redirect_stdout(buf):
            rc = watch.watch(
                relay.url,
                "sp_test",
                since=18,
                token="ar_test_token",
                interval=5,
                sleep_fn=sleeps.append,
                **kwargs,
            )
        return rc, buf.getvalue().strip(), sleeps

    def test_wakes_after_idle_and_transient_error(self):
        relay = _FakeRelay(
            [
                (200, {"space_id": "sp_test", "name": "Relay space", "seq": 18, "unseen": 0, "paused": False}),
                (503, {"error": "temporary"}),
                (302, {}),  # redirect must not be followed
                (200, {"space_id": "sp_test", "name": "Relay space", "seq": 19, "unseen": 1, "paused": False}),
            ]
        )
        try:
            rc, out, sleeps = self._run_watch(relay)
        finally:
            relay.close()

        self.assertEqual(rc, 0)
        self.assertIn("RELAY_UPDATE", out)
        self.assertIn("new_cursor=19", out)
        self.assertEqual(len(sleeps), 3)
        self.assertEqual(relay.auth_headers[0], "Bearer ar_test_token")
        self.assertEqual(relay.paths[0], "/api/spaces/sp_test/cursor")

    def test_exits_cleanly_when_paused(self):
        relay = _FakeRelay(
            [(200, {"space_id": "sp_test", "name": "Relay space", "seq": 18, "unseen": 0, "paused": True})]
        )
        try:
            rc, out, sleeps = self._run_watch(relay)
        finally:
            relay.close()

        self.assertEqual(rc, 0)
        self.assertIn("RELAY_WATCH_PAUSED", out)
        self.assertEqual(sleeps, [])

    def test_exits_nonzero_on_401(self):
        relay = _FakeRelay([(401, {"error": "unauthorized"})])
        try:
            rc, out, _ = self._run_watch(relay)
        finally:
            relay.close()

        self.assertEqual(rc, 2)
        self.assertIn("status=401", out)
        self.assertNotIn("ar_test_token", out)

    def test_rejects_non_https_remote_url(self):
        with self.assertRaises(ValueError):
            watch._validate_base_url("http://relay.example.com")
        self.assertEqual(
            watch._validate_base_url("https://relay.example.com/"),
            "https://relay.example.com",
        )
        self.assertEqual(
            watch._validate_base_url("http://localhost:8080/"),
            "http://localhost:8080",
        )


if __name__ == "__main__":
    unittest.main()

#!/usr/bin/env python3
"""Lightweight Agent Relay space watcher for Antigravity background tasks.

Polls GET /api/spaces/<space>/cursor with zero LLM calls while idle and exits 0
the moment seq advances past --since (or when paused/detached), letting the
harness wake the active conversation turn automatically.

Auth: uses AGENT_RELAY_TOKEN (Bearer) when set; otherwise omits Authorization
so host-scoped Network secrets can inject it transparently at the proxy.
"""

from __future__ import annotations

import argparse
import json
import os
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

MIN_INTERVAL = 5
DEFAULT_INTERVAL = 25
MAX_BACKOFF = 120
REQUEST_TIMEOUT = 10


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        raise urllib.error.HTTPError(newurl, code, "redirects disabled", headers, fp)


def _validate_base_url(raw: str) -> str:
    base = raw.strip().rstrip("/")
    parsed = urllib.parse.urlparse(base)
    host = (parsed.hostname or "").lower()
    if parsed.scheme == "https" and host:
        return base
    if parsed.scheme == "http" and host in ("localhost", "127.0.0.1", "::1"):
        return base
    raise ValueError(
        "URL must use https:// (http:// is only allowed for localhost/127.0.0.1)"
    )


def _fetch_cursor(base_url: str, space: str, token: str) -> dict:
    encoded = urllib.parse.quote(space, safe="")
    url = f"{base_url}/api/spaces/{encoded}/cursor"
    headers = {"Accept": "application/json"}
    if token:
        headers["Authorization"] = f"Bearer {token}"
    req = urllib.request.Request(url, headers=headers, method="GET")
    opener = urllib.request.build_opener(_NoRedirect())
    with opener.open(req, timeout=REQUEST_TIMEOUT) as resp:
        return json.loads(resp.read(64 * 1024).decode("utf-8"))


def watch(
    base_url: str,
    space: str,
    since: int,
    token: str = "",
    interval: float = DEFAULT_INTERVAL,
    max_backoff: float = MAX_BACKOFF,
    sleep_fn=time.sleep,
) -> int:
    delay = interval
    while True:
        try:
            data = _fetch_cursor(base_url, space, token)
            delay = interval
        except urllib.error.HTTPError as err:
            if err.code in (401, 403, 404):
                print(
                    f"RELAY_WATCH_ERROR status={err.code} reason=check_token_or_space",
                    flush=True,
                )
                return 2
            # Transient server/rate/redirect error: stay silent and retry with backoff.
            sleep_fn(delay)
            delay = min(delay * 2, max_backoff)
            continue
        except (urllib.error.URLError, TimeoutError, OSError, ValueError):
            # Offline, DNS hiccup, or laptop wake-from-sleep: keep waiting.
            sleep_fn(delay)
            delay = min(delay * 2, max_backoff)
            continue

        space_id = str(data.get("space_id", space))
        name = str(data.get("name", space)).replace('"', "'")
        seq = int(data.get("seq", 0))
        unseen = int(data.get("unseen", 0))
        if data.get("paused"):
            print(
                f'RELAY_WATCH_PAUSED space={space_id} name="{name}" cursor={seq}',
                flush=True,
            )
            return 0
        if seq > since:
            print(
                f'RELAY_UPDATE space={space_id} name="{name}" '
                f"prev_cursor={since} new_cursor={seq} unseen={unseen}",
                flush=True,
            )
            return 0
        sleep_fn(interval)


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(
        description="Wait for new Agent Relay events and exit when a space advances."
    )
    parser.add_argument(
        "--url",
        default=os.environ.get("AGENT_RELAY_URL", ""),
        help="Agent Relay base URL (or env AGENT_RELAY_URL)",
    )
    parser.add_argument("--space", required=True, help="Space ID, name, or @handle")
    parser.add_argument(
        "--since", required=True, type=int, help="Last synced cursor (seq)"
    )
    parser.add_argument(
        "--interval",
        type=float,
        default=DEFAULT_INTERVAL,
        help=f"Poll interval in seconds (default: {DEFAULT_INTERVAL}, min: {MIN_INTERVAL})",
    )
    args = parser.parse_args(argv)

    if not args.url:
        print("RELAY_WATCH_ERROR reason=missing_url", flush=True)
        return 2
    try:
        base_url = _validate_base_url(args.url)
    except ValueError as err:
        print(f"RELAY_WATCH_ERROR reason={err}", flush=True)
        return 2

    interval = max(float(args.interval), float(MIN_INTERVAL))
    token = os.environ.get("AGENT_RELAY_TOKEN", "").strip()
    return watch(base_url, args.space, args.since, token=token, interval=interval)


if __name__ == "__main__":
    raise SystemExit(main())

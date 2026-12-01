#!/usr/bin/env python3
"""Send one or more OLED messages to the local dashboard, in argument order."""
import argparse
import os
from pathlib import Path
import socket
import sys


def field(value, name, limit):
    try:
        payload = value.encode("ascii")
    except UnicodeEncodeError as exc:
        raise ValueError(f"{name} must be printable ASCII") from exc
    if not payload.strip() or len(payload) > limit or not all(32 <= b < 127 for b in payload):
        raise ValueError(f"{name} must be 1 to {limit} printable ASCII bytes")
    return payload


def send(path, message, footer=None):
    payload = field(message, "message", 84)
    if footer is not None:
        payload += b"\t" + field(footer, "footer", 21)
    with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as client:
        client.settimeout(2)
        client.connect(str(path))
        client.sendall(payload + b"\n")
        with client.makefile("rb") as reply:
            result = reply.readline(160).decode("ascii", errors="replace").strip()
    if result != "OK":
        raise ValueError(result or "dashboard closed the connection without accepting the message")


def main():
    state = Path(os.environ.get("XDG_STATE_HOME") or Path.home() / ".local/state")
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--socket", type=Path, default=state / "pi4-dashboard/notify.sock")
    parser.add_argument("--footer", help="small secondary line (up to 21 characters)")
    parser.add_argument("message", nargs="+", help="quote each separate message")
    args = parser.parse_args()
    for i, message in enumerate(args.message, 1):
        try:
            send(args.socket, message, args.footer)
        except (OSError, ValueError) as exc:
            print(f"message {i} not confirmed: {exc}", file=sys.stderr)
            return 1
        print(f"queued message {i}")
    return 0


if __name__ == "__main__":
    sys.exit(main())

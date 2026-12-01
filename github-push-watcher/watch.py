#!/usr/bin/env python3
"""Watch configured GitHub branch pushes and enqueue one OLED alert per commit."""
import argparse
import fcntl
from itertools import chain
import json
from pathlib import Path
import os
import re
import socket
import subprocess
import sys
import tempfile
import tomllib
import unicodedata
from urllib.error import HTTPError
from urllib.parse import quote, urlencode, urlsplit
from urllib.request import HTTPRedirectHandler, Request, build_opener

API = "https://api.github.com"
REPO = re.compile(r"[A-Za-z0-9-]+/[A-Za-z0-9_.-]+")
SHA = re.compile(r"[0-9a-f]{40}")
REF_TYPES = {"push", "force_push", "pr_merge", "merge_queue_merge"}


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


class GitHub:
    def __init__(self, token=""):
        self.opener = build_opener(NoRedirect())
        self.headers = {
            "Accept": "application/vnd.github+json",
            "X-GitHub-Api-Version": "2022-11-28",
            "User-Agent": "pi4-dashboard-push-watcher",
        }
        if token:
            self.headers["Authorization"] = f"Bearer {token}"

    def pages(self, path, **query):
        url = API + path + "?" + urlencode(query)
        seen = set()
        suffix = path.split('/', 4)[4]
        numeric_path = re.compile(r'/repositories/[0-9]+/' + re.escape(suffix))
        while url:
            parsed = urlsplit(url)
            if ((parsed.scheme, parsed.netloc) != ("https", "api.github.com")
                    or (parsed.path != path and not numeric_path.fullmatch(parsed.path))):
                raise ValueError("unexpected GitHub pagination link")
            if url in seen:
                raise ValueError("repeated GitHub pagination link")
            seen.add(url)
            try:
                with self.opener.open(Request(url, headers=self.headers), timeout=15) as reply:
                    raw = reply.read(20_000_001)
                    if len(raw) > 20_000_000:
                        raise ValueError("GitHub response exceeds size limit")
                    payload = json.loads(raw)
                    links = reply.headers.get_all("Link") or []
            except HTTPError as exc:
                raise RuntimeError(f"GitHub HTTP {exc.code} at {path}") from None
            yield payload
            url = next((m[1] for value in links for m in
                        re.finditer(r'<([^>]+)>;\s*rel="next"', value)), None)

    def activities(self, repo, branch):
        branch_ref = "refs/heads/" + branch
        for page in self.pages(f"/repos/{repo}/activity", ref=branch_ref,
                               direction="desc", per_page=100):
            for row in page:
                if row["ref"] != branch_ref:
                    raise ValueError("GitHub returned activity for a different branch")
                yield row

    def commits(self, repo, event):
        if event["activity_type"] not in REF_TYPES:
            return []
        before, after = event["before"], event["after"]
        if not SHA.fullmatch(before) or not SHA.fullmatch(after):
            raise ValueError("invalid commit SHA in GitHub activity")
        if before == after or after == "0" * 40:
            return []
        if before == "0" * 40:
            raise ValueError("push has no base commit; cannot enumerate it reliably")
        result = []
        expected = None
        shas = set()
        for page in self.pages(f"/repos/{repo}/compare/{before}...{after}", per_page=100):
            if expected is not None and expected != page["total_commits"]:
                raise ValueError("GitHub comparison changed during pagination")
            expected = page["total_commits"]
            for commit in page["commits"]:
                sha = commit["sha"]
                if not SHA.fullmatch(sha) or sha in shas:
                    raise ValueError("invalid or repeated SHA in GitHub comparison")
                shas.add(sha)
                result.append((sha, commit["commit"]["message"]))
        if expected != len(result):
            raise ValueError("GitHub returned an incomplete commit comparison")
        return result


def ascii_line(s):
    return " ".join(unicodedata.normalize("NFKD", s)
                    .encode("ascii", "ignore").decode().split())


def shorten(s, limit):
    return s if len(s) <= limit else s[:limit-1].rstrip() + "~"


def body_fits(s):
    rows = 1
    while len(s) > 21:
        end = s.rfind(" ", 0, 22)
        s = s[end if end > 0 else 21:].lstrip(" ")
        rows += 1
    return rows <= 4


def format_alert(repo, branch, sha, message):
    subject = ascii_line(next((line for line in message.splitlines() if line.strip()), ""))
    subject = "".join(c for c in subject if " " <= c <= "~") or "(No commit subject)"
    text = shorten(subject, 84)
    while not body_fits(text):
        text = shorten(subject, len(text) - 1)
    # A 21-character footer has 13 columns left after the SHA and separators.
    # Preserve the short name in full when possible; give a long branch at
    # least five columns, then let it use anything the repo did not need.
    name = repo.split("/")[1]
    branch = "".join(c for c in ascii_line(branch) if " " < c <= "~") or "?"
    name = shorten(name, 13 - min(5, len(branch)))
    branch = shorten(branch, 13 - len(name))
    return text, f"{sha[:6]} {name}/{branch}"


def send(socket_path, text, footer):
    with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as conn:
        conn.settimeout(3)
        conn.connect(str(socket_path))
        conn.sendall(f"{text}\t{footer}\n".encode("ascii"))
        with conn.makefile("rb") as reply:
            received = reply.readline(128)
    if received != b"OK\n":
        raise RuntimeError("OLED queue full" if received == b"ERR queue full\n"
                           else "OLED did not acknowledge the alert")


def load_config(path):
    with path.open("rb") as f:
        config = tomllib.load(f)
    keys = {"watch", "auth"}
    if set(config) - keys or config.get("auth", "none") not in ("gh", "none"):
        raise ValueError("unknown config option or auth mode")
    watches = []
    for target in config.get("watch", []):
        if set(target) != {"repo", "branch"}:
            raise ValueError("each watch needs repo and branch")
        repo, branch = target["repo"], target["branch"]
        if (not REPO.fullmatch(repo) or not branch or branch.startswith("refs/")
                or any(c.isspace() or c in "\\~^:?*[" or ord(c) < 32 or ord(c) == 127
                       for c in branch)):
            raise ValueError("invalid owner/repo or branch name")
        if (repo.lower(), branch) in [(r.lower(), b) for r, b in watches]:
            raise ValueError("duplicate watch entry")
        watches.append((repo, branch))
    if not watches:
        raise ValueError("configure at least one [[watch]]")
    return config.get("auth", "none"), watches


def auth_token(mode):
    if mode == "none":
        return ""
    result = subprocess.run(["gh", "auth", "token", "--hostname", "github.com"],
                            capture_output=True, text=True, timeout=10, check=False)
    token = result.stdout.strip()
    if result.returncode or not token or any(c.isspace() for c in token):
        raise RuntimeError("GitHub CLI authentication not available to the user service")
    return token


def save_state(path, state):
    with tempfile.NamedTemporaryFile(mode="w", encoding="utf-8",
                                    dir=path.parent, delete=False) as f:
        tmp = Path(f.name)
        try:
            json.dump(state, f, separators=(",", ":"))
            f.flush()
            os.fsync(f.fileno())
            tmp.replace(path)
            fd = os.open(path.parent, os.O_RDONLY | os.O_DIRECTORY)
            try:
                os.fsync(fd)
            finally:
                os.close(fd)
        finally:
            tmp.unlink(missing_ok=True)


def collect(api, state, state_path, repo, branch):
    key = f"{repo.lower()}:{branch}"
    events = iter(api.activities(repo, branch))
    first = next(events, None)
    if key not in state["cursors"]:
        # First run records the current activity; no historical alerts.
        state["cursors"][key] = first["id"] if first else None
        save_state(state_path, state)
        return 0
    if first is None:
        if state["cursors"][key] is not None:
            raise ValueError("saved activity is no longer visible; cursor not advanced")
        return 0
    cursor = state["cursors"][key]
    fresh = []
    seen = set()
    for row in chain((first,), events):
        if row["id"] == cursor:
            break
        if row["id"] not in seen:
            fresh.append(row)
            seen.add(row["id"])
    else:
        if cursor is not None:
            raise ValueError("saved activity is no longer visible; cursor not advanced")
    if not fresh:
        return 0
    staged = []
    for event in reversed(fresh):
        for sha, message in api.commits(repo, event):
            staged.append(format_alert(repo, branch, sha, message))
    state["pending"].extend(staged)
    state["cursors"][key] = first["id"]
    save_state(state_path, state)
    return len(staged)


def run(api, watches, state_path, socket_path):
    state_path.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    lock_path = state_path.with_suffix(".lock")
    fd = os.open(lock_path, os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW, 0o600)
    with os.fdopen(fd) as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            return 0
        if state_path.exists():
            state = json.loads(state_path.read_text())
            if state["version"] != 1:
                raise ValueError("unsupported watcher state version")
        else:
            state = {"version": 1, "cursors": {}, "pending": []}
        failed = False
        fresh = 0
        for repo, branch in watches:
            try:
                fresh += collect(api, state, state_path, repo, branch)
            except (OSError, ValueError, RuntimeError, KeyError, TypeError) as exc:
                print(f"{repo}:{branch}: {exc}", file=sys.stderr)
                failed = True
        delivered = 0
        for _ in range(min(32, len(state["pending"]))):
            try:
                send(socket_path, *state["pending"][0])
            except (OSError, RuntimeError) as exc:
                # Keep the first unacknowledged item and retry on the next run.
                print(f"Delivery paused: {exc}; {len(state['pending'])} pending", file=sys.stderr)
                break
            state["pending"].pop(0)
            save_state(state_path, state)
            delivered += 1
        print(f"Collected {fresh}; delivered {delivered}; pending {len(state['pending'])}")
        return int(failed)


def main():
    home = Path.home()
    config = Path(os.environ.get("XDG_CONFIG_HOME") or home / ".config")
    state = Path(os.environ.get("XDG_STATE_HOME") or home / ".local/state")
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--config", type=Path, default=config / "pi4-github-watcher/watches.toml")
    parser.add_argument("--state", type=Path, default=state / "pi4-github-watcher/state.json")
    parser.add_argument("--socket", type=Path, default=state / "pi4-dashboard/notify.sock")
    parser.add_argument("--preview-latest", action="store_true",
                        help="print alerts for the latest push without sending or updating state")
    args = parser.parse_args()
    try:
        mode, watches = load_config(args.config)
        api = GitHub(auth_token(mode))
        if args.preview_latest:
            for repo, branch in watches:
                event = next((e for e in api.activities(repo, branch)
                              if e["activity_type"] in REF_TYPES), None)
                if event:
                    for sha, message in api.commits(repo, event):
                        print(" | ".join(format_alert(repo, branch, sha, message)))
            return 0
        return run(api, watches, args.state, args.socket)
    except (OSError, ValueError, RuntimeError, KeyError, TypeError, subprocess.SubprocessError) as exc:
        print(f"GitHub watcher: {exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())

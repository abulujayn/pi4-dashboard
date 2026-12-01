from email.message import Message
import json
from pathlib import Path
import socket
import tempfile
import threading
import unittest
from unittest.mock import patch

import watch

REPO, BRANCH = "acme/screen", "main"
PREV, A, B, C = ("0" * 39 + n for n in "1234")


def activity(id, before, after, kind="push"):
    return {"id": id, "activity_type": kind, "before": before, "after": after,
            "ref": "refs/heads/main"}


class Fixture:
    def __init__(self):
        self.rows = [activity(1, "0" * 40, PREV, "branch_creation")]

    def activities(self, *target):
        return iter(self.rows)

    def commits(self, repo, event):
        if event["id"] == 2:
            return [(A, "First change\n\nDetails"), (B, "Second change")]
        if event["id"] == 3:
            return [(C, "Third change")]
        raise AssertionError("unexpected compare")


class WatchTests(unittest.TestCase):
    def test_format(self):
        self.assertEqual(watch.format_alert(REPO, BRANCH, "abcdef" + "0" * 34,
                                           "Résumé fix\n\nDetails"),
                         ("Resume fix", "abcdef screen/main"))
        text, footer = watch.format_alert("acme/an-extremely-long-repo",
                                        "feature/something-long", A, "but there is " * 50)
        self.assertLessEqual(len(text), 84)
        self.assertTrue(watch.body_fits(text))
        self.assertTrue(text.endswith("~"))
        self.assertEqual(len(footer), 21)
        self.assertEqual(footer.count("~"), 2)

    def test_comparison_pages_and_order(self):
        api = watch.GitHub()
        raw = lambda sha: {"sha": sha, "commit": {"message": "change"}}
        pages = [{"total_commits": 2, "commits": [raw(A)]},
                 {"total_commits": 2, "commits": [raw(B)]}]
        with patch.object(api, "pages", return_value=iter(pages)) as fetch:
            self.assertEqual(api.commits(REPO, activity(2, PREV, B, "force_push")),
                             [(A, "change"), (B, "change")])
            fetch.assert_called_once_with(f"/repos/{REPO}/compare/{PREV}...{B}", per_page=100)
        with patch.object(api, "pages", return_value=iter(pages[:1])):
            with self.assertRaisesRegex(ValueError, "incomplete"):
                api.commits(REPO, activity(2, PREV, B))

    def test_pagination_restricts_destination(self):
        class Reply:
            def __init__(self, next_url=None):
                self.headers = Message()
                if next_url:
                    self.headers.add_header("Link", f'<{next_url}>; rel="next"')
            def __enter__(self):
                return self
            def __exit__(self, *exception):
                pass
            def read(self, size):
                return b"[]"

        api = watch.GitHub("test-token")
        with patch.object(api.opener, "open", side_effect=[
            Reply(watch.API + "/repositories/123/activity?after=abc"), Reply()
        ]) as op:
            self.assertEqual(list(api.pages(f"/repos/{REPO}/activity")), [[], []])
            self.assertEqual(op.call_count, 2)
        with patch.object(api.opener, "open", return_value=Reply("https://elsewhere.invalid/")) as op:
            with self.assertRaisesRegex(ValueError, "pagination link"):
                list(api.pages(f"/repos/{REPO}/activity"))
            self.assertEqual(op.call_count, 1)

    def test_baseline_and_resume_after_backpressure(self):
        api = Fixture()
        with tempfile.TemporaryDirectory(prefix="pw-", dir="/tmp") as tmp:
            state = Path(tmp) / "state.json"
            sock = Path(tmp) / "sock"
            self.assertEqual(watch.run(api, [(REPO, BRANCH)], state, sock), 0)
            self.assertEqual(json.loads(state.read_text())["pending"], [])
            api.rows[:0] = [activity(3, B, C, "pr_merge"), activity(2, PREV, B)]
            received = []
            replies = [b"OK\n", b"ERR queue full\n", b"OK\n", b"OK\n"]
            with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as listener:
                listener.bind(str(sock))
                listener.settimeout(5)
                listener.listen()
                def server():
                    for reply in replies:
                        conn, _ = listener.accept()
                        with conn, conn.makefile("rb") as wire:
                            received.append(wire.readline())
                            conn.sendall(reply)
                t = threading.Thread(target=server)
                t.start()
                try:
                    self.assertEqual(watch.run(api, [(REPO, BRANCH)], state, sock), 0)
                    self.assertEqual(len(json.loads(state.read_text())["pending"]), 2)
                    self.assertEqual(watch.run(api, [(REPO, BRANCH)], state, sock), 0)
                finally:
                    t.join(timeout=6)
            self.assertEqual([s.split(b"\t")[0] for s in received],
                             [b"First change", b"Second change", b"Second change", b"Third change"])
            self.assertEqual(json.loads(state.read_text())["pending"], [])
            self.assertEqual(watch.run(api, [(REPO, BRANCH)], state, sock), 0)

    def test_missing_cursor_fails_without_replaying_history(self):
        api = Fixture()
        with tempfile.TemporaryDirectory() as tmp:
            state = Path(tmp) / "state.json"
            watch.run(api, [(REPO, BRANCH)], state, Path(tmp) / "sock")
            original = state.read_bytes()
            api.rows[:] = [activity(3, B, C)]
            self.assertEqual(watch.run(api, [(REPO, BRANCH)], state, Path(tmp) / "sock"), 1)
            self.assertEqual(state.read_bytes(), original)


if __name__ == "__main__":
    unittest.main()

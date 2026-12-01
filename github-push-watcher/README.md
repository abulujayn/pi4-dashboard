# GitHub push watcher

This separate Pi4 process reads [GitHub repository activity](https://docs.github.com/en/rest/repos/repos#list-repository-activities)
for each configured branch. It [compares the before and after commits](https://docs.github.com/en/rest/commits/commits#compare-two-commits)
for each update, in order, and sends each introduced commit as a separate
notification. It connects outbound to GitHub; there is no public listener
and the OLED container remains networkless.

The headline is the commit subject (first non-empty line). The footer is
`abcdef repo/branch`; long values are shortened with `~` so both names and
the six-character hash can fit the dashboard's 21-column footer. The OLED
font is ASCII only, so the watcher normalizes accents and omits characters
it cannot draw. This does not modify commits.

## Configure and run

Python 3.11+; no Python packages. Copy `watches.example.toml` to
`~/.config/pi4-github-watcher/watches.toml`, then add one `[[watch]]` per
repository and branch. Use `auth = "gh"` for a private repo or a higher API
rate limit. Run as the dashboard's Unix user; the watcher uses that user's
existing GitHub CLI login without saving another copy of the token. If
provisioning a separate GitHub credential, only repository contents read
access is needed. Do not put credentials in the TOML file.

From this subdirectory:

```sh
./watch.py --preview-latest         # print what the latest updates would show
./watch.py                          # first successful check baselines each branch
python3 -m unittest -v
```

The preview does not enqueue or update state. For polling, install a copy
of the watcher and the user timer. The installed copy keeps working when
you switch Git branches:

```sh
install -d "$HOME/.config/systemd/user" "$HOME/.local/libexec/pi4-github-watcher"
install -m 755 watch.py "$HOME/.local/libexec/pi4-github-watcher/watch.py"
install -m 644 pi4-github-watcher.{service,timer} "$HOME/.config/systemd/user/"
systemctl --user daemon-reload
systemctl --user enable --now pi4-github-watcher.timer
journalctl --user -u pi4-github-watcher.service -n 30
```

The timer checks about once a minute. For more than one public branch use
auth or increase the interval to avoid GitHub's unauthenticated limit.
Remove/disable it with `systemctl --user disable --now pi4-github-watcher.timer`.

## Delivery and recovery

Normal pushes, force pushes, PR merges and merge-queue merges are checked.
Creating a branch does not replay its existing ancestry; branch deletions
do not alert. First setup also does not replay old events. Multiple pushes
between checks are read separately. The watcher stores a cursor per repo and
branch and keeps unsent notifications in
`${XDG_STATE_HOME:-$HOME/.local/state}/pi4-github-watcher/state.json`.
It retries when the dashboard is unavailable or the queue is full and
removes a message after the dashboard acknowledges it. A crash around the
acknowledgment can repeat the last message; a dashboard restart clears
messages it had already accepted into its own in-memory queue.

If GitHub no longer exposes a saved cursor, or can no longer compare an old
push, the watcher logs the gap instead of guessing or silently skipping it.
To deliberately re-baseline a branch, stop the timer and service and remove
its key from `cursors` in the state file (keep `pending` if you still want
those alerts). Then re-enable the timer. Removed watch entries no longer
collect new alerts, but already queued ones are retained.

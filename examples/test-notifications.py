#!/usr/bin/env python3
"""Exercise a built Podman image end-to-end without opening the OLED."""
from datetime import datetime
from pathlib import Path
import subprocess
import sys
import tempfile
import time


def podman(*args):
    return subprocess.check_output(["podman", *args], text=True)


def wait_for(container, fragment, timeout=5):
    limit = time.monotonic() + timeout
    while time.monotonic() < limit:
        lines = podman("logs", "--timestamps", container).splitlines()
        for line in lines:
            if fragment in line:
                stamp, _ = line.split(" ", 1)
                return datetime.fromisoformat(stamp)
        time.sleep(0.25)
    raise AssertionError(f"not in dashboard output: {fragment!r}\n" + "\n".join(lines))


def main():
    image = sys.argv[1] if len(sys.argv) == 2 else "localhost/pi4-panel"
    with tempfile.TemporaryDirectory(prefix="oled-test-") as tmp:
        container = podman(
            "run", "-d", "--network", "none", "--read-only", "--cap-drop", "all",
            "--security-opt", "no-new-privileges", "--security-opt", "label=type:pi4_oled.process",
            "-v", f"{tmp}:/notify:Z", image,
            "-fake", "-serve", "-timeout", "400ms", "-notify-dir", "/notify",
        ).strip()
        try:
            first_sleep = wait_for(container, "display asleep")
            sender = [
                sys.executable, str(Path(__file__).with_name("notify.py")),
                "--socket", f"{tmp}/notify.sock",
            ]
            subprocess.run([*sender, "--footer", "pi4-dashboard/main", "Keep the screen awake for queued alerts"], check=True)
            subprocess.run([*sender, "Second demo"], check=True)
            first_show = wait_for(
                container, "NOTIFICATION | KEEP THE SCREEN AWAKE FOR QUEUED ALERTS | PI4-DASHBOARD/MAIN", 8,
            )
            first_flash = wait_for(container, "ALERT FLASH ON")
            wake = wait_for(container, "display awake")
            second_show = wait_for(container, "NOTIFICATION | SECOND DEMO", 33)
            assert (second_show - first_show).total_seconds() >= 29.98
            assert first_sleep < first_flash <= wake < first_show < second_show
            assert (first_show - wake).total_seconds() >= 2.50
            limit = time.monotonic() + 33
            while time.monotonic() < limit:
                output = podman("logs", "--timestamps", container)
                sleep = [row for row in output.splitlines() if "display asleep" in row]
                if len(sleep) == 2:
                    second_sleep = datetime.fromisoformat(sleep[-1].split(" ", 1)[0])
                    assert (second_sleep - second_show).total_seconds() >= 29.98
                    sequence = [line.split(" ", 1)[1].split(" | ")[0]
                                for line in output.splitlines()
                                if "ALERT FLASH " in line or "NOTIFICATION |" in line]
                    assert sequence == ["ALERT FLASH ON", "ALERT FLASH OFF"] * 15 + ["NOTIFICATION"] * 2
                    flash_on = [datetime.fromisoformat(line.split(" ", 1)[0])
                                for line in output.splitlines() if "ALERT FLASH ON" in line]
                    intervals = [(b - a).total_seconds() for a, b in zip(flash_on, flash_on[1:])]
                    average = sum(intervals) / len(intervals)
                    assert min(intervals) >= 0.166 and average < 0.195, intervals
                    print(f"Flash cadence: {average:.3f}s per pulse over {(first_show - first_flash).total_seconds():.2f}s")
                    print("PASS: fifteen flashes only at queue start, FIFO, full 30 seconds each, and return to sleep")
                    return
                time.sleep(0.25)
            raise AssertionError("did not return to sleep")
        finally:
            subprocess.run(["podman", "rm", "-f", container], check=True, stdout=subprocess.DEVNULL)


if __name__ == "__main__":
    main()

#!/usr/bin/env python3
"""Verify that the Pi probe policy leaves static checks in force."""
import contextlib
import io
import json
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import pi_runtime


class PiRuntimeTest(unittest.TestCase):
    def start_patch(self, patcher):
        self.addCleanup(patcher.stop)
        return patcher.start()

    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.runtime = Path(directory.name)
        for name in pi_runtime.NATIVE:
            path = self.runtime / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(name)
        for name in pi_runtime.NOTICES:
            shutil.copyfile(pi_runtime.HERE / "pi" / name, self.runtime / name)
        (self.runtime / "apilot-runtime.json").write_text(json.dumps({
            "version": pi_runtime.VERSION,
            "archive_sha256": pi_runtime.SHA256,
            "url": pi_runtime.URL,
            "signed_sha256": {name: pi_runtime.digest(self.runtime / name) for name in pi_runtime.NATIVE},
        }))
        self.start_patch(patch.object(pi_runtime.sys, "platform", "darwin"))
        self.verify_native = self.start_patch(patch.object(pi_runtime.subprocess, "run"))
        self.probe = self.start_patch(patch.object(pi_runtime.subprocess, "check_output"))

    def test_monterey_checks_every_signature_without_running_pi(self):
        self.probe.return_value = "12.7.6\n"
        output = io.StringIO()
        with contextlib.redirect_stdout(output):
            pi_runtime.verify(self.runtime)
        self.assertIn("Pi --version skipped on macOS 12.7.6", output.getvalue())
        self.probe.assert_called_once_with(
            ["/usr/sbin/sysctl", "-n", "kern.osproductversion"], text=True, timeout=8,
        )
        for name in pi_runtime.NATIVE:
            path = self.runtime / name
            self.verify_native.assert_any_call(["/usr/bin/lipo", path, "-verify_arch", "arm64"], check=True)
            self.verify_native.assert_any_call(["/usr/bin/codesign", "--verify", "--strict", path], check=True)

    def test_static_checks_reject_tampering_before_any_version_probe(self):
        (self.runtime / "pi").write_text("modified")
        with self.assertRaisesRegex(ValueError, "Pi binary changed: pi"):
            pi_runtime.verify(self.runtime)
        self.probe.assert_not_called()

    def test_signature_failure_stops_before_any_version_probe(self):
        def check(command, **kwargs):
            if command[0] == "/usr/bin/codesign":
                raise subprocess.CalledProcessError(1, command)
        self.verify_native.side_effect = check
        with self.assertRaises(subprocess.CalledProcessError):
            pi_runtime.verify(self.runtime)
        self.probe.assert_not_called()

    def test_supported_host_must_run_and_match_the_pinned_pi(self):
        for version, reported in (("13.0", pi_runtime.VERSION), ("27.2.1", "0.0.0")):
            with self.subTest(version=version):
                self.probe.reset_mock()
                self.probe.side_effect = [version, reported]
                if reported == pi_runtime.VERSION:
                    pi_runtime.verify(self.runtime)
                else:
                    with self.assertRaisesRegex(ValueError, "Unexpected bundled Pi version"):
                        pi_runtime.verify(self.runtime)
                self.assertEqual(self.probe.call_count, 2)
                self.assertEqual(self.probe.call_args.args[0], [self.runtime / "pi", "--version"])
                self.assertEqual(self.probe.call_args.kwargs["env"]["PI_OFFLINE"], "1")

    def test_unknown_host_version_cannot_skip_the_probe(self):
        self.probe.return_value = "unknown"
        with self.assertRaisesRegex(ValueError, "Could not verify the macOS product version"):
            pi_runtime.verify(self.runtime)


if __name__ == "__main__":
    unittest.main()

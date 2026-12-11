import importlib.util
from pathlib import Path
import subprocess
import unittest
from unittest.mock import patch

SPEC = importlib.util.spec_from_file_location("processing_fixture", Path(__file__).resolve().parents[1] / "deploy/processing/fixture/run.py")
FIXTURE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(FIXTURE)


class CleanupTest(unittest.TestCase):
    def test_all_removals_attempted_and_errors_preserved(self):
        failures = [subprocess.CalledProcessError(1, "first"), OSError("second")]
        with patch.object(FIXTURE.subprocess, "run", side_effect=[failures[0], None, failures[1], None]) as runner:
            with self.assertRaises(ExceptionGroup) as caught:
                FIXTURE.cleanup(["first", "second"], ["network1", "network2"])
        self.assertEqual(list(caught.exception.exceptions), failures)
        self.assertEqual([call.args[0] for call in runner.call_args_list], [
            ["docker", "rm", "-f", "second"], ["docker", "rm", "-f", "first"],
            ["docker", "network", "rm", "network2"], ["docker", "network", "rm", "network1"],
        ])

    def test_original_failure_survives_cleanup_failure(self):
        original = RuntimeError("fixture failed")
        removal = OSError("removal failed")
        with patch.object(FIXTURE.subprocess, "run", side_effect=removal):
            with self.assertRaises(ExceptionGroup) as caught:
                try:
                    raise original
                finally:
                    FIXTURE.cleanup(["container"], [])
        self.assertIs(caught.exception.__context__, original)
        self.assertEqual(list(caught.exception.exceptions), [removal])
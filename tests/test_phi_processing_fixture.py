import importlib.util
from pathlib import Path
import unittest

ROOT = Path(__file__).resolve().parents[1]

class ProcessingFixtureTest(unittest.TestCase):
    def test_disposable_processing_boundary(self):
        path = ROOT / "deploy/processing/fixture/run.py"
        self.assertTrue(path.exists(), "runnable synthetic processing fixture missing")
        spec = importlib.util.spec_from_file_location("processing_fixture", path)
        fixture = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(fixture)
        evidence = fixture.run()
        self.assertEqual(evidence["status"], "synthetic-complete")
        for check in ["controlled_udp_denied", "active_success", "active_cancel", "active_revoke", "local_model", "source", "public_state_denied", "phi_state_denied", "unrelated_peer_denied", "controlled_ip_denied", "controlled_tcp_listener_denied", "positive_listener_control", "relaxed_network_control", "wrong_workspace_read", "wrong_workspace_authorize", "proxy_denied", "subprocess_denied", "no_credentials", "status_only"]:
            self.assertTrue(evidence[check], check)

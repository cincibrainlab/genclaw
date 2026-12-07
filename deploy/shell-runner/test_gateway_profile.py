import json
import os
from pathlib import Path, PurePosixPath
import subprocess
import tempfile
import unittest


ROOT = Path(__file__).resolve().parents[2]


class GatewayProfileTest(unittest.TestCase):
    def render(self, *extra_files, selected_service=None):
        environment = {
            **os.environ,
            "GENCLAW_GATEWAY_IMAGE": "alpine:3.24",
            "GENCLAW_RUNNER_SOCKET_GID": "60001",
            "GENCLAW_WORKSPACES_GID": "60002",
            "GENCLAW_GATEWAY_STATE_DIR": "/tmp/genclaw-fixture/state",
            "GENCLAW_GATEWAY_CONFIG": "/tmp/genclaw-fixture/config.json",
            "GENCLAW_WORKSPACES_DIR": "/workspaces",
            "GENCLAW_RUNNER_SOCKET_DIR": "/run/genclaw-shell-runner",
        }
        args = [
            "docker", "compose", "--env-file", "/dev/null",
            "-f", "docker-compose.yml",
            "-f", "deploy/shell-runner/compose.gateway.yml",
        ]
        for path in extra_files:
            args.extend(["-f", path])
        args.extend(["--profile", "gateway", "config", "--format", "json"])
        if selected_service:
            args.append(selected_service)
        return json.loads(subprocess.check_output(args, cwd=ROOT, env=environment))

    def test_resolved_gateway_profile(self):
        model = self.render(selected_service="sciclaw-gateway")
        gateway = model["services"]["sciclaw-gateway"]
        self.assertEqual(gateway["user"], "65532:65532")
        self.assertTrue(gateway["read_only"])
        self.assertFalse(gateway.get("privileged"))
        self.assertFalse(gateway.get("cap_add"))
        self.assertEqual(gateway["cap_drop"], ["ALL"])
        self.assertEqual(gateway["security_opt"], ["no-new-privileges:true"])
        self.assertFalse(gateway.get("ports"))
        self.assertFalse(gateway.get("build"))
        self.assertFalse(gateway.get("network_mode"))
        self.assertEqual(list(gateway["networks"]), ["genclaw-gateway-services"])
        network = model["networks"]["genclaw-gateway-services"]
        self.assertTrue(network["internal"])
        self.assertFalse(network.get("enable_ipv6"))
        self.assertEqual(network["driver_opts"]["com.docker.network.bridge.gateway_mode_ipv4"], "isolated")
        self.assertEqual(gateway["environment"]["GENCLAW_EXEC_SANDBOX"], "runner")
        default_workspace = PurePosixPath(gateway["environment"]["PICOCLAW_AGENTS_DEFAULTS_WORKSPACE"])
        self.assertTrue(default_workspace.is_relative_to("/var/lib/genclaw"))
        self.assertFalse(default_workspace.is_relative_to("/workspaces"))
        self.assertEqual(
            {m["target"]: m.get("read_only", False) for m in gateway["volumes"]},
            {
                "/var/lib/genclaw": False,
                "/var/lib/genclaw/.picoclaw/config.json": True,
                "/workspaces": False,
                "/run/genclaw-shell-runner": True,
            },
        )
        self.assertTrue(all(not m["bind"]["create_host_path"] for m in gateway["volumes"]))


    def test_only_declared_peers_share_gateway_network(self):
        with tempfile.TemporaryDirectory() as directory:
            peer_file = Path(directory) / "peers.json"
            peer_file.write_text(json.dumps({"services": {
                "fixture-approved": {
                    "image": "alpine:3.24",
                    "networks": ["genclaw-gateway-services"],
                },
                "fixture-unrelated": {"image": "alpine:3.24"},
            }}))
            services = self.render(str(peer_file))["services"]
        gateway = set(services["sciclaw-gateway"]["networks"])
        self.assertEqual(gateway, set(services["fixture-approved"]["networks"]))
        self.assertFalse(gateway.intersection(services["fixture-unrelated"]["networks"]))


if __name__ == "__main__":
    unittest.main()

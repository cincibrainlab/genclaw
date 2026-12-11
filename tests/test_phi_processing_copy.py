"""Copy contract: local inference is not chat admission or OS isolation."""
from pathlib import Path
import unittest

ROOT = Path(__file__).resolve().parents[1]

class PHICopyTest(unittest.TestCase):
    def test_no_claim_that_disabled_chat_is_available(self):
        forbidden = {
            "docs/notes/phi-mode-local-model-flow.md": ["all chats use local inference", "patient channel = local", "Only one or two channels local", "Check three things in order"],
            "docs/phi-mode.html": ["Every chat uses your Ollama", "The result comes back into the same chat flow", "then route only private rooms to PHI", "If it replies, the boundary is working", "Private channel → local model", "Only one part of the stack moves", "Stays on the machine", "<strong>Privacy boundary</strong>"],
        }
        for path, phrases in forbidden.items():
            text = (ROOT / path).read_text()
            for phrase in phrases:
                with self.subTest(path=path, phrase=phrase):
                    self.assertNotIn(phrase, text)
            self.assertIn("PHI chat admission is disabled", text)
            self.assertIn("non-sensitive", text)
            self.assertIn("Local inference; tool/network controls are separate", text)
            self.assertNotIn("No data leaves your machine", text)

    def test_explicit_cloud_mapping_is_not_a_global_lock(self):
        for path in ("docs/phi-mode.html", "docs/notes/phi-mode-local-model-flow.md"):
            text = (ROOT / path).read_text()
            self.assertNotIn("Global PHI denies all gateway admission", text)
            self.assertNotIn("Global `phi` disables gateway chat admission", text)
            self.assertIn("explicit cloud mappings", text)
            self.assertIn("PHI-target", text)

    def test_admission_section_is_target_scoped(self):
        text = (ROOT / "docs/notes/phi-mode-local-model-flow.md").read_text()
        section = text.split("## Chat admission is temporarily unavailable", 1)[1].split("## CLI Commands", 1)[0]
        for phrase in ("effective target", "inherit", "explicit cloud", "heartbeat", "cron"):
            self.assertIn(phrase, section)

if __name__ == "__main__":
    unittest.main()

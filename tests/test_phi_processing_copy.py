"""Copy contract: local inference is not chat admission or OS isolation."""
from pathlib import Path
import unittest

ROOT = Path(__file__).resolve().parents[1]

class PHICopyTest(unittest.TestCase):
    def test_no_claim_that_disabled_chat_is_available(self):
        forbidden = {
            "docs/notes/phi-mode-local-model-flow.md": ["all chats use local inference", "patient channel = local", "Only one or two channels local", "Check three things in order"],
            "docs/phi-mode.html": ["Every chat uses your Ollama", "The result comes back into the same chat flow", "then route only private rooms to PHI", "If it replies, the boundary is working", "Private channel → local model"],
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

if __name__ == "__main__":
    unittest.main()

import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


PREVIEW = Path(__file__).with_name("preview_model_registry.py")


def parent(identity, status="active"):
    uses = ["text", "responses_api", "function_calling"]
    return {
        "status": status, "type": "text2text", "use_cases": uses,
        "flavors": [{
            "model_id": identity, "model_name": identity, "model_type": "text2text",
            "max_model_len": 32768, "use_cases": uses, "deprecated": False,
        }],
    }


class RefreshPreviewTest(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.feed = Path(directory.name, "feed.json")
        self.registry = Path(directory.name, "registry.json")

    def run_preview(self):
        return subprocess.run(
            [sys.executable, PREVIEW, self.feed, "--date", "2026-12-03", "--registry", self.registry],
            capture_output=True, text=True,
        )

    def test_exact_flavor_diff_is_repeatable_and_preserves_registry_and_policy(self):
        reviewed = {
            "display_name": "org/model", "context_window": 16384, "input_modalities": ["text"],
            "responses_api": True, "function_calling": True, "claude_alias": "retain-me",
        }
        registry = {"models": {"org/model": reviewed, "org/retired": reviewed},
                    "disables": [{"id": "org/model-fast", "reason": "incident"}]}
        self.registry.write_text(json.dumps(registry))
        self.feed.write_text(json.dumps([parent("org/model-fast"), parent("org/model")]))
        result = self.run_preview()
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertEqual(result.stdout, self.run_preview().stdout)
        self.assertEqual(self.registry.read_text(), json.dumps(registry))
        report = json.loads(result.stdout)
        self.assertEqual(report["source"], {
            "url": "https://tokenfactory.nebius.com/api/public/models_info",
            "date": "2026-12-03", "sha256": hashlib.sha256(self.feed.read_bytes()).hexdigest(),
        })
        self.assertEqual(list(report["additions"]), ["org/model-fast"])
        self.assertEqual(report["removals"], ["org/retired"])
        self.assertEqual(report["changes"]["org/model"]["context_window"], {"before": 16384, "after": 32768})
        self.assertNotIn("claude_alias", report["changes"]["org/model"])

    def test_conflicting_parent_and_missing_flavor_fields_are_visible(self):
        record = parent("org/new", status="error")
        record["flavors"][0]["use_cases"] = ["text", "function_calling"]
        del record["flavors"][0]["max_model_len"]
        self.feed.write_text(json.dumps([record]))
        self.registry.write_text('{"models": {}}')
        result = self.run_preview()
        self.assertEqual(result.returncode, 0, result.stderr)
        report = json.loads(result.stdout)
        self.assertEqual(report["unresolved"]["org/new"], ["context_window", "responses_api"])
        self.assertIn("Parent status is error", report["conflicts"]["org/new"])
        self.assertIn("Parent and flavor disagree on responses_api", report["conflicts"]["org/new"])
        self.assertIsNone(report["additions"]["org/new"]["responses_api"])
        self.assertEqual(report["provider"]["org/new"]["status"], "error")

    def test_output_modality_loss_and_unresolved_output_are_reviewable(self):
        embedding = parent("org/embed")
        embedding["flavors"][0]["model_type"] = "embedding"
        unknown = parent("org/unknown")
        del unknown["flavors"][0]["model_type"]
        self.feed.write_text(json.dumps([embedding, unknown, parent("org/new")]))
        self.registry.write_text(json.dumps({"models": {"org/embed": {"output_modalities": ["text"]}}}))
        result = self.run_preview()
        self.assertEqual(result.returncode, 0, result.stderr)
        report = json.loads(result.stdout)
        self.assertEqual(report["changes"]["org/embed"]["output_modalities"],
                         {"before": ["text"], "after": ["embedding"]})
        self.assertEqual(report["additions"]["org/new"]["output_modalities"], ["text"])
        self.assertIn("output_modalities", report["unresolved"]["org/unknown"])

    def test_ambiguous_or_malformed_input_stops_the_preview(self):
        record = parent("org/new")
        self.registry.write_text('{"models": {}}')
        for data, reason in [
            ([record, record], "duplicate exact model ID"),
            ([], "empty provider feed"),
            ([{"flavors": []}], "no flavors"),
            ([{"flavors": [{"model_id": " "}]}], "invalid model_id"),
        ]:
            with self.subTest(reason=reason):
                self.feed.write_text(json.dumps(data))
                result = self.run_preview()
                self.assertNotEqual(result.returncode, 0)
                self.assertIn(reason, result.stderr)
                self.assertEqual(result.stdout, "")

    def test_text_model_with_image_use_case_requires_modality_review(self):
        record = parent("org/vision")
        record["flavors"][0]["use_cases"].append("image")
        self.feed.write_text(json.dumps([record]))
        self.registry.write_text('{"models": {}}')
        result = self.run_preview()
        self.assertEqual(result.returncode, 0, result.stderr)
        report = json.loads(result.stdout)
        self.assertEqual(report["additions"]["org/vision"]["input_modalities"], ["text"])
        self.assertIn("Text-only model type with visual use cases", report["conflicts"]["org/vision"])


if __name__ == "__main__":
    unittest.main()

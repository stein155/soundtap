# SPDX-License-Identifier: GPL-3.0-only
# SPDX-FileCopyrightText: 2026 SoundTap contributors

"""The evidence checks a release's hardware reports go through (tools/release/hardware_evidence.py).

release_approval.py checks each model's report with them; test_sign_release.py runs the whole
approval, these the evidence files beside a report and the report's JSON on their own.
"""

import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[3] / "tools/release"))
import hardware_evidence
import release_approval


class EvidenceTests(unittest.TestCase):
    """An evidence file passes only beside its report, named for its model, non-empty, unchanged and used once."""

    def fixture(self, root: Path, target: str = "st10") -> dict:
        """Write one file per required evidence under root and return the report's evidence records."""
        evidence = {}
        for name in hardware_evidence.REQUIRED_EVIDENCE:
            path = root / f"hardware-{target}-{name}.txt"
            path.write_text(name)
            evidence[name] = {"path": path.name, "sha256": hardware_evidence.sha256(path)}
        return evidence

    def validate(self, root: Path, evidence: dict, target: str = "st10") -> None:
        """Check evidence beside a report in root."""
        hardware_evidence.validate_evidence(root.resolve(), evidence, target, hardware_evidence.REQUIRED_EVIDENCE)

    def test_complete_evidence_passes(self) -> None:
        """Every required file present, named for its model and unchanged passes."""
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            self.validate(root, self.fixture(root))

    def test_missing_or_extra_evidence_is_rejected(self) -> None:
        """A report without one of the files, or with one the gate does not ask for, is refused."""
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            evidence = self.fixture(root)
            serial = evidence.pop("serial_log")
            with self.assertRaisesRegex(ValueError, "missing=\\['serial_log'\\]"):
                self.validate(root, evidence)
            evidence["serial_log"] = serial
            evidence["photos"] = serial
            with self.assertRaisesRegex(ValueError, "extra=\\['photos'\\]"):
                self.validate(root, evidence)

    def test_evidence_escape_other_model_and_hash_mismatch_are_rejected(self) -> None:
        """Evidence outside the report's directory, named for another model or changed since is refused."""
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            evidence = self.fixture(root)
            evidence["dmesg"]["path"] = "../outside"
            with self.assertRaisesRegex(ValueError, "asset name"):
                self.validate(root, evidence)
            evidence["dmesg"]["path"] = "hardware-st20-dmesg.txt"
            with self.assertRaisesRegex(ValueError, "asset name"):
                self.validate(root, evidence)
            evidence["dmesg"]["path"] = "hardware-st10-dmesg.txt"
            evidence["dmesg"]["sha256"] = "0" * 64
            with self.assertRaisesRegex(ValueError, "hash mismatch"):
                self.validate(root, evidence)
            evidence["dmesg"]["sha256"] = "not hex"
            with self.assertRaisesRegex(ValueError, "not canonical"):
                self.validate(root, evidence)

    def test_empty_or_duplicate_evidence_is_rejected(self) -> None:
        """An empty evidence file or one file used for two kinds of evidence is refused."""
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            evidence = self.fixture(root)
            empty = root / "hardware-st10-empty.txt"
            empty.write_bytes(b"")
            evidence["dmesg"] = {"path": empty.name, "sha256": hardware_evidence.sha256(empty)}
            with self.assertRaisesRegex(ValueError, "empty"):
                self.validate(root, evidence)
            evidence["dmesg"] = evidence["serial_log"]
            with self.assertRaisesRegex(ValueError, "unique files"):
                self.validate(root, evidence)


class ReportJSONTests(unittest.TestCase):
    """A report is one JSON object without repeated keys, holding exactly the keys asked for."""

    def test_duplicate_keys_are_rejected(self) -> None:
        """A repeated key, which a JSON parser would otherwise resolve silently, is refused."""
        with tempfile.TemporaryDirectory() as temporary:
            report = Path(temporary) / "report.json"
            report.write_text('{"schema_version": 2, "schema_version": 2}')
            with self.assertRaisesRegex(ValueError, "duplicate JSON key"):
                hardware_evidence.load_report(report)

    def test_exact_keys(self) -> None:
        """A non-object or an object with other keys is refused, naming what differs."""
        with self.assertRaisesRegex(hardware_evidence.ReportShapeError, "must be an object"):
            hardware_evidence.require_exact_keys([], {"a"}, "report")
        with self.assertRaisesRegex(hardware_evidence.ReportShapeError, "missing=\\['a'\\], extra=\\['b'\\]"):
            hardware_evidence.require_exact_keys({"b": 1}, {"a"}, "report")
        hardware_evidence.require_exact_keys({"a": 1}, {"a"}, "report")

    def test_no_check_needs_a_console(self) -> None:
        """A production candidate in a closed speaker has no console: every model recovers and rolls back as the others do, over HTTP."""
        for checks in (hardware_evidence.ST10_CHECKS, hardware_evidence.ST20_CHECKS):
            self.assertIn("usb-recovery", checks)
            self.assertIn("bootcount-rollback", checks)
            self.assertFalse([c for c in checks if "serial" in c or "official" in c])

    def test_wla_has_no_usb_stick_check(self) -> None:
        """The WLA has no USB-stick route (dropped 2026-12-01): its report never asks for usb-recovery; the ST300's does."""
        self.assertNotIn("usb-recovery", release_approval.WLA_CHECKS)
        self.assertIn("bootcount-rollback", release_approval.WLA_CHECKS)
        self.assertIn("usb-recovery", release_approval.ST300_CHECKS)

    def test_check_sets_have_no_repeats(self) -> None:
        """Each model's check set names each check once, so a report's exact keys are the set."""
        for checks in (hardware_evidence.ST10_CHECKS, hardware_evidence.ST20_CHECKS):
            self.assertEqual(len(checks), len(set(checks)))


if __name__ == "__main__":
    unittest.main()

# SPDX-License-Identifier: Apache-2.0
import json
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest

import catalog


class CatalogTest(unittest.TestCase):
    def setUp(self):
        temp = TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.directory = Path(temp.name)
        self.candidate = self.directory / "demo.json"
        self.target = catalog.read_target(catalog.ROOT / "target.json")
        self.index = catalog.read_index(catalog.ROOT / "providers", self.target)
        self.new = catalog.read_release(catalog.ROOT / "fixtures/v0.1.1/demo.json", self.target)

    def check(self, **changes):
        self.candidate.write_text(json.dumps(dict(self.new, **changes)))
        return catalog.check_update(self.index, self.candidate, self.target)

    def test_release_update(self):
        self.assertEqual(self.check(), "demo v0.1.0 -> v0.1.1")
        self.index["demo"]["version"] = "v0.1.9"
        self.assertEqual(self.check(version="v0.1.10"), "demo v0.1.9 -> v0.1.10")
        for version in ("v0.1.9", "v0.1.8", "v0.1.010", "latest"):
            with self.subTest(version=version), self.assertRaisesRegex(ValueError, "version"):
                self.check(version=version)

    def test_rejects_identity_change(self):
        with self.assertRaisesRegex(ValueError, "provider"):
            self.check(name="other")
        with self.assertRaisesRegex(ValueError, "repository"):
            self.check(image="registry.example/other@sha256:" + "a" * 64)
        with self.assertRaisesRegex(ValueError, "Kyverno build"):
            self.check(kyvernoBuild="sha256:" + "2" * 64)

    def test_rejects_invalid_release(self):
        for changes in (
            {"name": "a" * 56}, {"name": "../demo"}, {"extra": True},
            {"image": "registry.example/demo:latest"},
            {"image": "registry.example/demo@sha256:" + "A" * 64},
            {"sha256ByArch": {"amd64": "b" * 64}},
            {"sha256ByArch": dict(self.new["sha256ByArch"], arm64="a" * 63)},
            {"sha256ByArch": dict(self.new["sha256ByArch"], arm64=42)},
            {"sha256ByArch": dict(self.new["sha256ByArch"], s390x="a" * 64)},
        ):
            with self.subTest(changes=changes), self.assertRaises(ValueError):
                self.check(**changes)

    def test_rejects_duplicates(self):
        self.check()
        (self.directory / "second.json").write_text(self.candidate.read_text())
        with self.assertRaisesRegex(ValueError, "duplicate provider"):
            catalog.read_index(self.directory, self.target)
        self.candidate.write_text('{"name":"first","name":"second"}')
        with self.assertRaisesRegex(ValueError, "duplicate JSON key"):
            catalog.read_release(self.candidate, self.target)

    def test_rejects_invalid_target(self):
        for change in ({"kyvernoBuild": "latest"}, {"architectures": []},
                       {"architectures": ["amd64", "amd64"]}, {"architectures": ["unknown"]}):
            self.candidate.write_text(json.dumps(dict(self.target, **change)))
            with self.subTest(change=change), self.assertRaises(ValueError):
                catalog.read_target(self.candidate)

    def test_helm_selection(self):
        demo = self.index["demo"]
        self.index["second"] = dict(demo, name="second")
        self.assertEqual(catalog.values(self.index, []), {"celLibraries": []})
        self.assertEqual(catalog.values(self.index, ["demo"]), {"celLibraries": [{
            "name": "demo", "image": demo["image"], "sha256ByArch": demo["sha256ByArch"],
        }]})
        self.assertEqual(catalog.values(self.index, ["second", "demo"]),
                         catalog.values(self.index, ["demo", "second"]))
        for names in (["unknown"], ["demo", "demo"]):
            with self.subTest(names=names), self.assertRaises(ValueError):
                catalog.values(self.index, names)


if __name__ == "__main__":
    unittest.main()

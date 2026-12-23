#!/usr/bin/env python3
"""Run after helm dependency build charts/kyverno. Requires Python 3 and PyYAML."""

import json
import os
from pathlib import Path
import subprocess
import unittest

import yaml


CHART = Path(__file__).resolve().parents[1]
DEMO = {
    "name": "demo",
    "image": "registry.example/demo@sha256:" + "a" * 64,
    "sha256ByArch": {"amd64": "b" * 64, "arm64": "c" * 64},
}
LIBRARIES = [
    DEMO,
    dict(DEMO, name="second", image="localhost:5000/second@sha256:" + "d" * 64),
]


def render(**values):
    return subprocess.run(
        [os.getenv("HELM", "helm"), "template", "kyverno", CHART,
         "--set", "crds.install=false", "-f", "-"],
        input=json.dumps(values), text=True, capture_output=True,
    )


class TestLibraries(unittest.TestCase):
    def pods(self, **values):
        result = render(**values)
        self.assertEqual(result.returncode, 0, result.stderr)
        return {
            doc["metadata"]["name"]: doc["spec"]["template"]["spec"]
            for doc in yaml.safe_load_all(result.stdout)
            if doc and doc["kind"] == "Deployment"
        }

    def test_default(self):
        pods = self.pods()
        self.assertEqual(pods, self.pods(celLibraries=[]))
        self.assertNotIn("KYVERNO_CEL_LIBRARIES", str(pods))
        self.assertNotIn("cel-lib-", str(pods))
        self.assertNotIn("initContainers", pods["kyverno-reports-controller"])

    def test_controllers(self):
        default = self.pods()
        pods = self.pods(celLibraries=LIBRARIES)
        for component in ("background", "cleanup"):
            name = f"kyverno-{component}-controller"
            self.assertEqual(pods[name], default[name])
        for component in ("admission", "reports"):
            pod = pods[f"kyverno-{component}-controller"]
            app, = pod["containers"]
            configs = [json.loads(env["value"]) for env in app["env"]
                       if env["name"] == "KYVERNO_CEL_LIBRARIES"]
            expected = []
            for lib in LIBRARIES:
                name = "cel-lib-" + lib["name"]
                path = "/kyverno-libs/" + lib["name"]
                expected.append(dict(name=lib["name"], path=path + "/library.so",
                                     sha256ByArch=lib["sha256ByArch"]))
                self.assertIn({"name": name, "emptyDir": {}}, pod["volumes"])
                self.assertIn({"name": name, "mountPath": path, "readOnly": True},
                              app["volumeMounts"])
                init, = [item for item in pod["initContainers"] if item["name"] == name]
                self.assertEqual(init["image"], lib["image"])
                self.assertNotIn("command", init)
                self.assertNotIn("args", init)
                self.assertTrue(init["securityContext"]["runAsNonRoot"])
                self.assertEqual(init["volumeMounts"], [{"name": name, "mountPath": "/out"}])
            self.assertEqual(configs, [expected])
            self.assertNotIn("KYVERNO_CEL_LIBRARIES", str(pod["initContainers"]))

    def test_optional_reports(self):
        pods = self.pods(celLibraries=LIBRARIES, reportsController={"enabled": False})
        self.assertNotIn("kyverno-reports-controller", pods)
        pods = self.pods(celLibraries=LIBRARIES, reportsServer={"enabled": True, "waitForReady": True})
        for component in ("admission", "reports"):
            pod = pods[f"kyverno-{component}-controller"]
            names = [init["name"] for init in pod["initContainers"]]
            self.assertIn("cel-lib-demo", names)
            self.assertIn("wait-for-reports-server", names)

    def test_many_providers(self):
        libraries = [dict(DEMO, name=f"provider-{i}") for i in range(32)]
        pods = self.pods(celLibraries=libraries)
        expected = [lib["name"] for lib in libraries]
        for component in ("admission", "reports"):
            pod = pods[f"kyverno-{component}-controller"]
            init = [c["name"] for c in pod["initContainers"] if c["name"].startswith("cel-lib-")]
            self.assertEqual(init, ["cel-lib-" + name for name in expected])
            app, = pod["containers"]
            config, = [json.loads(env["value"]) for env in app["env"]
                       if env["name"] == "KYVERNO_CEL_LIBRARIES"]
            self.assertEqual([lib["name"] for lib in config], expected)

    def test_invalid_values(self):
        for value in (
            {}, ["demo"], [DEMO, DEMO], [dict(DEMO, path="/tmp/test.so")],
            [dict(DEMO, name="../bad")], [dict(DEMO, name="a" * 56)],
            [dict(DEMO, image="example/demo:latest")],
            [dict(DEMO, image="example/demo@sha256:" + "A" * 64)],
            [dict(DEMO, sha256ByArch={})], [dict(DEMO, sha256ByArch={"amd64": "abc"})],
            [dict(DEMO, sha256ByArch={"amd64": "A" * 64})],
            [dict(DEMO, sha256ByArch={"arm64": 42})],
        ):
            with self.subTest(value=value):
                result = render(celLibraries=value)
                self.assertNotEqual(result.returncode, 0)
                self.assertIn("celLibraries", result.stderr)


if __name__ == "__main__":
    unittest.main()

#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""Build and exercise independent Go plugins with Kyverno's CEL loader."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
SDK_MODULE = "github.com/dsx-ai-factory/workload-map/karta/sdk"


def go(*args, cwd=ROOT):
    return subprocess.check_output(["go", *args], cwd=cwd, text=True)


def build_provider(out, name, provider, align):
    flags = []
    if align:
        # Use the host's versions of shared modules, as in build/Dockerfile.
        mod = out / f"{name}.mod"
        mod.write_text(go("run", HERE / "build/align.go", provider / "go.mod"))
        mod.with_suffix(".sum").write_bytes(
            (provider / "go.sum").read_bytes() + (ROOT / "go.sum").read_bytes()
        )
        flags = [f"-modfile={mod}"]
    go("build", *flags, "-buildmode=plugin", "-o", out / f"{name}.so", ".", cwd=provider)


def build(out, sdk, cli):
    provider = sdk / "examples/kyverno-cel"
    host_flags = []
    if cli:
        go("build", "-o", out / "kyverno", "./cmd/cli/kubectl-kyverno")
    else:
        # The small host and demo need only the provider's dependencies.
        mod = out / "host.mod"
        shutil.copyfile(provider / "go.mod", mod)
        shutil.copyfile(provider / "go.sum", mod.with_suffix(".sum"))
        go("mod", "edit", "-module=github.com/kyverno/kyverno",
           f"-replace={SDK_MODULE}={sdk}", mod)
        host_flags = [f"-modfile={mod}"]

    go("build", *host_flags, "-o", out / "smoke", "./examples/cel-plugins/smoke")
    go("build", *host_flags, "-buildmode=plugin", "-o", out / "demo.so", "./examples/cel-plugins/demo")
    build_provider(out, "karta", provider, align=cli)


def library(out, name):
    path = out / f"{name}.so"
    return dict(name=name, path=str(path), sha256=hashlib.sha256(path.read_bytes()).hexdigest())


def check(label, libraries, command, expected, code=0):
    env = dict(os.environ, KYVERNO_CEL_LIBRARIES=json.dumps(libraries))
    run = subprocess.run(command, env=env, capture_output=True, text=True)
    output = run.stdout + run.stderr
    if expected in ("true", "false"):
        matched = run.stdout.strip() == expected
    else:
        matched = expected in output
    if run.returncode != code or not matched:
        raise SystemExit(f"{label} expected exit {code} and {expected!r}, got {run.returncode}\n{output}")
    print(f"PASS  {label}  ({expected})")


def check_policy(out, label, libraries, policy, allowed, denied):
    apply = [out / "kyverno", "apply", policy, "--remove-color", "--resource"]
    check(f"CLI {label} allows {allowed.name}", libraries, apply + [allowed],
          "pass: 1, fail: 0, warn: 0, error: 0, skip: 0")
    check(f"CLI {label} denies {denied.name}", libraries, apply + [denied],
          "pass: 0, fail: 1, warn: 0, error: 0, skip: 0", 1)


def check_schedules(out):
    provider = HERE / "schedules"
    cli = out / "kyverno"
    go("build", "-o", cli, "./cmd/cli/kubectl-kyverno")
    go("test", "./...", cwd=provider)
    build_provider(out, "schedules", provider, align=True)
    libraries = [library(out, "schedules")]

    listing = [cli, "cel", "libraries"]
    reference = subprocess.check_output(
        listing + ["-o", "markdown"], env=dict(os.environ, KYVERNO_CEL_LIBRARIES=""), text=True
    )
    if reference != (HERE / "libraries.md").read_text():
        raise SystemExit("Regenerate libraries.md with kyverno cel libraries -o markdown and no providers")
    check("schedule function", libraries, listing, "schedules.runsOn(string, string) -> int")

    policy, hourly = provider / "policy.yaml", provider / "cronjob.yaml"
    frequent = out / "frequent.yaml"
    frequent.write_text(hourly.read_text().replace('"0 * * * *"', '"*/5 * * * *"'))
    check("no schedule provider", [], [cli, "apply", policy, "--resource", hourly],
          "undeclared reference to 'schedules'", 1)
    check_policy(out, "schedules", libraries, policy, hourly, frequent)


def check_generated(out):
    subprocess.run([out / "kyverno", "create", "cel-plugin", "acme"], cwd=out, check=True,
                   env=dict(os.environ, KYVERNO_CEL_LIBRARIES=""))
    provider = out / "acme"
    for name in ("go.mod", "main.go", "main_test.go", "policy.yaml"):
        if not (provider / name).is_file():
            raise SystemExit(f"Missing generated file acme/{name}")
    subprocess.run(["go", "mod", "tidy"], cwd=provider, check=True, env=dict(os.environ, GOFLAGS=""))
    subprocess.run(["go", "test", "./..."], cwd=provider, check=True)
    build_provider(out, "acme", provider, align=True)

    containers = [{"name": "app", "image": "ghcr.io/example/app:v1"}]
    pod = {"apiVersion": "v1", "kind": "Pod", "metadata": {"name": "sample"},
           "spec": {"containers": containers}}
    allowed, denied = out / "pod.json", out / "denied-pod.json"
    allowed.write_text(json.dumps(pod))
    containers.append({"name": "sidecar", "image": "other.example/sidecar:v1"})
    denied.write_text(json.dumps(pod))
    check_policy(out, "acme", [library(out, "acme")], provider / "policy.yaml", allowed, denied)


def exercise(out, job, cli):
    demo = library(out, "demo")
    karta = library(out, "karta")
    arch = go("env", "GOARCH").strip()
    karta["sha256ByArch"] = {arch: karta.pop("sha256")}
    both = [demo, karta]
    host = [out / "smoke", job]
    image = "demo.isApproved(object.spec.pytorchReplicaSpecs.Worker.template.spec.containers[0].image)"
    worker = "karta.podTemplate(object, 'worker', '').spec.containers.all(c, demo.isApproved(c.image))"

    check("no libraries", [], host + ["object.kind == 'PyTorchJob'"], "true")
    check("non-boolean result", [], host + ["'true'"], "expected a boolean result", 1)
    check("no demo", [], host + [image], "undeclared reference to 'demo'", 1)
    check("demo alone", [demo], host + [image], "true")
    check("no Karta", [demo], host + [worker], "undeclared reference to 'karta'", 1)
    check("worker", both, host + [worker], "true")
    check("master", both, host + [worker.replace("'worker'", "'master'")], "false")
    check("missing role", both, host + [worker.replace("'worker'", "'unknown'")],
          "found no pod template for this role", 1)
    check("wrong digest", [dict(demo, sha256="0" * 64)], host + ["true"], "SHA-256 mismatch", 1)
    check("duplicate name", [demo, demo], host + ["true"], "duplicate library name", 1)
    check("missing architecture", [dict(karta, sha256ByArch={})], host + ["true"],
          f'missing sha256ByArch entry for "{arch}"', 1)

    if cli:
        denied = json.loads(job.read_text())
        containers = denied["spec"]["pytorchReplicaSpecs"]["Worker"]["template"]["spec"]["containers"]
        containers[0]["image"] = "other.example/worker:v1"
        bad_job = out / "denied.json"
        bad_job.write_text(json.dumps(denied))
        check_policy(out, "Karta", [karta], job.parents[1] / "policy.yaml", job, bad_job)
        check_policy(out, "Karta + demo", both, HERE / "policy.yaml", job, bad_job)
        check_generated(out)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("sdk", nargs="?", type=Path, default=ROOT.parent / "workload-map/karta/sdk")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--cli", action="store_true", help="use Kyverno's dependencies and test kyverno apply")
    mode.add_argument("--schedules", action="store_true", help="test just the standalone CronJob example with the CLI")
    args = parser.parse_args()
    sdk = args.sdk.resolve()
    job = sdk / "examples/kyverno-cel/testdata/job.json"
    if not args.schedules and not job.is_file():
        parser.error(f"Cannot find {job}. Pass the path to karta/sdk.")
    os.environ.update(GOWORK="off", CGO_ENABLED="1",
                      GOFLAGS="-mod=readonly -tags=celplugins -trimpath -buildvcs=false")
    os.environ["GOTOOLCHAIN"] = go("env", "GOVERSION").strip()
    with tempfile.TemporaryDirectory() as directory:
        out = Path(directory).resolve()
        if args.schedules:
            check_schedules(out)
            return
        build(out, sdk, args.cli)
        exercise(out, job, args.cli)


if __name__ == "__main__":
    main()

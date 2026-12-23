#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""Validate release metadata offline and render selected libraries for Helm."""

import argparse
import json
from pathlib import Path
import re

ROOT = Path(__file__).resolve().parent
HELM_FIELDS = ("name", "image", "sha256ByArch")
SHA256 = r"[a-f0-9]{64}"
IMAGE = r"[a-z0-9.-]+(:[0-9]+)?/[a-z0-9]+(([._/]|__|-+)[a-z0-9]+)*@sha256:" + SHA256
VERSION = r"v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)"


def unique_fields(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError(f"duplicate JSON key {key!r}")
        result[key] = value
    return result


def read_object(path, fields):
    data = json.loads(path.read_text(encoding="utf-8"), object_pairs_hook=unique_fields)
    if not isinstance(data, dict) or set(data) != set(fields):
        raise ValueError(f"{path} requires exactly {', '.join(fields)}")
    return data


def matches(pattern, value):
    return isinstance(value, str) and re.fullmatch(pattern, value)


def read_target(path):
    target = read_object(path, ("kyvernoBuild", "architectures"))
    if not matches("sha256:" + SHA256, target["kyvernoBuild"]):
        raise ValueError("kyvernoBuild must pin the target build by SHA-256")
    arches = target["architectures"]
    if (not isinstance(arches, list) or not arches
            or any(arch not in ("amd64", "arm64", "s390x") for arch in arches)
            or len(set(arches)) != len(arches)):
        raise ValueError("expected distinct supported Linux architectures")
    return target


def read_release(path, target):
    release = read_object(path, (*HELM_FIELDS, "version", "kyvernoBuild"))
    name = release["name"]
    if not matches(r"[a-z0-9]([-a-z0-9]{0,53}[a-z0-9])?", name):
        raise ValueError(f"{path} requires a DNS label of at most 55 characters")
    if not matches(VERSION, release["version"]):
        raise ValueError(f"{name} requires a vMAJOR.MINOR.PATCH version")
    if release["kyvernoBuild"] != target["kyvernoBuild"]:
        raise ValueError(f"{name} targets a different Kyverno build")
    if not matches(IMAGE, release["image"]):
        raise ValueError(f"{name} requires an image pinned by @sha256")
    hashes = release["sha256ByArch"]
    if not isinstance(hashes, dict) or set(hashes) != set(target["architectures"]):
        raise ValueError(f"{name} must cover exactly the target architectures")
    for arch, digest in hashes.items():
        if not matches(SHA256, digest):
            raise ValueError(f"{name} has an invalid library SHA-256 for {arch}")
    return release


def read_index(directory, target):
    index = {}
    for path in sorted(directory.glob("*.json")):
        release = read_release(path, target)
        name = release["name"]
        if name in index:
            raise ValueError(f"duplicate provider {name}")
        if path.stem != name:
            raise ValueError(f"expected {name}.json, found {path.name}")
        index[name] = release
    if not index:
        raise ValueError(f"no providers found in {directory}")
    return index


def check_update(index, path, target):
    new = read_release(path, target)
    if new["name"] != path.stem or path.stem not in index:
        raise ValueError("update must match an existing provider and filename")
    old = index[path.stem]
    if old["image"].split("@")[0] != new["image"].split("@")[0]:
        raise ValueError("image repository changes require separate review")

    def version(release):
        return tuple(map(int, release["version"][1:].split(".")))

    if version(new) <= version(old):
        raise ValueError(f"version must increase from {old['version']}")
    return f"{path.stem} {old['version']} -> {new['version']}"


def values(index, names):
    if len(names) != len(set(names)):
        raise ValueError("duplicate provider selection")
    libraries = []
    for name in sorted(names):
        if name not in index:
            raise ValueError(f"unknown provider {name!r}")
        libraries.append({field: index[name][field] for field in HELM_FIELDS})
    return {"celLibraries": libraries}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--target", type=Path, default=ROOT / "target.json")
    parser.add_argument("--providers", type=Path, default=ROOT / "providers")
    commands = parser.add_subparsers(dest="command", required=True)
    commands.add_parser("validate")
    commands.add_parser("check-update").add_argument("candidate", type=Path)
    commands.add_parser("values").add_argument("names", nargs="*")
    args = parser.parse_args()
    try:
        target = read_target(args.target)
        index = read_index(args.providers, target)
        if args.command == "validate":
            for name, release in index.items():
                print(name, release["version"])
        elif args.command == "check-update":
            print(check_update(index, args.candidate, target))
        else:
            print(json.dumps(values(index, args.names), sort_keys=True, indent=2))
    except (OSError, ValueError) as error:
        parser.error(str(error))


if __name__ == "__main__":
    main()

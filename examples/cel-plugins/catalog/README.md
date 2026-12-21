# Local CEL provider catalog

A provider releases `demo` v0.1.1. The catalog currently lists v0.1.0 in
[`providers/demo.json`](providers/demo.json). The release PR changes that file.
The operator decides when to generate new Helm values. Kyverno never reads
the catalog.

All image names and digests here are placeholders. The example works offline
with Python 3. It does not publish images, open PRs or install anything.

## Try the update

Run these commands from this directory. The fixture represents the proposed
catalog after the update.

```sh
python3 catalog.py validate
python3 catalog.py values demo
python3 catalog.py check-update fixtures/v0.1.1/demo.json
python3 catalog.py --providers fixtures/v0.1.1 values demo
python3 -B -m unittest -v
```

The check prints `demo v0.1.0 -> v0.1.1`. The image digest changes from
`aaaa…` to `dddd…`. The arm64 library digest changes from `cccc…` to `ffff…`.
The values include only the requested providers. With no names, `values`
returns an empty `celLibraries` list.

Helm accepts the generated JSON directly. With chart dependencies available,
preview the proposed release from this checkout.

```sh
python3 catalog.py --providers fixtures/v0.1.1 values demo |
  helm template kyverno ../../../charts/kyverno -f -
```

## Proposed release PR in a separate catalog repository

Use this directory as the root of that repository. Maintainers pin the
Kyverno build and Linux architectures in [`target.json`](target.json).
`kyvernoBuild` identifies a build record by its SHA-256. A real record
would identify the exact host binaries, Go toolchain, build flags and
shared dependencies. The example checks the identifier for equality.
It cannot prove that a library will load.

1. Provider release automation opens a PR changing only
   `providers/<name>.json`. It bumps the version, pins the OCI image index
   and records the SHA-256 of each platform's `/plugin/library.so`.
2. Read-only CI checks out a clean, trusted base and fetches the proposed
   commit without checking it out. It runs `bash check-pr.sh "$PR_HEAD_SHA"`
   from the base. The script reads one regular JSON file from the proposed
   tree. It rejects a changed repository, build, architecture set or provider
   name and requires a higher `vMAJOR.MINOR.PATCH` version. New providers and
   changes to the trusted target need separate maintainer review.
3. Before approval, verify the signed index against the independently
   approved publisher and recompute the library hashes from the images.
   After review, run native load and policy tests against the pinned host
   on each architecture in isolated runners. These checks are outside this
   offline demo.
4. After merge, the operator selects providers from a reviewed catalog
   revision and uses the resulting values with the matching Kyverno build.

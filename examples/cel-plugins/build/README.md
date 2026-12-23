# Build Kyverno and native CEL libraries

Run these commands from the Kyverno root. Use a Buildx builder with native
workers or emulation for each target architecture. Each build runs the target
platform's Go 1.27.5 compiler and C toolchain with
`CGO_ENABLED=1 -tags=celplugins -trimpath`. All outputs stay local.

The Dockerfile pins the builder and runtime images by index digest.
Both use Debian Bookworm on amd64 and arm64. The Bookworm indexes omit
s390x, so both use Debian Trixie on s390x.

## Test one platform

Choose the Linux platform matching your Docker host. The provider image copies
`/plugin/library.so` to a writable `/out` mount as UID 65534 with mode 0644.
For a local bind mount, run the copy as the directory owner.

```sh
build=examples/cel-plugins/build/build.sh
platform=linux/arm64
"$build" --platform "$platform" --load smoke cel-smoke:local
"$build" --platform "$platform" --load provider cel-demo:local
out=$(mktemp -d)
chmod 755 "$out"
docker run --rm --read-only --user "$(id -u):$(id -g)" -v "$out:/out" cel-demo:local
sha=$(docker run --rm --entrypoint cat cel-demo:local /plugin/library.sha256 | cut -d' ' -f1)
printf '%s\n' '{"image":"ghcr.io/example/worker:v1"}' > "$out/object.json"
docker run --rm --read-only -v "$out:/data:ro" \
  -e KYVERNO_CEL_LIBRARIES="[{\"name\":\"demo\",\"path\":\"/data/library.so\",\"sha256\":\"$sha\"}]" \
  cel-smoke:local /data/object.json 'demo.isApproved(object.image)'
```

Expect `true`. Only load trusted native code. A plugin runs with all host
permissions. Keep the library directory private and read-only during use.

## Build release artifacts

Select a builder with OCI export support, such as a docker-container builder.
Keep the same source revisions and builder images across all commands.

```sh
platforms=linux/amd64,linux/arm64,linux/s390x
for target in kyverno reports-controller kubectl-kyverno smoke; do
  "$build" --platform "$platforms" --oci "/tmp/$target.tar" "$target" "example/$target:v1"
done
"$build" --platform "$platforms" --oci /tmp/demo.tar provider example/demo:v1
"$build" --platform "$platforms" --files /tmp/demo provider
for file in /tmp/demo/linux_*/library.sha256; do echo "$file"; cat "$file"; done
```

Each platform directory contains `library.so` and its SHA-256 checksum.
Use the hex value under the matching Go architecture in `sha256ByArch`.
Pin the provider image separately by its registry index digest. To export
a host binary, use `--files DIR` with its target and omit the image name.

## Build another provider

Point `--provider` at a checkout containing the module and its local
replacements. Both `--module` (relative to that checkout) and `--package`
(relative to the module) default to `.`. The package must be `main` and
export `func KyvernoCEL() cel.SingletonLibrary`.

```sh
"$build" --platform "$platforms" --provider ../workload-map/karta/sdk \
  --module examples/kyverno-cel --oci /tmp/karta.tar provider example/karta:v1
"$build" --platform "$platforms" --provider ../workload-map/karta/sdk \
  --module examples/kyverno-cel --files /tmp/karta provider
```

Only the provider is compiled. The build writes a temporary module file and
checksum file outside both checkouts. Shared modules use Kyverno's versions.
For example, Karta requests `k8s.io/api` v0.37.4 and this host uses v0.37.1.
The build selects v0.37.1 and excludes v0.37.4 to prevent a transitive upgrade.
It preserves the SDK's relative replacement. Conflicting replacements fail.
Keep both modules tidy and test each library with the actual host for every
platform. Rebuild the library when the toolchain, build flags or shared
packages change.

# Native CEL libraries for Kyverno

A team already uses a Go library to count scheduled starts for a CronJob.
The [standalone example](schedules/README.md) exposes that code to a
Kyverno policy as `schedules.runsOn`. From the repository root, run
`./examples/cel-plugins/check.py --schedules` to build the CLI and provider
and test both policy decisions. It needs Go 1.27.5, a C compiler and Python 3
on Linux or macOS.

![The schedule provider counts 24 hourly starts or 288 five-minute starts. The policy allows at most 24.](../../img/cel-function.png)

## Inspect the local compiler

Run `kyverno cel libraries` with this branch's CLI to see the library IDs
and function signatures for cluster-scoped `ValidatingPolicy` in Kubernetes
mode. It includes operators and internal entries. The command inspects the
local process. It does not query the controllers or the provider catalog.

The [built-in list](libraries.md) uses no external providers. Regenerate it
from the repository root with the same CLI. The standalone check compares
this file with the compiler output.

```sh
KYVERNO_CEL_LIBRARIES='[]' kyverno cel libraries -o markdown > examples/cel-plugins/libraries.md
```

## Combine providers

[This policy](policy.yaml) checks worker images when a user creates or updates a
`kubeflow.org/v1` PyTorchJob. Kyverno passes the full job as `object`. Karta
returns the worker Pod template. The empty instance selects the single template
for that role. The [demo library](demo/main.go) checks each container image.

```cel
karta.podTemplate(object, 'worker', '').spec.containers.all(c, demo.isApproved(c.image))
```

In the sample job, `ghcr.io/example/worker:v1` passes. Selecting `master` instead
returns `false` for `other.example/master:v1`. An unknown role raises a CEL error.
The policy uses `failurePolicy: Fail` and `validationActions: [Deny]`.

![Helm stages each provider in its own volume. Kyverno loads the libraries at startup and combines two functions in a worker image check.](../../img/cel-libraries.png)

The engine has no provider list built into it. Add one entry to
`celLibraries` for each trusted provider and roll out the controllers.
Each library can expose several functions. Use distinct library names,
function namespaces and overload IDs. No change to Kyverno is needed
when adding a compatible provider to a plugin-enabled build.

## Run locally

Use Go 1.27.5, a C compiler and Python 3 on a platform that supports Go plugins.
Run from the Kyverno root with a trusted checkout of the Karta SDK containing
`examples/kyverno-cel` and its `testdata/job.json`.

```sh
./examples/cel-plugins/check.py ../workload-map/karta/sdk
```

The script builds the [small CEL host](smoke/main.go) once with Kyverno's
[loader](../../pkg/cel/nativeplugins). It restarts that binary with no libraries,
with `demo.so`, then with both `demo.so` and `karta.so`. It checks the results
above and verifies that a bad digest, a duplicate name or a missing architecture
stops startup. This check uses a temporary copy of the provider's Go module
dependencies. Neither checkout changes.

To exercise the Kyverno policy compiler and admission evaluator locally, run

```sh
./examples/cel-plugins/check.py --cli ../workload-map/karta/sdk
```

This builds the CLI and host with Kyverno's dependencies and aligns the
providers' shared packages. It runs `kyverno apply` with two PyTorchJob policies.

- The CLI loads only `karta.so` for the Karta SDK's `examples/kyverno-cel/policy.yaml`.
  The policy checks the image prefix with CEL's `startsWith`.
- The [combined policy](policy.yaml) uses `karta.so` and `demo.so` together.

For each policy, expect one pass for the original job and one denial after
changing the worker image to `other.example/worker:v1`.

The CLI check also generates an `acme` provider in a temporary directory,
runs its Go tests and builds `acme.so`. With only that library loaded, the
generated policy allows a Pod running `ghcr.io/example/app:v1` and denies it
when a second container uses `other.example/sidecar:v1`. No cluster is required.

## Create a provider

From the Kyverno root, use the CLI in this checkout to generate a standalone
Go module. Docker Buildx packages the library in a local provider image.

```sh
go run ./cmd/cli/kubectl-kyverno create cel-plugin acme
go -C acme mod tidy
go -C acme test ./...
./examples/cel-plugins/build/build.sh --platform "linux/$(go env GOARCH)" \
  --provider ./acme --load provider cel-acme:local
```

The generated `acme/policy.yaml` evaluates
`object.spec.containers.all(c, acme.isApproved(c.image))` against the incoming
Pod. To change the allowed prefix, edit `acme/main.go` and its tests in
`acme/main_test.go`, then rebuild the provider image.

## Load a library

![Each controller Pod gets one init container and one temporary volume per provider. Restarting the controller reuses the file. Replacing the Pod stages it again.](../../img/cel-pod-startup.png)

Only load trusted native code. A plugin runs with the host's privileges.
Keep plugin files and their directories read-only to untrusted users.

1. Build the admission controller, reports controller and CLI once with
   `CGO_ENABLED=1` and `-tags celplugins`. Default builds reject configured plugins.
2. Build each provider as a Go `main` package with `-buildmode=plugin`. Export
   `func KyvernoCEL() cel.SingletonLibrary`. Match the host's Go toolchain,
   platform, build flags and shared packages. Rebuild providers when these change.
3. Set `KYVERNO_CEL_LIBRARIES` to a JSON array. Each entry needs the library's
   `LibraryName()` as `name`, an absolute `.so` path as `path`, and either
   `sha256` or a `sha256ByArch` map keyed by Go architecture. Restart the host
   to load changes. Kyverno exposes these functions to cluster-scoped
   `ValidatingPolicy` resources in Kubernetes mode.

See the [build instructions](build/), [provider catalog](catalog/) and
[Helm configuration](../../charts/kyverno/README.md#native-cel-libraries)
for packaging, selecting and deploying providers.

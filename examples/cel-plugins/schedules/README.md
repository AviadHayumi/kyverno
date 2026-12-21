# Count scheduled starts on a maintenance day

The [policy](policy.yaml) checks the incoming [CronJob](cronjob.yaml) on
create or update. It requires an explicit UTC time zone. The [provider](main.go)
counts scheduled starts on January 1, 2027. The policy sets the limit.

```cel
has(object.spec.timeZone) && object.spec.timeZone == 'Etc/UTC' &&
schedules.runsOn(object.spec.schedule, '2027-01-01') <= 24
```

| Schedule | Scheduled starts | Decision |
| --- | ---: | --- |
| `0 * * * *` | 24 | Allow |
| `*/5 * * * *` | 288 | Deny |

The count covers one UTC day, including midnight at the start. It ignores
suspension, missed starts and concurrency settings. The function accepts
five-field cron schedules up to 256 bytes. Invalid inputs return a CEL error.

## Try it locally

Run from the Kyverno root with Go 1.27.5 and a C compiler on Linux or macOS.
For a single command that builds both binaries, checks the [library
list](../libraries.md) and tests both decisions, run

```sh
./examples/cel-plugins/check.py --schedules
```

To inspect each step, use the commands below instead. The alignment helper
writes a temporary module file so the provider uses the same versions of
shared Go dependencies as the CLI.

```sh
p=examples/cel-plugins/schedules
out=$(mktemp -d)
go -C "$p" test ./...
export CGO_ENABLED=1 GOWORK=off
export GOFLAGS="-mod=readonly -tags=celplugins -trimpath -buildvcs=false"
go build -o "$out/kyverno" ./cmd/cli/kubectl-kyverno
go run ./examples/cel-plugins/build/align.go "$p/go.mod" > "$out/provider.mod"
cat "$p/go.sum" go.sum > "$out/provider.sum"
go -C "$p" build -modfile="$out/provider.mod" -buildmode=plugin -o "$out/schedules.so" .
```

Only load trusted code. The plugin runs with the CLI's privileges.
Register the library at startup and evaluate the hourly schedule.

```sh
sha=$(shasum -a 256 "$out/schedules.so" | cut -d' ' -f1)
export KYVERNO_CEL_LIBRARIES="[{\"name\":\"schedules\",\"path\":\"$out/schedules.so\",\"sha256\":\"$sha\"}]"
"$out/kyverno" cel libraries | grep schedules
"$out/kyverno" apply "$p/policy.yaml" --resource "$p/cronjob.yaml"
```

Expect one pass. Change the schedule to every five minutes and run again.
Expect one failure and exit code 1.

```sh
sed 's|schedule: .*|schedule: "*/5 * * * *"|' "$p/cronjob.yaml" > "$out/frequent.yaml"
"$out/kyverno" apply "$p/policy.yaml" --resource "$out/frequent.yaml"
```

## Package the provider

The [shared builder](../build/README.md) can also package the library as a
Linux init container. This command loads the image into local Docker.

```sh
./examples/cel-plugins/build/build.sh --platform "linux/$(go env GOARCH)" \
  --provider ./examples/cel-plugins/schedules --load provider cel-schedules:local
```

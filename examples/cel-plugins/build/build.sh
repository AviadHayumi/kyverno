#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

usage() {
    echo "Usage: $0 --platform linux/ARCH[,linux/ARCH...] [--provider DIR [--module DIR] [--package DIR]] (--load | --oci FILE | --files DIR) TARGET [IMAGE]" >&2
    exit 2
}

root=$(cd "$(dirname "$0")/../../.." && pwd)
platform=
output=
provider=
module=
package=
while [[ $# -gt 0 ]]; do
    case "$1" in
        --platform) platform=${2:?}; shift 2 ;;
        --provider) provider=${2:?}; shift 2 ;;
        --module) module=${2:?}; shift 2 ;;
        --package) package=${2:?}; shift 2 ;;
        --load) output=load; shift ;;
        --oci|--files) output=${1#--}; dest=${2:?}; shift 2 ;;
        *) break ;;
    esac
done
[[ $platform =~ ^linux/(amd64|arm64|s390x)(,linux/(amd64|arm64|s390x))*$ ]] || usage
target=${1:-}
args=(--platform "$platform" --file "$root/examples/cel-plugins/build/Dockerfile")
if [[ $target == provider ]]; then
    if [[ -n $provider ]]; then
        module=${module:-.}
        [[ -f "$provider/$module/go.mod" ]] || usage
    else
        [[ -z $module && -z $package ]] || usage
        provider="$root/examples/cel-plugins/demo"
    fi
    args+=(--build-context "provider-src=$provider" --build-arg "PROVIDER_MODULE=$module"
           --build-arg "PROVIDER_PACKAGE=${package:-.}")
else
    [[ -z $provider && -z $module && -z $package ]] || usage
    case "$target" in
        kyverno|reports-controller) host="cmd/$target" ;;
        kubectl-kyverno) host="cmd/cli/$target" ;;
        smoke) host="examples/cel-plugins/$target" ;;
        *) usage ;;
    esac
    args+=(--build-arg "HOST_PACKAGE=$host")
fi
case "$output" in
    load)
        [[ $# == 2 && $platform != *,* ]] || usage
        args+=(--load --tag "$2") ;;
    oci)
        [[ $# == 2 ]] || usage
        args+=(--output "type=oci,dest=$dest" --tag "$2") ;;
    files)
        [[ $# == 1 ]] || usage
        if [[ $target == provider ]]; then target="provider-files"; else target="host-files"; fi
        args+=(--output "type=local,dest=$dest") ;;
    *) usage ;;
esac
exec docker buildx build "${args[@]}" --target "$target" "$root"

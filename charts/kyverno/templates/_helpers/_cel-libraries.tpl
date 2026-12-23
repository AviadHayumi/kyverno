{{/* Validate the provider list before rendering any pod fields. Only pass
the library identity, mounted path and file digests to the controller. */}}
{{- define "kyverno.celLibraries.config" -}}
{{- if not (kindIs "slice" .) -}}
  {{- fail "celLibraries must be a list" -}}
{{- end -}}
{{- $seen := dict -}}
{{- $config := list -}}
{{- $image := "^([a-z0-9.-]+(:[0-9]+)?/)?[a-z0-9]+(([._/]|__|-+)[a-z0-9]+)*(:[A-Za-z0-9_][A-Za-z0-9_.-]{0,127})?@sha256:[a-f0-9]{64}$" -}}
{{- range $index, $lib := . -}}
  {{- if or (not (kindIs "map" $lib)) (omit $lib "name" "image" "sha256ByArch") -}}
    {{- fail (printf "celLibraries[%d] must contain only name, image and sha256ByArch" $index) -}}
  {{- end -}}
  {{- if or (not (kindIs "string" $lib.name)) (not (regexMatch "^[a-z0-9]([-a-z0-9]{0,53}[a-z0-9])?$" $lib.name)) -}}
    {{- fail (printf "celLibraries[%d].name must be a DNS label of at most 55 characters" $index) -}}
  {{- end -}}
  {{- if hasKey $seen $lib.name -}}
    {{- fail (printf "celLibraries contains duplicate name %q" $lib.name) -}}
  {{- end -}}
  {{- $_ := set $seen $lib.name true -}}
  {{- if or (not (kindIs "string" $lib.image)) (not (regexMatch $image $lib.image)) -}}
    {{- fail (printf "celLibraries[%d].image must be pinned by @sha256:<64 lowercase hex digits>" $index) -}}
  {{- end -}}
  {{- if or (not (kindIs "map" $lib.sha256ByArch)) (empty $lib.sha256ByArch) -}}
    {{- fail (printf "celLibraries[%d].sha256ByArch must be a nonempty map" $index) -}}
  {{- end -}}
  {{- range $arch, $sha := $lib.sha256ByArch -}}
    {{- if or (not (regexMatch "^[a-z0-9]+$" $arch)) (not (kindIs "string" $sha)) (not (regexMatch "^[a-f0-9]{64}$" $sha)) -}}
      {{- fail (printf "celLibraries[%d].sha256ByArch requires a GOARCH key and 64 lowercase hex digits per entry" $index) -}}
    {{- end -}}
  {{- end -}}
  {{- $path := printf "/kyverno-libs/%s/library.so" $lib.name -}}
  {{- $config = append $config (dict "name" $lib.name "path" $path "sha256ByArch" $lib.sha256ByArch) -}}
{{- end -}}
{{- if $config -}}
  {{- $config | mustToJson -}}
{{- end -}}
{{- end -}}

{{- define "kyverno.celLibraries.initContainers" -}}
{{- range . }}
- name: cel-lib-{{ .name }}
  image: {{ .image | quote }}
  securityContext:
    runAsUser: 65534
    runAsGroup: 65534
    runAsNonRoot: true
    privileged: false
    allowPrivilegeEscalation: false
    readOnlyRootFilesystem: true
    capabilities:
      drop:
        - ALL
    seccompProfile:
      type: RuntimeDefault
  volumeMounts:
    - name: cel-lib-{{ .name }}
      mountPath: /out
{{- end }}
{{- end -}}

{{- define "kyverno.celLibraries.volumeMounts" -}}
{{- range . }}
- name: cel-lib-{{ .name }}
  mountPath: /kyverno-libs/{{ .name }}
  readOnly: true
{{- end }}
{{- end -}}

{{- define "kyverno.celLibraries.volumes" -}}
{{- range . }}
- name: cel-lib-{{ .name }}
  emptyDir: {}
{{- end }}
{{- end -}}

{{- define "org.labels" -}}
app.kubernetes.io/part-of: codeaf-org
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}
{{- define "org.image" -}}
{{- $override := index .root.Values.images .name -}}
{{- if $override -}}{{ $override }}{{- else -}}
{{ .root.Values.registry }}/codeaf-org{{ if ne .name "codeaf" }}-{{ .name }}{{ end }}:{{ .root.Values.tag }}
{{- end -}}
{{- end -}}

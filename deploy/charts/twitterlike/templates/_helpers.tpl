{{- define "twitterlike.labels" -}}
app.kubernetes.io/part-of: twitterlike
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{/* 映像位址：有 digest 用 digest，否則用 global.imageTag */}}
{{- define "twitterlike.image" -}}
{{- $root := index . 0 -}}{{- $name := index . 1 -}}
{{- $digest := index $root.Values.images $name | default "" -}}
{{- if $digest -}}
{{ $root.Values.global.registry }}/{{ $name }}@{{ $digest }}
{{- else -}}
{{ $root.Values.global.registry }}/{{ $name }}:{{ $root.Values.global.imageTag }}
{{- end -}}
{{- end -}}

{{- define "twitterlike.podSecurity" -}}
runAsNonRoot: true
# distroless 的 nonroot（映像裡是名稱，k8s 需要數字才能驗證不是 root）
runAsUser: 65532
runAsGroup: 65532
seccompProfile:
  type: RuntimeDefault
{{- end -}}

{{- define "twitterlike.containerSecurity" -}}
allowPrivilegeEscalation: false
capabilities:
  drop: ["ALL"]
{{- end -}}

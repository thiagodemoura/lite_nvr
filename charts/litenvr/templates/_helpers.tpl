{{- define "litenvr.fullname" -}}
{{- if contains .Chart.Name .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name .Chart.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}

{{- define "litenvr.mqttName" -}}
{{- printf "%s-mqtt" (include "litenvr.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "litenvr.secretName" -}}
{{- if .Values.existingSecret -}}{{ .Values.existingSecret }}{{- else -}}{{ include "litenvr.fullname" . }}{{- end -}}
{{- end -}}

{{- define "litenvr.labels" -}}
app.kubernetes.io/part-of: litenvr
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version }}
{{- end -}}

{{- define "litenvr.mqttHost" -}}
{{- if .Values.mqtt.enabled -}}
{{ include "litenvr.mqttName" . }}:{{ .Values.mqtt.service.port }}
{{- else -}}
{{ .Values.mqtt.externalHost }}
{{- end -}}
{{- end -}}

{{/* Stored password: reuses the existing Secret's value so it does not change on every upgrade. */}}
{{- define "litenvr.keepSecret" -}}
{{- $ctx := index . 0 -}}{{- $key := index . 1 -}}{{- $given := index . 2 -}}
{{- if $given -}}
{{- $given -}}
{{- else -}}
{{- $old := lookup "v1" "Secret" $ctx.Release.Namespace (include "litenvr.fullname" $ctx) -}}
{{- if and $old $old.data (hasKey $old.data $key) -}}
{{- index $old.data $key | b64dec -}}
{{- else -}}
{{- randAlphaNum 20 -}}
{{- end -}}
{{- end -}}
{{- end -}}

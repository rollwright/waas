{{- define "waas-ui.name" -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- end }}

{{- define "waas-ui.labels" -}}
app.kubernetes.io/name: waas-ui
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Values.image.tag | default .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version }}
{{- end }}

{{- define "waas-ui.selector" -}}
app.kubernetes.io/name: waas-ui
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- /* The values checked: someone who may record, and a database for more than one pod. */}}
{{- define "waas-ui.check" -}}
{{- if and (gt (int .Values.replicas) 1) (not .Values.database.secret.name) }}
{{- fail "replicas above 1 need database.secret.name: in memory, each pod would keep its own deployments" }}
{{- end }}
{{- if not (or .Values.keys.secret .Values.oidc.issuers) }}
{{- fail "keys.secret or oidc.issuers is required, or no pipeline could record" }}
{{- end }}
{{- if and .Values.ingress.enabled (not .Values.ingress.host) }}
{{- fail "ingress.host is required with the ingress enabled" }}
{{- end }}
{{- end }}

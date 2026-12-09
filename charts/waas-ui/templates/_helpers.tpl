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

{{- /* The values checked: a database, and someone who may record. */}}
{{- define "waas-ui.check" -}}
{{- if not .Values.database.secret.name }}
{{- fail "database.secret.name is required: a Secret holding the PostgreSQL URL" }}
{{- end }}
{{- if not (or .Values.keys.secret .Values.oidc.issuers) }}
{{- fail "keys.secret or oidc.issuers is required, or no pipeline could record" }}
{{- end }}
{{- if and .Values.ingress.enabled (not .Values.ingress.host) }}
{{- fail "ingress.host is required with the ingress enabled" }}
{{- end }}
{{- end }}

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
{{- with .Values.login.providers }}
{{- if not (or $.Values.login.url $.Values.ingress.host) }}
{{- fail "login.url or ingress.host is required with login.providers: where providers send people back to" }}
{{- end }}
{{- if and (gt (int $.Values.replicas) 1) (not $.Values.login.sessionKey.secret) }}
{{- fail "replicas above 1 need login.sessionKey.secret: with a random key, a session holds on one pod only" }}
{{- end }}
{{- range . }}
{{- if not (and .clientSecret .clientSecret.secret .clientSecret.key) }}
{{- fail (printf "login provider %s: clientSecret.secret and clientSecret.key are required" .name) }}
{{- end }}
{{- end }}
{{- end }}
{{- if and .Values.ingress.enabled (not .Values.ingress.host) }}
{{- fail "ingress.host is required with the ingress enabled" }}
{{- end }}
{{- end }}

{{- /* The UI's address for sign-in callbacks. */}}
{{- define "waas-ui.loginURL" -}}
{{- .Values.login.url | default (printf "https://%s" .Values.ingress.host) | trimSuffix "/" -}}
{{- end }}

{{- /* The environment variable a provider's client secret is read from. */}}
{{- define "waas-ui.clientSecretEnv" -}}
WAAS_UI_LOGIN_{{ . | upper | replace "-" "_" }}_CLIENT_SECRET
{{- end }}

{{- /* login.yaml: the providers, each client secret read from its environment variable. */}}
{{- define "waas-ui.loginConfig" -}}
{{- $providers := list }}
{{- range .Values.login.providers }}
{{- $p := omit . "clientSecret" }}
{{- $_ := set $p "clientSecretEnv" (include "waas-ui.clientSecretEnv" .name) }}
{{- $providers = append $providers $p }}
{{- end }}
{{- dict "url" (include "waas-ui.loginURL" .) "sessionHours" (int .Values.login.sessionHours) "providers" $providers | toYaml }}
{{- end }}

{{- define "nosquare.name" -}}
{{- if contains .Chart.Name .Release.Name }}{{ .Release.Name | trunc 52 | trimSuffix "-" }}{{ else }}{{ printf "%s-%s" .Release.Name .Chart.Name | trunc 52 | trimSuffix "-" }}{{ end }}
{{- end }}

{{- define "nosquare.selector" -}}
app.kubernetes.io/name: {{ .Chart.Name }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{- define "nosquare.labels" -}}
{{ include "nosquare.selector" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ .Chart.Name }}-{{ .Chart.Version | replace "+" "_" }}
{{- end }}

{{/* A released chart carries the digest of its image in the file image.digest. It applies only to the image it was taken
from: a tag or another repository set in the values wins. */}}
{{- define "nosquare.image" -}}
{{- $i := .Values.image }}
{{- $released := .Files.Get "image.digest" | trim }}
{{- if $i.digest }}{{ $i.repository }}@{{ $i.digest }}
{{- else if and $released (not $i.tag) (eq $i.repository "ghcr.io/layer87-labs/nosquare") }}{{ $i.repository }}:{{ .Chart.AppVersion }}@{{ $released }}
{{- else }}{{ $i.repository }}:{{ $i.tag | default .Chart.AppVersion }}
{{- end }}
{{- end }}

{{- define "nosquare.host" -}}
{{ (urlParse (required "baseURL is required, e.g. https://nosquare.example.org" .Values.baseURL)).hostname }}
{{- end }}

{{- define "nosquare.podSecurity" -}}
automountServiceAccountToken: false
enableServiceLinks: false
securityContext:
  runAsNonRoot: true
  runAsUser: 65532
  runAsGroup: 65532
  seccompProfile: {type: RuntimeDefault}
{{- with .Values.imagePullSecrets }}
imagePullSecrets: {{ toYaml . | nindent 2 }}
{{- end }}
{{- end }}

{{- define "nosquare.containerSecurity" -}}
allowPrivilegeEscalation: false
readOnlyRootFilesystem: true
capabilities: {drop: [ALL]}
{{- end }}

{{- define "nosquare.serviceAccountName" -}}
{{- .Values.serviceAccount.name | default (ternary (include "nosquare.name" .) "default" .Values.serviceAccount.create) }}
{{- end }}

{{/* Variables of the server and the migration that name the database: always from Secrets. */}}
{{- define "nosquare.secretEnv" -}}
- name: {{ .name }}
  valueFrom: {secretKeyRef: {name: {{ .ref.name | quote }}, key: {{ .ref.key | quote }}}}
{{- end }}

{{/* Where a pod may run, for the server and the migration alike. */}}
{{- define "nosquare.scheduling" -}}
{{- with .Values.priorityClassName }}
priorityClassName: {{ . | quote }}
{{- end }}
{{- with .Values.nodeSelector }}
nodeSelector: {{- toYaml . | nindent 2 }}
{{- end }}
{{- with .Values.tolerations }}
tolerations: {{- toYaml . | nindent 2 }}
{{- end }}
{{- with .Values.affinity }}
affinity: {{- toYaml . | nindent 2 }}
{{- end }}
{{- end }}

{{/* What nobody should overlook before the address is public. Both can be answered with a deliberate value. */}}
{{- define "nosquare.checkExposure" -}}
{{- range $name := list "NOSQUARE_DATABASE_URL" "NOSQUARE_DATABASE_OWNER_URL" "NOSQUARE_SMTP_PASSWORD" }}
{{- if hasKey ($.Values.settings | default dict) $name }}
{{- fail (printf "settings.%s is a password in your values: put it into a Secret and name it in database.serverSecret, database.ownerSecret or smtp.secret" $name) }}
{{- end }}
{{- end }}
{{- if and .Values.httpRoute.enabled (not .Values.httpRoute.parentRefs) }}
{{- fail "httpRoute.parentRefs is missing: name the Gateway the route belongs to, e.g. [{name: gateway, namespace: gateway-system}]" }}
{{- end }}
{{- if or .Values.ingress.enabled .Values.httpRoute.enabled }}
{{- if not (hasKey (.Values.settings | default dict) "NOSQUARE_TRUSTED_PROXIES") }}
{{- fail "settings.NOSQUARE_TRUSTED_PROXIES is missing: name the networks your ingress controller connects from, or all visitors share one limit and one of them can block sign-in for everybody. \"\" if there is no proxy that sets X-Forwarded-For" }}
{{- end }}
{{- if and .Values.networkPolicy.enabled (not .Values.networkPolicy.ingressFrom) }}
{{- fail "networkPolicy.ingressFrom is missing: name the namespace or pods of your ingress controller, or every pod of the cluster can go around it. [{namespaceSelector: {}}] if that is what you want" }}
{{- end }}
{{- end }}
{{- end }}

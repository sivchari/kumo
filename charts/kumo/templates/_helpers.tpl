{{/*
Expand the name of the chart.
*/}}
{{- define "kumo.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
We truncate at 63 chars because some Kubernetes name fields are limited to this (by the DNS naming spec).
If release name contains chart name it will be used as a full name.
*/}}
{{- define "kumo.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{/*
Create chart name and version as used by the chart label.
*/}}
{{- define "kumo.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels
*/}}
{{- define "kumo.labels" -}}
helm.sh/chart: {{ include "kumo.chart" . }}
{{ include "kumo.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/*
Selector labels
*/}}
{{- define "kumo.selectorLabels" -}}
app.kubernetes.io/name: {{ include "kumo.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
In-cluster kumo endpoint injected into Pods.
*/}}
{{- define "kumo.endpoint" -}}
{{- printf "http://%s.%s.svc.cluster.local:4566" (include "kumo.fullname" .) .Release.Namespace }}
{{- end }}

{{/*
Namespace selector for AWS env injection: the opt-in label unless
injection.namespaceSelector overrides it.
*/}}
{{- define "kumo.injectionNamespaceSelector" -}}
{{- $default := dict "matchLabels" (dict .Values.injection.namespaceLabelKey .Values.injection.namespaceLabelValue) }}
{{- toYaml (.Values.injection.namespaceSelector | default $default) }}
{{- end }}

{{/*
Environment variables injected into every container and init container.
*/}}
{{- define "kumo.injectionEnv" -}}
- name: AWS_ENDPOINT_URL
  value: {{ include "kumo.endpoint" . | quote }}
- name: AWS_ACCESS_KEY_ID
  value: {{ .Values.injection.aws.accessKeyId | quote }}
- name: AWS_SECRET_ACCESS_KEY
  value: {{ .Values.injection.aws.secretAccessKey | quote }}
- name: AWS_DEFAULT_REGION
  value: {{ .Values.injection.aws.region | quote }}
{{- end }}

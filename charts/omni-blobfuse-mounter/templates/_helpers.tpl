{{/*
Expand the name of the chart.
*/}}
{{- define "omni-blobfuse-mounter.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Create a default fully qualified app name.
Truncated to 63 chars because Kubernetes name fields are limited to this.
*/}}
{{- define "omni-blobfuse-mounter.fullname" -}}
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
Chart label — used to track the chart version that installed a resource.
*/}}
{{- define "omni-blobfuse-mounter.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels applied to every resource.
*/}}
{{- define "omni-blobfuse-mounter.labels" -}}
helm.sh/chart: {{ include "omni-blobfuse-mounter.chart" . }}
{{ include "omni-blobfuse-mounter.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
app.kubernetes.io/part-of: cast-ai-omni
{{- end }}

{{/*
Selector labels — used by the DaemonSet selector and pod template.
*/}}
{{- define "omni-blobfuse-mounter.selectorLabels" -}}
app.kubernetes.io/name: {{ include "omni-blobfuse-mounter.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
ServiceAccount name — either the override, the release fullname, or a custom value.
*/}}
{{- define "omni-blobfuse-mounter.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "omni-blobfuse-mounter.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{/*
Name of the Secret that holds Azure Blob credentials.
If azure.existingSecret is set, that name is used.
Otherwise, a Secret is created with the release fullname + "-azure-creds".
*/}}
{{- define "omni-blobfuse-mounter.secretName" -}}
{{- if .Values.azure.existingSecret }}
{{- .Values.azure.existingSecret }}
{{- else }}
{{- printf "%s-azure-creds" (include "omni-blobfuse-mounter.fullname" .) }}
{{- end }}
{{- end }}

{{/*
Key within the Secret for the storage account name.
*/}}
{{- define "omni-blobfuse-mounter.secretKeyAccountName" -}}
{{- if .Values.azure.existingSecret -}}
{{- .Values.azure.existingSecretKeys.storageAccountName -}}
{{- else -}}
STORAGE_ACCOUNT_NAME
{{- end -}}
{{- end }}

{{/*
Key within the Secret for the storage account key.
*/}}
{{- define "omni-blobfuse-mounter.secretKeyAccountKey" -}}
{{- if .Values.azure.existingSecret -}}
{{- .Values.azure.existingSecretKeys.storageAccountKey -}}
{{- else -}}
STORAGE_ACCOUNT_KEY
{{- end -}}
{{- end }}

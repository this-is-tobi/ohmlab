{{/*
Chart full name (used for labelling).
*/}}
{{- define "ohmlab.fullname" -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/*
Labels of the argocd-agent principal's objects, upstream's own.
*/}}
{{- define "ohmlab.agentPrincipalLabels" -}}
app.kubernetes.io/name: argocd-agent-principal
app.kubernetes.io/part-of: argocd-agent
app.kubernetes.io/component: principal
{{- end -}}

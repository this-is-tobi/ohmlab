{{/*
Labels of the agent's objects, upstream's own.
*/}}
{{- define "argocd-agent.labels" -}}
app.kubernetes.io/name: argocd-agent-agent
app.kubernetes.io/part-of: argocd-agent
app.kubernetes.io/component: agent
{{- end -}}

{{/* Labels on every resource. The selector uses the same two. */}}
{{- define "afterdose.labels" -}}
app.kubernetes.io/name: afterdose
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/* Settings the server and adduser both read. */}}
{{- define "afterdose.env" -}}
- name: DATABASE_URL
  value: sqlite:/data/overlay.db
- name: SECRET_KEY
  valueFrom:
    secretKeyRef:
      name: {{ .Release.Name }}
      key: SECRET_KEY
- name: SYNC_SECRET
  valueFrom:
    secretKeyRef:
      name: {{ .Release.Name }}
      key: SYNC_SECRET
{{- range $name, $value := .Values.env }}
- name: {{ $name }}
  value: {{ $value | quote }}
{{- end }}
{{- end }}

{{/* Pod settings for a non-root, distroless-style container. */}}
{{- define "afterdose.podSecurity" -}}
runAsNonRoot: true
runAsUser: 65532
runAsGroup: 65532
fsGroup: 65532
seccompProfile:
  type: RuntimeDefault
{{- end }}

{{/* Locked-down container settings. */}}
{{- define "afterdose.containerSecurity" -}}
allowPrivilegeEscalation: false
readOnlyRootFilesystem: true
capabilities:
  drop: [ALL]
{{- end }}

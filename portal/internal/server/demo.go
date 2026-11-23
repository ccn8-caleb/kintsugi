package server

// Placeholder data shown on the dashboard until real integrations exist.
// Nothing here is read from a cluster, cloud account or secret store.
// Replace each piece as the corresponding integration is built:
//   - demoSummary / demoClusters: cluster inventory (EKS API / Flux status)
//   - demoConfigs: config storage (SSM / ConfigMaps)
//   - demoSecrets: secret store metadata (Secrets Manager / ESO status)

// demoFields lists the overview response fields that come from this file, so
// the UI can label them "Sample data". Keep it in sync when replacing a piece.
var demoFields = []string{
	"summary.clustersHealthy",
	"summary.gitopsStatus",
	"summary.monthlySpendUsd",
	"clusters",
	"configs",
	"secrets",
}

func demoSummary(activeAlerts int) map[string]any {
	return map[string]any{
		"clustersHealthy": "2 / 3 Active",
		"gitopsStatus":    "In Sync",
		"activeAlerts":    activeAlerts, // real: policy violations from the audit DB
		"monthlySpendUsd": 412,
	}
}

var demoClusters = []map[string]any{
	{
		"name":           "prod-core-01",
		"environment":    "production",
		"k8sVersion":     "1.31",
		"nodes":          6,
		"gitRevision":    "main@8f3a1c2",
		"status":         "healthy",
		"overlayPath":    "gitops/clusters/prod/kustomization.yaml",
		"connectPrereq":  "Requires active Tailscale/VPN session and ProdReadOnly IAM role.",
		"connectCommand": "aws eks update-kubeconfig --name prod-core-01 --region ap-northeast-1 && kubectl get pods -A",
	},
	{
		"name":           "staging-app-01",
		"environment":    "staging",
		"k8sVersion":     "1.31",
		"nodes":          3,
		"gitRevision":    "main@8f3a1c2",
		"status":         "healthy",
		"overlayPath":    "gitops/clusters/staging/kustomization.yaml",
		"connectPrereq":  "Requires StagingEngineer IAM role.",
		"connectCommand": "aws eks update-kubeconfig --name staging-app-01 --region ap-northeast-1",
	},
	{
		"name":           "dev-sandbox-01",
		"environment":    "development",
		"k8sVersion":     "1.30",
		"nodes":          0,
		"gitRevision":    "main@8f3a1c2",
		"status":         "sleeping",
		"overlayPath":    "gitops/clusters/dev/kustomization.yaml",
		"connectPrereq":  "Scaled to zero by FinOps off-hours policy (7 PM – 7 AM).",
		"connectCommand": "aws eks update-kubeconfig --name dev-sandbox-01 --region ap-northeast-1",
	},
}

var demoConfigs = []map[string]string{
	{"key": "LOG_LEVEL", "environment": "production", "value": "info"},
	{"key": "LOG_LEVEL", "environment": "development", "value": "debug"},
	{"key": "FINOPS_OFFHOURS_CRON", "environment": "development", "value": "0 19 * * 1-5"},
}

var demoSecrets = []map[string]string{
	{"key": "DATABASE_URL", "vaultPath": "aws-sm://kintsugi/prod/db-url", "esoStatus": "SecretSynced"},
	{"key": "GRAFANA_PROXY_TOKEN", "vaultPath": "aws-sm://kintsugi/prod/grafana", "esoStatus": "SecretSynced"},
}

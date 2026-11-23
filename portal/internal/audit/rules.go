package audit

// Rule is a policy rule as stored in the policy_rules table. The table is the
// only source of rules: the portal reads it directly, and the kintsugi-audit
// CLI fetches it from the portal.
type Rule struct {
	ID           string   `json:"id"`
	Scope        string   `json:"scope"`       // one of the Scope* constants
	Environment  string   `json:"environment"` // "all" or a single environment
	Severity     string   `json:"severity"`    // "info" | "warn" | "block"
	Description  string   `json:"description"`
	RequiredKeys []string `json:"requiredKeys"`
	Enabled      bool     `json:"enabled"`
}

// Rule scopes: what a rule checks.
const (
	ScopeTerraformTag   = "terraform_tag"   // tags on Terraform resources under infra/ or terraform/
	ScopeK8sLabel       = "k8s_label"       // metadata.labels on Kubernetes manifests under gitops/
	ScopeDockerLabel    = "docker_label"    // labels on local Docker containers
	ScopeFleetAlignment = "fleet_alignment" // reported by cluster integrations, not by the repo scan
)

// Finding statuses.
const (
	StatusPass      = "pass"
	StatusDrift     = "drift"     // fails a warn/info rule, or could not be verified
	StatusViolation = "violation" // fails a block rule; makes the scan exit non-zero
)

// failStatus is the status for a resource that fails rule r.
func failStatus(r Rule) string {
	if r.Severity == "block" {
		return StatusViolation
	}
	return StatusDrift
}

// appliesTo reports whether r is enabled for the scanned environment.
func (r Rule) appliesTo(env string) bool {
	return r.Enabled && (r.Environment == "all" || r.Environment == env)
}

// rulesFor returns the rules with the given scope that apply to env.
func rulesFor(rules []Rule, scope, env string) []Rule {
	var out []Rule
	for _, r := range rules {
		if r.Scope == scope && r.appliesTo(env) {
			out = append(out, r)
		}
	}
	return out
}

// missingKeys returns the required keys not present in have.
func missingKeys(required []string, have map[string]bool) []string {
	missing := []string{}
	for _, k := range required {
		if !have[k] {
			missing = append(missing, k)
		}
	}
	return missing
}

package config

import (
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
)

// OIDCProvider is one OpenID Connect identity provider. Several can be enabled
// at once (e.g. Authentik and Microsoft 365 during a migration).
//
// Providers are listed in OIDC_PROVIDERS (comma-separated IDs); each one's
// settings use the prefix OIDC_<ID>_, e.g. for ID "microsoft":
//
//	OIDC_PROVIDERS=authentik,microsoft
//	OIDC_MICROSOFT_ISSUER_URL=https://login.microsoftonline.com/<tenant-id>/v2.0
//	OIDC_MICROSOFT_CLIENT_ID=...
//	OIDC_MICROSOFT_CLIENT_SECRET=...
//	OIDC_MICROSOFT_DISPLAY_NAME=Microsoft 365
//	OIDC_MICROSOFT_SUBJECT_CLAIM=oid
type OIDCProvider struct {
	// ID appears in URLs (/api/v1/auth/oidc/<id>/callback). It can be renamed
	// without unlinking users: identities are keyed by the issuer URL.
	ID           string
	DisplayName  string   // sign-in button label (default: the ID)
	IssuerURL    string   // must match the provider's discovery "issuer" exactly
	ClientID     string   //
	ClientSecret string   //
	Scopes       []string // default "openid email profile"
	// SubjectClaim is the ID token claim that identifies the user (default
	// "sub"). Use "oid" for Microsoft Entra ID: it is the user's object ID and
	// stays the same across app registrations, unlike Entra's per-app "sub".
	SubjectClaim string
	// RequiredAMR, if set, must appear in the ID token's "amr" claim (e.g.
	// "mfa"), so sign-ins without provider-enforced MFA are refused. Leave
	// empty for Entra ID (enforce MFA with Conditional Access instead).
	RequiredAMR string
}

var providerIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}$`)

func loadOIDCProviders() ([]OIDCProvider, error) {
	if os.Getenv("OIDC_ISSUER_URL") != "" && os.Getenv("OIDC_PROVIDERS") == "" {
		return nil, fmt.Errorf("OIDC settings are now per provider: set OIDC_PROVIDERS=<id> and OIDC_<ID>_ISSUER_URL etc. (see .env.example)")
	}

	var providers []OIDCProvider
	for _, id := range strings.Split(os.Getenv("OIDC_PROVIDERS"), ",") {
		id = strings.TrimSpace(strings.ToLower(id))
		if id == "" {
			continue
		}
		if !providerIDPattern.MatchString(id) {
			return nil, fmt.Errorf("OIDC_PROVIDERS: invalid provider ID %q (use lowercase letters, digits and dashes)", id)
		}
		if slices.ContainsFunc(providers, func(p OIDCProvider) bool { return p.ID == id }) {
			return nil, fmt.Errorf("OIDC_PROVIDERS: duplicate provider ID %q", id)
		}
		p, err := loadOIDCProvider(id)
		if err != nil {
			return nil, err
		}
		for _, other := range providers {
			if other.IssuerURL == p.IssuerURL {
				return nil, fmt.Errorf("OIDC providers %q and %q have the same issuer URL", other.ID, id)
			}
		}
		providers = append(providers, p)
	}
	return providers, nil
}

func loadOIDCProvider(id string) (OIDCProvider, error) {
	prefix := "OIDC_" + strings.ToUpper(strings.ReplaceAll(id, "-", "_")) + "_"
	get := func(key, fallback string) string { return envOrDefault(prefix+key, fallback) }

	p := OIDCProvider{
		ID:           id,
		DisplayName:  get("DISPLAY_NAME", id),
		IssuerURL:    strings.TrimSpace(get("ISSUER_URL", "")),
		ClientID:     get("CLIENT_ID", ""),
		ClientSecret: get("CLIENT_SECRET", ""),
		Scopes:       strings.Fields(get("SCOPES", "openid email profile")),
		SubjectClaim: get("SUBJECT_CLAIM", "sub"),
		RequiredAMR:  get("REQUIRED_AMR", ""),
	}

	var missing []string
	for key, val := range map[string]string{"ISSUER_URL": p.IssuerURL, "CLIENT_ID": p.ClientID, "CLIENT_SECRET": p.ClientSecret} {
		if val == "" {
			missing = append(missing, prefix+key)
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return OIDCProvider{}, fmt.Errorf("OIDC provider %q is listed in OIDC_PROVIDERS but %s not set", id, strings.Join(missing, ", "))
	}

	u, err := url.Parse(p.IssuerURL)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return OIDCProvider{}, fmt.Errorf("%sISSUER_URL must be an absolute URL, got %q", prefix, p.IssuerURL)
	}
	if err := checkMicrosoftIssuer(u); err != nil {
		return OIDCProvider{}, fmt.Errorf("%sISSUER_URL: %w", prefix, err)
	}
	if !slices.Contains(p.Scopes, "openid") {
		return OIDCProvider{}, fmt.Errorf("%sSCOPES must include openid", prefix)
	}
	return p, nil
}

// checkMicrosoftIssuer rejects Entra ID's multi-tenant endpoints. They would
// accept accounts from any Microsoft tenant (or personal accounts), and their
// discovery documents don't name a fixed issuer, so tokens can't be pinned to
// your organisation.
func checkMicrosoftIssuer(u *url.URL) error {
	if !strings.EqualFold(u.Host, "login.microsoftonline.com") {
		return nil
	}
	tenant := strings.ToLower(strings.Split(strings.Trim(u.Path, "/"), "/")[0])
	switch tenant {
	case "common", "organizations", "consumers", "":
		return fmt.Errorf("use your tenant-specific issuer https://login.microsoftonline.com/<tenant-id>/v2.0, not %q", tenant)
	}
	if !strings.HasSuffix(strings.TrimRight(u.Path, "/"), "/v2.0") {
		return fmt.Errorf("use the v2.0 issuer: https://login.microsoftonline.com/%s/v2.0", tenant)
	}
	return nil
}

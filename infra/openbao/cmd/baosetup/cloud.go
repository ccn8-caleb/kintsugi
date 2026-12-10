package main

// Cloud secrets engines: OpenBao's AWS and Azure engines mint short-lived
// cloud credentials for other projects' tools (build-helpers' real-cloud
// tests, for one). In OpenBao 2.x they're external plugins, not part of the
// server binary, so this installs them from pinned releases, verifies them
// against digests recorded here, registers and mounts them. See the README's
// "Cloud credentials" section.

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/openbao/openbao/api/v2"
)

// pluginsDir is mounted read-only into the container as the server's
// plugin_directory (compose.yaml, config/openbao.hcl). Gitignored.
const pluginsDir = "plugins"

// pluginRelease is one engine plugin release from github.com/openbao/openbao-plugins.
type pluginRelease struct {
	Engine  string            // "aws" or "azure": the catalog name and mount path
	Version string            // release tag suffix, e.g. v0.3.3
	Arch    map[string]string // GOARCH -> asset platform suffix
	SHA256  map[string]string // GOARCH -> SHA-256 of the .tar.gz asset
}

// cloudPlugins pins each release and its archives' digests, taken from the
// release's checksums file when they were added here. A download that
// doesn't match is refused. To upgrade: change Version and the digests
// (checksums-secrets-<engine>.txt in the release), and run -cloud-engines.
var cloudPlugins = []pluginRelease{
	{
		Engine: "aws", Version: "v0.3.3",
		Arch: map[string]string{"amd64": "amd64_v1", "arm64": "arm64_v8"},
		SHA256: map[string]string{
			"amd64": "468030d8462a154e3e66c9b7e7df951c8e37973aec0e6ab3df37af567c4af825",
			"arm64": "549d72a9570920cb07be425a4487a4e7abc78d311b3e6ca85b3e4ee9bfbf4931",
		},
	},
	{
		Engine: "azure", Version: "v0.23.1",
		Arch: map[string]string{"amd64": "amd64_v1", "arm64": "arm64_v8"},
		SHA256: map[string]string{
			"amd64": "d95d43232ef2a8e4894111cc249e69bec6854727a61a89d885d470bc8ffa89e4",
			"arm64": "1cd2b80d6a4f6a4fcf407031dbcca730dfae3a48dd90e9476a024645b090ba4f",
		},
	},
}

// Binary is the plugin executable's name, as it is inside the archive.
func (p pluginRelease) Binary(arch string) string {
	return "openbao-plugin-secrets-" + p.Engine + "_linux_" + p.Arch[arch]
}

// URL is where the release archive is downloaded from.
func (p pluginRelease) URL(arch string) string {
	return fmt.Sprintf("https://github.com/openbao/openbao-plugins/releases/download/secrets-%s-%s/%s.tar.gz",
		p.Engine, p.Version, p.Binary(arch))
}

// CatalogName is the plugin's name in OpenBao's catalog. Re-registering it
// with a new binary (an upgrade) replaces the entry; mounts then reload.
func (p pluginRelease) CatalogName() string { return "secrets-" + p.Engine }

// verifyAndExtract checks the archive against the pinned digest, then
// returns the named binary from it.
func verifyAndExtract(archive []byte, wantSHA, binary string) ([]byte, error) {
	sum := sha256.Sum256(archive)
	if got := hex.EncodeToString(sum[:]); got != wantSHA {
		return nil, fmt.Errorf("checksum mismatch: got %s, want %s (refusing to install)", got, wantSHA)
	}
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%s not found in the archive", binary)
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag == tar.TypeReg && filepath.Base(h.Name) == binary {
			return io.ReadAll(io.LimitReader(tr, 512<<20))
		}
	}
}

// installPlugins downloads (unless already present), verifies, registers
// and mounts the AWS and Azure engines. arch is the server's architecture.
func installPlugins(ctx context.Context, c *api.Client, arch string) error {
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		return err
	}
	mounts, err := c.Sys().ListMountsWithContext(ctx)
	if err != nil {
		return err
	}
	for _, p := range cloudPlugins {
		want, ok := p.SHA256[arch]
		if !ok {
			return fmt.Errorf("no pinned %s plugin for architecture %s", p.Engine, arch)
		}
		path := filepath.Join(pluginsDir, p.Binary(arch))
		bin, err := os.ReadFile(path)
		if err != nil {
			archive, err := download(ctx, p.URL(arch))
			if err != nil {
				return fmt.Errorf("%s plugin: %w", p.Engine, err)
			}
			if bin, err = verifyAndExtract(archive, want, p.Binary(arch)); err != nil {
				return fmt.Errorf("%s plugin %s: %w", p.Engine, p.Version, err)
			}
			// 0755: the container's openbao user runs it through the read-only mount.
			if err := os.WriteFile(path, bin, 0o755); err != nil {
				return err
			}
			fmt.Printf("downloaded and verified the %s plugin %s\n", p.Engine, p.Version)
		}
		sum := sha256.Sum256(bin)
		if err := c.Sys().RegisterPluginWithContext(ctx, &api.RegisterPluginInput{
			Name: p.CatalogName(), Type: api.PluginTypeSecrets, Command: p.Binary(arch), SHA256: hex.EncodeToString(sum[:]),
		}); err != nil {
			return fmt.Errorf("register the %s plugin (is plugin_directory set and the plugins/ mount in place? docker compose up -d): %w", p.Engine, err)
		}
		if _, mounted := mounts[p.Engine+"/"]; mounted {
			// Picks up a re-registered (upgraded) binary.
			if _, err := c.Sys().ReloadPluginWithContext(ctx, &api.ReloadPluginInput{Plugin: p.CatalogName()}); err != nil {
				return fmt.Errorf("reload the %s plugin: %w", p.Engine, err)
			}
			continue
		}
		if err := c.Sys().MountWithContext(ctx, p.Engine, &api.MountInput{
			Type:        p.CatalogName(),
			Description: "Short-lived " + p.Engine + " credentials (baosetup -cloud-engines)",
		}); err != nil {
			return fmt.Errorf("enable the %s engine: %w", p.Engine, err)
		}
		fmt.Printf("enabled the %s secrets engine at %s/\n", p.Engine, p.Engine)
	}
	return nil
}

func download(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 256<<20))
}

// awsRootKey is the part of `aws iam create-access-key` output baosetup reads.
type awsRootKey struct {
	AccessKey struct {
		AccessKeyID     string `json:"AccessKeyId"`
		SecretAccessKey string `json:"SecretAccessKey"`
	} `json:"AccessKey"`
}

// azureRootSecret is the part of `az ad app credential reset` output baosetup reads.
type azureRootSecret struct {
	AppID    string `json:"appId"`
	Password string `json:"password"`
	Tenant   string `json:"tenant"`
}

// readRootJSON decodes the root credential JSON piped to stdin, strictly:
// unknown shapes are an error rather than an empty credential.
func readRootJSON(r io.Reader, v any) error {
	data, err := io.ReadAll(io.LimitReader(bufio.NewReader(r), 1<<20))
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return errors.New("nothing on stdin: pipe the credential JSON in (see the README)")
	}
	return json.Unmarshal(data, v)
}

// configureAWSRoot stores the AWS engine's root key, then has OpenBao
// rotate it: the key that was piped in stops working, and only OpenBao
// knows the new one. A brand-new IAM key can take a few seconds to work,
// so the rotation is retried briefly.
func configureAWSRoot(ctx context.Context, c *api.Client, stdin io.Reader, region string) error {
	var k awsRootKey
	if err := readRootJSON(stdin, &k); err != nil {
		return fmt.Errorf("-aws-root: %w", err)
	}
	if k.AccessKey.AccessKeyID == "" || k.AccessKey.SecretAccessKey == "" {
		return errors.New("-aws-root: expected the JSON of `aws iam create-access-key` (AccessKey.AccessKeyId and SecretAccessKey)")
	}
	if _, err := c.Logical().WriteWithContext(ctx, "aws/config/root", map[string]any{
		"access_key": k.AccessKey.AccessKeyID, "secret_key": k.AccessKey.SecretAccessKey, "region": region,
	}); err != nil {
		return fmt.Errorf("write aws/config/root: %w", err)
	}
	if err := retry(ctx, 90*time.Second, func() error {
		_, err := c.Logical().WriteWithContext(ctx, "aws/config/rotate-root", nil)
		return err
	}); err != nil {
		return fmt.Errorf("rotate the AWS root key (the piped-in key is still stored; rerun to retry): %w", err)
	}
	fmt.Println("configured the AWS engine and rotated its key: the key you piped in no longer works")
	return nil
}

// configureAzureRoot stores the Azure engine's identity, then has OpenBao
// rotate its secret, as for AWS. Entra ID can take a while to accept a new
// secret, so the rotation is retried for longer.
func configureAzureRoot(ctx context.Context, c *api.Client, stdin io.Reader, subscription string) error {
	var s azureRootSecret
	if err := readRootJSON(stdin, &s); err != nil {
		return fmt.Errorf("-azure-root: %w", err)
	}
	if s.AppID == "" || s.Password == "" || s.Tenant == "" {
		return errors.New("-azure-root: expected the JSON of `az ad app credential reset` (appId, password, tenant)")
	}
	if subscription == "" {
		return errors.New("-azure-root needs -azure-subscription")
	}
	if _, err := c.Logical().WriteWithContext(ctx, "azure/config", map[string]any{
		"subscription_id": subscription, "tenant_id": s.Tenant, "client_id": s.AppID, "client_secret": s.Password,
	}); err != nil {
		return fmt.Errorf("write azure/config: %w", err)
	}
	if err := retry(ctx, 3*time.Minute, func() error {
		_, err := c.Logical().WriteWithContext(ctx, "azure/rotate-root", nil)
		return err
	}); err != nil {
		return fmt.Errorf("rotate the Azure engine's secret (the piped-in secret is still stored; rerun to retry): %w", err)
	}
	fmt.Println("configured the Azure engine and rotated its secret: the secret you piped in no longer works")
	return nil
}

func retry(ctx context.Context, limit time.Duration, f func() error) error {
	deadline := time.Now().Add(limit)
	for {
		err := f()
		if err == nil || time.Now().After(deadline) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(5 * time.Second):
		}
	}
}

// consumer is a project whose tools read their own secrets and cloud
// credentials from this OpenBao.
type consumer struct {
	Name             string
	AWSRoleARN       string // assumed by the AWS engine for aws/creds/<name>
	AzureAppObjectID string // the app the Azure engine adds a short-lived secret to
	MaxTTL           string // longest a credential lives, e.g. 3h
}

var consumerName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// PolicyName is the consumer's policy, and its token's display name.
func (k consumer) PolicyName() string { return "consumer-" + k.Name }

// TokenFile is where the consumer's token is written.
func (k consumer) TokenFile() string { return filepath.Join(secretsDir, k.Name+"-token") }

// Policy lets the consumer read its own KV secrets
// (secret/kintsugi/<name>/...), get credentials from its own engine roles,
// read the Azure engine's non-secret config (tenant and subscription), and
// revoke its own leases. Nothing else.
func (k consumer) Policy() string {
	n := k.Name
	var b strings.Builder
	fmt.Fprintf(&b, "# %s: written by baosetup -consumer %s.\n", k.PolicyName(), n)
	fmt.Fprintf(&b, "path \"secret/data/%s/%s/*\" { capabilities = [\"read\"] }\n", prefix, n)
	fmt.Fprintf(&b, "path \"secret/metadata/%s/%s\" { capabilities = [\"list\"] }\n", prefix, n)
	fmt.Fprintf(&b, "path \"secret/metadata/%s/%s/*\" { capabilities = [\"list\", \"read\"] }\n", prefix, n)
	if k.AWSRoleARN != "" {
		fmt.Fprintf(&b, "path \"aws/creds/%s\" { capabilities = [\"read\", \"update\"] }\n", n)
		fmt.Fprintf(&b, "path \"sys/leases/revoke/aws/creds/%s/*\" { capabilities = [\"update\"] }\n", n)
	}
	if k.AzureAppObjectID != "" {
		fmt.Fprintf(&b, "path \"azure/creds/%s\" { capabilities = [\"read\"] }\n", n)
		fmt.Fprintf(&b, "path \"azure/config\" { capabilities = [\"read\"] }\n")
		fmt.Fprintf(&b, "path \"sys/leases/revoke/azure/creds/%s/*\" { capabilities = [\"update\"] }\n", n)
	}
	return b.String()
}

// setupConsumer writes the consumer's engine roles and policy, and issues
// or renews its token.
func setupConsumer(ctx context.Context, c *api.Client, k consumer) error {
	if !consumerName.MatchString(k.Name) {
		return fmt.Errorf("-consumer %q: use lowercase letters, digits and dashes", k.Name)
	}
	ttl, err := time.ParseDuration(k.MaxTTL)
	if err != nil {
		return fmt.Errorf("-consumer-ttl: %w", err)
	}
	if k.AWSRoleARN != "" {
		if _, err := c.Logical().WriteWithContext(ctx, "aws/roles/"+k.Name, map[string]any{
			"credential_type": "assumed_role", "role_arns": []string{k.AWSRoleARN},
			"default_sts_ttl": int(ttl.Seconds()), "max_sts_ttl": int(ttl.Seconds()),
		}); err != nil {
			return fmt.Errorf("write aws/roles/%s (run -cloud-engines and -aws-root first): %w", k.Name, err)
		}
		fmt.Printf("AWS role %s: assumes %s for up to %s\n", k.Name, k.AWSRoleARN, k.MaxTTL)
	}
	if k.AzureAppObjectID != "" {
		if _, err := c.Logical().WriteWithContext(ctx, "azure/roles/"+k.Name, map[string]any{
			"application_object_id": k.AzureAppObjectID, "ttl": k.MaxTTL, "max_ttl": k.MaxTTL,
		}); err != nil {
			return fmt.Errorf("write azure/roles/%s (run -cloud-engines and -azure-root first): %w", k.Name, err)
		}
		fmt.Printf("Azure role %s: a new secret on application %s for up to %s\n", k.Name, k.AzureAppObjectID, k.MaxTTL)
	}
	if err := c.Sys().PutPolicyWithContext(ctx, k.PolicyName(), k.Policy()); err != nil {
		return fmt.Errorf("write policy %s: %w", k.PolicyName(), err)
	}
	if raw, err := os.ReadFile(k.TokenFile()); err == nil {
		if _, err := c.Auth().Token().RenewWithContext(ctx, string(raw), 0); err == nil {
			fmt.Println("renewed", k.Name+"'s token (", k.TokenFile(), ")")
			return nil
		}
	}
	secret, err := c.Auth().Token().CreateOrphanWithContext(ctx, &api.TokenCreateRequest{
		Policies: []string{k.PolicyName()}, NoDefaultPolicy: true, Period: tokenPeriod.String(), DisplayName: k.PolicyName(),
	})
	if err != nil {
		return fmt.Errorf("create %s's token: %w", k.Name, err)
	}
	// 0600: read by the consumer's tools as this user; secrets/ is 0700.
	if err := os.WriteFile(k.TokenFile(), []byte(secret.Auth.ClientToken), 0o600); err != nil {
		return err
	}
	abs, _ := filepath.Abs(k.TokenFile())
	fmt.Printf("issued %s's token (policy %s) to %s\n", k.Name, k.PolicyName(), abs)
	return nil
}

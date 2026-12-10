// Command baosetup prepares the development OpenBao in infra/openbao for
// Kintsugi. Safe to run repeatedly:
//
//	go run ./cmd/baosetup -key-only          # before the first `docker compose up`
//	go run ./cmd/baosetup [-seed] [-portal-env ../../portal/.env.container]
//	go run ./cmd/baosetup -cloud-engines     # AWS and Azure secrets engines (cloud.go)
//	aws iam create-access-key ... | go run ./cmd/baosetup -aws-root
//	az ad app credential reset ... | go run ./cmd/baosetup -azure-root -azure-subscription <id>
//	go run ./cmd/baosetup -consumer <project> [-consumer-aws-role-arn ...] [-consumer-azure-app-object-id ...]
//
// It creates the static unseal key, initializes the server (root token and
// recovery key kept in secrets/init.json), enables KV v2 at secret/, writes the
// kintsugi-portal policy (list/read on metadata only, never values), and issues
// or renews the portal's token (secrets/portal-token). Secrets are written to
// files under secrets/ (gitignored) and never printed.
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/openbao/openbao/api/v2"
)

const (
	secretsDir    = "secrets"
	keyFile       = "secrets/unseal.key"
	initFile      = "secrets/init.json"
	portalToken   = "secrets/portal-token"
	mountPath     = "secret"
	prefix        = "kintsugi"
	portalPolicy  = "kintsugi-portal"
	tokenPeriod   = 8760 * time.Hour // renewed by every run of this tool
	portalAddrDev = "http://openbao:8200"
)

// The portal reads metadata only: it can list and describe secrets, not read them.
const policyHCL = `# Kintsugi portal: Configs & Secrets inventory (metadata only).
path "secret/metadata/kintsugi" { capabilities = ["list", "read"] }
path "secret/metadata/kintsugi/*" { capabilities = ["list", "read"] }
`

// Development placeholders for -seed: the secrets the repository declares.
// Values are random; replace them with real ones as needed.
var seeds = []string{
	"portal/ADMIN_PASSWORD",
	"portal/ADMIN_TOTP_SECRET",
	"portal/CLI_API_TOKEN",
	"portal/OIDC_AUTHENTIK_CLIENT_SECRET",
	"portal/OIDC_MICROSOFT_CLIENT_SECRET",
	"portal/DATABASE_URL",
	"portal/POSTGRES_PASSWORD",
	"monitoring/GRAFANA_ADMIN_PASSWORD",
	"monitoring/GRAFANA_OAUTH_CLIENT_SECRET",
	"monitoring/GF_SECURITY_ADMIN_PASSWORD",
	"monitoring/GF_AUTH_GENERIC_OAUTH_CLIENT_SECRET",
}

func main() {
	addr := flag.String("addr", "http://127.0.0.1:8200", "OpenBao address from this machine")
	keyOnly := flag.Bool("key-only", false, "only create secrets/unseal.key (run before the first docker compose up)")
	seed := flag.Bool("seed", false, "write random development secrets under secret/kintsugi/ (existing ones are kept)")
	portalEnv := flag.String("portal-env", "", "also set SECRETS_BACKEND/OPENBAO_* in this env file (e.g. ../../portal/.env.container)")
	var o cloudOptions
	flag.BoolVar(&o.engines, "cloud-engines", false, "install, register and mount the AWS and Azure secrets engine plugins (pinned, checksum-verified)")
	flag.StringVar(&o.arch, "plugin-arch", runtime.GOARCH, "the OpenBao server's CPU architecture (amd64 or arm64)")
	flag.BoolVar(&o.awsRoot, "aws-root", false, "configure the AWS engine from `aws iam create-access-key` JSON on stdin, then rotate that key")
	flag.StringVar(&o.awsRegion, "aws-region", "us-east-1", "region for the AWS engine's STS and IAM calls")
	flag.BoolVar(&o.azureRoot, "azure-root", false, "configure the Azure engine from `az ad app credential reset` JSON on stdin, then rotate that secret")
	flag.StringVar(&o.azureSubscription, "azure-subscription", "", "subscription ID for the Azure engine (with -azure-root)")
	flag.StringVar(&o.consumer.Name, "consumer", "", "set up a project that reads its secrets here: its policy, token and engine roles")
	flag.StringVar(&o.consumer.AWSRoleARN, "consumer-aws-role-arn", "", "with -consumer: IAM role the AWS engine assumes for it")
	flag.StringVar(&o.consumer.AzureAppObjectID, "consumer-azure-app-object-id", "", "with -consumer: object ID of the Entra application the Azure engine adds secrets to")
	flag.StringVar(&o.consumer.MaxTTL, "consumer-ttl", "3h", "with -consumer: longest a cloud credential lives")
	flag.Parse()
	if o.awsRoot && o.azureRoot {
		fmt.Fprintln(os.Stderr, "baosetup: -aws-root and -azure-root both read stdin; run them separately")
		os.Exit(2)
	}

	if err := run(*addr, *keyOnly, *seed, *portalEnv, o); err != nil {
		fmt.Fprintln(os.Stderr, "baosetup:", err)
		os.Exit(1)
	}
}

// cloudOptions are the cloud engine and consumer steps (cloud.go), each
// done only when asked for.
type cloudOptions struct {
	engines, awsRoot, azureRoot bool
	arch, awsRegion             string
	azureSubscription           string
	consumer                    consumer
}

func run(addr string, keyOnly, seed bool, portalEnv string, o cloudOptions) error {
	if err := os.MkdirAll(secretsDir, 0o700); err != nil {
		return err
	}
	// Tighten it even if it already existed with looser permissions.
	if err := os.Chmod(secretsDir, 0o700); err != nil {
		return err
	}
	// Before the first `docker compose up`: otherwise Docker creates the
	// plugins/ bind-mount source owned by root, and -cloud-engines can't
	// write to it.
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		return err
	}
	created, err := ensureKey()
	if err != nil {
		return err
	}
	if created {
		fmt.Println("created", keyFile, "(back it up: without it the data can't be unsealed)")
	}
	if keyOnly {
		fmt.Println("next: docker compose up -d, then go run ./cmd/baosetup")
		return nil
	}

	// Long enough to download the plugins and wait out cloud identity
	// propagation during root rotation.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cfg := api.DefaultConfig()
	cfg.Address = addr
	client, err := api.NewClient(cfg)
	if err != nil {
		return err
	}
	client.ClearToken()

	initialized, err := waitForServer(ctx, client)
	if err != nil {
		return err
	}
	root, err := ensureInitialized(ctx, client, initialized)
	if err != nil {
		return err
	}
	client.SetToken(root)
	if err := waitUnsealed(ctx, client); err != nil {
		return err
	}
	if err := ensureMount(ctx, client); err != nil {
		return err
	}
	if err := ensureTokenMaxTTL(ctx, client); err != nil {
		return err
	}
	if err := client.Sys().PutPolicyWithContext(ctx, portalPolicy, policyHCL); err != nil {
		return fmt.Errorf("write policy: %w", err)
	}
	fmt.Println("policy", portalPolicy, "allows list/read on secret/metadata/kintsugi/* only")
	token, err := ensurePortalToken(ctx, client)
	if err != nil {
		return err
	}
	if seed {
		n, err := seedSecrets(ctx, client)
		if err != nil {
			return err
		}
		fmt.Printf("seeded %d new development secrets under secret/%s/ (random values, not printed)\n", n, prefix)
	}
	if portalEnv != "" {
		if err := setEnvFile(portalEnv, map[string]string{
			"SECRETS_BACKEND": "openbao",
			"SECRETS_PREFIX":  prefix,
			"OPENBAO_ADDR":    portalAddrDev,
			"OPENBAO_MOUNT":   mountPath,
			"OPENBAO_TOKEN":   token,
		}); err != nil {
			return err
		}
		fmt.Println("updated", portalEnv, "(SECRETS_BACKEND=openbao, OPENBAO_ADDR="+portalAddrDev+", token); restart the portal container")
	}
	if o.engines {
		if err := installPlugins(ctx, client, o.arch); err != nil {
			return err
		}
	}
	if o.awsRoot {
		if err := configureAWSRoot(ctx, client, os.Stdin, o.awsRegion); err != nil {
			return err
		}
	}
	if o.azureRoot {
		if err := configureAzureRoot(ctx, client, os.Stdin, o.azureSubscription); err != nil {
			return err
		}
	}
	if o.consumer.Name != "" {
		if err := setupConsumer(ctx, client, o.consumer); err != nil {
			return err
		}
	}
	abs, _ := filepath.Abs(portalToken)
	fmt.Println("for npm run dev: SECRETS_BACKEND=openbao SECRETS_PREFIX=" + prefix + " OPENBAO_ADDR=" + addr + " OPENBAO_TOKEN_FILE=" + abs)
	return nil
}

func ensureKey() (bool, error) {
	if _, err := os.Stat(keyFile); err == nil {
		return false, nil
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return false, err
	}
	// 0644: the container's openbao user must read it through the bind mount;
	// the secrets/ directory itself is 0700.
	return true, os.WriteFile(keyFile, key, 0o644)
}

func waitForServer(ctx context.Context, c *api.Client) (bool, error) {
	for {
		initialized, err := c.Sys().InitStatusWithContext(ctx)
		if err == nil {
			return initialized, nil
		}
		select {
		case <-ctx.Done():
			return false, fmt.Errorf("OpenBao is not answering at %s (docker compose up -d?): %w", c.Address(), err)
		case <-time.After(2 * time.Second):
		}
	}
}

type initResult struct {
	RootToken    string   `json:"root_token"`
	RecoveryKeys []string `json:"recovery_keys_b64"`
}

func ensureInitialized(ctx context.Context, c *api.Client, initialized bool) (string, error) {
	if initialized {
		raw, err := os.ReadFile(initFile)
		if err != nil {
			return "", fmt.Errorf("server is initialized but %s is missing: %w", initFile, err)
		}
		var r initResult
		if err := json.Unmarshal(raw, &r); err != nil || r.RootToken == "" {
			return "", fmt.Errorf("%s has no root token", initFile)
		}
		return r.RootToken, nil
	}
	res, err := c.Sys().InitWithContext(ctx, &api.InitRequest{RecoveryShares: 1, RecoveryThreshold: 1})
	if err != nil {
		return "", fmt.Errorf("initialize: %w", err)
	}
	raw, _ := json.MarshalIndent(initResult{RootToken: res.RootToken, RecoveryKeys: res.RecoveryKeysB64}, "", "  ")
	if err := os.WriteFile(initFile, raw, 0o600); err != nil {
		return "", err
	}
	fmt.Println("initialized; root token and recovery key saved to", initFile)
	return res.RootToken, nil
}

func waitUnsealed(ctx context.Context, c *api.Client) error {
	for {
		st, err := c.Sys().SealStatusWithContext(ctx)
		if err == nil && !st.Sealed {
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.New("OpenBao stays sealed: is secrets/unseal.key the key it was initialized with?")
		case <-time.After(time.Second):
		}
	}
}

func ensureMount(ctx context.Context, c *api.Client) error {
	mounts, err := c.Sys().ListMountsWithContext(ctx)
	if err != nil {
		return err
	}
	if _, ok := mounts[mountPath+"/"]; ok {
		return nil
	}
	if err := c.Sys().MountWithContext(ctx, mountPath, &api.MountInput{Type: "kv", Options: map[string]string{"version": "2"}}); err != nil {
		return fmt.Errorf("enable kv v2 at %s/: %w", mountPath, err)
	}
	fmt.Println("enabled KV v2 at", mountPath+"/")
	return nil
}

// ensureTokenMaxTTL raises the token auth mount's maximum lease to
// tokenPeriod. OpenBao caps every token's TTL, a periodic one's too, at the
// mount's maximum, 32 days by default: without this the one-year tokens
// expire after 32 days unless this tool runs again in time. Runs before the
// tokens are issued or renewed, so a renewal takes them to the full period.
func ensureTokenMaxTTL(ctx context.Context, c *api.Client) error {
	cfg, err := c.Sys().MountConfigWithContext(ctx, "auth/token")
	if err != nil {
		return fmt.Errorf("read the token mount's settings: %w", err)
	}
	if time.Duration(cfg.MaxLeaseTTL)*time.Second >= tokenPeriod {
		return nil
	}
	if err := c.Sys().TuneMountWithContext(ctx, "auth/token", api.MountConfigInput{MaxLeaseTTL: tokenPeriod.String()}); err != nil {
		return fmt.Errorf("raise the token mount's maximum lease to %s: %w", tokenPeriod, err)
	}
	fmt.Println("raised the token mount's maximum lease to", tokenPeriod, "so tokens last their full period")
	return nil
}

// ensurePortalToken renews the saved token if it still works, else issues one.
func ensurePortalToken(ctx context.Context, c *api.Client) (string, error) {
	if raw, err := os.ReadFile(portalToken); err == nil {
		tok := string(raw)
		if _, err := c.Auth().Token().RenewWithContext(ctx, tok, 0); err == nil {
			fmt.Println("renewed the portal token (", portalToken, ")")
			return tok, nil
		}
	}
	secret, err := c.Auth().Token().CreateOrphanWithContext(ctx, &api.TokenCreateRequest{
		Policies: []string{portalPolicy}, NoDefaultPolicy: true, Period: tokenPeriod.String(), DisplayName: "kintsugi-portal",
	})
	if err != nil {
		return "", fmt.Errorf("create portal token: %w", err)
	}
	// 0644 so the portal container (non-root) can read it if mounted; secrets/ is 0700.
	if err := os.WriteFile(portalToken, []byte(secret.Auth.ClientToken), 0o644); err != nil {
		return "", err
	}
	fmt.Println("issued a portal token (metadata-only policy) to", portalToken)
	return secret.Auth.ClientToken, nil
}

func seedSecrets(ctx context.Context, c *api.Client) (int, error) {
	kv := c.KVv2(mountPath)
	n := 0
	for _, p := range seeds {
		path := prefix + "/" + p
		if _, err := kv.GetMetadata(ctx, path); err == nil {
			continue
		}
		value := make([]byte, 24)
		if _, err := rand.Read(value); err != nil {
			return n, err
		}
		if _, err := kv.Put(ctx, path, map[string]any{"value": base64.RawURLEncoding.EncodeToString(value)}); err != nil {
			return n, fmt.Errorf("seed %s: %w", path, err)
		}
		if err := kv.PatchMetadata(ctx, path, api.KVMetadataPatchInput{CustomMetadata: map[string]any{"seeded-by": "baosetup", "purpose": "development"}}); err != nil {
			return n, fmt.Errorf("seed metadata %s: %w", path, err)
		}
		n++
	}
	return n, nil
}

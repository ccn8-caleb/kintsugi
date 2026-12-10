package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func tarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func TestVerifyAndExtract(t *testing.T) {
	archive := tarGz(t, map[string]string{"LICENSE": "MPL", "openbao-plugin-secrets-aws_linux_amd64_v1": "BINARY"})
	sum := sha256.Sum256(archive)
	good := hex.EncodeToString(sum[:])

	bin, err := verifyAndExtract(archive, good, "openbao-plugin-secrets-aws_linux_amd64_v1")
	if err != nil || string(bin) != "BINARY" {
		t.Fatalf("got %q, %v", bin, err)
	}
	if _, err := verifyAndExtract(archive, strings.Repeat("0", 64), "openbao-plugin-secrets-aws_linux_amd64_v1"); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Errorf("a tampered archive was accepted: %v", err)
	}
	if _, err := verifyAndExtract(archive, good, "something-else"); err == nil {
		t.Error("a missing binary wasn't reported")
	}
}

func TestPluginReleases(t *testing.T) {
	aws := cloudPlugins[0]
	if got := aws.URL("amd64"); got != "https://github.com/openbao/openbao-plugins/releases/download/secrets-aws-v0.3.3/openbao-plugin-secrets-aws_linux_amd64_v1.tar.gz" {
		t.Errorf("URL = %s", got)
	}
	for _, p := range cloudPlugins {
		for _, arch := range []string{"amd64", "arm64"} {
			if len(p.SHA256[arch]) != 64 || p.Arch[arch] == "" {
				t.Errorf("%s %s: missing pinned digest or platform", p.Engine, arch)
			}
		}
	}
}

func TestConsumerPolicy(t *testing.T) {
	k := consumer{Name: "build-helpers", AWSRoleARN: "arn:aws:iam::1:role/bh-e2e-github-e2e"}
	p := k.Policy()
	for _, want := range []string{
		`path "secret/data/kintsugi/build-helpers/*" { capabilities = ["read"] }`,
		`path "aws/creds/build-helpers" { capabilities = ["read", "update"] }`,
		`path "sys/leases/revoke/aws/creds/build-helpers/*" { capabilities = ["update"] }`,
	} {
		if !strings.Contains(p, want) {
			t.Errorf("policy lacks %s\n%s", want, p)
		}
	}
	if strings.Contains(p, "azure") {
		t.Errorf("no Azure role was set, but the policy grants Azure paths:\n%s", p)
	}
	if strings.Contains(p, `secret/data/kintsugi/*`) || strings.Contains(p, `secret/data/kintsugi/portal`) {
		t.Errorf("the policy reaches beyond the consumer's own secrets:\n%s", p)
	}
	k.AzureAppObjectID = "00000000-0000-0000-0000-000000000001"
	if p := k.Policy(); !strings.Contains(p, `path "azure/creds/build-helpers"`) || !strings.Contains(p, `path "azure/config" { capabilities = ["read"] }`) {
		t.Errorf("Azure paths missing:\n%s", p)
	}
	for name, ok := range map[string]bool{"build-helpers": true, "x": true, "Build": false, "a/b": false, "": false, "-x": false} {
		if consumerName.MatchString(name) != ok {
			t.Errorf("consumer name %q: valid = %v, want %v", name, !ok, ok)
		}
	}
}

func TestReadRootJSON(t *testing.T) {
	var k awsRootKey
	if err := readRootJSON(strings.NewReader(`{"AccessKey":{"AccessKeyId":"AKIA1","SecretAccessKey":"s"}}`), &k); err != nil || k.AccessKey.AccessKeyID != "AKIA1" {
		t.Errorf("aws: %+v, %v", k, err)
	}
	if err := readRootJSON(strings.NewReader("  \n"), &k); err == nil || !strings.Contains(err.Error(), "nothing on stdin") {
		t.Errorf("empty stdin: %v", err)
	}
	var s azureRootSecret
	if err := readRootJSON(strings.NewReader(`{"appId":"a","password":"p","tenant":"t"}`), &s); err != nil || s.Password != "p" {
		t.Errorf("azure: %+v, %v", s, err)
	}
	if err := readRootJSON(strings.NewReader(`not json`), &s); err == nil {
		t.Error("malformed JSON accepted")
	}
}

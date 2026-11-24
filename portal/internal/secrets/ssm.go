package secrets

import (
	"context"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/aws-sdk-go-v2/service/ssm/types"
)

// SSM reads AWS Systems Manager Parameter Store metadata with
// DescribeParameters only (the IAM policy needs nothing else).
type SSM struct {
	client *ssm.Client
	prefix string
	region string
}

// NewSSM uses the standard AWS credential chain (env, profile, instance or
// task role). endpoint overrides the service URL (LocalStack, moto); "" = AWS.
func NewSSM(ctx context.Context, prefix, endpoint string) (*SSM, error) {
	cfg, err := awsconfig.LoadDefaultConfig(ctx)
	if err != nil {
		return nil, fmt.Errorf("AWS configuration: %w", err)
	}
	if cfg.Region == "" {
		return nil, fmt.Errorf("AWS_REGION is not set")
	}
	client := ssm.NewFromConfig(cfg, func(o *ssm.Options) {
		if endpoint != "" {
			o.BaseEndpoint = aws.String(endpoint)
		}
	})
	return &SSM{client: client, prefix: prefix, region: cfg.Region}, nil
}

func (s *SSM) Name() string { return "aws-ssm" }

func (s *SSM) Location() string {
	if s.prefix == "" {
		return s.region + " (all parameters)"
	}
	return s.region + " " + s.prefix
}

func (s *SSM) List(ctx context.Context) ([]StoreEntry, []string, error) {
	in := &ssm.DescribeParametersInput{MaxResults: aws.Int32(50)}
	if s.prefix != "" {
		path := "/" + strings.Trim(s.prefix, "/")
		in.ParameterFilters = []types.ParameterStringFilter{{Key: aws.String("Path"), Option: aws.String("Recursive"), Values: []string{path}}}
	}
	var out []StoreEntry
	var warnings []string
	p := ssm.NewDescribeParametersPaginator(s.client, in)
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return nil, nil, err
		}
		for _, m := range page.Parameters {
			e := StoreEntry{
				Path:        aws.ToString(m.Name),
				Type:        string(m.Type),
				Version:     m.Version,
				ModifiedBy:  aws.ToString(m.LastModifiedUser),
				Description: aws.ToString(m.Description),
			}
			if m.LastModifiedDate != nil {
				e.LastModified = *m.LastModifiedDate
			}
			out = append(out, e)
		}
		if len(out) >= maxStoreEntries {
			warnings = append(warnings, fmt.Sprintf("listed the first %d parameters only; narrow SECRETS_PREFIX", maxStoreEntries))
			break
		}
	}
	return out, warnings, nil
}

func (s *SSM) RotateCommand(e StoreEntry) string {
	typ := e.Type
	if typ == "" {
		typ = "SecureString"
	}
	// read -rs keeps the value off the screen, out of shell history and out of this command.
	return fmt.Sprintf(`read -rsp 'New value: ' VALUE && echo && aws ssm put-parameter --region %s --name %s --type %s --overwrite --value "$VALUE"; unset VALUE`,
		shellQuote(s.region), shellQuote(e.Path), typ)
}

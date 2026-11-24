package secrets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// OpenBao reads KV v2 metadata (LIST and GET <mount>/metadata/...) from
// OpenBao, or HashiCorp Vault, which has the same API. It never calls
// <mount>/data/..., so a policy with only list/read on metadata suffices.
type OpenBao struct {
	addr      *url.URL
	token     string
	mount     string
	prefix    string
	namespace string
	http      *http.Client
}

func NewOpenBao(addr, token, mount, prefix, namespace string) (*OpenBao, error) {
	u, err := url.Parse(strings.TrimRight(addr, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("OPENBAO_ADDR must be an http(s) URL, got %q", addr)
	}
	if token == "" {
		return nil, errors.New("OPENBAO_TOKEN (or OPENBAO_TOKEN_FILE) is not set")
	}
	if mount == "" {
		mount = "secret"
	}
	return &OpenBao{addr: u, token: token, mount: strings.Trim(mount, "/"), prefix: strings.Trim(prefix, "/"),
		namespace: namespace, http: &http.Client{Timeout: 10 * time.Second,
			// The token must never follow a redirect to another host.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (o *OpenBao) Name() string { return "openbao" }

func (o *OpenBao) Location() string {
	return fmt.Sprintf("%s %s/%s", o.addr.Host, o.mount, o.prefix)
}

func (o *OpenBao) call(ctx context.Context, method, path string, dst any) (int, error) {
	u := *o.addr
	u.Path = strings.TrimRight(u.Path, "/") + "/v1/" + o.mount + "/metadata/" + path
	req, err := http.NewRequestWithContext(ctx, method, u.String(), nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("X-Vault-Token", o.token)
	if o.namespace != "" {
		req.Header.Set("X-Vault-Namespace", o.namespace)
	}
	res, err := o.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return res.StatusCode, nil
	}
	if res.StatusCode != http.StatusOK {
		var e struct {
			Errors []string `json:"errors"`
		}
		_ = json.NewDecoder(res.Body).Decode(&e)
		return res.StatusCode, fmt.Errorf("%s %s: HTTP %d %s", method, u.Path, res.StatusCode, strings.Join(e.Errors, "; "))
	}
	return res.StatusCode, json.NewDecoder(res.Body).Decode(dst)
}

func (o *OpenBao) List(ctx context.Context) ([]StoreEntry, []string, error) {
	var leaves []string
	var warnings []string
	var walk func(dir string, depth int) error
	walk = func(dir string, depth int) error {
		if depth > 12 || len(leaves) >= maxStoreEntries {
			return nil
		}
		var body struct {
			Data struct {
				Keys []string `json:"keys"`
			} `json:"data"`
		}
		if _, err := o.call(ctx, "LIST", dir, &body); err != nil {
			return err
		}
		for _, k := range body.Data.Keys {
			p := strings.TrimPrefix(dir+"/"+k, "/")
			if strings.HasSuffix(k, "/") {
				if err := walk(strings.TrimSuffix(p, "/"), depth+1); err != nil {
					return err
				}
			} else {
				leaves = append(leaves, p)
			}
		}
		return nil
	}
	if err := walk(o.prefix, 0); err != nil {
		return nil, nil, err
	}
	if len(leaves) >= maxStoreEntries {
		leaves = leaves[:maxStoreEntries]
		warnings = append(warnings, fmt.Sprintf("listed the first %d entries only; narrow SECRETS_PREFIX", maxStoreEntries))
	}

	out := make([]StoreEntry, len(leaves))
	errs := make([]error, len(leaves))
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i, p := range leaves {
		wg.Add(1)
		go func(i int, p string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			var body struct {
				Data struct {
					CurrentVersion int64             `json:"current_version"`
					UpdatedTime    time.Time         `json:"updated_time"`
					CustomMetadata map[string]string `json:"custom_metadata"`
				} `json:"data"`
			}
			if _, err := o.call(ctx, http.MethodGet, p, &body); err != nil {
				errs[i] = err
				return
			}
			out[i] = StoreEntry{Path: p, Type: "kv", Version: body.Data.CurrentVersion, LastModified: body.Data.UpdatedTime, Metadata: body.Data.CustomMetadata}
		}(i, p)
	}
	wg.Wait()
	entries := out[:0]
	for i, e := range out {
		if errs[i] != nil {
			warnings = append(warnings, fmt.Sprintf("could not read metadata of %s: %v", leaves[i], errs[i]))
			continue
		}
		entries = append(entries, e)
	}
	return entries, warnings, nil
}

func (o *OpenBao) RotateCommand(e StoreEntry) string {
	// kv patch changes one field and keeps the others; "-" reads the value from stdin.
	return fmt.Sprintf("bao kv patch -mount=%s %s FIELD=-   # replace FIELD, then type the value and press Ctrl-D",
		shellQuote(o.mount), shellQuote(e.Path))
}

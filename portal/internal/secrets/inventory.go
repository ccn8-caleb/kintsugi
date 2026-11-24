package secrets

import (
	"sort"
	"strings"
	"time"
)

// Item is one config or secret across the three layers.
type Item struct {
	// ID is the normalized name, or "store:<path>" for a store entry nothing declares.
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	Kind     string       `json:"kind"` // secret | config
	Declared []Source     `json:"declared"`
	Runtime  []Source     `json:"runtime"`
	Store    []StoreEntry `json:"store"`
	// Value is a config's value as written in the repository (never set for secrets).
	Value    string   `json:"value,omitempty"`
	Findings []string `json:"findings"`
	// RotateCommand sets a new value for the first store entry (secrets in the store only).
	RotateCommand string `json:"rotateCommand,omitempty"`
	// Placement is where the item should live (store | environment | shared | git), with the reason.
	Placement       string `json:"placement"`
	PlacementReason string `json:"placementReason"`
}

// StoreStatus is the secret store as the inventory saw it.
type StoreStatus struct {
	Backend  string `json:"backend"`  // aws-ssm | openbao | "" (none configured)
	Location string `json:"location"` // region/address and prefix
	State    string `json:"state"`    // off | ok | error
	Message  string `json:"message,omitempty"`
	Entries  int    `json:"entries"`
}

// Inventory is the /secrets page's data.
type Inventory struct {
	Items       []Item         `json:"items"`
	Store       StoreStatus    `json:"store"`
	MaxAgeDays  int            `json:"maxAgeDays"`
	Counts      map[string]int `json:"counts"` // per finding, plus "secret" and "config"
	Warnings    []string       `json:"warnings"`
	RepoFiles   int            `json:"repoFiles"`
	Containers  int            `json:"containers"`
	EnvFiles    []string       `json:"envFiles"`
	GeneratedAt time.Time      `json:"generatedAt"`
}

// Input is everything Build combines.
type Input struct {
	Declared *Declared
	Runtime  []RuntimeContainer
	Store    Store // nil when no backend is configured
	Entries  []StoreEntry
	StoreErr error
	Now      time.Time
	MaxAge   time.Duration
}

// findingOrder ranks findings, most urgent first (also the item sort order).
var findingOrder = []string{FindingHardcoded, FindingMissingInStore, FindingNotInRuntime, FindingRotationDue, FindingNotDeclared}

// Build cross-references the layers into items with findings.
func Build(in Input) Inventory {
	d := in.Declared
	if d == nil {
		d = newDeclared()
	}
	items := map[string]*Item{}
	get := func(id, name string) *Item {
		it := items[id]
		if it == nil {
			it = &Item{ID: id, Name: name, Declared: []Source{}, Runtime: []Source{}, Store: []StoreEntry{}, Findings: []string{}}
			items[id] = it
		}
		return it
	}

	refs := map[string]string{} // store path named in the repository → item ID
	for id, sources := range d.Sources {
		it := get(id, d.Names[id])
		it.Declared = append(it.Declared, sources...)
		it.Kind = d.Kinds[id]
		for _, s := range sources {
			if s.Ref != "" {
				refs[s.Ref] = id
			}
		}
	}

	storeOK := in.Store != nil && in.StoreErr == nil
	if storeOK {
		for _, e := range in.Entries {
			id, ok := refs[e.Path]
			if !ok {
				id = Normalize(e.Path)
				if _, declared := items[id]; !declared {
					id = "store:" + e.Path
				}
			}
			it := get(id, e.Path)
			it.Store = append(it.Store, e)
			if it.Kind == "" && e.Secret() {
				it.Kind = KindSecret
			}
		}
	}

	// Runtime: a container counts for an item only when it belongs to a Compose
	// project the repository declares the item for. Common names
	// (POSTGRES_PASSWORD…) would otherwise match unrelated projects.
	projects := map[string]map[string]bool{} // item ID → Compose projects
	for id, it := range items {
		for _, s := range it.Declared {
			if s.Scope == "" || !(strings.HasPrefix(s.Origin, "compose-") || s.Origin == "env-example") {
				continue
			}
			if projects[id] == nil {
				projects[id] = map[string]bool{}
			}
			projects[id][strings.SplitN(s.Scope, "/", 2)[0]] = true
		}
	}
	byScope := map[string]RuntimeContainer{}
	for _, rc := range in.Runtime {
		if rc.Project != "" && rc.Service != "" {
			byScope[rc.Project+"/"+rc.Service] = rc
		}
		attach := func(name string, src Source) {
			id := Normalize(name)
			if it := items[id]; it != nil && rc.Project != "" && projects[id][rc.Project] {
				it.Runtime = append(it.Runtime, src)
			}
		}
		for _, name := range rc.Env {
			attach(name, Source{Layer: "runtime", Origin: "docker-env", Scope: rc.Name, Detail: composeLabel(rc)})
		}
		for _, name := range rc.Secrets {
			attach(name, Source{Layer: "runtime", Origin: "docker-secret", Scope: rc.Name, Detail: "/run/secrets/" + name})
		}
	}

	inv := Inventory{
		Items: []Item{}, MaxAgeDays: int(in.MaxAge.Hours() / 24), Counts: map[string]int{},
		Warnings: append([]string{}, d.Warnings...), RepoFiles: d.Files, Containers: len(in.Runtime),
		EnvFiles: d.EnvFiles, GeneratedAt: in.Now,
	}
	switch {
	case in.Store == nil:
		inv.Store = StoreStatus{State: "off", Message: "no secret store configured (SECRETS_BACKEND)"}
	case in.StoreErr != nil:
		inv.Store = StoreStatus{Backend: in.Store.Name(), Location: in.Store.Location(), State: "error", Message: in.StoreErr.Error()}
	default:
		inv.Store = StoreStatus{Backend: in.Store.Name(), Location: in.Store.Location(), State: "ok", Entries: len(in.Entries)}
	}

	for _, it := range items {
		if it.Kind == "" {
			it.Kind = KindConfig
			if SecretByName(it.Name) {
				it.Kind = KindSecret
			}
		}
		finish(it, in, storeOK, byScope)
		inv.Counts[it.Kind]++
		for _, f := range it.Findings {
			inv.Counts[f]++
		}
		inv.Items = append(inv.Items, *it)
	}
	sort.Slice(inv.Items, func(i, j int) bool {
		a, b := urgency(inv.Items[i]), urgency(inv.Items[j])
		if a != b {
			return a < b
		}
		return inv.Items[i].Name < inv.Items[j].Name
	})
	return inv
}

func composeLabel(rc RuntimeContainer) string {
	if rc.Project == "" {
		return ""
	}
	return rc.Project + "/" + rc.Service
}

// finish strips secret values and works out an item's findings and value.
func finish(it *Item, in Input, storeOK bool, byScope map[string]RuntimeContainer) {
	secret := it.Kind == KindSecret
	add := func(f string) {
		for _, x := range it.Findings {
			if x == f {
				return
			}
		}
		it.Findings = append(it.Findings, f)
	}
	required := false // declared somewhere other than as a commented-out example
	for i := range it.Declared {
		s := &it.Declared[i]
		if secret {
			s.Value = "" // a source may have kept a value before the item was known to be a secret
			if s.Literal {
				add(FindingHardcoded)
			}
		} else if it.Value == "" && s.Value != "" {
			it.Value = s.Value
		}
		if s.Detail != "optional (commented out)" {
			required = true
		}
		// Not in runtime: the Compose service runs, but without this variable or secret file.
		if rc, ok := byScope[s.Scope]; ok && (s.Origin == "compose-environment" || s.Origin == "compose-secret") {
			want := "docker-env"
			if s.Origin == "compose-secret" {
				want = "docker-secret"
			}
			found := false
			for _, r := range it.Runtime {
				if r.Scope == rc.Name && r.Origin == want {
					found = true
				}
			}
			if !found {
				add(FindingNotInRuntime)
			}
		}
	}
	if storeOK {
		switch {
		case len(it.Store) == 0 && secret && required && len(it.Declared) > 0 && !onlyFileSecrets(it.Declared):
			add(FindingMissingInStore)
		case len(it.Store) > 0 && len(it.Declared) == 0:
			add(FindingNotDeclared)
		}
		for _, e := range it.Store {
			if e.Secret() && in.MaxAge > 0 && !e.LastModified.IsZero() && in.Now.Sub(e.LastModified) > in.MaxAge {
				add(FindingRotationDue)
			}
		}
		if secret && len(it.Store) > 0 && in.Store != nil {
			it.RotateCommand = in.Store.RotateCommand(it.Store[0])
		}
	}
	sort.SliceStable(it.Findings, func(i, j int) bool { return rank(it.Findings[i]) < rank(it.Findings[j]) })
	it.Placement, it.PlacementReason = placement(it)
}

// onlyFileSecrets: Compose file secrets, SealedSecrets and SOPS files carry
// their (encrypted) values in the repository, so the store isn't expected to.
func onlyFileSecrets(sources []Source) bool {
	for _, s := range sources {
		switch s.Origin {
		case "compose-secret", "SealedSecret", "sops", "Secret":
		default:
			return false
		}
	}
	return true
}

func rank(f string) int {
	for i, x := range findingOrder {
		if x == f {
			return i
		}
	}
	return len(findingOrder)
}

func urgency(it Item) int {
	if len(it.Findings) == 0 {
		return len(findingOrder) + 1
	}
	return rank(it.Findings[0])
}

package catalog

import (
	"keyfold/internal/access"
	"testing"
)

func TestBindings(t *testing.T) {
	for _, r := range []access.Rule{
		{Operation: access.Operation{Name: "op", Kind: "mcp", Service: "issues", Tool: "execute"}, Catalog: "opentrack", Member: "get_issue"},
		{Operation: access.Operation{Name: "op", Kind: "mcp", Service: "brain", Tool: "execute"}, Catalog: "encephalon", Member: "brain.recall"},
		{Operation: access.Operation{Name: "op", Kind: "api", Service: "api", Method: "GET", Path: "/issues/10"}, Catalog: "openapi", Member: "/issues/{id}", SpecPath: "/spec.json"},
	} {
		rules := []access.Rule{r}
		if _, err := Group(access.Profile{Rules: rules}); err != nil {
			t.Fatal(err)
		}
		before := Observe(rules, map[string]string{})
		now := Observe(rules, map[string]string{})
		for _, k := range required(r) {
			before.Tools[k] = "one"
			now.Tools[k] = "one"
		}
		if !now.Allows(r, before) {
			t.Fatal("matching operation blocked")
		}
		now.Tools["new"] = "new"
		if d := Compare(rules, now, before); len(d.Added) != 1 || len(d.Blocked) != 0 {
			t.Fatal("addition expanded or blocked existing rights")
		}
		keys := required(r)
		now.Tools[keys[len(keys)-1]] = "two"
		if d := Compare(rules, now, before); len(d.Changed) != 1 || len(d.Blocked) != 1 {
			t.Fatal("member change not detected")
		}
		r.Origin = "https://another.example"
		if Observe([]access.Rule{r}, before.Tools).Allows(r, before) {
			t.Fatal("binding change accepted")
		}
	}
}

func TestGroupRefusesConflictingOrigins(t *testing.T) {
	a := access.Rule{Operation: access.Operation{Service: "one", Kind: "mcp"}, Catalog: "mcp", Origin: "https://first.example"}
	b := a
	b.Origin = "https://second.example"
	if _, err := Group(access.Profile{Rules: []access.Rule{a, b}}); err == nil {
		t.Fatal("mixed origins")
	}
	if matchesPath("/repos/{owner}/pulls", "/repos/other/settings") {
		t.Fatal("unrelated route")
	}
}

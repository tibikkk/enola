package impact

import (
	"slices"
	"testing"

	"github.com/enola-labs/enola/internal/facts"
	"github.com/enola-labs/enola/internal/resolve"
)

// overlapStore is two changed functions: Shared calls both, OnlyA and OnlyB call
// one each, and Top calls Shared.
func overlapStore() *facts.Store {
	s := facts.NewStore()
	symbol := func(name string, calls ...string) facts.Fact {
		f := facts.Fact{Kind: facts.KindSymbol, Name: name, File: "pkg/" + name + ".go",
			Props: map[string]any{"symbol_kind": facts.SymbolFunc}}
		for _, c := range calls {
			f.Relations = append(f.Relations, facts.Relation{Kind: facts.RelCalls, Target: c})
		}
		return f
	}
	s.Add(
		symbol("pkg.ChangedA"), symbol("pkg.ChangedB"),
		symbol("pkg.Shared", "pkg.ChangedA", "pkg.ChangedB"),
		symbol("pkg.OnlyA", "pkg.ChangedA"),
		symbol("pkg.OnlyB", "pkg.ChangedB"),
		symbol("pkg.Top", "pkg.Shared"),
	)
	s.BuildGraph()
	return s
}

func unionDependents(r Report) []string {
	var names []string
	for _, nodes := range r.ByDepth {
		for _, n := range nodes {
			names = append(names, n.Name)
		}
	}
	slices.Sort(names)
	return names
}

func TestAnalyze_SeveralTargetsCountASharedDependentOnce(t *testing.T) {
	r := resolve.Resolver{Store: overlapStore()}
	a, err := Analyze(r, Request{Target: "pkg.ChangedA"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := Analyze(r, Request{Target: "pkg.ChangedB"})
	if err != nil {
		t.Fatal(err)
	}
	if a.TotalDependents != 3 || b.TotalDependents != 3 {
		t.Fatalf("single targets = %d and %d, want 3 and 3", a.TotalDependents, b.TotalDependents)
	}

	union, err := Analyze(r, Request{Targets: []string{"pkg.ChangedA", "pkg.ChangedB"}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"pkg.OnlyA", "pkg.OnlyB", "pkg.Shared", "pkg.Top"}
	if got := unionDependents(union); union.TotalDependents != 4 || !slices.Equal(got, want) {
		t.Fatalf("union = %d %v, want 4 %v", union.TotalDependents, got, want)
	}
	if len(union.Targets) != 2 {
		t.Fatalf("targets = %+v, want both named", union.Targets)
	}
}

func TestAnalyze_SeveralTargetsCapTheUnionNotEachTarget(t *testing.T) {
	r := resolve.Resolver{Store: overlapStore()}
	union, err := Analyze(r, Request{Target: "pkg.ChangedA", Targets: []string{"pkg.ChangedB"}, MaxNodes: 3})
	if err != nil {
		t.Fatal(err)
	}
	if union.TotalDependents != 4 || !union.Stats.Truncated || len(unionDependents(union)) > 3 {
		t.Fatalf("total %d, truncated %v, listed %v; want an exact 4 over a capped list",
			union.TotalDependents, union.Stats.Truncated, unionDependents(union))
	}
}

func TestAnalyze_ATargetThatDependsOnAnotherIsNotADependent(t *testing.T) {
	r := resolve.Resolver{Store: overlapStore()}
	union, err := Analyze(r, Request{Targets: []string{"pkg.ChangedA", "pkg.Shared"}})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"pkg.OnlyA", "pkg.Top"}
	if got := unionDependents(union); union.TotalDependents != 2 || !slices.Equal(got, want) {
		t.Fatalf("union = %d %v, want 2 %v", union.TotalDependents, got, want)
	}
}

func TestAnalyze_AnUnknownTargetFailsTheWholeUnion(t *testing.T) {
	r := resolve.Resolver{Store: overlapStore()}
	if _, err := Analyze(r, Request{Targets: []string{"pkg.ChangedA", "nothing.Here"}}); err == nil {
		t.Fatal("want an error: a union missing one target would read as complete")
	}
}

func TestAnalyze_OneTargetInTheListIsTheSingleAnswer(t *testing.T) {
	r := resolve.Resolver{Store: overlapStore()}
	single, err := Analyze(r, Request{Target: "pkg.ChangedA"})
	if err != nil {
		t.Fatal(err)
	}
	listed, err := Analyze(r, Request{Target: "pkg.ChangedA", Targets: []string{"pkg.ChangedA"}})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := single.JSON()
	b, _ := listed.JSON()
	if string(a) != string(b) {
		t.Fatalf("answers differ:\n%s\n%s", a, b)
	}
}

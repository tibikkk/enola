package impact

import (
	"fmt"
	"slices"
	"strings"

	"github.com/enola-labs/enola/internal/facts"
	"github.com/enola-labs/enola/internal/resolve"
)

// TargetNote is how one target of a union was resolved.
type TargetNote struct {
	Query     string `json:"query"`
	Matched   string `json:"matched"`
	Ambiguous bool   `json:"ambiguous,omitempty"`
	// Alternatives are the other nodes the query also matched.
	Alternatives []string `json:"alternatives,omitempty"`
	SeedKind     string   `json:"seed_kind,omitempty"`
	// TargetDeclarations lists the symbols sharing this target's name.
	TargetDeclarations []facts.Declaration `json:"target_declarations,omitempty"`
}

// Describe is the target's line in a rendered union.
func (t TargetNote) Describe() string {
	line := t.Matched
	if t.Query != t.Matched {
		line = fmt.Sprintf("%q: %s", t.Query, t.Matched)
	}
	if t.SeedKind != "" {
		line += " (" + t.SeedKind + ")"
	}
	if len(t.Alternatives) > 0 {
		line += "; also matched: " + strings.Join(t.Alternatives, ", ")
	}
	if note := SharedNameNote(t.TargetDeclarations); note != "" {
		line += "; " + note
	}
	return line
}

// targets is Target and Targets together, without blanks or repeats.
func (req Request) targets() []string {
	var out []string
	for _, t := range append([]string{req.Target}, req.Targets...) {
		if t != "" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// analyzeUnion resolves every target as a query of its own would, then walks
// back from all of them at once. A target that cannot be resolved fails the
// whole report: a union missing one would read as complete.
func analyzeUnion(r resolve.Resolver, req Request, targets []string) (Report, error) {
	var (
		union                 Report
		names, routes, labels []string
		crossRepos            []string
		packages              = map[string]int{}
		modules               = map[ModuleDependent]int{}
		pages                 = map[string]facts.GoverningPage{}
		isTarget              = map[[2]string]bool{}
	)
	for _, target := range targets {
		one := req
		one.Target, one.Targets = target, nil
		report, w, err := analyze(r, one)
		if err != nil {
			return Report{}, fmt.Errorf("target %q: %w", target, err)
		}
		if !report.Resolved() {
			return report, nil
		}
		note := TargetNote{
			Query: target, Matched: report.Target, SeedKind: report.SeedKind,
			TargetDeclarations: report.TargetDeclarations,
		}
		if res := report.Resolution; res != nil {
			note.Matched, note.Ambiguous, note.Alternatives = res.Matched, res.Ambiguous, res.Alternatives
		}
		union.Targets = append(union.Targets, note)
		labels = append(labels, note.Matched)
		names = append(names, w.names...)
		routes = append(routes, w.routes...)
		crossRepos = append(crossRepos, report.CrossRepoImpact...)
		for name, depth := range w.packages {
			if have, ok := packages[name]; !ok || depth < have {
				packages[name] = depth
			}
		}
		for _, m := range report.Modules {
			key := ModuleDependent{Module: m.Module, Repo: m.Repo}
			if have, ok := modules[key]; !ok || m.Depth < have {
				modules[key] = m.Depth
			}
		}
		for _, page := range report.GoverningIntent {
			pages[page.Page] = page
		}
		if report.SeedKind == SeedsPackage || len(report.Modules) > 0 {
			repo, name := facts.SplitScoped(report.Target)
			isTarget[[2]string{repo, name}] = true
		}
	}

	graph := r.Store.Graph()
	union.ImpactResult = graph.ImpactUnion(strings.Join(labels, ", "), names, crossRepos,
		req.MaxDepth, req.MaxNodes, req.IncludeForward, InterfaceDispatch(r.Store, graph))

	// A package that is itself a target is not a dependent of the change.
	for m, depth := range modules {
		if isTarget[[2]string{m.Repo, m.Module}] || isTarget[[2]string{"", m.Module}] {
			continue
		}
		m.Depth = depth
		union.Modules = append(union.Modules, m)
	}
	slices.SortFunc(union.Modules, func(a, b ModuleDependent) int {
		if a.Depth != b.Depth {
			return a.Depth - b.Depth
		}
		if c := strings.Compare(a.Module, b.Module); c != 0 {
			return c
		}
		return strings.Compare(a.Repo, b.Repo)
	})

	for _, page := range pages {
		union.GoverningIntent = append(union.GoverningIntent, page)
	}
	slices.SortFunc(union.GoverningIntent, func(a, b facts.GoverningPage) int { return strings.Compare(a.Page, b.Page) })
	if n := len(union.GoverningIntent); n > 0 {
		union.Summary += fmt.Sprintf(" — governed by %d intent page(s)", n)
	}

	return withEndpoints(r.Store, withPackages(r.Store, union), routes, packages), nil
}

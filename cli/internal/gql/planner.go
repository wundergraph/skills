package gql

import (
	"fmt"
	"sort"
	"strings"

	"github.com/wundergraph/graphql-go-tools/v2/pkg/ast"

	"github.com/wundergraph/skills/cli/internal/output"
)

type PlanFetch struct {
	ID         int      `json:"id"`
	Subgraph   string   `json:"subgraph"`
	Kind       string   `json:"kind"` // "root" | "entity" | "requires"
	ParentType string   `json:"parentType"`
	Fields     []string `json:"fields"`
	DependsOn  []int    `json:"dependsOn,omitempty"`
}

type QueryPlan struct {
	OperationName       string      `json:"operationName"`
	OperationType       string      `json:"operationType"`
	FetchCount          int         `json:"fetchCount"`
	EntityHops          int         `json:"entityHops"`
	MaxDepth            int         `json:"maxDepth"`
	EstimatedComplexity int         `json:"estimatedComplexity"`
	SubgraphsTouched    []string    `json:"subgraphsTouched"`
	Fetches             []PlanFetch `json:"fetches"`
}

type PlanDiffItem struct {
	Operation        string   `json:"operation"`
	BaseFetches      int      `json:"baseFetches"`
	CandidateFetches int      `json:"candidateFetches"`
	FetchDelta       int      `json:"fetchDelta"`
	BaseHops         int      `json:"baseHops"`
	CandidateHops    int      `json:"candidateHops"`
	HopDelta         int      `json:"hopDelta"`
	ComplexityDelta  int      `json:"complexityDelta"`
	Verdict          string   `json:"verdict"` // "improved" | "regressed" | "unchanged"
	AddedSubgraphs   []string `json:"addedSubgraphs,omitempty"`
	RemovedSubgraphs []string `json:"removedSubgraphs,omitempty"`
}

// BuildQueryPlan parses an operation via graphql-go-tools/v2 and computes a
// deterministic federated fetch plan against the composed ownership map.
func BuildQueryPlan(comp ComposeResult, operationSDL string) (*QueryPlan, []output.Diagnostic) {
	if comp.SupergraphSDL != "" {
		vr := ValidateOperation(comp.SupergraphSDL, operationSDL, "", false)
		if !vr.Valid {
			return nil, vr.Diagnostics
		}
	}

	opDoc, diags := ParseDocument(operationSDL, "<operation>")
	if len(diags) > 0 {
		return nil, diags
	}
	if len(opDoc.OperationDefinitions) == 0 {
		return nil, []output.Diagnostic{{
			Severity: "error",
			Rule:     "missing-operation",
			Message:  "Document contains no executable GraphQL operation.",
		}}
	}

	// Build lookup: type.field -> FieldOwnership
	ownerByCoord := make(map[string]FieldOwnership, len(comp.Ownership))
	for _, fo := range comp.Ownership {
		ownerByCoord[fo.TypeName+"."+fo.FieldName] = fo
	}

	op := opDoc.OperationDefinitions[0]
	opName := opDoc.OperationDefinitionNameString(0)
	if opName == "" {
		opName = "anonymous"
	}
	rootType := "Query"
	opType := "query"
	switch op.OperationType {
	case ast.OperationTypeMutation:
		rootType = "Mutation"
		opType = "mutation"
	case ast.OperationTypeSubscription:
		rootType = "Subscription"
		opType = "subscription"
	}

	var fetches []PlanFetch
	sgTouched := make(map[string]bool)
	maxDepth := 0
	complexity := 0

	var walk func(parentType string, currentSG string, parentFetchID int, selSetRef int, depth int, providedFields map[string]bool)
	walk = func(parentType, currentSG string, parentFetchID int, selSetRef int, depth int, providedFields map[string]bool) {
		if selSetRef < 0 || selSetRef >= len(opDoc.SelectionSets) {
			return
		}
		if depth > maxDepth {
			maxDepth = depth
		}
		// Group fields at this selection set by chosen subgraph
		grouped := make(map[string][]int) // sg -> fieldRefs
		for _, selRef := range opDoc.SelectionSets[selSetRef].SelectionRefs {
			sel := opDoc.Selections[selRef]
			if sel.Kind == ast.SelectionKindInlineFragment {
				inl := opDoc.InlineFragments[sel.Ref]
				targetType := parentType
				if inl.TypeCondition.Type >= 0 {
					targetType = NamedTypeOf(opDoc, inl.TypeCondition.Type)
				}
				walk(targetType, currentSG, parentFetchID, inl.SelectionSet, depth, providedFields)
				continue
			}
			if sel.Kind == ast.SelectionKindFragmentSpread {
				fsName := opDoc.FragmentSpreadNameString(sel.Ref)
				for fi := range opDoc.FragmentDefinitions {
					if opDoc.FragmentDefinitionNameString(fi) == fsName {
						fd := opDoc.FragmentDefinitions[fi]
						targetType := NamedTypeOf(opDoc, fd.TypeCondition.Type)
						walk(targetType, currentSG, parentFetchID, fd.SelectionSet, depth, providedFields)
					}
				}
				continue
			}
			if sel.Kind != ast.SelectionKindField {
				continue
			}
			fn := opDoc.FieldNameString(sel.Ref)
			if fn == "__typename" {
				continue
			}
			complexity += depth
			fo, ok := ownerByCoord[parentType+"."+fn]
			chosenSG := currentSG
			if currentSG != "" && providedFields[fn] {
				// Provided locally by currentSG via @provides — avoid extra entity hop!
				chosenSG = currentSG
			} else if ok && len(fo.Subgraphs) > 0 {
				// Stay in currentSG if it owns/shares the field; otherwise hop to first owner.
				stay := false
				for _, s := range fo.Subgraphs {
					if s == currentSG {
						stay = true
						break
					}
				}
				if !stay {
					chosenSG = fo.Subgraphs[0]
				}
			}
			if chosenSG == "" {
				chosenSG = "unknown"
			}
			grouped[chosenSG] = append(grouped[chosenSG], sel.Ref)
		}

		for _, sg := range sortedMapKeys(grouped) {
			fRefs := grouped[sg]
			var fNames []string
			for _, fr := range fRefs {
				fNames = append(fNames, opDoc.FieldNameString(fr))
			}
			sgTouched[sg] = true

			fetchID := parentFetchID
			if currentSG == "" || sg != currentSG {
				kind := "root"
				var deps []int
				if parentFetchID > 0 {
					kind = "entity"
					deps = []int{parentFetchID}
				}
				fetchID = len(fetches) + 1
				// Account for @requires extra hop BEFORE consumer fetch and wire DependsOn
				for _, fn := range fNames {
					fo := ownerByCoord[parentType+"."+fn]
					if fo.Requires != "" {
						for _, rf := range parseFieldSetTopLevel(fo.Requires) {
							rfo := ownerByCoord[parentType+"."+rf]
							if len(rfo.Subgraphs) > 0 && rfo.Subgraphs[0] != sg && rfo.Subgraphs[0] != currentSG {
								sgTouched[rfo.Subgraphs[0]] = true
								reqID := len(fetches) + 1
								fetches = append(fetches, PlanFetch{
									ID:         reqID,
									Subgraph:   rfo.Subgraphs[0],
									Kind:       "requires",
									ParentType: parentType,
									Fields:     []string{rf},
									DependsOn:  deps,
								})
								deps = append(append([]int{}, deps...), reqID)
							}
						}
					}
				}
				fetchID = len(fetches) + 1
				fetches = append(fetches, PlanFetch{
					ID:         fetchID,
					Subgraph:   sg,
					Kind:       kind,
					ParentType: parentType,
					Fields:     fNames,
					DependsOn:  deps,
				})
			} else if parentFetchID > 0 {
				// Append co-located child fields to existing fetch summary
				idx := parentFetchID - 1
				for _, fn := range fNames {
					fetches[idx].Fields = append(fetches[idx].Fields, fmt.Sprintf("%s.%s", parentType, fn))
				}
			}

			for _, fr := range fRefs {
				f := opDoc.Fields[fr]
				if f.HasSelections {
					fn := opDoc.FieldNameString(fr)
					nextType := ""
					var childProvided map[string]bool
					if fo, ok := ownerByCoord[parentType+"."+fn]; ok {
						nextType = stripTypeWrappers(fo.FieldType)
						if fo.Provides != "" {
							childProvided = make(map[string]bool)
							for _, pf := range parseFieldSetTopLevel(fo.Provides) {
								childProvided[pf] = true
							}
						}
					}
					if nextType != "" {
						walk(nextType, sg, fetchID, f.SelectionSet, depth+1, childProvided)
					}
				}
			}
		}
	}

	walk(rootType, "", 0, op.SelectionSet, 1, nil)

	hops := 0
	for _, pf := range fetches {
		if pf.Kind == "entity" || pf.Kind == "requires" {
			hops++
		}
	}
	touched := sortedMapKeys(sgTouched)
	sort.Strings(touched)
	return &QueryPlan{
		OperationName:       opName,
		OperationType:       opType,
		FetchCount:          len(fetches),
		EntityHops:          hops,
		MaxDepth:            maxDepth,
		EstimatedComplexity: complexity,
		SubgraphsTouched:    touched,
		Fetches:             fetches,
	}, nil
}

// DiffQueryPlans compares query plans for a list of operations across two composed graphs.
func DiffQueryPlans(baseComp, candComp ComposeResult, operations map[string]string) ([]PlanDiffItem, []output.Diagnostic) {
	var items []PlanDiffItem
	for _, name := range sortedMapKeys(operations) {
		op := operations[name]
		bp, bdiags := BuildQueryPlan(baseComp, op)
		if len(bdiags) > 0 {
			return nil, bdiags
		}
		cp, cdiags := BuildQueryPlan(candComp, op)
		if len(cdiags) > 0 {
			return nil, cdiags
		}
		fDelta := cp.FetchCount - bp.FetchCount
		hDelta := cp.EntityHops - bp.EntityHops
		cDelta := cp.EstimatedComplexity - bp.EstimatedComplexity
		verdict := "unchanged"
		if fDelta < 0 || (fDelta == 0 && hDelta < 0) {
			verdict = "improved"
		} else if fDelta > 0 || (fDelta == 0 && hDelta > 0) {
			verdict = "regressed"
		}
		items = append(items, PlanDiffItem{
			Operation:        name,
			BaseFetches:      bp.FetchCount,
			CandidateFetches: cp.FetchCount,
			FetchDelta:       fDelta,
			BaseHops:         bp.EntityHops,
			CandidateHops:    cp.EntityHops,
			HopDelta:         hDelta,
			ComplexityDelta:  cDelta,
			Verdict:          verdict,
			AddedSubgraphs:   setDiff(cp.SubgraphsTouched, bp.SubgraphsTouched),
			RemovedSubgraphs: setDiff(bp.SubgraphsTouched, cp.SubgraphsTouched),
		})
	}
	return items, nil
}

func stripTypeWrappers(t string) string {
	t = strings.TrimSpace(t)
	for {
		if strings.HasSuffix(t, "!") {
			t = strings.TrimSuffix(t, "!")
			continue
		}
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") {
			t = t[1 : len(t)-1]
			continue
		}
		break
	}
	return t
}

func setDiff(a, b []string) []string {
	bm := make(map[string]bool, len(b))
	for _, x := range b {
		bm[x] = true
	}
	var out []string
	for _, x := range a {
		if !bm[x] {
			out = append(out, x)
		}
	}
	return out
}

package composition

import (
	"context"
	"time"
)

// MergeRequestProvider returns merged requests for this repository and branch
// pair only. Adapters must verify repository identity and reject fork sources.
// The Core independently correlates the preserved SHA and captured base history.
type MergeRequestProvider interface {
	MergedRequests(context.Context, string, string) ([]MergeRequest, error)
}

type MergeRequest struct {
	Project      string `json:"project"`
	Number       int    `json:"number"`
	SourceSHA    string `json:"sourceSha"`
	MergeCommit  string `json:"mergeCommit,omitempty"`
	SquashCommit string `json:"squashCommit,omitempty"`
}

// MergeRequestEvidence is diagnostic local evidence, never shared revision data
// or authorization to remove a source or promote an incomplete composition.
type MergeRequestEvidence struct {
	State      string         `json:"state"`
	ObservedAt time.Time      `json:"observedAt"`
	Requests   []MergeRequest `json:"requests,omitempty"`
}

func enrichMissingSources(ctx context.Context, git ReconciliationGit, provider MergeRequestProvider, changes []InputChange, base Input) error {
	if provider == nil || base.SHA == "" {
		return nil
	}
	for i := range changes {
		change := &changes[i]
		if change.Position == 0 || change.State != "missing" || change.PreviousSHA == "" || change.Integration == "integrated" {
			continue
		}
		evidence := &MergeRequestEvidence{State: "not_found", ObservedAt: time.Now().UTC()}
		change.MergeRequests = evidence
		requests, err := provider.MergedRequests(ctx, change.Name, base.Name)
		if ctx.Err() != nil {
			evidence.State = "unavailable"
			return ctx.Err()
		}
		if err != nil {
			// Provider outages and malformed/incomplete results cannot erase Git
			// evidence or turn source absence into proof of integration.
			evidence.State = "unavailable"
			continue
		}
		unknown := false
		for _, request := range requests {
			if request.Number <= 0 || request.SourceSHA != change.PreviousSHA {
				continue
			}
			evidence.Requests = append(evidence.Requests, request)
			evidence.State = "unproven"
			validResult := false
			for _, result := range []string{request.MergeCommit, request.SquashCommit} {
				if !ValidObjectID(result) {
					continue
				}
				validResult = true
				relation, err := git.Ancestry(ctx, result, base.SHA)
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if err != nil || relation != "not_ancestor" && relation != "ancestor" {
					unknown = true
				} else if relation == "ancestor" {
					evidence.State, change.Integration = "integrated", "integrated"
					break
				}
			}
			if evidence.State == "integrated" {
				break
			}
			unknown = unknown || !validResult
		}
		if unknown && evidence.State != "integrated" {
			evidence.State = "unknown"
		}
	}
	return nil
}

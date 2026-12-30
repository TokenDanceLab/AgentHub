package domain

import "slices"

// ReviewState is derived from the latest revision and its evidence. It carries
// no authority: the same checks run again in the decision and delivery writes.
type ReviewState struct {
	RevisionID   string       `json:"revision_id"`
	ChecksPassed bool         `json:"checks_passed"`
	RerunChecks  []string     `json:"rerun_checks"`
	ApprovedMode DeliveryMode `json:"approved_mode,omitempty"`
}

// ReviewChecks evaluates the entire check set, including interruptions that
// recovery marks stale. Only a current pass of the same name clears that debt.
func ReviewChecks(r Revision, checks []Check) ReviewState {
	result := ReviewState{RevisionID: r.RevisionID}
	passed := make(map[string]bool)
	interrupted := make(map[string]bool)
	blocked := false
	for _, c := range checks {
		if c.RevisionID != r.RevisionID || c.ContentDigest != r.ContentDigest {
			continue
		}
		if c.Status == CheckStatusInterrupted {
			interrupted[c.CheckName] = true
		}
		if c.Stale {
			continue
		}
		if c.Status == CheckStatusPassed {
			passed[c.CheckName] = true
		} else {
			blocked = true
		}
	}
	for name := range interrupted {
		if !passed[name] {
			result.RerunChecks = append(result.RerunChecks, name)
		}
	}
	slices.Sort(result.RerunChecks)
	result.ChecksPassed = len(passed) > 0 && !blocked && len(result.RerunChecks) == 0
	return result
}

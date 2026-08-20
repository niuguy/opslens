package domain

import "testing"

func TestHypothesisStatusTransitions(t *testing.T) {
	tests := []struct {
		from HypothesisStatus
		to   HypothesisStatus
		want bool
	}{
		{HypothesisStatusCandidate, HypothesisStatusValidated, true},
		{HypothesisStatusCandidate, HypothesisStatusInvalidated, true},
		{HypothesisStatusCandidate, HypothesisStatusInconclusive, true},
		{HypothesisStatusInconclusive, HypothesisStatusCandidate, true},
		{HypothesisStatusValidated, HypothesisStatusCandidate, true},
		{HypothesisStatusInvalidated, HypothesisStatusCandidate, true},
		{HypothesisStatusValidated, HypothesisStatusInvalidated, false},
		{HypothesisStatusCandidate, HypothesisStatusCandidate, false},
	}
	for _, test := range tests {
		if got := test.from.CanTransitionTo(test.to); got != test.want {
			t.Errorf("%s -> %s = %t, want %t", test.from, test.to, got, test.want)
		}
	}
}

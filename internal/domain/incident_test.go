package domain

import "testing"

func TestIncidentLifecycleTransitions(t *testing.T) {
	tests := []struct {
		from IncidentStatus
		to   IncidentStatus
		want bool
	}{
		{IncidentStatusTriage, IncidentStatusInvestigating, true},
		{IncidentStatusTriage, IncidentStatusCancelled, true},
		{IncidentStatusInvestigating, IncidentStatusMitigating, true},
		{IncidentStatusInvestigating, IncidentStatusMonitoring, true},
		{IncidentStatusInvestigating, IncidentStatusResolved, true},
		{IncidentStatusMitigating, IncidentStatusInvestigating, true},
		{IncidentStatusMonitoring, IncidentStatusResolved, true},
		{IncidentStatusResolved, IncidentStatusInvestigating, true},
		{IncidentStatusResolved, IncidentStatusPostIncident, true},
		{IncidentStatusResolved, IncidentStatusClosed, true},
		{IncidentStatusPostIncident, IncidentStatusClosed, true},
		{IncidentStatusClosed, IncidentStatusInvestigating, false},
		{IncidentStatusCancelled, IncidentStatusInvestigating, false},
		{IncidentStatusInvestigating, IncidentStatusInvestigating, false},
		{IncidentStatusTriage, IncidentStatusClosed, false},
	}
	for _, test := range tests {
		if got := test.from.CanTransitionTo(test.to); got != test.want {
			t.Errorf("%s -> %s = %t, want %t", test.from, test.to, got, test.want)
		}
	}
}

func TestIncidentLifecycleClassifications(t *testing.T) {
	if !IncidentStatusInvestigating.Active() || !IncidentStatusMonitoring.Active() {
		t.Fatal("active response statuses were not classified as active")
	}
	if IncidentStatusResolved.Active() || !IncidentStatusResolved.Mutable() {
		t.Fatal("resolved status should be mutable but not active")
	}
	if !IncidentStatusClosed.Terminal() || IncidentStatusClosed.Mutable() {
		t.Fatal("closed status should be terminal and immutable")
	}
}

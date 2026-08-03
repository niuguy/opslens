package playbook

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/niuguy/opslens/internal/domain"
)

func TestParseAndCatalogSnapshot(t *testing.T) {
	data := []byte(validPlaybookYAML)
	got, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	got.SourcePath = "playbooks/payment.opslens-playbook.yaml"
	if got.Metadata.ID != "payment-unreachable" ||
		len(got.Spec.Investigation) != 2 {
		t.Fatalf("unexpected playbook: %+v", got)
	}
	snapshot, err := CatalogSnapshot(
		got,
		data,
		"local",
		"demo",
		time.Date(2026, 7, 30, 12, 0, 0, 0, time.UTC),
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Queries) != 2 {
		t.Fatalf("unexpected query count: %+v", snapshot.Queries)
	}
	if snapshot.Queries[0].Name != "payment-errors" ||
		snapshot.Queries[0].Language != domain.QueryLanguageLogQL ||
		snapshot.Queries[0].Provider != "loki" ||
		snapshot.Queries[0].ServiceKey != "shop/checkout" {
		t.Fatalf("unexpected first query: %+v", snapshot.Queries[0])
	}
	if snapshot.Queries[1].Provider != "prometheus" {
		t.Fatalf("unexpected inferred provider: %+v", snapshot.Queries[1])
	}
	if snapshot.SourcePath != got.SourcePath ||
		snapshot.ContentHash == "" ||
		snapshot.Queries[0].Source.EndLine < 1 {
		t.Fatalf("unexpected snapshot: %+v", snapshot)
	}
}

func TestParseRejectsUnsafeOrInconsistentPlaybooks(t *testing.T) {
	tests := map[string]string{
		"unknown field": strings.Replace(
			validPlaybookYAML,
			"  title: Payment service unreachable",
			"  title: Payment service unreachable\n  unexpected: value",
			1,
		),
		"unknown reference": strings.Replace(
			validPlaybookYAML,
			"      - payment-errors",
			"      - missing-evidence",
			1,
		),
		"unsafe mitigation": strings.Replace(
			validPlaybookYAML,
			"    requiresApproval: true",
			"    requiresApproval: false",
			1,
		),
		"wrong query language": strings.Replace(
			validPlaybookYAML,
			"      language: logql",
			"      language: promql",
			1,
		),
		"relative metadata source": strings.Replace(
			validPlaybookYAML,
			"https://example.com/checkout",
			"docs/checkout",
			1,
		),
	}
	for name, input := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := Parse([]byte(input)); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestDiscoverFindsOnlyPlaybooksAndRejectsDuplicateIDs(t *testing.T) {
	root := t.TempDir()
	writePlaybook(t, root, "playbooks/a.opslens-playbook.yaml", validPlaybookYAML)
	if err := os.WriteFile(
		filepath.Join(root, "notes.yaml"),
		[]byte("ordinary: configuration\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	results, err := Discover(root, "playbooks")
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 ||
		results[0].SourcePath != "playbooks/a.opslens-playbook.yaml" {
		t.Fatalf("unexpected discovery results: %+v", results)
	}

	writePlaybook(t, root, "playbooks/b.opslens-playbook.yml", validPlaybookYAML)
	if _, err := Discover(root, "playbooks"); err == nil ||
		!strings.Contains(err.Error(), "duplicate playbook ID") {
		t.Fatalf("expected duplicate ID error, got %v", err)
	}
}

func TestDiscoverSkipsGeneratedAndPrivateDirectories(t *testing.T) {
	root := t.TempDir()
	for _, directory := range []string{".git", ".opslens", "node_modules", "vendor", "dist"} {
		path := filepath.Join(root, directory)
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(path, "invalid.opslens-playbook.yaml"),
			[]byte("not a playbook"),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
	}
	results, err := Discover(root, root)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 0 {
		t.Fatalf("discovered ignored playbooks: %+v", results)
	}
}

func TestLoadFileRejectsSymlinkOutsideProject(t *testing.T) {
	project := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.opslens-playbook.yaml")
	if err := os.WriteFile(outside, []byte(validPlaybookYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(project, "linked.opslens-playbook.yaml")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	_, _, err := LoadFile(project, link)
	if err == nil || !strings.Contains(err.Error(), "resolves outside") {
		t.Fatalf("expected symlink containment error, got %v", err)
	}
}

func writePlaybook(t *testing.T, root, relative, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

const validPlaybookYAML = `apiVersion: opslens.playbook/v1alpha1
kind: InvestigationPlaybook
metadata:
  id: payment-unreachable
  title: Payment service unreachable
  version: 1.0.0
  description: Investigate checkout failures caused by payment reachability.
  owners:
    - checkout-team
  tags:
    - payments
  lastReviewed: "2026-07-30"
  sources:
    - title: Checkout architecture
      url: https://example.com/checkout
      license: CC-BY-4.0
spec:
  services:
    - shop/checkout
    - shop/payment
  triggers:
    alerts:
      - CheckoutPaymentFailuresHigh
    errors:
      - payment connection failed
    symptoms:
      - Checkout cannot complete payment
  prerequisites:
    - Confirm the incident window.
  evidence:
    - id: payment-errors
      kind: log
      service: shop/checkout
      purpose: Confirm connection errors over the incident window.
      query:
        language: logql
        provider: loki
        expression: '{service_name="checkout"} |= "payment connection failed"'
      supports:
        - Checkout is failing to reach payment.
    - id: payment-failure-rate
      kind: metric
      service: shop/checkout
      purpose: Measure payment failures.
      query:
        language: promql
        expression: sum(rate(checkout_payment_failures_total[5m]))
  investigation:
    - id: confirm-errors
      instruction: Confirm the exact failure and affected window.
      evidenceRefs:
        - payment-errors
    - id: measure-impact
      instruction: Measure whether payment failures increased.
      evidenceRefs:
        - payment-failure-rate
  mitigations:
    - id: rollback-endpoint
      action: Restore the last known-good payment endpoint configuration.
      risk: A rollback can revert unrelated configuration.
      requiresApproval: true
      validation:
        - Confirm checkout payment errors return to baseline.
      rollback:
        - Reapply the prior configuration if recovery validation fails.
  escalation:
    - Escalate to the payment owner if reachability remains unproven.
  completion:
    - Record the confirmed cause, mitigation, and validation evidence.
`

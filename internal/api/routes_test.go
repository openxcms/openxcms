package api

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/santhosh-tekuri/jsonschema/v5"

	"openxcms/internal/intake"
	"openxcms/internal/queue"
	"openxcms/internal/testenv"
)

func TestMain(m *testing.M) { testenv.Main(m) }

func TestCaseRoutes(t *testing.T) {
	const me = "7b0c2a8e-4f1d-4c39-9b7e-2d1f0a6c5e11"
	open := wireCommand{Type: "case.open", RequestID: "r1", Target: map[string]string{"court": "EXAMPLE-PROBATE", "caseType": "GC-CONS-ESTATE"}}
	k1, t1, err := routes["case.open"](me, open)
	if err != nil {
		t.Fatal(err)
	}
	k2, _, _ := routes["case.open"](me, open)
	if k1 != k2 || t1.(map[string]string)["caseId"] != k1 {
		t.Errorf("a retry names another case: %s %s", k1, k2)
	}
	if k3, _, _ := routes["case.open"]("someone-else", open); k3 == k1 {
		t.Error("two users' requests name the same case")
	}
	// The case's later events share its partition.
	k4, _, err := routes["case.event"](me, wireCommand{Type: "case.event", Target: map[string]string{"caseId": k1}})
	if err != nil || queue.Partition(k4) != queue.Partition(k1) {
		t.Errorf("event partition: %v", err)
	}
	for name, c := range map[string]wireCommand{
		"lower-case court":   {Type: "case.open", Target: map[string]string{"court": "example", "caseType": "GC-CONS-ESTATE"}},
		"extra target":       {Type: "case.open", Target: map[string]string{"court": "EXAMPLE-PROBATE", "caseType": "GC-CONS-ESTATE", "caseId": k1}},
		"event without case": {Type: "case.event", Target: map[string]string{}},
		"event bad case":     {Type: "case.event", Target: map[string]string{"caseId": "../x"}},
		"publish no court":   {Type: "caseType.publish", Target: map[string]string{"caseType": "GC-CONS-ESTATE"}},
	} {
		if _, _, err := routes[c.Type](me, c); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestCaseOutcome(t *testing.T) {
	o := outcomeEvent(queue.Status{State: "committed", CommitLSN: "0/1", Result: json.RawMessage(`{"caseId":"c","caseNumber":"GC-CONS-ESTATE-2027-000001","state":"pending","revision":1}`)})
	if o.CaseID != "c" || o.CaseNumber != "GC-CONS-ESTATE-2027-000001" || o.Revision != 1 {
		t.Errorf("%+v", o)
	}
}

func TestFilingPartitions(t *testing.T) {
	id := uuid.New()
	opening, existing := intake.CaseIDFor(id), uuid.New()
	if intake.TaskPartition(id, nil) != id.String() || intake.TaskPartition(id, &opening) != id.String() || intake.TaskPartition(id, &existing) != existing.String() {
		t.Fatal("opening retries must stay together and follow-ups must use the case")
	}
}

func TestReviewedFilingContract(t *testing.T) {
	schema, err := jsonschema.Compile("../../schemas/command.v1.5.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"case.open", "case.event"} {
		input := map[string]any{"event": "test"}
		cmd := map[string]any{"type": code, "requestId": "req", "input": input}
		if err := schema.Validate(cmd); err != nil {
			t.Fatal(err)
		}
		input["filingId"] = "test"
		if schema.Validate(cmd) == nil {
			t.Error("client filing ID accepted")
		}
		delete(input, "filingId")
		input["input"] = map[string]any{"filing": map[string]any{}}
		if schema.Validate(cmd) == nil {
			t.Error("client review accepted")
		}
	}
}

func TestPaymentBoundary(t *testing.T) {
	schema, err := jsonschema.Compile("../../schemas/command.v1.5.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		field, value string
		ok           bool
	}{
		{"cardToken", "tok_example", true}, {"cardLast4", "4242", true}, {"cardLast4", "12345", false},
		{"cardNumber", "4111111111111111", false}, {"cardToken", "4111 1111-1111 1111", false},
		{"payerName", "4111111111111111", false}, {"cvv", "123", false},
	} {
		input := map[string]any{"amount": "50.00", "method": "card", tc.field: tc.value}
		raw, _ := json.Marshal(input)
		cmd := map[string]any{"type": "payment.record", "requestId": "test", "input": input}
		if safePayment(raw) != tc.ok || (schema.Validate(cmd) == nil) != tc.ok {
			t.Errorf("wrong policy for %s", tc.field)
		}
	}
}

func FuzzPaymentBoundary(f *testing.F) {
	f.Add("token")
	f.Add("4111 1111 1111 1111")
	f.Fuzz(func(t *testing.T, value string) {
		raw, err := json.Marshal(map[string]string{"amount": "10", "cardNumber": value})
		if err != nil || safePayment(raw) {
			t.Fatal("unexpected payment field reached queue boundary")
		}
	})
}

func TestReconciliationContract(t *testing.T) {
	schema, err := jsonschema.Compile("../../schemas/events.v1.8.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(outcomeEvent(queue.Status{State: "dead", CommandID: uuid.New()}))
	var event map[string]any
	if err := json.Unmarshal(b, &event); err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(event); err != nil || event["outcome"] != "reconciliationPending" {
		t.Fatalf("outcome: %v %v", event, err)
	}
}

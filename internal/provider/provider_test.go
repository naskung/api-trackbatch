package provider

import (
	"context"
	"testing"

	"github.com/naskung/api-trackbatch/internal/carrier"
	"github.com/naskung/api-trackbatch/internal/shipment"
)

type plain struct{}

func (plain) Name() string      { return "plain" }
func (plain) MaxBatchSize() int { return 3 }
func (plain) Track(context.Context, carrier.Code, []string) (map[string]shipment.Outcome, error) {
	return nil, nil
}

func TestChargedMakesAProviderMeteredAndKeepsTheRest(t *testing.T) {
	p := Charged(plain{})
	if !IsMetered(p) || IsMetered(plain{}) {
		t.Fatal("charged providers are metered, plain ones are not")
	}
	if p.Name() != "plain" || p.MaxBatchSize() != 3 {
		t.Fatalf("name %q batch %d", p.Name(), p.MaxBatchSize())
	}
	if Charged(p) != p || Charged(nil) != nil {
		t.Fatal("charging twice or charging nothing changes nothing")
	}
}

package insurance_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/insurance"
	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

var errBoom = errors.New("boom")

// fakeESI fakes the public insurance call. It fails with err when it is set.
type fakeESI struct {
	prices []esiapi.InsurancePricesGetInner
	err    error
}

func (f *fakeESI) InsurancePrices(context.Context) ([]esiapi.InsurancePricesGetInner, error) {
	return f.prices, f.err
}

// fakeNames names types from a fixed map.
type fakeNames struct{ types map[int64]string }

func (f fakeNames) TypeNames(_ context.Context, ids []int64) map[int64]string {
	out := map[int64]string{}
	for _, id := range ids {
		if n, ok := f.types[id]; ok {
			out[id] = n
		}
	}
	return out
}

func service(client *fakeESI, names fakeNames) *insurance.Service {
	return insurance.New(func() *fakeESI { return client }, names)
}

func TestPrices_MapsFields(t *testing.T) {
	client := &fakeESI{prices: []esiapi.InsurancePricesGetInner{{
		TypeId: 587,
		Levels: []esiapi.InsurancePricesGetInnerLevelsInner{
			{Cost: 900.0, Payout: 450.0, Name: "Standard"},
			{Cost: 1350.0, Payout: 675.0, Name: "Extended"},
		},
	}}}

	out, err := service(client, fakeNames{}).Prices(context.Background(), insurance.PricesInput{})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	want := insurance.PricesOutput{Prices: []insurance.InsurancePrice{{
		TypeID: 587,
		Levels: []insurance.InsuranceLevel{
			{Cost: 900.0, Payout: 450.0, Name: "Standard"},
			{Cost: 1350.0, Payout: 675.0, Name: "Extended"},
		},
	}}}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("out = %+v, want %+v", out, want)
	}
}

func TestPrices_PropagatesESIError(t *testing.T) {
	_, err := service(&fakeESI{err: errBoom}, fakeNames{}).Prices(context.Background(), insurance.PricesInput{})
	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v, want wrapping %v", err, errBoom)
	}
	if want := "list insurance prices: boom"; err.Error() != want {
		t.Errorf("err = %q, want %q", err, want)
	}
}

func TestPrices_ResolvesTypeName(t *testing.T) {
	client := &fakeESI{prices: []esiapi.InsurancePricesGetInner{{TypeId: 587}, {TypeId: 588}}}

	out, err := service(client, fakeNames{types: map[int64]string{587: "Rifter"}}).Prices(context.Background(), insurance.PricesInput{})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if out.Prices[0].TypeName != "Rifter" {
		t.Errorf("Prices[0].TypeName = %q, want %q", out.Prices[0].TypeName, "Rifter")
	}
	if out.Prices[1].TypeName != "" {
		t.Errorf("Prices[1].TypeName = %q, want empty for an unnamed type", out.Prices[1].TypeName)
	}
}

func TestOperations_NamesAndKinds(t *testing.T) {
	want := []string{"list_insurance_prices"}
	var got []string
	for _, op := range service(&fakeESI{}, fakeNames{}).Operations() {
		got = append(got, op.Name)
		if op.Kind != operation.Read {
			t.Errorf("%s: Kind = %v, want operation.Read", op.Name, op.Kind)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("operation names = %v, want %v", got, want)
	}
}

// Package insurance answers questions about ship insurance: the cost and
// payout of each insurance level for every insurable ship type. It is public
// data, so no operation needs a logged-in character. Its operations are
// exposed by the MCP server and the CLI through operation.Operation.
package insurance

import (
	"context"
	"fmt"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/operation"
)

// publicESI is the public ESI call Service makes.
type publicESI interface {
	InsurancePrices(ctx context.Context) ([]esiapi.InsurancePricesGetInner, error)
}

// typeNames resolves type IDs to names for the additive TypeName field.
type typeNames interface {
	TypeNames(ctx context.Context, ids []int64) map[int64]string
}

// Service holds the insurance operations.
type Service struct {
	openPublic func() publicESI
	types      typeNames
}

// New returns a Service. openPublic builds a public ESI client and types
// resolves type names. It is generic so callers outside the package can pass
// concrete values without naming the unexported interfaces.
func New[P publicESI, T typeNames](openPublic func() P, types T) *Service {
	return &Service{
		openPublic: func() publicESI { return openPublic() },
		types:      types,
	}
}

// Operations wraps each method as an operation.Operation.
func (s *Service) Operations() []operation.Operation {
	return []operation.Operation{
		operation.New("list_insurance_prices",
			"List insurance price levels for every insurable ship type (public data, no character required).",
			operation.Read, s.Prices),
	}
}

// --- list_insurance_prices (public, no input) ---

type InsuranceLevel struct {
	Cost   float64 `json:"cost"`
	Payout float64 `json:"payout"`
	Name   string  `json:"name"`
}

type InsurancePrice struct {
	TypeID   int64            `json:"typeId"`
	TypeName string           `json:"typeName,omitempty"`
	Levels   []InsuranceLevel `json:"levels"`
}

type PricesInput struct{}
type PricesOutput struct {
	Prices []InsurancePrice `json:"prices"`
}

// Prices lists the insurance levels of every insurable ship type, naming each
// type. A type the SDE lacks stays unnamed rather than failing the call.
func (s *Service) Prices(ctx context.Context, _ PricesInput) (PricesOutput, error) {
	raw, err := s.openPublic().InsurancePrices(ctx)
	if err != nil {
		return PricesOutput{}, fmt.Errorf("list insurance prices: %w", err)
	}
	prices := make([]InsurancePrice, len(raw))
	for i, p := range raw {
		levels := make([]InsuranceLevel, len(p.Levels))
		for j, l := range p.Levels {
			levels[j] = InsuranceLevel{Cost: l.Cost, Payout: l.Payout, Name: l.Name}
		}
		prices[i] = InsurancePrice{TypeID: p.TypeId, Levels: levels}
	}
	ids := make([]int64, len(prices))
	for i, p := range prices {
		ids[i] = p.TypeID
	}
	names := s.types.TypeNames(ctx, ids)
	for i := range prices {
		prices[i].TypeName = names[prices[i].TypeID]
	}
	return PricesOutput{Prices: prices}, nil
}

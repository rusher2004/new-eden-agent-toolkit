package skinr

import (
	"context"
	"fmt"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
)

// --- shared types ---

// SkinrListingTarget flattens CharactersParagonHubSkinrItemTarget, a 4-variant oneOf. Kind names
// the active variant ("public", "alliance", "corporation", "character"); ID is set for every Kind
// but "public".
type SkinrListingTarget struct {
	Kind string `json:"kind"`
	ID   *int64 `json:"id,omitempty"`
}

func toSkinrListingTarget(t esiapi.CharactersParagonHubSkinrItemTarget) *SkinrListingTarget {
	switch {
	case t.Public != nil && t.Public.Public != nil:
		return &SkinrListingTarget{Kind: "public"}
	case t.AllianceId != nil && t.AllianceId.AllianceId != nil:
		return &SkinrListingTarget{Kind: "alliance", ID: t.AllianceId.AllianceId}
	case t.CorporationId != nil && t.CorporationId.CorporationId != nil:
		return &SkinrListingTarget{Kind: "corporation", ID: t.CorporationId.CorporationId}
	case t.CharacterId != nil && t.CharacterId.CharacterId != nil:
		return &SkinrListingTarget{Kind: "character", ID: t.CharacterId.CharacterId}
	default:
		return nil
	}
}

// SkinrListing is one Paragon Hub SKINR listing. Price is a 2-variant oneOf in ESI ({"isk": n}
// or {"plex": n}); exactly one of PriceIsk/PricePlex is set. Target is populated only by
// list_character_paragon_hub_skinr_listings -- ESI omits it from every other listing endpoint.
type SkinrListing struct {
	ListingID    string              `json:"listingId"`
	SkinrID      string              `json:"skinrId"`
	SellerID     int64               `json:"sellerId"`
	State        string              `json:"state"`
	Quantity     int64               `json:"quantity"`
	PriceIsk     *float64            `json:"priceIsk,omitempty"`
	PricePlex    *int64              `json:"pricePlex,omitempty"`
	Created      time.Time           `json:"created"`
	Expires      time.Time           `json:"expires"`
	LastModified time.Time           `json:"lastModified"`
	Target       *SkinrListingTarget `json:"target,omitempty"`
}

func setSkinrListingPrice(l *SkinrListing, p esiapi.CharactersParagonHubSkinrItemPrice) {
	if p.Isk != nil {
		l.PriceIsk = p.Isk.Isk
	}
	if p.Plex != nil {
		l.PricePlex = p.Plex.Plex
	}
}

func toSkinrListings(items []esiapi.ParagonHubSkinrInternalItem) []SkinrListing {
	out := make([]SkinrListing, len(items))
	for i, it := range items {
		out[i] = SkinrListing{
			ListingID: it.Id, SkinrID: it.SkinrId, SellerID: it.SellerId, State: it.State, Quantity: it.Quantity,
			Created: it.Created, Expires: it.Expires, LastModified: it.LastModified,
		}
		setSkinrListingPrice(&out[i], it.Price)
	}
	return out
}

// SkinrListingsPage is the output shape of the public listings operation.
type SkinrListingsPage struct {
	Listings   []SkinrListing `json:"listings"`
	NextAfter  *string        `json:"nextAfter,omitempty"`
	NextBefore *string        `json:"nextBefore,omitempty"`
}

func nextCursor(c *esiapi.Cursor) (after, before *string) {
	if c == nil {
		return nil, nil
	}
	return c.After, c.Before
}

// --- list_paragon_hub_skinr_listings (public, cursor-paginated) ---

type PublicListingsInput struct {
	After  string `json:"after,omitempty" jsonschema:"cursor to walk forward from; omit to start from the beginning. Mutually exclusive with before"`
	Before string `json:"before,omitempty" jsonschema:"cursor to walk backward from; omit to start from the end. Mutually exclusive with after"`
	Limit  int64  `json:"limit,omitempty" jsonschema:"records to return per page, 10-100; omit for ESI's default of 10"`
}

// PublicListings browses the SKINR listings publicly available on the Paragon Hub.
func (s *Service) PublicListings(ctx context.Context, in PublicListingsInput) (SkinrListingsPage, error) {
	items, cursor, err := s.openPublic().ParagonHubSkinrListings(ctx, in.After, in.Before, in.Limit)
	if err != nil {
		return SkinrListingsPage{}, fmt.Errorf("list paragon hub skinr listings: %w", err)
	}
	out := SkinrListingsPage{Listings: toSkinrListings(items)}
	out.NextAfter, out.NextBefore = nextCursor(cursor)
	return out, nil
}

// --- list_character_paragon_hub_skinr_listings (private, cursor-paginated) ---

type PostedListingsInput struct {
	CharacterID int32  `json:"characterId" jsonschema:"the character ID to check"`
	After       string `json:"after,omitempty" jsonschema:"cursor to walk forward from; omit to start from the beginning. Mutually exclusive with before"`
	Before      string `json:"before,omitempty" jsonschema:"cursor to walk backward from; omit to start from the end. Mutually exclusive with after"`
	Limit       int64  `json:"limit,omitempty" jsonschema:"records to return per page, 10-100; omit for ESI's default of 10"`
}
type PostedListingsOutput struct {
	CharacterID int32          `json:"characterId"`
	Listings    []SkinrListing `json:"listings"`
	NextAfter   *string        `json:"nextAfter,omitempty"`
	NextBefore  *string        `json:"nextBefore,omitempty"`
}

// PostedListings lists the SKINR listings a logged-in character has posted,
// with who each targets. An unknown character fails with
// character.ErrNotFound before any ESI client is opened.
func (s *Service) PostedListings(ctx context.Context, in PostedListingsInput) (PostedListingsOutput, error) {
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, "list character paragon hub skinr listings")
	if err != nil {
		return PostedListingsOutput{}, err
	}
	items, cursor, err := client.CharacterParagonHubSkinrListings(ctx, in.After, in.Before, in.Limit)
	if err != nil {
		return PostedListingsOutput{}, fmt.Errorf("list character paragon hub skinr listings: %w", err)
	}
	out := PostedListingsOutput{CharacterID: in.CharacterID, Listings: make([]SkinrListing, len(items))}
	for i, it := range items {
		out.Listings[i] = SkinrListing{
			ListingID: it.Id, SkinrID: it.SkinrId, SellerID: it.SellerId, State: it.State, Quantity: it.Quantity,
			Created: it.Created, Expires: it.Expires, LastModified: it.LastModified, Target: toSkinrListingTarget(it.Target),
		}
		setSkinrListingPrice(&out.Listings[i], it.Price)
	}
	out.NextAfter, out.NextBefore = nextCursor(cursor)
	return out, nil
}

// --- list_paragon_hub_skinr_listings_for_character (private, cursor-paginated) ---

type ListingsForCharacterInput struct {
	CharacterID int32  `json:"characterId" jsonschema:"the character whose visible listings to browse"`
	After       string `json:"after,omitempty" jsonschema:"cursor to walk forward from; omit to start from the beginning. Mutually exclusive with before"`
	Before      string `json:"before,omitempty" jsonschema:"cursor to walk backward from; omit to start from the end. Mutually exclusive with after"`
	Limit       int64  `json:"limit,omitempty" jsonschema:"records to return per page, 10-100; omit for ESI's default of 10"`
}
type ListingsForCharacterOutput struct {
	CharacterID int32          `json:"characterId"`
	Listings    []SkinrListing `json:"listings"`
	NextAfter   *string        `json:"nextAfter,omitempty"`
	NextBefore  *string        `json:"nextBefore,omitempty"`
}

// ListingsForCharacter browses the listings visible to a logged-in character.
// An unknown character fails with character.ErrNotFound before any ESI client
// is opened.
func (s *Service) ListingsForCharacter(ctx context.Context, in ListingsForCharacterInput) (ListingsForCharacterOutput, error) {
	// Not character.Open: it appends " for character N" to its what, which
	// this tool's name already ends in, and the tool's text has always been
	// "...for character N: character not found" but "...for character: <cause>"
	// for an open failure, so both are written out as they were.
	found, err := character.Known(s.characters, in.CharacterID)
	if err != nil {
		return ListingsForCharacterOutput{}, err
	}
	if !found {
		return ListingsForCharacterOutput{}, fmt.Errorf("list paragon hub skinr listings for character %d: %w", in.CharacterID, character.ErrNotFound)
	}
	client, err := s.openCharacter(ctx, in.CharacterID)
	if err != nil {
		return ListingsForCharacterOutput{}, fmt.Errorf("list paragon hub skinr listings for character: %w", err)
	}
	items, cursor, err := client.ParagonHubSkinrListingsForCharacter(ctx, in.After, in.Before, in.Limit)
	if err != nil {
		return ListingsForCharacterOutput{}, fmt.Errorf("list paragon hub skinr listings for character: %w", err)
	}
	out := ListingsForCharacterOutput{CharacterID: in.CharacterID, Listings: toSkinrListings(items)}
	out.NextAfter, out.NextBefore = nextCursor(cursor)
	return out, nil
}

// --- list_paragon_hub_skinr_listings_for_corporation (private, cursor-paginated) ---

type ListingsForCorporationInput struct {
	CharacterID   int32  `json:"characterId" jsonschema:"the logged-in character whose token authorizes the request"`
	CorporationID int64  `json:"corporationId" jsonschema:"the corporation whose visible listings to browse"`
	After         string `json:"after,omitempty" jsonschema:"cursor to walk forward from; omit to start from the beginning. Mutually exclusive with before"`
	Before        string `json:"before,omitempty" jsonschema:"cursor to walk backward from; omit to start from the end. Mutually exclusive with after"`
	Limit         int64  `json:"limit,omitempty" jsonschema:"records to return per page, 10-100; omit for ESI's default of 10"`
}
type ListingsForCorporationOutput struct {
	CharacterID   int32          `json:"characterId"`
	CorporationID int64          `json:"corporationId"`
	Listings      []SkinrListing `json:"listings"`
	NextAfter     *string        `json:"nextAfter,omitempty"`
	NextBefore    *string        `json:"nextBefore,omitempty"`
}

// ListingsForCorporation browses the listings visible to a corporation, using
// a logged-in character to authorize. An unknown character fails with
// character.ErrNotFound before any ESI client is opened.
func (s *Service) ListingsForCorporation(ctx context.Context, in ListingsForCorporationInput) (ListingsForCorporationOutput, error) {
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, "list paragon hub skinr listings for corporation")
	if err != nil {
		return ListingsForCorporationOutput{}, err
	}
	items, cursor, err := client.ParagonHubSkinrListingsForCorporation(ctx, in.CorporationID, in.After, in.Before, in.Limit)
	if err != nil {
		return ListingsForCorporationOutput{}, fmt.Errorf("list paragon hub skinr listings for corporation: %w", err)
	}
	out := ListingsForCorporationOutput{CharacterID: in.CharacterID, CorporationID: in.CorporationID, Listings: toSkinrListings(items)}
	out.NextAfter, out.NextBefore = nextCursor(cursor)
	return out, nil
}

// --- list_paragon_hub_skinr_listings_for_alliance (private, cursor-paginated) ---

type ListingsForAllianceInput struct {
	CharacterID int32  `json:"characterId" jsonschema:"the logged-in character whose token authorizes the request"`
	AllianceID  int64  `json:"allianceId" jsonschema:"the alliance whose visible listings to browse"`
	After       string `json:"after,omitempty" jsonschema:"cursor to walk forward from; omit to start from the beginning. Mutually exclusive with before"`
	Before      string `json:"before,omitempty" jsonschema:"cursor to walk backward from; omit to start from the end. Mutually exclusive with after"`
	Limit       int64  `json:"limit,omitempty" jsonschema:"records to return per page, 10-100; omit for ESI's default of 10"`
}
type ListingsForAllianceOutput struct {
	CharacterID int32          `json:"characterId"`
	AllianceID  int64          `json:"allianceId"`
	Listings    []SkinrListing `json:"listings"`
	NextAfter   *string        `json:"nextAfter,omitempty"`
	NextBefore  *string        `json:"nextBefore,omitempty"`
}

// ListingsForAlliance browses the listings visible to an alliance, using a
// logged-in character to authorize. An unknown character fails with
// character.ErrNotFound before any ESI client is opened.
func (s *Service) ListingsForAlliance(ctx context.Context, in ListingsForAllianceInput) (ListingsForAllianceOutput, error) {
	client, err := character.Open(ctx, s.characters, s.openCharacter, in.CharacterID, "list paragon hub skinr listings for alliance")
	if err != nil {
		return ListingsForAllianceOutput{}, err
	}
	items, cursor, err := client.ParagonHubSkinrListingsForAlliance(ctx, in.AllianceID, in.After, in.Before, in.Limit)
	if err != nil {
		return ListingsForAllianceOutput{}, fmt.Errorf("list paragon hub skinr listings for alliance: %w", err)
	}
	out := ListingsForAllianceOutput{CharacterID: in.CharacterID, AllianceID: in.AllianceID, Listings: toSkinrListings(items)}
	out.NextAfter, out.NextBefore = nextCursor(cursor)
	return out, nil
}

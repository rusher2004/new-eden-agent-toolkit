package skinr_test

import (
	"context"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/skinr"
)

func iskPrice(v float64) esiapi.CharactersParagonHubSkinrItemPrice {
	return esiapi.CharactersParagonHubSkinrItemPrice{Isk: &esiapi.Isk{Isk: &v}}
}

func plexPrice(v int64) esiapi.CharactersParagonHubSkinrItemPrice {
	return esiapi.CharactersParagonHubSkinrItemPrice{Plex: &esiapi.Plex{Plex: &v}}
}

func TestPublicListings_FlattensPriceAndCursor(t *testing.T) {
	created := time.Unix(1000, 0).UTC()
	prevCursor := "prev"
	p := &fakePublicESI{
		listings: []esiapi.ParagonHubSkinrInternalItem{
			{Id: "l-1", SkinrId: "s-1", SellerId: 11, State: "active", Quantity: 1, Created: created, Price: plexPrice(3899)},
			{Id: "l-2", SkinrId: "s-2", SellerId: 12, State: "sold_out", Quantity: 0, Price: iskPrice(1.5e8)},
		},
		cursor: &esiapi.Cursor{Before: &prevCursor},
	}

	out, err := service(t, &fakeCharacterESI{}, p, nil).PublicListings(context.Background(), skinr.PublicListingsInput{Limit: 50})
	if err != nil {
		t.Fatalf("PublicListings returned error: %v", err)
	}
	want := `{"listings":[` +
		`{"listingId":"l-1","skinrId":"s-1","sellerId":11,"state":"active","quantity":1,"pricePlex":3899,"created":"1970-01-01T00:16:40Z","expires":"0001-01-01T00:00:00Z","lastModified":"0001-01-01T00:00:00Z"},` +
		`{"listingId":"l-2","skinrId":"s-2","sellerId":12,"state":"sold_out","quantity":0,"priceIsk":150000000,"created":"0001-01-01T00:00:00Z","expires":"0001-01-01T00:00:00Z","lastModified":"0001-01-01T00:00:00Z"}],` +
		`"nextBefore":"prev"}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
	if p.gotLimit != 50 || p.gotAfter != "" || p.gotBefore != "" {
		t.Errorf("forwarded after=%q before=%q limit=%d, want only limit 50", p.gotAfter, p.gotBefore, p.gotLimit)
	}
}

func TestPublicListings_ForwardsCursorsAndAbsentNextStaysAbsent(t *testing.T) {
	p := &fakePublicESI{}

	out, err := service(t, &fakeCharacterESI{}, p, nil).PublicListings(context.Background(), skinr.PublicListingsInput{After: "a", Before: "b", Limit: 10})
	if err != nil {
		t.Fatalf("PublicListings returned error: %v", err)
	}
	if got, want := jsonOf(t, out), `{"listings":[]}`; got != want {
		t.Errorf("out = %s, want %s (no next cursor, not null)", got, want)
	}
	if p.gotAfter != "a" || p.gotBefore != "b" || p.gotLimit != 10 {
		t.Errorf("forwarded after=%q before=%q limit=%d, want a/b/10", p.gotAfter, p.gotBefore, p.gotLimit)
	}
}

func TestPublicListings_PropagatesError(t *testing.T) {
	if _, err := service(t, &fakeCharacterESI{}, &fakePublicESI{err: errBoom}, nil).PublicListings(context.Background(), skinr.PublicListingsInput{}); err == nil {
		t.Fatal("PublicListings returned nil error, want the ESI error")
	}
}

func TestPostedListings_FlattensTarget(t *testing.T) {
	c := &fakeCharacterESI{posted: []esiapi.CharactersParagonHubSkinrItem{
		{Id: "l-1", Price: iskPrice(1000), Target: esiapi.CharactersParagonHubSkinrItemTarget{Public: &esiapi.Public{Public: new(true)}}},
		{Id: "l-2", Price: plexPrice(10), Target: esiapi.CharactersParagonHubSkinrItemTarget{AllianceId: &esiapi.AllianceId{AllianceId: new(int64(99000001))}}},
		{Id: "l-3", Price: plexPrice(10), Target: esiapi.CharactersParagonHubSkinrItemTarget{CorporationId: &esiapi.CorporationId{CorporationId: new(int64(98000001))}}},
		{Id: "l-4", Price: plexPrice(10), Target: esiapi.CharactersParagonHubSkinrItemTarget{CharacterId: &esiapi.CharacterId{CharacterId: new(int64(2112000001))}}},
		{Id: "l-5", Price: plexPrice(10)},
	}}

	out, err := service(t, c, &fakePublicESI{}, nil).PostedListings(context.Background(), skinr.PostedListingsInput{CharacterID: 7, After: "a", Before: "b", Limit: 20})
	if err != nil {
		t.Fatalf("PostedListings returned error: %v", err)
	}
	const times = `"created":"0001-01-01T00:00:00Z","expires":"0001-01-01T00:00:00Z","lastModified":"0001-01-01T00:00:00Z"`
	want := `{"characterId":7,"listings":[` +
		`{"listingId":"l-1","skinrId":"","sellerId":0,"state":"","quantity":0,"priceIsk":1000,` + times + `,"target":{"kind":"public"}},` +
		`{"listingId":"l-2","skinrId":"","sellerId":0,"state":"","quantity":0,"pricePlex":10,` + times + `,"target":{"kind":"alliance","id":99000001}},` +
		`{"listingId":"l-3","skinrId":"","sellerId":0,"state":"","quantity":0,"pricePlex":10,` + times + `,"target":{"kind":"corporation","id":98000001}},` +
		`{"listingId":"l-4","skinrId":"","sellerId":0,"state":"","quantity":0,"pricePlex":10,` + times + `,"target":{"kind":"character","id":2112000001}},` +
		`{"listingId":"l-5","skinrId":"","sellerId":0,"state":"","quantity":0,"pricePlex":10,` + times + `}]}`
	if got := jsonOf(t, out); got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
	if c.gotAfter != "a" || c.gotBefore != "b" || c.gotLimit != 20 {
		t.Errorf("forwarded after=%q before=%q limit=%d, want a/b/20", c.gotAfter, c.gotBefore, c.gotLimit)
	}
}

func TestPostedListings_ReturnsBothNextCursors(t *testing.T) {
	next, prev := "n", "p"
	c := &fakeCharacterESI{cursor: &esiapi.Cursor{After: &next, Before: &prev}}

	out, err := service(t, c, &fakePublicESI{}, nil).PostedListings(context.Background(), skinr.PostedListingsInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("PostedListings returned error: %v", err)
	}
	if got, want := jsonOf(t, out), `{"characterId":7,"listings":[],"nextAfter":"n","nextBefore":"p"}`; got != want {
		t.Errorf("out = %s, want %s", got, want)
	}
}

func TestTargetedListings_ForwardIDsAndEchoThem(t *testing.T) {
	one := []esiapi.ParagonHubSkinrInternalItem{{Id: "l-1", Price: plexPrice(10)}}
	const row = `{"listingId":"l-1","skinrId":"","sellerId":0,"state":"","quantity":0,"pricePlex":10,"created":"0001-01-01T00:00:00Z","expires":"0001-01-01T00:00:00Z","lastModified":"0001-01-01T00:00:00Z"}`
	ctx := context.Background()

	c := &fakeCharacterESI{listings: one}
	a, err := service(t, c, &fakePublicESI{}, nil).ListingsForAlliance(ctx, skinr.ListingsForAllianceInput{CharacterID: 7, AllianceID: 99000001, After: "a", Limit: 30})
	if err != nil {
		t.Fatalf("ListingsForAlliance returned error: %v", err)
	}
	if got, want := jsonOf(t, a), `{"characterId":7,"allianceId":99000001,"listings":[`+row+`]}`; got != want {
		t.Errorf("alliance out = %s, want %s", got, want)
	}
	if c.gotAlliance != 99000001 || c.gotAfter != "a" || c.gotBefore != "" || c.gotLimit != 30 {
		t.Errorf("alliance forwarded %d after=%q before=%q limit=%d, want 99000001/a//30", c.gotAlliance, c.gotAfter, c.gotBefore, c.gotLimit)
	}

	c = &fakeCharacterESI{listings: one}
	co, err := service(t, c, &fakePublicESI{}, nil).ListingsForCorporation(ctx, skinr.ListingsForCorporationInput{CharacterID: 7, CorporationID: 98000001, Before: "b"})
	if err != nil {
		t.Fatalf("ListingsForCorporation returned error: %v", err)
	}
	if got, want := jsonOf(t, co), `{"characterId":7,"corporationId":98000001,"listings":[`+row+`]}`; got != want {
		t.Errorf("corporation out = %s, want %s", got, want)
	}
	if c.gotCorporation != 98000001 || c.gotBefore != "b" || c.gotAfter != "" || c.gotLimit != 0 {
		t.Errorf("corporation forwarded %d after=%q before=%q limit=%d, want 98000001//b/0", c.gotCorporation, c.gotAfter, c.gotBefore, c.gotLimit)
	}

	c = &fakeCharacterESI{listings: one}
	ch, err := service(t, c, &fakePublicESI{}, nil).ListingsForCharacter(ctx, skinr.ListingsForCharacterInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("ListingsForCharacter returned error: %v", err)
	}
	if got, want := jsonOf(t, ch), `{"characterId":7,"listings":[`+row+`]}`; got != want {
		t.Errorf("character out = %s, want %s", got, want)
	}
	if c.forCharacterCalls != 1 || c.forAllianceCalls != 0 || c.forCorporationCalls != 0 {
		t.Errorf("calls character/alliance/corporation = %d/%d/%d, want 1/0/0", c.forCharacterCalls, c.forAllianceCalls, c.forCorporationCalls)
	}
}

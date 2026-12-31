package killmail_test

import (
	"context"
	"errors"
	"testing"
	"time"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/rusher2004/new-eden-agent-toolkit/character"
	"github.com/rusher2004/new-eden-agent-toolkit/config"
	"github.com/rusher2004/new-eden-agent-toolkit/killmail"
)

var errBoom = errors.New("boom")

// fakeCharacterESI fakes the recent-killmail listing calls and records the
// corporation and page each was asked for.
type fakeCharacterESI struct {
	refs       []esiapi.CharactersCharacterIdKillmailsRecentGetInner
	totalPages int32
	err        error

	gotCorporation int64
	gotPage        int32
}

func (f *fakeCharacterESI) CharacterKillmailsRecent(_ context.Context, page int32) ([]esiapi.CharactersCharacterIdKillmailsRecentGetInner, int32, error) {
	f.gotPage = page
	return f.refs, f.totalPages, f.err
}

func (f *fakeCharacterESI) CorporationKillmailsRecent(_ context.Context, corporationID int64, page int32) ([]esiapi.CharactersCharacterIdKillmailsRecentGetInner, int32, error) {
	f.gotCorporation, f.gotPage = corporationID, page
	return f.refs, f.totalPages, f.err
}

// fakePublicESI fakes get_killmail's one ESI call.
type fakePublicESI struct {
	detail *esiapi.KillmailsKillmailIdKillmailHashGet
	err    error

	gotID   int64
	gotHash string
}

func (f *fakePublicESI) KillmailDetail(_ context.Context, id int64, hash string) (*esiapi.KillmailsKillmailIdKillmailHashGet, error) {
	f.gotID, f.gotHash = id, hash
	return f.detail, f.err
}

type registry struct{ ids []int32 }

func (r registry) Load() (config.Config, error) {
	var cfg config.Config
	for _, id := range r.ids {
		cfg.Characters = append(cfg.Characters, config.Character{ID: id})
	}
	return cfg, nil
}

// fakeNames resolves names from fixed maps, for types and places alike, and
// records whether moons were asked for.
type fakeNames struct {
	types, systems, moons, factions map[int64]string
	moonCalls                       *int
}

func pick(names map[int64]string, ids []int64) map[int64]string {
	out := map[int64]string{}
	for _, id := range ids {
		if n, ok := names[id]; ok {
			out[id] = n
		}
	}
	return out
}

func (f fakeNames) TypeNames(_ context.Context, ids []int64) map[int64]string {
	return pick(f.types, ids)
}

func (f fakeNames) SystemNames(_ context.Context, ids []int64) map[int64]string {
	return pick(f.systems, ids)
}

func (f fakeNames) MoonNames(_ context.Context, ids []int64) map[int64]string {
	if f.moonCalls != nil {
		*f.moonCalls++
	}
	return pick(f.moons, ids)
}

func (f fakeNames) FactionNames(_ context.Context, ids []int64) map[int64]string {
	return pick(f.factions, ids)
}

// service builds a Service whose opener records the characters it was asked
// for.
func service(t *testing.T, c *fakeCharacterESI, p *fakePublicESI, names fakeNames, opened *[]int32) *killmail.Service {
	t.Helper()
	return killmail.New(
		func(_ context.Context, id int32) (*fakeCharacterESI, error) {
			if opened != nil {
				*opened = append(*opened, id)
			}
			return c, nil
		},
		func() *fakePublicESI { return p },
		registry{ids: []int32{7}}, names, names)
}

func TestCharacterRecent_MapsFieldsAndDefaultsPageTo1(t *testing.T) {
	c := &fakeCharacterESI{refs: []esiapi.CharactersCharacterIdKillmailsRecentGetInner{{KillmailId: 123, KillmailHash: "abc123hash"}}, totalPages: 5}
	var opened []int32

	out, err := service(t, c, nil, fakeNames{}, &opened).CharacterRecent(context.Background(), killmail.CharacterRecentInput{CharacterID: 7})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if out.CharacterID != 7 || out.Page != 1 || out.TotalPages != 5 || len(out.Killmails) != 1 {
		t.Fatalf("out = %+v, want CharacterID=7 Page=1 TotalPages=5 with one killmail", out)
	}
	if k := out.Killmails[0]; k.KillmailID != 123 || k.KillmailHash != "abc123hash" {
		t.Errorf("killmail = %+v, want KillmailID=123 KillmailHash=abc123hash", k)
	}
	if len(opened) != 1 || opened[0] != 7 {
		t.Errorf("opened %v, want [7]", opened)
	}
	if c.gotPage != 0 {
		t.Errorf("ESI got page %d, want the omitted page 0 passed through", c.gotPage)
	}
}

func TestCharacterRecent_ReportsTheAskedPage(t *testing.T) {
	c := &fakeCharacterESI{totalPages: 5}

	out, err := service(t, c, nil, fakeNames{}, nil).CharacterRecent(context.Background(), killmail.CharacterRecentInput{CharacterID: 7, Page: 3})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if out.Page != 3 || c.gotPage != 3 {
		t.Errorf("out.Page = %d, ESI page = %d, want 3 and 3", out.Page, c.gotPage)
	}
}

func TestCorporationRecent_MapsFieldsAndDefaultsPageTo1(t *testing.T) {
	c := &fakeCharacterESI{refs: []esiapi.CharactersCharacterIdKillmailsRecentGetInner{{KillmailId: 456, KillmailHash: "def456hash"}}, totalPages: 3}
	var opened []int32

	out, err := service(t, c, nil, fakeNames{}, &opened).CorporationRecent(context.Background(), killmail.CorporationRecentInput{CharacterID: 7, CorporationID: 98000001})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if out.CharacterID != 7 || out.CorporationID != 98000001 || out.Page != 1 || out.TotalPages != 3 || len(out.Killmails) != 1 {
		t.Fatalf("out = %+v, want CharacterID=7 CorporationID=98000001 Page=1 TotalPages=3 with one killmail", out)
	}
	if k := out.Killmails[0]; k.KillmailID != 456 || k.KillmailHash != "def456hash" {
		t.Errorf("killmail = %+v, want KillmailID=456 KillmailHash=def456hash", k)
	}
	if c.gotCorporation != 98000001 {
		t.Errorf("ESI got corporation %d, want 98000001", c.gotCorporation)
	}
	if len(opened) != 1 || opened[0] != 7 {
		t.Errorf("opened %v, want [7]", opened)
	}
}

func TestRecent_UnknownCharacterOpensNothing(t *testing.T) {
	var opened []int32
	svc := service(t, &fakeCharacterESI{}, nil, fakeNames{}, &opened)

	_, err := svc.CharacterRecent(context.Background(), killmail.CharacterRecentInput{CharacterID: 999})
	if !errors.Is(err, character.ErrNotFound) {
		t.Fatalf("character: err = %v, want wrapping ErrNotFound", err)
	}
	if want := "list character killmails recent for character 999: character not found"; err.Error() != want {
		t.Errorf("character: err = %q, want %q", err, want)
	}
	_, err = svc.CorporationRecent(context.Background(), killmail.CorporationRecentInput{CharacterID: 999, CorporationID: 98000001})
	if !errors.Is(err, character.ErrNotFound) {
		t.Fatalf("corporation: err = %v, want wrapping ErrNotFound", err)
	}
	if want := "list corporation killmails recent for character 999: character not found"; err.Error() != want {
		t.Errorf("corporation: err = %q, want %q", err, want)
	}
	if len(opened) != 0 {
		t.Errorf("opened %v, want no client opened", opened)
	}
}

func TestRecent_WrapsESIError(t *testing.T) {
	svc := service(t, &fakeCharacterESI{err: errBoom}, nil, fakeNames{}, nil)

	_, err := svc.CharacterRecent(context.Background(), killmail.CharacterRecentInput{CharacterID: 7})
	if !errors.Is(err, errBoom) || err.Error() != "list character killmails recent: boom" {
		t.Errorf("character: err = %v, want \"list character killmails recent: boom\" wrapping errBoom", err)
	}
	_, err = svc.CorporationRecent(context.Background(), killmail.CorporationRecentInput{CharacterID: 7, CorporationID: 98000001})
	if !errors.Is(err, errBoom) || err.Error() != "list corporation killmails recent: boom" {
		t.Errorf("corporation: err = %v, want \"list corporation killmails recent: boom\" wrapping errBoom", err)
	}
}

func TestRecent_WrapsOpenError(t *testing.T) {
	svc := killmail.New(
		func(context.Context, int32) (*fakeCharacterESI, error) { return nil, errBoom },
		func() *fakePublicESI { return nil }, registry{ids: []int32{7}}, fakeNames{}, fakeNames{})

	_, err := svc.CharacterRecent(context.Background(), killmail.CharacterRecentInput{CharacterID: 7})
	if !errors.Is(err, errBoom) || err.Error() != "list character killmails recent: boom" {
		t.Errorf("character: err = %v, want \"list character killmails recent: boom\" wrapping errBoom", err)
	}
	_, err = svc.CorporationRecent(context.Background(), killmail.CorporationRecentInput{CharacterID: 7, CorporationID: 98000001})
	if !errors.Is(err, errBoom) || err.Error() != "list corporation killmails recent: boom" {
		t.Errorf("corporation: err = %v, want \"list corporation killmails recent: boom\" wrapping errBoom", err)
	}
}

func TestRefs_MapsEveryReference(t *testing.T) {
	got := killmail.KillmailRefs([]esiapi.CharactersCharacterIdKillmailsRecentGetInner{
		{KillmailId: 1, KillmailHash: "a"}, {KillmailId: 2, KillmailHash: "b"},
	})
	if len(got) != 2 || got[0] != (killmail.KillmailRef{KillmailID: 1, KillmailHash: "a"}) || got[1] != (killmail.KillmailRef{KillmailID: 2, KillmailHash: "b"}) {
		t.Errorf("KillmailRefs = %+v, want the two references in order", got)
	}
}

func TestGet_MapsFields(t *testing.T) {
	killmailTime := time.Unix(1000, 0)
	moonID := int64(40000001)
	warID := int64(500)

	attackerAllianceID := int64(1)
	attackerCharacterID := int64(2)
	attackerCorporationID := int64(3)
	attackerFactionID := int64(4)
	attackerShipTypeID := int64(5)
	attackerWeaponTypeID := int64(6)

	victimAllianceID := int64(10)
	victimCharacterID := int64(20)
	victimCorporationID := int64(30)
	victimFactionID := int64(40)

	outerQuantityDestroyed := int64(100)
	outerQuantityDropped := int64(200)
	innerQuantityDestroyed := int64(300)
	innerQuantityDropped := int64(400)

	p := &fakePublicESI{detail: &esiapi.KillmailsKillmailIdKillmailHashGet{
		KillmailId:    999,
		KillmailTime:  killmailTime,
		SolarSystemId: 30000142,
		MoonId:        &moonID,
		WarId:         &warID,
		Attackers: []esiapi.KillmailsKillmailIdKillmailHashGetAttackersInner{{
			AllianceId: &attackerAllianceID, CharacterId: &attackerCharacterID, CorporationId: &attackerCorporationID,
			DamageDone: 5000, FactionId: &attackerFactionID, FinalBlow: true, SecurityStatus: -1.5,
			ShipTypeId: &attackerShipTypeID, WeaponTypeId: &attackerWeaponTypeID,
		}},
		Victim: esiapi.KillmailsKillmailIdKillmailHashGetVictim{
			AllianceId: &victimAllianceID, CharacterId: &victimCharacterID, CorporationId: &victimCorporationID,
			DamageTaken: 12000, FactionId: &victimFactionID, ShipTypeId: 670,
			Items: []esiapi.KillmailsKillmailIdKillmailHashGetVictimItemsInner{{
				Flag: 1, ItemTypeId: 2, Singleton: 0,
				QuantityDestroyed: &outerQuantityDestroyed, QuantityDropped: &outerQuantityDropped,
				Items: []esiapi.KillmailsKillmailIdKillmailHashGetVictimItemsInnerItemsInner{{
					Flag: 3, ItemTypeId: 4, Singleton: 1,
					QuantityDestroyed: &innerQuantityDestroyed, QuantityDropped: &innerQuantityDropped,
				}},
			}},
			Position: &esiapi.KillmailsKillmailIdKillmailHashGetVictimPosition{X: 1.1, Y: 2.2, Z: 3.3},
		},
	}}

	out, err := service(t, nil, p, fakeNames{}, nil).Get(context.Background(), killmail.GetInput{KillmailID: 999, KillmailHash: "somehash"})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if p.gotID != 999 || p.gotHash != "somehash" {
		t.Errorf("ESI got killmail %d %q, want 999 \"somehash\"", p.gotID, p.gotHash)
	}

	if out.KillmailID != 999 || !out.KillmailTime.Equal(killmailTime) || out.SolarSystemID != 30000142 ||
		out.MoonID == nil || *out.MoonID != moonID || out.WarID == nil || *out.WarID != warID {
		t.Fatalf("out = %+v, want KillmailID=999 KillmailTime=%v SolarSystemID=30000142 MoonID=%d WarID=%d", out, killmailTime, moonID, warID)
	}

	if len(out.Attackers) != 1 {
		t.Fatalf("out.Attackers = %+v, want one attacker", out.Attackers)
	}
	a := out.Attackers[0]
	if a.AllianceID == nil || *a.AllianceID != attackerAllianceID ||
		a.CharacterID == nil || *a.CharacterID != attackerCharacterID ||
		a.CorporationID == nil || *a.CorporationID != attackerCorporationID ||
		a.DamageDone != 5000 ||
		a.FactionID == nil || *a.FactionID != attackerFactionID ||
		!a.FinalBlow || a.SecurityStatus != -1.5 ||
		a.ShipTypeID == nil || *a.ShipTypeID != attackerShipTypeID ||
		a.WeaponTypeID == nil || *a.WeaponTypeID != attackerWeaponTypeID {
		t.Errorf("attacker = %+v, want AllianceID=%d CharacterID=%d CorporationID=%d DamageDone=5000 FactionID=%d FinalBlow=true SecurityStatus=-1.5 ShipTypeID=%d WeaponTypeID=%d",
			a, attackerAllianceID, attackerCharacterID, attackerCorporationID, attackerFactionID, attackerShipTypeID, attackerWeaponTypeID)
	}

	v := out.Victim
	if v.AllianceID == nil || *v.AllianceID != victimAllianceID ||
		v.CharacterID == nil || *v.CharacterID != victimCharacterID ||
		v.CorporationID == nil || *v.CorporationID != victimCorporationID ||
		v.DamageTaken != 12000 ||
		v.FactionID == nil || *v.FactionID != victimFactionID ||
		v.ShipTypeID != 670 {
		t.Errorf("victim = %+v, want AllianceID=%d CharacterID=%d CorporationID=%d DamageTaken=12000 FactionID=%d ShipTypeID=670",
			v, victimAllianceID, victimCharacterID, victimCorporationID, victimFactionID)
	}
	if v.Position == nil || v.Position.X != 1.1 || v.Position.Y != 2.2 || v.Position.Z != 3.3 {
		t.Errorf("victim.Position = %+v, want X=1.1 Y=2.2 Z=3.3", v.Position)
	}

	if len(v.Items) != 1 {
		t.Fatalf("victim.Items = %+v, want one item", v.Items)
	}
	outer := v.Items[0]
	if outer.Flag != 1 || outer.ItemTypeID != 2 || outer.Singleton != 0 ||
		outer.QuantityDestroyed == nil || *outer.QuantityDestroyed != outerQuantityDestroyed ||
		outer.QuantityDropped == nil || *outer.QuantityDropped != outerQuantityDropped {
		t.Errorf("outer item = %+v, want Flag=1 ItemTypeID=2 Singleton=0 QuantityDestroyed=%d QuantityDropped=%d",
			outer, outerQuantityDestroyed, outerQuantityDropped)
	}
	if len(outer.Items) != 1 {
		t.Fatalf("outer.Items = %+v, want one nested item", outer.Items)
	}
	inner := outer.Items[0]
	if inner.Flag != 3 || inner.ItemTypeID != 4 || inner.Singleton != 1 ||
		inner.QuantityDestroyed == nil || *inner.QuantityDestroyed != innerQuantityDestroyed ||
		inner.QuantityDropped == nil || *inner.QuantityDropped != innerQuantityDropped {
		t.Errorf("inner item = %+v, want Flag=3 ItemTypeID=4 Singleton=1 QuantityDestroyed=%d QuantityDropped=%d",
			inner, innerQuantityDestroyed, innerQuantityDropped)
	}
}

func TestGet_HandlesNilOptionalFields(t *testing.T) {
	killmailTime := time.Unix(2000, 0)
	moonCalls := 0
	p := &fakePublicESI{detail: &esiapi.KillmailsKillmailIdKillmailHashGet{
		KillmailId:    111,
		KillmailTime:  killmailTime,
		SolarSystemId: 30000142,
		Attackers: []esiapi.KillmailsKillmailIdKillmailHashGetAttackersInner{{
			DamageDone: 100, FinalBlow: false, SecurityStatus: 0,
		}},
		Victim: esiapi.KillmailsKillmailIdKillmailHashGetVictim{DamageTaken: 200, ShipTypeId: 587},
	}}

	out, err := service(t, nil, p, fakeNames{moonCalls: &moonCalls}, nil).Get(context.Background(), killmail.GetInput{KillmailID: 111, KillmailHash: "nilhash"})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}

	if out.KillmailID != 111 || !out.KillmailTime.Equal(killmailTime) || out.SolarSystemID != 30000142 {
		t.Fatalf("out = %+v, want KillmailID=111 KillmailTime=%v SolarSystemID=30000142", out, killmailTime)
	}
	if out.MoonID != nil || out.WarID != nil {
		t.Errorf("MoonID = %v, WarID = %v, want both nil", out.MoonID, out.WarID)
	}
	if moonCalls != 0 || out.MoonName != "" {
		t.Errorf("moon lookups = %d, MoonName = %q, want none and empty", moonCalls, out.MoonName)
	}
	if len(out.Attackers) != 1 {
		t.Fatalf("out.Attackers = %+v, want one attacker", out.Attackers)
	}
	a := out.Attackers[0]
	if a.AllianceID != nil || a.CharacterID != nil || a.CorporationID != nil || a.FactionID != nil ||
		a.ShipTypeID != nil || a.WeaponTypeID != nil || a.DamageDone != 100 || a.FinalBlow || a.SecurityStatus != 0 {
		t.Errorf("attacker = %+v, want all optional fields nil, DamageDone=100 FinalBlow=false SecurityStatus=0", a)
	}
	v := out.Victim
	if v.AllianceID != nil || v.CharacterID != nil || v.CorporationID != nil || v.FactionID != nil {
		t.Errorf("victim = %+v, want all optional ID fields nil", v)
	}
	if v.DamageTaken != 200 || v.ShipTypeID != 587 || v.Position != nil || len(v.Items) != 0 {
		t.Errorf("victim = %+v, want DamageTaken=200 ShipTypeID=587, no position, no items", v)
	}
}

func TestGet_WrapsESIError(t *testing.T) {
	_, err := service(t, nil, &fakePublicESI{err: errBoom}, fakeNames{}, nil).Get(context.Background(), killmail.GetInput{KillmailID: 999, KillmailHash: "somehash"})
	if !errors.Is(err, errBoom) || err.Error() != "get killmail: boom" {
		t.Errorf("err = %v, want \"get killmail: boom\" wrapping errBoom", err)
	}
}

func TestGet_ResolvesTypeNames(t *testing.T) {
	shipTypeID, weaponTypeID := int64(587), int64(2456)
	p := &fakePublicESI{detail: &esiapi.KillmailsKillmailIdKillmailHashGet{
		Attackers: []esiapi.KillmailsKillmailIdKillmailHashGetAttackersInner{{ShipTypeId: &shipTypeID, WeaponTypeId: &weaponTypeID, FinalBlow: true}},
		Victim: esiapi.KillmailsKillmailIdKillmailHashGetVictim{
			ShipTypeId: 587,
			Items: []esiapi.KillmailsKillmailIdKillmailHashGetVictimItemsInner{
				{ItemTypeId: 34, Items: []esiapi.KillmailsKillmailIdKillmailHashGetVictimItemsInnerItemsInner{{ItemTypeId: 34}, {ItemTypeId: 35}}},
			},
		},
	}}
	names := fakeNames{types: map[int64]string{587: "Rifter", 2456: "125mm Gatling AutoCannon II", 34: "Tritanium"}}

	out, err := service(t, nil, p, names, nil).Get(context.Background(), killmail.GetInput{KillmailID: 1, KillmailHash: "abc"})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if out.Victim.ShipTypeName != "Rifter" {
		t.Errorf("Victim.ShipTypeName = %q, want %q", out.Victim.ShipTypeName, "Rifter")
	}
	if out.Attackers[0].ShipTypeName != "Rifter" {
		t.Errorf("Attackers[0].ShipTypeName = %q, want %q", out.Attackers[0].ShipTypeName, "Rifter")
	}
	if out.Attackers[0].WeaponTypeName != "125mm Gatling AutoCannon II" {
		t.Errorf("Attackers[0].WeaponTypeName = %q, want %q", out.Attackers[0].WeaponTypeName, "125mm Gatling AutoCannon II")
	}
	if len(out.Victim.Items) != 1 || out.Victim.Items[0].ItemTypeName != "Tritanium" {
		t.Fatalf("Victim.Items = %+v, want one item with ItemTypeName=Tritanium", out.Victim.Items)
	}
	inner := out.Victim.Items[0].Items
	if len(inner) != 2 || inner[0].ItemTypeName != "Tritanium" {
		t.Fatalf("Victim.Items[0].Items = %+v, want two items, the first named Tritanium", inner)
	}
	if inner[1].ItemTypeName != "" {
		t.Errorf("an item the SDE lacks is named %q, want it left empty", inner[1].ItemTypeName)
	}
}

func TestGet_ResolvesLocationNames(t *testing.T) {
	moonID := int64(40009087)
	p := &fakePublicESI{detail: &esiapi.KillmailsKillmailIdKillmailHashGet{
		SolarSystemId: 30000142,
		MoonId:        &moonID,
		Victim:        esiapi.KillmailsKillmailIdKillmailHashGetVictim{ShipTypeId: 587},
	}}
	names := fakeNames{systems: map[int64]string{30000142: "Jita"}, moons: map[int64]string{40009087: "Jita IV - Moon 4"}}

	out, err := service(t, nil, p, names, nil).Get(context.Background(), killmail.GetInput{KillmailID: 1, KillmailHash: "abc"})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if out.SolarSystemName != "Jita" {
		t.Errorf("SolarSystemName = %q, want %q", out.SolarSystemName, "Jita")
	}
	if out.MoonName != "Jita IV - Moon 4" {
		t.Errorf("MoonName = %q, want %q", out.MoonName, "Jita IV - Moon 4")
	}
}

func TestGet_ResolvesFactionNames(t *testing.T) {
	attackerFactionID := int64(500001)
	victimFactionID := int64(500002)
	p := &fakePublicESI{detail: &esiapi.KillmailsKillmailIdKillmailHashGet{
		Attackers: []esiapi.KillmailsKillmailIdKillmailHashGetAttackersInner{{FactionId: &attackerFactionID, FinalBlow: true}},
		Victim:    esiapi.KillmailsKillmailIdKillmailHashGetVictim{FactionId: &victimFactionID, ShipTypeId: 587},
	}}
	names := fakeNames{factions: map[int64]string{500001: "Caldari State", 500002: "Gallente Federation"}}

	out, err := service(t, nil, p, names, nil).Get(context.Background(), killmail.GetInput{KillmailID: 1, KillmailHash: "abc"})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if len(out.Attackers) != 1 || out.Attackers[0].FactionName != "Caldari State" {
		t.Errorf("Attackers = %+v, want one entry FactionName=%q", out.Attackers, "Caldari State")
	}
	if out.Victim.FactionName != "Gallente Federation" {
		t.Errorf("Victim.FactionName = %q, want %q", out.Victim.FactionName, "Gallente Federation")
	}
}

// A name the SDE lacks is dropped, never an error.
func TestGet_FailedNameLookupsAreDropped(t *testing.T) {
	moonID := int64(40009087)
	factionID := int64(500001)
	p := &fakePublicESI{detail: &esiapi.KillmailsKillmailIdKillmailHashGet{
		SolarSystemId: 30000142, MoonId: &moonID,
		Victim: esiapi.KillmailsKillmailIdKillmailHashGetVictim{ShipTypeId: 587, FactionId: &factionID},
	}}

	out, err := service(t, nil, p, fakeNames{}, nil).Get(context.Background(), killmail.GetInput{KillmailID: 1, KillmailHash: "abc"})
	if err != nil {
		t.Fatalf("returned error: %v", err)
	}
	if out.SolarSystemName != "" || out.MoonName != "" || out.Victim.ShipTypeName != "" || out.Victim.FactionName != "" {
		t.Errorf("out = %+v, want every name left empty", out)
	}
}

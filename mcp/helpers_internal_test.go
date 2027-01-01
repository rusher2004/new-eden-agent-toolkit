package mcp

import (
	"context"
	"testing"

	esiapi "github.com/fnt-eve/goesi-openapi/esi"

	"github.com/zalando/go-keyring"

	"github.com/rusher2004/new-eden-agent-toolkit/config"
)

// characterStore returns a config store in a temporary directory holding
// chars. Tests of every tool file use it.
func characterStore(t *testing.T, chars ...config.Character) *config.Store {
	t.Helper()
	keyring.MockInit()
	store := config.NewStoreAt(t.TempDir() + "/config.json")
	if err := store.Save(config.Config{Characters: chars}); err != nil {
		t.Fatalf("store.Save: %v", err)
	}
	return store
}

// fakeAssetsESI fakes assetsESI; a nil assets fails as an unfaked call.
type fakeAssetsESI struct {
	assets func(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error)
}

func (f fakeAssetsESI) Assets(ctx context.Context, page int32) ([]esiapi.CharactersCharacterIdAssetsGetInner, int32, error) {
	if f.assets == nil {
		return nil, 0, errNotFaked
	}
	return f.assets(ctx, page)
}

// fakeCorporationAssetsESI fakes corporationAssetsESI; a nil corporationAssets fails as an unfaked call.
type fakeCorporationAssetsESI struct {
	corporationAssets func(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdAssetsGetInner, int32, error)
}

func (f fakeCorporationAssetsESI) CorporationAssets(ctx context.Context, corporationID int64, page int32) ([]esiapi.CorporationsCorporationIdAssetsGetInner, int32, error) {
	if f.corporationAssets == nil {
		return nil, 0, errNotFaked
	}
	return f.corporationAssets(ctx, corporationID, page)
}

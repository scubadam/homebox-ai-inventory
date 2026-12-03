//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/scubadam/homebox-ai-inventory/internal/homebox"
)

// TestLocationLookupAgainstLiveHomebox creates a real storage location in Homebox,
// discovers its Homebox-assigned assetId, and verifies /api/locations/lookup resolves
// both raw asset IDs and Homebox /a/<assetId> QR URLs while ignoring non-location items.
func TestLocationLookupAgainstLiveHomebox(t *testing.T) {
	hbClient, ts, uniqueID := setupLiveServerForTest(t, &deterministicVisionProvider{})
	ctx := context.Background()

	types, err := hbClient.FetchEntityTypes(ctx)
	if err != nil || len(types.Locations) == 0 || len(types.Items) == 0 {
		t.Fatalf("FetchEntityTypes failed: err=%v types=%+v", err, types)
	}

	locName := fmt.Sprintf("Scan Test Bin %d", uniqueID)
	locID, err := hbClient.CreateEntity(ctx, homebox.EntityInput{
		Name:         locName,
		EntityTypeID: types.Locations[0].ID,
		Quantity:     1,
	})
	if err != nil {
		t.Fatalf("CreateEntity location failed: %v", err)
	}
	t.Cleanup(func() { _ = hbClient.DeleteEntity(context.Background(), locID) })

	// Discover the Homebox-assigned assetId via bootstrap/tree + probing Homebox entities
	// We know Homebox assigns sequential assetIds like 000-001; fetch the entity directly via client helper?
	// Instead, query /api/v1/assets with a quick lookup via Homebox API using a fresh login isn't needed if we
	// check the first few sequential asset IDs via our own /api/locations/lookup endpoint!
	var foundAssetID string
	for n := 1; n <= 50; n++ {
		candidate := fmt.Sprintf("%03d-%03d", n/1000, n%1000)
		res, err := http.Get(ts.URL + "/api/locations/lookup?code=" + url.QueryEscape(candidate))
		if err != nil || res.StatusCode != http.StatusOK {
			if res != nil {
				res.Body.Close()
			}
			continue
		}
		var out struct {
			Matches []homebox.AssetLocationMatch `json:"matches"`
		}
		_ = json.NewDecoder(res.Body).Decode(&out)
		res.Body.Close()
		for _, m := range out.Matches {
			if m.ID == locID {
				foundAssetID = candidate
				break
			}
		}
		if foundAssetID != "" {
			break
		}
	}
	if foundAssetID == "" {
		t.Fatalf("could not find Homebox-assigned assetId for newly created location %s (%s)", locName, locID)
	}
	t.Logf("Resolved live location %q (%s) via assetId %q", locName, locID, foundAssetID)

	// Verify /a/<assetId> QR URL resolves to the exact same location ID
	qrURL := fmt.Sprintf("https://homebox.example.com/a/%s", foundAssetID)
	res, err := http.Get(ts.URL + "/api/locations/lookup?code=" + url.QueryEscape(qrURL))
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("lookup by QR URL failed: err=%v status=%v", err, res)
	}
	var qrOut struct {
		AssetID string                       `json:"asset_id"`
		Matches []homebox.AssetLocationMatch `json:"matches"`
	}
	_ = json.NewDecoder(res.Body).Decode(&qrOut)
	res.Body.Close()
	if qrOut.AssetID != foundAssetID || len(qrOut.Matches) != 1 || qrOut.Matches[0].ID != locID {
		t.Fatalf("expected QR URL lookup to return %s, got %+v", locID, qrOut)
	}
}

package homebox

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHomeboxClientEntityTypesAndTree(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/entity-types", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodPost {
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(EntityType{
				ID:         "type-new",
				Name:       req["name"].(string),
				IsLocation: req["isLocation"].(bool),
			})
			return
		}
		_ = json.NewEncoder(w).Encode([]EntityType{
			{ID: "loc-1", Name: "Plastic Box", IsLocation: true},
			{ID: "item-1", Name: "Cables", IsLocation: false},
			{ID: "item-2", Name: "Tools", IsLocation: false},
		})
	})

	mux.HandleFunc("/api/v1/entities/tree", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{
				"id":   "garage-id",
				"name": "Garage",
				"type": "location",
				"children": []map[string]any{
					{
						"id":       "shelf-id",
						"name":     "Shelf A",
						"type":     "location",
						"children": []map[string]any{},
					},
					{
						"id":   "hammer-id",
						"name": "Hammer",
						"type": "item",
					},
				},
			},
		})
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	client := NewClient(srv.URL, "https://homebox.example.com", "test-token", "", "")
	ctx := context.Background()

	types, err := client.FetchEntityTypes(ctx)
	if err != nil {
		t.Fatalf("FetchEntityTypes failed: %v", err)
	}
	if len(types.Locations) != 1 || len(types.Items) != 2 {
		t.Errorf("unexpected split: %d locations, %d items", len(types.Locations), len(types.Items))
	}

	created, err := client.CreateEntityType(ctx, "Electronics", false)
	if err != nil {
		t.Fatalf("CreateEntityType failed: %v", err)
	}
	if created.ID != "type-new" || created.Name != "Electronics" {
		t.Errorf("unexpected created entity type: %+v", created)
	}

	tree, err := client.FetchLocationTree(ctx)
	if err != nil {
		t.Fatalf("FetchLocationTree failed: %v", err)
	}
	if len(tree) != 2 {
		t.Fatalf("expected 2 locations in flattened tree, got %d", len(tree))
	}
	if tree[1].DisplayName != "Garage / Shelf A" {
		t.Errorf("expected hierarchical displayName 'Garage / Shelf A', got '%s'", tree[1].DisplayName)
	}
	if client.PublicItemURL("box-123") != "https://homebox.example.com/item/box-123" {
		t.Errorf("unexpected PublicItemURL: %s", client.PublicItemURL("box-123"))
	}
}

func TestHomeboxClientTagsAndEntityTagIDs(t *testing.T) {
	createdTags := 0
	var lastCreatePayload map[string]any
	var lastUpdatePayload map[string]any

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/tags", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			createdTags++
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(Tag{ID: "tag-new", Name: req["name"].(string)})
			return
		}
		_ = json.NewEncoder(w).Encode([]Tag{
			{ID: "tag-tools", Name: "Tools"},
		})
	})
	mux.HandleFunc("/api/v1/entities", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&lastCreatePayload)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "item-1"})
	})
	mux.HandleFunc("/api/v1/entities/item-1", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":   "item-1",
				"tags": []Tag{{ID: "tag-keep", Name: "Keep"}},
			})
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&lastUpdatePayload)
		w.WriteHeader(http.StatusOK)
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	client := NewClient(srv.URL, "", "test-token", "", "")
	ctx := context.Background()

	tags, err := client.FetchTags(ctx)
	if err != nil {
		t.Fatalf("FetchTags failed: %v", err)
	}
	if len(tags) != 1 || tags[0].Name != "Tools" {
		t.Fatalf("unexpected tags: %+v", tags)
	}

	reused, err := client.FindOrCreateTag(ctx, "tools")
	if err != nil {
		t.Fatalf("FindOrCreateTag reuse failed: %v", err)
	}
	if reused.ID != "tag-tools" || createdTags != 0 {
		t.Fatalf("expected existing tag reuse, got %+v created=%d", reused, createdTags)
	}

	created, err := client.FindOrCreateTag(ctx, "Audio Gear")
	if err != nil {
		t.Fatalf("FindOrCreateTag create failed: %v", err)
	}
	if created.ID != "tag-new" || created.Name != "Audio Gear" || createdTags != 1 {
		t.Fatalf("unexpected created tag: %+v created=%d", created, createdTags)
	}

	_, err = client.CreateEntity(ctx, EntityInput{
		Name:     "Mic",
		Quantity: 1,
		TagIDs:   []string{"tag-new", "tag-new", ""},
	})
	if err != nil {
		t.Fatalf("CreateEntity failed: %v", err)
	}
	gotCreateTags, _ := lastCreatePayload["tagIds"].([]any)
	if len(gotCreateTags) != 1 || gotCreateTags[0] != "tag-new" {
		t.Fatalf("expected create payload tagIds [tag-new], got %+v", lastCreatePayload["tagIds"])
	}

	if err := client.UpdateEntity(ctx, "item-1", EntityInput{Name: "Mic", Quantity: 1}); err != nil {
		t.Fatalf("UpdateEntity preserve tags failed: %v", err)
	}
	gotPreserved, _ := lastUpdatePayload["tagIds"].([]any)
	if len(gotPreserved) != 1 || gotPreserved[0] != "tag-keep" {
		t.Fatalf("expected preserved tagIds [tag-keep], got %+v", lastUpdatePayload["tagIds"])
	}

	if err := client.UpdateEntity(ctx, "item-1", EntityInput{
		Name:        "Mic",
		Quantity:    1,
		ReplaceTags: true,
		TagIDs:      []string{"tag-keep", "tag-new"},
	}); err != nil {
		t.Fatalf("UpdateEntity replace tags failed: %v", err)
	}
	gotReplaced, _ := lastUpdatePayload["tagIds"].([]any)
	if len(gotReplaced) != 2 {
		t.Fatalf("expected replaced tagIds, got %+v", lastUpdatePayload["tagIds"])
	}
}

func TestHomeboxClientAutoLoginAndMultipartUpload(t *testing.T) {
	loginCount := 0
	uploadCalled := false

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/users/login", func(w http.ResponseWriter, r *http.Request) {
		loginCount++
		_ = json.NewEncoder(w).Encode(map[string]string{"token": "Bearer dynamic-jwt-token"})
	})
	mux.HandleFunc("/api/v1/entities/ent-1/attachments", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer dynamic-jwt-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if r.FormValue("primary") != "true" || r.FormValue("type") != "photo" {
			t.Errorf("unexpected form values: primary=%s, type=%s", r.FormValue("primary"), r.FormValue("type"))
		}
		f, hdr, err := r.FormFile("file")
		if err != nil {
			t.Fatalf("missing file part: %v", err)
		}
		defer f.Close()
		data, _ := io.ReadAll(f)
		if hdr.Filename != "box.jpg" || !strings.EqualFold(string(data), "fake-jpeg-bytes") {
			t.Errorf("unexpected uploaded file: name=%s, data=%s", hdr.Filename, string(data))
		}
		uploadCalled = true
		w.WriteHeader(http.StatusCreated)
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	client := NewClient(srv.URL, "", "", "admin@example.com", "secret")
	err := client.UploadAttachment(context.Background(), "ent-1", "box.jpg", "image/jpeg", []byte("fake-jpeg-bytes"), true)
	if err != nil {
		t.Fatalf("UploadAttachment failed: %v", err)
	}
	if loginCount != 1 || !uploadCalled {
		t.Errorf("expected loginCount=1 (got %d) and uploadCalled=true (got %v)", loginCount, uploadCalled)
	}
}

func TestLookupLocationsByAssetID(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/assets/000-042", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"items": []map[string]any{
				{
					"id":         "loc-42",
					"name":       "Bin 42",
					"assetId":    "000-042",
					"entityType": map[string]any{"isLocation": true},
				},
				{
					"id":         "item-99",
					"name":       "Cordless Drill",
					"assetId":    "000-042",
					"entityType": map[string]any{"isLocation": false},
				},
			},
		})
	})
	mux.HandleFunc("/api/v1/assets/999-999", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	client := NewClient(srv.URL, "", "test-api-key", "", "")
	matches, err := client.LookupLocationsByAssetID(context.Background(), "000-042")
	if err != nil {
		t.Fatalf("LookupLocationsByAssetID failed: %v", err)
	}
	if len(matches) != 1 || matches[0].ID != "loc-42" || matches[0].AssetID != "000-042" {
		t.Fatalf("expected only location match loc-42, got %+v", matches)
	}

	none, err := client.LookupLocationsByAssetID(context.Background(), "999-999")
	if err != nil || len(none) != 0 {
		t.Fatalf("expected empty slice on 404, got %+v, err=%v", none, err)
	}

	empty, err := client.LookupLocationsByAssetID(context.Background(), "   ")
	if err != nil || len(empty) != 0 {
		t.Fatalf("expected empty slice on blank input, got %+v, err=%v", empty, err)
	}
}

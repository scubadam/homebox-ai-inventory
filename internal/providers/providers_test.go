package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/scubadam/homebox-ai-inventory/internal/config"
	"github.com/scubadam/homebox-ai-inventory/internal/homebox"
)

func TestBuildPromptModesAndMultiAngle(t *testing.T) {
	// Update mode with 2 angles
	req := AnalyzeRequest{
		Mode: "update",
		Images: []ImageInput{
			{Filename: "angle1.jpg", Bytes: []byte("img1")},
			{Filename: "angle2.jpg", Bytes: []byte("img2")},
		},
		ExistingTypeNames: []string{"Cables", "Tools"},
		ExistingTagNames:  []string{"Audio", "XLR"},
		ExistingItems: []homebox.ContainerItem{
			{ID: "id-1", Name: "HDMI Cable", Quantity: 2, EntityTypeName: "Cables", Tags: []homebox.Tag{{ID: "tag-av", Name: "AV"}}},
		},
	}
	prompt := BuildPrompt(req)
	if !strings.Contains(prompt, "TASK FOR UPDATE MODE") {
		t.Errorf("expected update mode instructions in prompt")
	}
	if !strings.Contains(prompt, "HDMI Cable") {
		t.Errorf("expected existing item HDMI Cable in prompt")
	}
	if !strings.Contains(prompt, "Current available tags in Homebox: [Audio, XLR]") {
		t.Errorf("expected existing Homebox tags in prompt")
	}
	if !strings.Contains(prompt, "Tags: [AV]") {
		t.Errorf("expected existing item tags in update-mode prompt")
	}
	if !strings.Contains(prompt, "recommended_new_tags") {
		t.Errorf("expected recommended_new_tags instructions in prompt")
	}
	if !strings.Contains(prompt, "SAME container/box/shelf from DIFFERENT ANGLES") {
		t.Errorf("expected multi-angle deduplication note in prompt")
	}
	if !strings.Contains(prompt, "EXTERIOR COVER DETECTION") {
		t.Errorf("expected exterior cover detection instructions for multi-photo update/new mode")
	}
	if strings.Contains(prompt, "box_2d") {
		t.Errorf("did not expect box_2d instructions when IsolateItemPhotos is false")
	}

	// IsolateItemPhotos enabled
	reqCrop := req
	reqCrop.IsolateItemPhotos = true
	promptCrop := BuildPrompt(reqCrop)
	if !strings.Contains(promptCrop, "box_2d") || !strings.Contains(promptCrop, "crop_photo_index") {
		t.Errorf("expected box_2d and crop_photo_index instructions when IsolateItemPhotos is true")
	}

	// Add mode
	reqAdd := AnalyzeRequest{
		Mode:   "add",
		Images: []ImageInput{{Filename: "a.jpg"}, {Filename: "b.jpg"}},
	}
	promptAdd := BuildPrompt(reqAdd)
	if !strings.Contains(promptAdd, "TASK FOR 'ADD ITEMS' MODE") {
		t.Errorf("expected add items instructions in prompt")
	}
}

func TestParseCleanJSONHandlesCodeFencesAndPreamble(t *testing.T) {
	rawWithFence := "Sure! Here is the JSON:\n```json\n{\n  \"container_name\": \"Tool Box\",\n  \"recommended_new_categories\": [\"Hand Tools\"],\n  \"recommended_new_tags\": [\"Workshop\"],\n  \"items\": [{\"name\": \"Wrench\", \"quantity\": 1, \"description\": \"10mm\", \"category\": \"Hand Tools\", \"fallback_existing_category\": \"Misc\", \"tags\": [\"Workshop\", \"Metric\"], \"existing_id\": 42}]\n}\n```"
	res, err := ParseCleanJSON(rawWithFence)
	if err != nil {
		t.Fatalf("ParseCleanJSON failed: %v", err)
	}
	if res.ContainerName != "Tool Box" || len(res.Items) != 1 || res.Items[0].Name != "Wrench" {
		t.Errorf("unexpected parsed result: %+v", res)
	}
	if res.Items[0].ExistingID == nil || *res.Items[0].ExistingID != "42" {
		t.Errorf("expected numeric existing_id 42 to parse as string '42', got %+v", res.Items[0].ExistingID)
	}
	if len(res.RecommendedNewTags) != 1 || res.RecommendedNewTags[0] != "Workshop" {
		t.Errorf("expected recommended_new_tags to parse, got %v", res.RecommendedNewTags)
	}
	if len(res.Items[0].Tags) != 2 || res.Items[0].Tags[0] != "Workshop" || res.Items[0].Tags[1] != "Metric" {
		t.Errorf("expected item tags to parse, got %v", res.Items[0].Tags)
	}
}

func TestGeminiProviderAnalyze(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "gemini-2.5-flash:generateContent") {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.Header.Get("x-goog-api-key") != "test-gemini-key" && r.URL.Query().Get("key") != "test-gemini-key" {
			t.Errorf("missing or wrong API key: header=%q, query=%q", r.Header.Get("x-goog-api-key"), r.URL.Query().Get("key"))
		}
		resp := map[string]any{
			"candidates": []map[string]any{
				{
					"content": map[string]any{
						"parts": []map[string]any{
							{
								"text": `{"container_name":"Cable Bin","recommended_new_categories":[],"items":[{"name":"USB-C Cable","quantity":3,"description":"Braided","category":"Cables","fallback_existing_category":"Cables","status":"new","photo_indices":[0]}]}`,
							},
						},
					},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	p := NewGeminiProvider(srv.URL, "gemini-2.5-flash", "test-gemini-key", 5*time.Second)
	res, err := p.Analyze(context.Background(), AnalyzeRequest{
		Mode:   "new",
		Images: []ImageInput{{Filename: "1.jpg", Bytes: []byte("img")}},
	})
	if err != nil {
		t.Fatalf("GeminiProvider.Analyze failed: %v", err)
	}
	if res.ContainerName != "Cable Bin" || len(res.Items) != 1 || res.Items[0].Quantity != 3 {
		t.Errorf("unexpected Gemini result: %+v", res)
	}
}

func TestOllamaAndOpenAIProvidersAnalyze(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/chat", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"message": map[string]any{
				"content": "```json\n{\"container_name\":\"Ollama Box\",\"items\":[{\"name\":\"Raspberry Pi\",\"quantity\":1,\"description\":\"Pi 5\",\"category\":\"SBC\",\"fallback_existing_category\":\"Electronics\"}]}\n```",
			},
		})
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{
				{
					"message": map[string]any{
						"content": `{"container_name":"OpenAI Box","items":[{"name":"Multimeter","quantity":1,"description":"Fluke","category":"Tools","fallback_existing_category":"Tools"}]}`,
					},
				},
			},
		})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	ollamaP := NewOllamaOpenAIProvider("ollama", srv.URL, "moondream", "", 5*time.Second)
	resOllama, err := ollamaP.Analyze(context.Background(), AnalyzeRequest{
		Mode:   "new",
		Images: []ImageInput{{Filename: "1.jpg", Bytes: []byte("img")}},
	})
	if err != nil {
		t.Fatalf("Ollama Analyze failed: %v", err)
	}
	if resOllama.ContainerName != "Ollama Box" || resOllama.Items[0].Name != "Raspberry Pi" {
		t.Errorf("unexpected Ollama result: %+v", resOllama)
	}

	openaiP := NewOllamaOpenAIProvider("openai", srv.URL, "gpt-4o-mini", "sk-test", 5*time.Second)
	resOAI, err := openaiP.Analyze(context.Background(), AnalyzeRequest{
		Mode:   "new",
		Images: []ImageInput{{Filename: "1.jpg", Bytes: []byte("img")}},
	})
	if err != nil {
		t.Fatalf("OpenAI Analyze failed: %v", err)
	}
	if resOAI.ContainerName != "OpenAI Box" || resOAI.Items[0].Name != "Multimeter" {
		t.Errorf("unexpected OpenAI result: %+v", resOAI)
	}
}

func TestAnthropicStubAndFactory(t *testing.T) {
	cfg := &config.Config{AIProvider: "anthropic", AIModel: "claude-3-5-sonnet"}
	p, err := NewFromConfig(cfg)
	if err != nil {
		t.Fatalf("NewFromConfig failed for anthropic: %v", err)
	}
	_, err = p.Analyze(context.Background(), AnalyzeRequest{})
	if err == nil || !strings.Contains(err.Error(), "stub") {
		t.Errorf("expected anthropic stub error message, got: %v", err)
	}
}

func TestGeminiProviderAnalyzeWithItemCrops(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("failed to decode request body: %v", err)
		}
		genCfg, _ := body["generationConfig"].(map[string]any)
		schema, _ := genCfg["responseSchema"].(map[string]any)
		props, _ := schema["properties"].(map[string]any)
		itemsSchema, _ := props["items"].(map[string]any)
		itemObj, _ := itemsSchema["items"].(map[string]any)
		itemProps, _ := itemObj["properties"].(map[string]any)
		if _, ok := itemProps["box_2d"]; !ok {
			t.Errorf("expected box_2d in Gemini item schema when IsolateItemPhotos is true")
		}
		if _, ok := itemProps["crop_photo_index"]; !ok {
			t.Errorf("expected crop_photo_index in Gemini item schema when IsolateItemPhotos is true")
		}
		if _, ok := itemProps["tags"]; !ok {
			t.Errorf("expected tags in Gemini item schema")
		}
		if _, ok := props["recommended_new_tags"]; !ok {
			t.Errorf("expected recommended_new_tags in Gemini responseSchema")
		}

		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []map[string]any{
				{
					"content": map[string]any{
						"parts": []map[string]any{
							{
								"text": `{"container_name":"Kitchen Drawer","recommended_new_categories":[],"items":[{"name":"Peeler","quantity":1,"description":"Green peeler","category":"Kitchenware","fallback_existing_category":"Misc","status":"new","photo_indices":[0],"crop_photo_index":0,"box_2d":[100,200,500,600]}]}`,
							},
						},
					},
				},
			},
		})
	}))
	defer srv.Close()

	p := NewGeminiProvider(srv.URL, "gemini-2.5-flash", "test-gemini-key", 5*time.Second)
	res, err := p.Analyze(context.Background(), AnalyzeRequest{
		Mode:              "new",
		IsolateItemPhotos: true,
		Images:            []ImageInput{{Filename: "drawer.jpg", Bytes: []byte("drawer")}},
	})
	if err != nil {
		t.Fatalf("GeminiProvider.Analyze failed: %v", err)
	}
	if len(res.Items) != 1 || len(res.Items[0].Box2D) != 4 || res.Items[0].CropPhotoIndex == nil || *res.Items[0].CropPhotoIndex != 0 {
		t.Errorf("unexpected crop metadata on parsed item: %+v", res.Items)
	}
}

func TestGeminiProviderAnalyzeWithExteriorCover(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatalf("failed to decode request body: %v", err)
		}
		genCfg, _ := body["generationConfig"].(map[string]any)
		schema, _ := genCfg["responseSchema"].(map[string]any)
		props, _ := schema["properties"].(map[string]any)
		if _, ok := props["cover_photo_index"]; !ok {
			t.Errorf("expected cover_photo_index in Gemini responseSchema")
		}
		if _, ok := props["exterior_photo_indices"]; !ok {
			t.Errorf("expected exterior_photo_indices in Gemini responseSchema")
		}
		itemsSchema, _ := props["items"].(map[string]any)
		itemObj, _ := itemsSchema["items"].(map[string]any)
		itemProps, _ := itemObj["properties"].(map[string]any)
		if _, ok := itemProps["box_2d"]; ok {
			t.Errorf("did not expect box_2d in Gemini item schema when IsolateItemPhotos is false")
		}

		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates": []map[string]any{
				{
					"content": map[string]any{
						"parts": []map[string]any{
							{
								"text": `{"container_name":"Kitchen Drawer","cover_photo_index":0,"exterior_photo_indices":[0],"recommended_new_categories":[],"items":[{"name":"Peeler","quantity":1,"description":"Green peeler","category":"Kitchenware","fallback_existing_category":"Misc","status":"new","photo_indices":[1]}]}`,
							},
						},
					},
				},
			},
		})
	}))
	defer srv.Close()

	p := NewGeminiProvider(srv.URL, "gemini-2.5-flash", "test-gemini-key", 5*time.Second)
	res, err := p.Analyze(context.Background(), AnalyzeRequest{
		Mode:              "new",
		IsolateItemPhotos: false,
		Images: []ImageInput{
			{Filename: "exterior.jpg", Bytes: []byte("ext")},
			{Filename: "interior.jpg", Bytes: []byte("int")},
		},
	})
	if err != nil {
		t.Fatalf("GeminiProvider.Analyze failed: %v", err)
	}
	if res.CoverPhotoIndex == nil || *res.CoverPhotoIndex != 0 {
		t.Errorf("expected CoverPhotoIndex=0, got %+v", res.CoverPhotoIndex)
	}
	if len(res.ExteriorPhotoIndices) != 1 || res.ExteriorPhotoIndices[0] != 0 {
		t.Errorf("expected ExteriorPhotoIndices=[0], got %v", res.ExteriorPhotoIndices)
	}
	if len(res.Items) != 1 || len(res.Items[0].Box2D) != 0 {
		t.Errorf("expected no box_2d on parsed item, got %+v", res.Items)
	}
}

func TestBuildPromptLanguageInstructions(t *testing.T) {
	base := AnalyzeRequest{
		Mode:              "new",
		Images:            []ImageInput{{Filename: "a.jpg"}},
		ExistingTypeNames: []string{"Tools"},
	}

	// No language configured: prompt is unchanged (no language section).
	if p := BuildPrompt(base); strings.Contains(p, "OUTPUT LANGUAGE") {
		t.Errorf("did not expect a language section when Language is empty")
	}

	for _, mode := range []string{"new", "update", "add"} {
		req := base
		req.Mode = mode
		req.Language = "German (Deutsch)"
		p := BuildPrompt(req)
		if !strings.Contains(p, "OUTPUT LANGUAGE: German (Deutsch)") {
			t.Errorf("mode %s: expected language header in prompt", mode)
		}
		for _, want := range []string{
			"container_name", "recommended_new_categories", "recommended_new_tags",
			"Keep all JSON keys", "existing_id", "fallback_existing_category", "verbatim",
		} {
			if !strings.Contains(p, want) {
				t.Errorf("mode %s: expected %q in language instructions", mode, want)
			}
		}
	}

	// Whitespace-only language is treated as unset.
	req := base
	req.Language = "   "
	if p := BuildPrompt(req); strings.Contains(p, "OUTPUT LANGUAGE") {
		t.Errorf("whitespace-only language should not add instructions")
	}
}

func TestProvidersSendLanguageInstruction(t *testing.T) {
	var geminiBody, ollamaBody, openaiBody string
	capture := func(dst *string, resp string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			b := new(strings.Builder)
			buf := make([]byte, 4096)
			for {
				n, err := r.Body.Read(buf)
				b.Write(buf[:n])
				if err != nil {
					break
				}
			}
			*dst = b.String()
			_, _ = w.Write([]byte(resp))
		}
	}
	items := `{\"container_name\":\"Werkzeugkiste\",\"items\":[]}`
	gSrv := httptest.NewServer(capture(&geminiBody, `{"candidates":[{"content":{"parts":[{"text":"`+items+`"}]}}]}`))
	defer gSrv.Close()
	oSrv := httptest.NewServer(capture(&ollamaBody, `{"message":{"content":"`+items+`"}}`))
	defer oSrv.Close()
	aSrv := httptest.NewServer(capture(&openaiBody, `{"choices":[{"message":{"content":"`+items+`"}}]}`))
	defer aSrv.Close()

	req := AnalyzeRequest{
		Mode:     "new",
		Language: "Spanish (Español)",
		Images:   []ImageInput{{Filename: "a.jpg", Bytes: []byte("x"), ContentType: "image/jpeg"}},
	}
	ctx := context.Background()

	res, err := NewGeminiProvider(gSrv.URL, "m", "key", time.Second).Analyze(ctx, req)
	if err != nil || res.ContainerName != "Werkzeugkiste" {
		t.Fatalf("gemini analyze: res=%+v err=%v", res, err)
	}
	if _, err := NewOllamaOpenAIProvider("ollama", oSrv.URL, "m", "", time.Second).Analyze(ctx, req); err != nil {
		t.Fatalf("ollama analyze: %v", err)
	}
	if _, err := NewOllamaOpenAIProvider("openai", aSrv.URL, "m", "k", time.Second).Analyze(ctx, req); err != nil {
		t.Fatalf("openai analyze: %v", err)
	}
	for name, body := range map[string]string{"gemini": geminiBody, "ollama": ollamaBody, "openai": openaiBody} {
		if !strings.Contains(body, "OUTPUT LANGUAGE: Spanish") {
			t.Errorf("%s request did not carry the language instruction", name)
		}
	}
}

func TestOllamaProviderThinkOption(t *testing.T) {
	var captured map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = nil
		if err := json.NewDecoder(r.Body).Decode(&captured); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"message": map[string]any{
				"content": `{"container_name":"Test Box","items":[]}`,
			},
		})
	}))
	defer srv.Close()

	req := AnalyzeRequest{
		Mode:   "new",
		Images: []ImageInput{{Filename: "a.jpg", Bytes: []byte("img"), ContentType: "image/jpeg"}},
	}

	// Default (nil): "think" key must be omitted so non-thinking Ollama models don't 400
	pDefault := NewOllamaOpenAIProvider("ollama", srv.URL, "llava-phi3", "", 5*time.Second)
	if _, err := pDefault.Analyze(context.Background(), req); err != nil {
		t.Fatalf("default Analyze failed: %v", err)
	}
	if _, exists := captured["think"]; exists {
		t.Errorf("expected 'think' key to be omitted by default, got %v", captured["think"])
	}

	// Explicit false: "think": false is sent
	thinkFalse := false
	pFalse := NewOllamaOpenAIProvider("ollama", srv.URL, "qwen3.5", "", 5*time.Second).WithThink(&thinkFalse)
	if _, err := pFalse.Analyze(context.Background(), req); err != nil {
		t.Fatalf("think=false Analyze failed: %v", err)
	}
	if v, exists := captured["think"]; !exists || v != false {
		t.Errorf("expected think=false in payload, got exists=%v val=%v", exists, v)
	}

	// Explicit true via factory config: "think": true is sent
	thinkTrue := true
	pFactory, err := NewFromConfig(&config.Config{
		AIProvider:    "ollama",
		AIBaseURL:     srv.URL,
		AIModel:       "qwen3.5",
		AITimeout:     5 * time.Second,
		AIOllamaThink: &thinkTrue,
	})
	if err != nil {
		t.Fatalf("NewFromConfig failed: %v", err)
	}
	if _, err := pFactory.Analyze(context.Background(), req); err != nil {
		t.Fatalf("think=true Analyze failed: %v", err)
	}
	if v, exists := captured["think"]; !exists || v != true {
		t.Errorf("expected think=true in payload, got exists=%v val=%v", exists, v)
	}
}

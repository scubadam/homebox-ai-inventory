package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/scubadam/homebox-ai-inventory/internal/config"
	"github.com/scubadam/homebox-ai-inventory/internal/homebox"
	"github.com/scubadam/homebox-ai-inventory/internal/imaging"
	"github.com/scubadam/homebox-ai-inventory/internal/languages"
	"github.com/scubadam/homebox-ai-inventory/internal/providers"
	"github.com/scubadam/homebox-ai-inventory/web"
)

// ImageSession holds optimized photos and extracted item crops in memory between /api/analyze and /api/commit.
type ImageSession struct {
	CreatedAt time.Time
	Images    []providers.ImageInput
	Crops     map[string][]byte
}

// Server implements all HTTP endpoints for homebox-ai-inventory.
type Server struct {
	cfg      *config.Config
	hb       *homebox.Client
	provider providers.VisionProvider

	mu       sync.RWMutex
	sessions map[string]ImageSession
}

// New creates a new Server instance wired with the Homebox client and VisionProvider.
func New(cfg *config.Config, hb *homebox.Client, provider providers.VisionProvider) *Server {
	return &Server{
		cfg:      cfg,
		hb:       hb,
		provider: provider,
		sessions: make(map[string]ImageSession),
	}
}

// Handler returns the root http.Handler with CORS middleware and all routes registered.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Static PWA routes
	mux.HandleFunc("GET /", s.handleIndex)
	mux.HandleFunc("GET /manifest.json", s.handleManifest)
	mux.HandleFunc("GET /sw.js", s.handleServiceWorker)
	mux.HandleFunc("GET /helpers.js", s.handleHelpersJS)
	mux.HandleFunc("GET /i18n.js", s.handleI18nJS)
	mux.HandleFunc("GET /i18n/{locale}", s.handleI18nLocale)
	mux.HandleFunc("GET /html5-qrcode.min.js", s.handleQRCodeLib)
	mux.HandleFunc("GET /icons/{name}", s.handleIcon)
	mux.HandleFunc("GET /favicon.ico", s.handleFavicon)
	mux.HandleFunc("GET /apple-touch-icon.png", s.handleAppleTouchIcon)

	// Health & status routes
	mux.HandleFunc("GET /api/health", s.handleHealth)

	// Core Inventory API routes
	mux.HandleFunc("GET /api/bootstrap", s.handleBootstrap)
	mux.HandleFunc("GET /api/locations/lookup", s.handleLocationLookup)
	mux.HandleFunc("POST /api/entity-types", s.handleCreateEntityType)
	mux.HandleFunc("GET /api/tags", s.handleListTags)
	mux.HandleFunc("POST /api/tags", s.handleCreateTag)
	mux.HandleFunc("GET /api/attachment-proxy/{entity_id}/{attachment_id}", s.handleAttachmentProxy)
	mux.HandleFunc("GET /api/session-crop/{session_id}/{crop_id}", s.handleSessionCrop)
	mux.HandleFunc("GET /api/container-items/{container_id}", s.handleContainerItems)
	mux.HandleFunc("POST /api/analyze", s.handleAnalyze)
	mux.HandleFunc("POST /api/commit", s.handleCommit)

	return corsMiddleware(s.basicAuthMiddleware(mux))
}

func (s *Server) basicAuthMiddleware(next http.Handler) http.Handler {
	if !s.cfg.AuthEnabled {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Health check is always unauthenticated so probes and monitoring succeed
		if r.URL.Path == "/api/health" {
			next.ServeHTTP(w, r)
			return
		}

		user, pass, ok := r.BasicAuth()
		if !ok || subtle.ConstantTimeCompare([]byte(user), []byte(s.cfg.AuthUsername)) != 1 ||
			subtle.ConstantTimeCompare([]byte(pass), []byte(s.cfg.AuthPassword)) != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="Homebox AI Inventory"`)
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		} else {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func writeError(w http.ResponseWriter, status int, detail string) {
	writeJSON(w, status, map[string]string{"detail": detail})
}

func generateSessionID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%s-%s-%s-%s-%s",
		hex.EncodeToString(b[0:4]),
		hex.EncodeToString(b[4:6]),
		hex.EncodeToString(b[6:8]),
		hex.EncodeToString(b[8:10]),
		hex.EncodeToString(b[10:16]),
	)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	data, err := fs.ReadFile(web.StaticFS, "static/index.html")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "index.html not found")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleManifest(w http.ResponseWriter, _ *http.Request) {
	data, err := fs.ReadFile(web.StaticFS, "static/manifest.json")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "manifest.json not found")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleServiceWorker(w http.ResponseWriter, _ *http.Request) {
	data, err := fs.ReadFile(web.StaticFS, "static/sw.js")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "sw.js not found")
		return
	}
	w.Header().Set("Content-Type", "application/javascript")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleHelpersJS(w http.ResponseWriter, _ *http.Request) {
	data, err := fs.ReadFile(web.StaticFS, "static/helpers.js")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "helpers.js not found")
		return
	}
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleI18nJS(w http.ResponseWriter, _ *http.Request) {
	data, err := fs.ReadFile(web.StaticFS, "static/i18n.js")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "i18n.js not found")
		return
	}
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleI18nLocale(w http.ResponseWriter, r *http.Request) {
	locale := r.PathValue("locale")
	data, err := web.LoadLocaleJSON(locale)
	if err != nil {
		writeError(w, http.StatusNotFound, "Locale not found")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleQRCodeLib(w http.ResponseWriter, _ *http.Request) {
	data, err := fs.ReadFile(web.StaticFS, "static/html5-qrcode.min.js")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "html5-qrcode.min.js not found")
		return
	}
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

var allowedIcons = map[string]string{
	"favicon-32.png":        "static/icons/favicon-32.png",
	"apple-touch-icon.png":  "static/icons/apple-touch-icon.png",
	"icon-192.png":          "static/icons/icon-192.png",
	"icon-512.png":          "static/icons/icon-512.png",
	"icon-maskable-512.png": "static/icons/icon-maskable-512.png",
}

func (s *Server) serveEmbeddedPNG(w http.ResponseWriter, assetPath string) {
	data, err := fs.ReadFile(web.StaticFS, assetPath)
	if err != nil {
		writeError(w, http.StatusNotFound, "Icon not found")
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleIcon(w http.ResponseWriter, r *http.Request) {
	assetPath, ok := allowedIcons[r.PathValue("name")]
	if !ok {
		writeError(w, http.StatusNotFound, "Icon not found")
		return
	}
	s.serveEmbeddedPNG(w, assetPath)
}

func (s *Server) handleFavicon(w http.ResponseWriter, _ *http.Request) {
	s.serveEmbeddedPNG(w, "static/icons/favicon-32.png")
}

func (s *Server) handleAppleTouchIcon(w http.ResponseWriter, _ *http.Request) {
	s.serveEmbeddedPNG(w, "static/icons/apple-touch-icon.png")
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	provName := ""
	if s.provider != nil {
		provName = s.provider.Name()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":      "ok",
		"ai_provider": provName,
		"ai_model":    s.cfg.AIModel,
		"homebox_url": s.cfg.HomeboxPublicURL,
	})
}

func (s *Server) handleBootstrap(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	typesData, err := s.hb.FetchEntityTypes(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	locations, err := s.hb.FetchLocationTree(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	tags, err := s.hb.FetchTags(ctx)
	if err != nil {
		log.Printf("warning: could not load Homebox tags: %v", err)
		tags = []homebox.Tag{}
	}
	provName := ""
	if s.provider != nil {
		provName = s.provider.Name()
	}
	aiTimeoutSec := int(s.cfg.AITimeout / time.Second)
	if aiTimeoutSec <= 0 {
		aiTimeoutSec = 60
	}
	uiLocales, _ := web.ListLocales()
	writeJSON(w, http.StatusOK, map[string]any{
		"locations":             locations,
		"location_types":        typesData.Locations,
		"item_types":            typesData.Items,
		"tags":                  tags,
		"ai_provider":           provName,
		"ai_model":              s.cfg.AIModel,
		"ai_timeout_seconds":    aiTimeoutSec,
		"languages":             languages.List(),
		"default_language":      s.cfg.AILanguage,
		"default_language_code": languages.CodeOf(s.cfg.AILanguage),
		"ui_locales":            uiLocales,
	})
}

func (s *Server) handleLocationLookup(w http.ResponseWriter, r *http.Request) {
	rawCode := strings.TrimSpace(r.URL.Query().Get("code"))
	if rawCode == "" {
		writeError(w, http.StatusBadRequest, "Missing code query parameter")
		return
	}
	assetID := extractAssetIDFromCode(rawCode)
	if assetID == "" {
		writeJSON(w, http.StatusOK, map[string]any{"matches": []homebox.AssetLocationMatch{}})
		return
	}
	matches, err := s.hb.LookupLocationsByAssetID(r.Context(), assetID)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"asset_id": assetID,
		"matches":  matches,
	})
}

// extractAssetIDFromCode extracts a Homebox asset ID from either a Homebox short URL
// (e.g. https://homebox.example.com/a/000-042) or a raw barcode value (e.g. 000-042).
func extractAssetIDFromCode(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(raw), "http://") || strings.HasPrefix(strings.ToLower(raw), "https://") {
		u, err := url.Parse(raw)
		if err != nil {
			return ""
		}
		segs := strings.Split(strings.Trim(u.Path, "/"), "/")
		for i := 0; i+1 < len(segs); i++ {
			if strings.EqualFold(segs[i], "a") && strings.TrimSpace(segs[i+1]) != "" {
				return strings.TrimSpace(segs[i+1])
			}
		}
		return ""
	}
	if strings.HasPrefix(raw, "/a/") {
		rest := strings.TrimPrefix(raw, "/a/")
		if idx := strings.IndexAny(rest, "/?#"); idx >= 0 {
			rest = rest[:idx]
		}
		return strings.TrimSpace(rest)
	}
	return raw
}

func (s *Server) handleCreateEntityType(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name       string `json:"name"`
		IsLocation bool   `json:"isLocation"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "Valid entity type name is required")
		return
	}
	created, err := s.hb.CreateEntityType(r.Context(), req.Name, req.IsLocation)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, created)
}

func (s *Server) handleListTags(w http.ResponseWriter, r *http.Request) {
	tags, err := s.hb.FetchTags(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, tags)
}

func (s *Server) handleCreateTag(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "Valid tag name is required")
		return
	}
	created, err := s.hb.FindOrCreateTag(r.Context(), req.Name)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, created)
}

func (s *Server) handleAttachmentProxy(w http.ResponseWriter, r *http.Request) {
	entityID := r.PathValue("entity_id")
	attachmentID := r.PathValue("attachment_id")
	if entityID == "" || attachmentID == "" {
		writeError(w, http.StatusBadRequest, "Missing entity_id or attachment_id")
		return
	}
	data, contentType, err := s.hb.FetchAttachment(r.Context(), entityID, attachmentID)
	if err != nil {
		writeError(w, http.StatusNotFound, "Attachment not found")
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleSessionCrop(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("session_id")
	cropID := r.PathValue("crop_id")
	if sessionID == "" || cropID == "" {
		writeError(w, http.StatusBadRequest, "Missing session_id or crop_id")
		return
	}
	sess, ok := s.getSession(sessionID)
	if !ok {
		writeError(w, http.StatusNotFound, "Session not found")
		return
	}
	cropBytes, ok := sess.Crops[cropID]
	if !ok || len(cropBytes) == 0 {
		writeError(w, http.StatusNotFound, "Crop not found")
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=300")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(cropBytes)
}

func (s *Server) handleContainerItems(w http.ResponseWriter, r *http.Request) {
	containerID := r.PathValue("container_id")
	if containerID == "" {
		writeError(w, http.StatusBadRequest, "Missing container_id")
		return
	}
	details, err := s.hb.GetContainerDetails(r.Context(), containerID)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, details)
}

// ProcessedItem is the normalized item structure returned by /api/analyze to the PWA UI.
type ProcessedItem struct {
	Name          string        `json:"name"`
	Quantity      int           `json:"quantity"`
	Description   string        `json:"description"`
	CategoryName  string        `json:"categoryName"`
	EntityTypeID  string        `json:"entityTypeId"`
	Status        string        `json:"status"`
	ExistingID    *string       `json:"existingId"`
	PhotoIndices  []int         `json:"photo_indices,omitempty"`
	CropID        string        `json:"crop_id,omitempty"`
	CropURL       string        `json:"crop_url,omitempty"`
	Tags          []homebox.Tag `json:"tags,omitempty"`
	SuggestedTags []string      `json:"suggestedTags,omitempty"`
}

func (s *Server) handleAnalyze(w http.ResponseWriter, r *http.Request) {
	// Limit request body to 64MB to prevent denial-of-service / memory exhaustion
	r.Body = http.MaxBytesReader(w, r.Body, 64<<20)
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid multipart form data: "+err.Error())
		return
	}

	mode := strings.TrimSpace(r.FormValue("mode"))
	if mode == "" {
		mode = "new"
	}
	containerID := strings.TrimSpace(r.FormValue("container_id"))
	isolateItems := r.FormValue("isolate_items") == "true" || r.FormValue("isolate_items") == "1"

	// Output language: per-request override, falling back to the server default (AI_LANGUAGE).
	language := s.cfg.AILanguage
	if reqLang := strings.TrimSpace(r.FormValue("language")); reqLang != "" {
		resolved, err := languages.Resolve(reqLang)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		language = resolved
	}

	files := r.MultipartForm.File["files"]
	if len(files) == 0 {
		writeError(w, http.StatusBadRequest, "No files provided")
		return
	}
	if len(files) > 20 {
		writeError(w, http.StatusBadRequest, "Too many files uploaded (maximum 20 photos per analysis)")
		return
	}

	optImages := make([]providers.ImageInput, 0, len(files))
	for _, fh := range files {
		f, err := fh.Open()
		if err != nil {
			continue
		}
		rawBytes, err := io.ReadAll(f)
		_ = f.Close()
		if err != nil || len(rawBytes) == 0 {
			continue
		}

		cType := fh.Header.Get("Content-Type")
		if cType == "" {
			cType = "image/jpeg"
		}

		optBytes, err := imaging.OptimizeImage(rawBytes, s.cfg.MaxImageDimension, s.cfg.JPEGQuality)
		if err != nil {
			log.Printf("image optimization fallback for %s: %v", fh.Filename, err)
		} else {
			cType = "image/jpeg"
		}

		fname := fh.Filename
		if fname == "" {
			fname = "photo.jpg"
		}
		optImages = append(optImages, providers.ImageInput{
			Filename:    fname,
			Bytes:       optBytes,
			ContentType: cType,
		})
	}

	if len(optImages) == 0 {
		writeError(w, http.StatusBadRequest, "No valid images uploaded")
		return
	}

	sessionID := generateSessionID()

	ctx := r.Context()
	typesData, err := s.hb.FetchEntityTypes(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	existingTypeNames := make([]string, 0, len(typesData.Items))
	typeNameToID := make(map[string]string, len(typesData.Items))
	fallbackTypeID := ""
	if len(typesData.Items) > 0 {
		fallbackTypeID = typesData.Items[0].ID
	}
	for _, t := range typesData.Items {
		existingTypeNames = append(existingTypeNames, t.Name)
		typeNameToID[strings.ToLower(strings.TrimSpace(t.Name))] = t.ID
	}

	existingTags, err := s.hb.FetchTags(ctx)
	if err != nil {
		log.Printf("warning: could not load Homebox tags: %v", err)
		existingTags = []homebox.Tag{}
	}
	existingTagNames := make([]string, 0, len(existingTags))
	tagByName := make(map[string]homebox.Tag, len(existingTags))
	for _, tag := range existingTags {
		existingTagNames = append(existingTagNames, tag.Name)
		tagByName[normalizeLabel(tag.Name)] = tag
	}

	var existingItemsList []homebox.ContainerItem
	if mode == "update" && containerID != "" {
		if details, err := s.hb.GetContainerDetails(ctx, containerID); err == nil {
			existingItemsList = details.Items
		} else {
			log.Printf("warning: could not load existing items for container %s: %v", containerID, err)
		}
	}

	parsed, err := s.provider.Analyze(ctx, providers.AnalyzeRequest{
		Mode:              mode,
		Images:            optImages,
		ExistingTypeNames: existingTypeNames,
		ExistingTagNames:  existingTagNames,
		ExistingItems:     existingItemsList,
		IsolateItemPhotos: isolateItems,
		Language:          language,
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	// Filter recommended new categories that do not exist yet
	recCats := []string{}
	seenRec := make(map[string]bool)
	for _, c := range parsed.RecommendedNewCategories {
		cClean := strings.TrimSpace(c)
		cLower := strings.ToLower(cClean)
		if cClean != "" && typeNameToID[cLower] == "" && !seenRec[cLower] {
			recCats = append(recCats, cClean)
			seenRec[cLower] = true
		}
	}

	existingByID := make(map[string]homebox.ContainerItem, len(existingItemsList))
	for _, ex := range existingItemsList {
		existingByID[ex.ID] = ex
	}

	processedItems := make([]ProcessedItem, 0, len(parsed.Items))
	matchedExistingIDs := make(map[string]bool)
	crops := make(map[string][]byte)

	for _, item := range parsed.Items {
		catName := strings.TrimSpace(item.Category)
		fallbackName := strings.ToLower(strings.TrimSpace(item.FallbackExistingCategory))

		entityTypeID := typeNameToID[strings.ToLower(catName)]
		if entityTypeID == "" {
			if fbID, ok := typeNameToID[fallbackName]; ok {
				entityTypeID = fbID
			} else {
				entityTypeID = fallbackTypeID
			}
		}

		var exID *string
		if mode != "add" && item.ExistingID != nil && strings.TrimSpace(*item.ExistingID) != "" {
			val := strings.TrimSpace(*item.ExistingID)
			exID = &val
			matchedExistingIDs[val] = true
		}

		validPIndices := []int{}
		for _, idx := range item.PhotoIndices {
			if idx >= 0 && idx < len(optImages) {
				validPIndices = append(validPIndices, idx)
			}
		}
		if len(validPIndices) == 0 && len(optImages) > 0 {
			validPIndices = []int{0}
		}

		name := strings.TrimSpace(item.Name)
		if name == "" {
			name = "Untitled Item"
		}
		qty := item.Quantity
		if qty < 1 {
			qty = 1
		}
		status := item.Status
		if mode == "add" || (status != "matched" && status != "new") {
			status = "new"
		}

		cropID := ""
		cropURL := ""
		if isolateItems && len(item.Box2D) == 4 && len(crops) < 100 && len(optImages) > 0 {
			cropSrcIdx := validPIndices[0]
			if item.CropPhotoIndex != nil && *item.CropPhotoIndex >= 0 && *item.CropPhotoIndex < len(optImages) {
				cropSrcIdx = *item.CropPhotoIndex
			}
			box := [4]int{item.Box2D[0], item.Box2D[1], item.Box2D[2], item.Box2D[3]}
			if croppedBytes, cropErr := imaging.CropNormalizedBox(optImages[cropSrcIdx].Bytes, box, 0.06, 800, 85); cropErr == nil {
				cropID = fmt.Sprintf("c%d", len(crops))
				crops[cropID] = croppedBytes
				cropURL = fmt.Sprintf("/api/session-crop/%s/%s", sessionID, cropID)
			} else {
				log.Printf("skipping crop for item '%s': %v", name, cropErr)
			}
		}

		var itemTags []homebox.Tag
		if exID != nil {
			if ex, ok := existingByID[*exID]; ok {
				itemTags = append([]homebox.Tag{}, ex.Tags...)
			}
		}
		itemTags, suggestedTags := applySuggestedTags(itemTags, item.Tags, tagByName)

		processedItems = append(processedItems, ProcessedItem{
			Name:          name,
			Quantity:      qty,
			Description:   item.Description,
			CategoryName:  catName,
			EntityTypeID:  entityTypeID,
			Status:        status,
			ExistingID:    exID,
			PhotoIndices:  validPIndices,
			CropID:        cropID,
			CropURL:       cropURL,
			Tags:          itemTags,
			SuggestedTags: suggestedTags,
		})
	}

	s.saveSession(sessionID, optImages, crops)

	exteriorIndices := []int{}
	seenExt := make(map[int]bool)
	if mode != "add" && len(optImages) > 1 {
		for _, idx := range parsed.ExteriorPhotoIndices {
			if idx >= 0 && idx < len(optImages) && !seenExt[idx] {
				exteriorIndices = append(exteriorIndices, idx)
				seenExt[idx] = true
			}
		}
	}

	var coverPhotoIndex *int
	if mode != "add" && len(optImages) > 1 {
		if parsed.CoverPhotoIndex != nil && *parsed.CoverPhotoIndex >= 0 && *parsed.CoverPhotoIndex < len(optImages) {
			idx := *parsed.CoverPhotoIndex
			coverPhotoIndex = &idx
		} else if len(exteriorIndices) > 0 {
			idx := exteriorIndices[0]
			coverPhotoIndex = &idx
		}
	}

	missingItems := []ProcessedItem{}
	if mode == "update" && len(existingItemsList) > 0 {
		for _, ex := range existingItemsList {
			if !matchedExistingIDs[ex.ID] {
				idCopy := ex.ID
				missingItems = append(missingItems, ProcessedItem{
					Name:         ex.Name,
					Quantity:     ex.Quantity,
					Description:  ex.Description,
					CategoryName: ex.EntityTypeName,
					EntityTypeID: ex.EntityTypeID,
					Status:       "missing",
					ExistingID:   &idCopy,
					Tags:         ex.Tags,
				})
			}
		}
	}

	containerName := strings.TrimSpace(parsed.ContainerName)
	if containerName == "" {
		containerName = "New Container"
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"session_id":             sessionID,
		"container_name":         containerName,
		"cover_photo_index":      coverPhotoIndex,
		"exterior_photo_indices": exteriorIndices,
		"recommended_categories": recCats,
		"recommended_tags":       collectRecommendedTags(parsed, tagByName),
		"items":                  processedItems,
		"missing_items":          missingItems,
		"photo_count":            len(optImages),
	})
}

// CommitItem represents a single reviewed item submitted to /api/commit.
type CommitItem struct {
	Name         string   `json:"name"`
	Quantity     int      `json:"quantity"`
	Description  string   `json:"description"`
	EntityTypeID string   `json:"entityTypeId"`
	Status       string   `json:"status"`
	ExistingID   *string  `json:"existingId"`
	Action       string   `json:"action"` // "save", "delete", "ignore"
	PhotoIndices []int    `json:"photo_indices"`
	CropID       string   `json:"crop_id"`
	AttachCrop   bool     `json:"attach_crop"`
	TagIDs       []string `json:"tagIds"`
}

// CommitPayload represents the JSON body sent by the PWA to /api/commit.
type CommitPayload struct {
	SessionID            string       `json:"session_id"`
	Mode                 string       `json:"mode"` // "new", "create", "update", "add"
	ContainerID          *string      `json:"container_id"`
	ParentID             *string      `json:"parent_id"`
	ContainerName        string       `json:"container_name"`
	ContainerTypeID      *string      `json:"container_type_id"`
	Items                []CommitItem `json:"items"`
	PrimaryPhotoRef      *string      `json:"primary_photo_ref"`
	DeletedAttachmentIDs []string     `json:"deleted_attachment_ids"`
}

func (s *Server) handleCommit(w http.ResponseWriter, r *http.Request) {
	var payload CommitPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid JSON payload: "+err.Error())
		return
	}
	if payload.Mode == "" {
		payload.Mode = "new"
	}

	session, ok := s.getSession(payload.SessionID)
	if !ok || len(session.Images) == 0 {
		writeError(w, http.StatusBadRequest, "Image session expired or no photos found")
		return
	}

	ctx := r.Context()
	containerID := ""
	if payload.ContainerID != nil {
		containerID = strings.TrimSpace(*payload.ContainerID)
	}
	containerTypeID := ""
	if payload.ContainerTypeID != nil {
		containerTypeID = strings.TrimSpace(*payload.ContainerTypeID)
	}

	// Mode 0: "add" mode - attach photos directly to newly created items inside an existing container
	if payload.Mode == "add" {
		if containerID == "" {
			writeError(w, http.StatusBadRequest, "Target container ID is required in Add Items mode")
			return
		}
		createdCount := 0
		uploadedPhotosCount := 0

		for _, item := range payload.Items {
			if item.Action == "ignore" {
				continue
			}
			qty := item.Quantity
			if qty < 1 {
				qty = 1
			}
			parentID := containerID
			itemID, err := s.hb.CreateEntity(ctx, homebox.EntityInput{
				Name:         strings.TrimSpace(item.Name),
				ParentID:     &parentID,
				EntityTypeID: item.EntityTypeID,
				Description:  item.Description,
				Quantity:     qty,
				TagIDs:       item.TagIDs,
			})
			if err != nil {
				log.Printf("error creating item '%s': %v", item.Name, err)
				continue
			}
			createdCount++

			cropUploaded := false
			if s.uploadItemCrop(ctx, itemID, session, item) {
				uploadedPhotosCount++
				cropUploaded = true
			}

			targetIndices := item.PhotoIndices
			if len(targetIndices) == 0 && len(session.Images) == 1 && !cropUploaded {
				targetIndices = []int{0}
			}
			for order, pIdx := range targetIndices {
				if pIdx >= 0 && pIdx < len(session.Images) {
					img := session.Images[pIdx]
					isPrimary := (!cropUploaded && order == 0)
					if err := s.hb.UploadAttachment(ctx, itemID, img.Filename, img.ContentType, img.Bytes, isPrimary); err == nil {
						uploadedPhotosCount++
					} else {
						log.Printf("warning: failed to upload photo #%d to item %s: %v", pIdx+1, itemID, err)
					}
				}
			}
		}

		s.deleteSession(payload.SessionID)
		writeJSON(w, http.StatusOK, map[string]any{
			"success":               true,
			"container_id":          containerID,
			"container_name":        payload.ContainerName,
			"created_count":         createdCount,
			"updated_count":         0,
			"deleted_count":         0,
			"uploaded_photos_count": uploadedPhotosCount,
			"deleted_photos_count":  0,
			"view_url":              s.hb.PublicItemURL(containerID),
		})
		return
	}

	// Mode 1: "new" or "create" vs "update"
	if payload.Mode == "new" || payload.Mode == "create" {
		var parentID *string
		if payload.ParentID != nil && strings.TrimSpace(*payload.ParentID) != "" {
			val := strings.TrimSpace(*payload.ParentID)
			parentID = &val
		}
		createdID, err := s.hb.CreateEntity(ctx, homebox.EntityInput{
			Name:         strings.TrimSpace(payload.ContainerName),
			ParentID:     parentID,
			EntityTypeID: containerTypeID,
			Description:  fmt.Sprintf("Created via Homebox AI Inventory Assistant with %d items.", len(payload.Items)),
			Quantity:     1,
		})
		if err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		containerID = createdID
	} else if payload.ContainerName != "" && containerID != "" {
		if err := s.hb.UpdateEntity(ctx, containerID, homebox.EntityInput{
			Name:         strings.TrimSpace(payload.ContainerName),
			EntityTypeID: containerTypeID,
		}); err != nil {
			log.Printf("warning: failed to update container name for %s: %v", containerID, err)
		}
	}

	// Step 2: Delete requested existing attachments in update mode
	deletedPhotosCount := 0
	if containerID != "" && len(payload.DeletedAttachmentIDs) > 0 {
		for _, attID := range payload.DeletedAttachmentIDs {
			if err := s.hb.DeleteAttachment(ctx, containerID, attID); err == nil {
				deletedPhotosCount++
			} else {
				log.Printf("warning: failed to delete attachment %s: %v", attID, err)
			}
		}
	}

	// Step 3: Determine Primary Cover photo
	primaryNewIdx := -1
	primaryRef := ""
	if payload.PrimaryPhotoRef != nil {
		primaryRef = strings.TrimSpace(*payload.PrimaryPhotoRef)
	}
	if strings.HasPrefix(primaryRef, "new:") {
		if idx, err := strconv.Atoi(strings.TrimPrefix(primaryRef, "new:")); err == nil {
			primaryNewIdx = idx
		} else {
			primaryNewIdx = 0
		}
	} else if primaryRef == "" && (payload.Mode == "new" || payload.Mode == "create") {
		primaryNewIdx = 0
	}

	uploadedPhotosCount := 0
	for idx, img := range session.Images {
		isPrimary := (idx == primaryNewIdx)
		if err := s.hb.UploadAttachment(ctx, containerID, img.Filename, img.ContentType, img.Bytes, isPrimary); err == nil {
			uploadedPhotosCount++
		} else {
			log.Printf("warning: failed to upload photo #%d to container %s: %v", idx+1, containerID, err)
		}
	}

	// Step 4: Update existing attachment primary flag if needed
	if strings.HasPrefix(primaryRef, "existing:") && containerID != "" {
		chosenAttID := strings.TrimPrefix(primaryRef, "existing:")
		if err := s.hb.SetAttachmentPrimary(ctx, containerID, chosenAttID, true); err != nil {
			log.Printf("warning: failed to set existing attachment %s as primary: %v", chosenAttID, err)
		}
	} else if primaryNewIdx >= 0 && containerID != "" && payload.Mode == "update" {
		if currAtts, err := s.hb.GetEntityAttachments(ctx, containerID); err == nil {
			for _, att := range currAtts {
				if att.Primary && primaryRef != "existing:"+att.ID {
					_ = s.hb.SetAttachmentPrimary(ctx, containerID, att.ID, false)
				}
			}
		}
	}

	// Step 5: Synchronize items (Create, Update, Delete)
	createdCount := 0
	updatedCount := 0
	deletedCount := 0

	for _, item := range payload.Items {
		exID := ""
		if item.ExistingID != nil {
			exID = strings.TrimSpace(*item.ExistingID)
		}
		if item.Action == "delete" && exID != "" {
			if err := s.hb.DeleteEntity(ctx, exID); err == nil {
				deletedCount++
			} else {
				log.Printf("error deleting item %s: %v", exID, err)
			}
			continue
		}
		if item.Action == "ignore" {
			continue
		}
		qty := item.Quantity
		if qty < 1 {
			qty = 1
		}
		if exID != "" {
			updateInput := homebox.EntityInput{
				Name:         strings.TrimSpace(item.Name),
				Quantity:     qty,
				EntityTypeID: item.EntityTypeID,
				Description:  item.Description,
			}
			if item.TagIDs != nil {
				updateInput.ReplaceTags = true
				updateInput.TagIDs = item.TagIDs
			}
			if err := s.hb.UpdateEntity(ctx, exID, updateInput); err == nil {
				updatedCount++
				if s.uploadItemCrop(ctx, exID, session, item) {
					uploadedPhotosCount++
				}
			} else {
				log.Printf("error updating item %s: %v", exID, err)
			}
			continue
		}

		parentID := containerID
		if createdItemID, err := s.hb.CreateEntity(ctx, homebox.EntityInput{
			Name:         strings.TrimSpace(item.Name),
			ParentID:     &parentID,
			EntityTypeID: item.EntityTypeID,
			Description:  item.Description,
			Quantity:     qty,
			TagIDs:       item.TagIDs,
		}); err == nil {
			createdCount++
			if s.uploadItemCrop(ctx, createdItemID, session, item) {
				uploadedPhotosCount++
			}
		} else {
			log.Printf("error creating item '%s': %v", item.Name, err)
		}
	}

	s.deleteSession(payload.SessionID)
	writeJSON(w, http.StatusOK, map[string]any{
		"success":               true,
		"container_id":          containerID,
		"container_name":        payload.ContainerName,
		"created_count":         createdCount,
		"updated_count":         updatedCount,
		"deleted_count":         deletedCount,
		"uploaded_photos_count": uploadedPhotosCount,
		"deleted_photos_count":  deletedPhotosCount,
		"view_url":              s.hb.PublicItemURL(containerID),
	})
}

func (s *Server) uploadItemCrop(ctx context.Context, itemID string, session ImageSession, item CommitItem) bool {
	if !item.AttachCrop || item.CropID == "" || itemID == "" {
		return false
	}
	cropBytes, ok := session.Crops[item.CropID]
	if !ok || len(cropBytes) == 0 {
		return false
	}
	filename := fmt.Sprintf("item-%s.jpg", item.CropID)
	if err := s.hb.UploadAttachment(ctx, itemID, filename, "image/jpeg", cropBytes, true); err != nil {
		log.Printf("warning: failed to upload cropped photo %s to item %s: %v", item.CropID, itemID, err)
		return false
	}
	return true
}

func (s *Server) saveSession(id string, images []providers.ImageInput, crops map[string][]byte) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Evict sessions older than 30 minutes
	cutoff := time.Now().Add(-30 * time.Minute)
	for k, v := range s.sessions {
		if v.CreatedAt.Before(cutoff) {
			delete(s.sessions, k)
		}
	}

	// Bound in-memory session growth: if 50 or more sessions exist, prune oldest
	for len(s.sessions) >= 50 {
		var oldestKey string
		var oldestTime time.Time
		first := true
		for k, v := range s.sessions {
			if first || v.CreatedAt.Before(oldestTime) {
				oldestKey = k
				oldestTime = v.CreatedAt
				first = false
			}
		}
		if oldestKey != "" {
			delete(s.sessions, oldestKey)
		} else {
			break
		}
	}

	s.sessions[id] = ImageSession{
		CreatedAt: time.Now(),
		Images:    images,
		Crops:     crops,
	}
}

func (s *Server) getSession(id string) (ImageSession, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	sess, ok := s.sessions[id]
	return sess, ok
}

func (s *Server) deleteSession(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, id)
}

func normalizeLabel(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

func tagAlreadyPresent(tags []homebox.Tag, candidate homebox.Tag) bool {
	wantID := strings.TrimSpace(candidate.ID)
	wantName := normalizeLabel(candidate.Name)
	for _, tag := range tags {
		if wantID != "" && tag.ID == wantID {
			return true
		}
		if wantName != "" && normalizeLabel(tag.Name) == wantName {
			return true
		}
	}
	return false
}

// applySuggestedTags auto-applies AI tag names that already exist in Homebox and
// returns genuinely new names as suggestions. Existing item tags are preserved.
func applySuggestedTags(existing []homebox.Tag, suggested []string, tagByName map[string]homebox.Tag) ([]homebox.Tag, []string) {
	itemTags := append([]homebox.Tag{}, existing...)
	newNames := []string{}
	seenNew := make(map[string]bool)
	for _, raw := range suggested {
		name := strings.TrimSpace(raw)
		key := normalizeLabel(name)
		if key == "" {
			continue
		}
		if tag, ok := tagByName[key]; ok {
			if !tagAlreadyPresent(itemTags, tag) {
				itemTags = append(itemTags, tag)
			}
			continue
		}
		if !seenNew[key] {
			newNames = append(newNames, name)
			seenNew[key] = true
		}
	}
	return itemTags, newNames
}

func collectRecommendedTags(parsed *providers.RawVisionResult, tagByName map[string]homebox.Tag) []string {
	recTags := []string{}
	seen := make(map[string]bool)
	add := func(raw string) {
		name := strings.TrimSpace(raw)
		key := normalizeLabel(name)
		if key == "" || seen[key] {
			return
		}
		if _, exists := tagByName[key]; exists {
			return
		}
		recTags = append(recTags, name)
		seen[key] = true
	}
	if parsed == nil {
		return recTags
	}
	for _, name := range parsed.RecommendedNewTags {
		add(name)
	}
	for _, item := range parsed.Items {
		for _, name := range item.Tags {
			add(name)
		}
	}
	return recTags
}

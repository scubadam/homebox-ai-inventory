<p align="center">
  <img src="docs/images/logo.png" width="260" alt="Homebox AI Inventory — Vision-Powered Inventory Scanner">
</p>

# Homebox AI Inventory 📦🤖

A lightweight, mobile-first Progressive Web App (PWA) companion for [Homebox](https://homebox.software) that leverages multimodal AI vision to effortlessly scan, catalog, and synchronize containers, boxes, drawers, and physical inventory.

Built in **Go**, compiled to a single static binary running on **distroless** (~15MB multi-arch image), and embedded with zero frontend build dependencies.

---

## 📸 See It in Action

Turn a photo of any drawer, tote, or shelf into a fully cataloged Homebox container in seconds:

<p align="center">
  <table>
    <tr>
      <td align="center"><img src="docs/images/03-photo-ready.jpg" width="195" alt="1. Snap or upload photos and tap Scan with Gemini"><br><sub><b>1. Snap &amp; Scan</b><br>Attach angles &amp; pick cover</sub></td>
      <td align="center"><img src="docs/images/05-review-items.jpg" width="195" alt="2. Review AI-detected items, quantities, and categories"><br><sub><b>2. AI Review &amp; Edit</b><br>Verify counts &amp; categories</sub></td>
      <td align="center"><img src="docs/images/08-saved-confirmation.png" width="195" alt="3. Sync summary confirmation with Open in Homebox"><br><sub><b>3. One-Tap Sync</b><br>Creates container &amp; items</sub></td>
      <td align="center"><img src="docs/images/10-homebox-photo-and-items.jpg" width="195" alt="4. Result inside Homebox with photo and indexed items"><br><sub><b>4. Ready in Homebox</b><br>Photo &amp; items searchable</sub></td>
    </tr>
  </table>
</p>

👉 **[See the full step-by-step visual walkthrough](docs/walkthrough.md)**

---

## 🌟 Key Features

* **📱 Mobile-First PWA Experience**: Installable directly to your phone's home screen with native rear camera acquisition and drag-and-drop gallery uploads.
* **⚡ Client-Side Canvas Compression**: High-res smartphone captures (10–25MB) are resized in the browser to 1600px (~250KB) in ~50ms, eliminating upload timeouts and payload limits.
* **📦 3 Workflow Modes**:
  * **`[ 📦 New Box ]`**: Take multi-angle photos of an uncataloged container, auto-generate title, categories, and items, and create both the container and contents in Homebox.
  * **`[ 🔄 Re-Inventory (Audit) ]`**: Reconciles photos against existing database items. Flags `matched` items with updated counts and `missing` items with interactive **`[ Keep ]` / `[ ✕ Delete ]`** toggles.
  * **`[ ➕ Add Items ]`**: Add items into an existing box with photos attached directly to the individual item entities (with multi-photo attribution chips).
* **🔄 Multi-Angle Synthesis & Deduplication**: Capture dense bins or drawers from different angles and depths; vision models deduplicate items so each physical item is counted only once.
* **🏷️ Smart Categories & Tags**: Auto-applies existing Homebox categories and tags during AI analysis, suggests new entity types (`POST /api/v1/entity-types`) and tags (`POST /api/v1/tags`) in 1 tap, and includes a per-item `+ Tag` picker.
* **⭐ Cover Photo Management**: View existing photos, delete outdated images, and designate any photo as the Primary Cover in Homebox.

---

## 🧠 Pluggable AI Vision Providers

Configure your preferred vision model via environment variables:

| Provider | `AI_PROVIDER` | Default Model | Best For | Notes |
| :--- | :--- | :--- | :--- | :--- |
| **Google Gemini** | `gemini` (default) | `gemini-2.5-flash` | Production & multi-angle | Fast (~5s), free tier available, constrained JSON schema. |
| **Local Ollama** | `ollama` | `llava-phi3` | Privacy / offline | 100% self-hosted on GPU (`llava-phi3` fits in 4GB VRAM; `qwen2.5vl:7b` or `gemma3:12b` recommended for dense bins). |
| **OpenAI / Compatible** | `openai` | `gpt-4o-mini` | Hosted alternative | Also supports OpenRouter, LiteLLM, Groq, and vLLM. |
| **Anthropic Claude** | `anthropic` | `claude-3-5-sonnet` | Custom / Community | Stubbed and ready for community PRs. |

> **Local Ollama tips:** Set `AI_BASE_URL=http://<ollama-host>:11434` for a remote Ollama server, increase `AI_TIMEOUT_SECONDS` (e.g. `180`, which automatically scales both the server write timeout and PWA fetch timeout), and set `AI_OLLAMA_THINK=false` if using a thinking/reasoning model such as `qwen3.5` to avoid reasoning-token latency.

### 🌍 Output Language

By default the AI writes item names, descriptions and suggested categories in English. Set `AI_LANGUAGE` (Helm: `ai.language`) to change the server-wide default, using an ISO 639-1 code (`de`, `fr`, `es`, ...), a language name (`German`, `Deutsch`), or any short free-text language the model understands. Each user can also pick a language per device from the ⚙️ **Settings** screen in the PWA; that choice overrides the server default.

Existing Homebox categories are matched verbatim and never translated; only newly suggested categories, names and descriptions are localized. Languages live in a single registry in [`internal/languages`](internal/languages/languages.go), so adding one is a one-line change.

---

## 🚀 Quickstart: Docker Compose

Deploy `homebox-ai-inventory` as a lightweight sidecar alongside your official Homebox container:

```yaml
services:
  homebox:
    image: ghcr.io/sysadminsmedia/homebox:latest
    container_name: homebox
    restart: unless-stopped
    environment:
      - HBOX_MODE=production
      - HBOX_STORAGE_CONN_STRING=file:///data?no_tmp_dir=true
      - HBOX_OPTIONS_ALLOW_REGISTRATION=true
      - HBOX_WEB_PORT=7745
      - HBOX_AUTH_API_KEY_PEPPER=change-me-to-at-least-32-random-bytes
    volumes:
      - homebox_data:/data
    ports:
      - "7745:7745"

  homebox-ai-inventory:
    image: ghcr.io/scubadam/homebox-ai-inventory:latest
    container_name: homebox-ai-inventory
    restart: unless-stopped
    environment:
      - PORT=8000
      - HOMEBOX_URL=http://homebox:7745
      - HOMEBOX_PUBLIC_URL=http://localhost:7745
      - HOMEBOX_API_KEY=your-homebox-api-key # OR use HOMEBOX_USERNAME and HOMEBOX_PASSWORD
      - AI_PROVIDER=gemini # gemini, ollama, or openai
      - AI_API_KEY=your-gemini-or-openai-api-key
      - AI_MODEL=gemini-2.5-flash
    ports:
      - "8000:8000"
    depends_on:
      - homebox

volumes:
  homebox_data:
```

Open `http://localhost:8000` on your smartphone browser and tap **Add to Home Screen**.

---

## ☸️ Kubernetes (Helm Chart)

Deploy via the official Helm chart:

```bash
helm install homebox-ai-inventory oci://ghcr.io/scubadam/charts/homebox-ai-inventory \
  --set homebox.url="http://homebox.homebox.svc.cluster.local:7745" \
  --set ai.provider="gemini" \
  --set secrets.existingSecret="inventory-ai-secret" \
  --set ingress.enabled=true \
  --set ingress.hosts[0].host="inventory.yourdomain.com"
```

See [`charts/homebox-ai-inventory/values.yaml`](charts/homebox-ai-inventory/values.yaml) for full configuration options.

---

## 💡 Design Philosophy & Comparison

If you're exploring AI companions for Homebox, you may also be familiar with [Duelion/homebox-companion](https://github.com/Duelion/homebox-companion). Both projects bring AI vision to Homebox, but they are built for different workflows and infrastructure priorities:

| Feature / Goal | **Homebox AI Inventory** (This Project) | **Homebox Companion** (Duelion) |
| :--- | :--- | :--- |
| **Primary Focus** | **Mobile-first camera intake tool:** Fast walk-around bin scanning, canvas cropping, and instant Homebox commit. | **Comprehensive inventory assistant:** Web dashboard with conversational AI chat, natural language queries, and item editing. |
| **Tech Stack** | **Pure Go 1.26** static binary + embedded zero-dependency PWA. No Node, no Python runtime. | **Python (FastAPI)** + **Node (SvelteKit + Tailwind)** + LiteLLM. |
| **Container & RAM** | **~15MB image** (`distroless/static:nonroot`), consumes **~1MB–15MB RAM**. Ideal for Raspberry Pi & low-power clusters. | **~500MB+ image**, consumes **~150MB–300MB+ RAM**. |
| **State & Storage** | **100% Stateless:** Zero local databases or volumes required. Direct proxy to Homebox REST API. | **Stateful:** Requires persistent storage volume (`/app/data`) for local database and settings. |
| **Image Processing** | **On-Device Canvas Cropping:** Browser canvas auto-rotates (EXIF), compresses, and extracts individual items with clean bounding-box cover crops. | Server-side / client-side photo attachments without automated on-device canvas item cropping. |
| **Local Privacy** | **First-Class Ollama:** Native support for local vision models (`llama3.2-vision`, `llava-phi3`) with zero cloud dependencies. | Optimized primarily around OpenAI API models. |
| **Deployment** | Docker Compose + **Official OCI Helm Chart** (supporting Ingress, Gateway API, ESO, cert-manager). | Docker Compose. |
| **License** | **GNU AGPLv3** (strictly aligned with upstream Homebox). | GNU GPLv3. |

*In short:* If you want an interactive AI chatbot to search and converse with your inventory via OpenAI, check out [Duelion/homebox-companion](https://github.com/Duelion/homebox-companion). If you want an ultra-lightweight, stateless mobile camera companion that runs locally on your homelab for ~1MB of RAM and crops items out of totes, `homebox-ai-inventory` is purpose-built for that.

---

## 🛠️ Development & Testing

### Using DevContainer
Open in VS Code or GitHub Codespaces. The devcontainer automatically boots an ephemeral Homebox instance on `:7745` and configures the Go toolchain.

### Running Tests Locally
```bash
# Run unit tests with Go race detector
go test -v -race ./...

# Run live Homebox and VLM integration tests
TEST_HOMEBOX_URL=http://localhost:7745 go test -tags=integration -v ./tests/integration/...
```

---

## 🤝 Contributing

Contributions are welcome! See [`CONTRIBUTING.md`](CONTRIBUTING.md) for guidelines on adding new AI vision providers or enhancing the PWA frontend.

---

## 📄 License

Licensed under the [GNU Affero General Public License v3.0 (AGPL-3.0)](LICENSE).

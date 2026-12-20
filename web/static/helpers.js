// Pure frontend helpers shared between the embedded PWA (window.AppHelpers)
// and Node.js unit tests (module.exports). Zero runtime dependencies.
(function (root, factory) {
  const api = factory();
  if (typeof module === 'object' && module.exports) {
    module.exports = api;
  }
  if (root) {
    root.AppHelpers = api;
  }
})(typeof globalThis !== 'undefined' ? globalThis : this, function () {
  function escapeHtml(str) {
    if (str === null || str === undefined) return '';
    return String(str)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#039;');
  }

  function formatProviderDisplayName(provider) {
    const p = (provider || 'AI').trim();
    if (!p) return 'AI';
    const lower = p.toLowerCase();
    if (lower === 'gemini') return 'Gemini';
    if (lower === 'ollama') return 'Ollama';
    if (lower === 'openai') return 'OpenAI';
    if (lower === 'anthropic') return 'Claude';
    return p.charAt(0).toUpperCase() + p.slice(1);
  }

  function formatLanguageLabel(lang) {
    if (!lang) return '';
    if (lang.native_name && lang.native_name !== lang.name) {
      return `${lang.name} - ${lang.native_name}`;
    }
    return lang.name || lang.code || '';
  }

  function extractUUIDFromCode(raw) {
    const m = String(raw || '').match(
      /[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}/
    );
    return m ? m[0].toLowerCase() : '';
  }

  function filterLocations(locations, query) {
    const all = Array.isArray(locations) ? locations : [];
    const q = (query || '').trim().toLowerCase();
    if (!q) return all;
    const tokens = q.split(/\s+/).filter(Boolean);
    const exact = [];
    const prefix = [];
    const rest = [];
    for (const loc of all) {
      const disp = (loc.displayName || '').toLowerCase();
      const name = (loc.name || '').toLowerCase();
      if (!tokens.every((t) => disp.includes(t) || name.includes(t))) continue;
      if (name === q || disp === q) exact.push(loc);
      else if (name.startsWith(q) || disp.startsWith(q)) prefix.push(loc);
      else rest.push(loc);
    }
    return exact.concat(prefix, rest);
  }

  function computeScanTimeoutMs(aiTimeoutSeconds) {
    const secs = Number(aiTimeoutSeconds);
    const baseSec = Number.isFinite(secs) && secs > 0 ? secs : 60;
    return Math.round((baseSec + 15) * 1000);
  }

  return {
    escapeHtml,
    formatProviderDisplayName,
    formatLanguageLabel,
    extractUUIDFromCode,
    filterLocations,
    computeScanTimeoutMs,
  };
});

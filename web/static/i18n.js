// Zero-dependency i18n helper shared between the embedded PWA (window.AppI18n)
// and Node.js unit tests (module.exports).
(function (root, factory) {
  const api = factory();
  if (typeof module === 'object' && module.exports) {
    module.exports = api;
  }
  if (root) {
    root.AppI18n = api;
  }
})(typeof globalThis !== 'undefined' ? globalThis : this, function () {
  // Strip single-line (//) comments outside JSON string literals so .jsonc
  // locale files can carry human-readable header disclaimers.
  function stripJsonComments(text) {
    const src = String(text || '');
    let out = '';
    let inString = false;
    let escaped = false;
    for (let i = 0; i < src.length; i++) {
      const ch = src[i];
      if (inString) {
        out += ch;
        if (escaped) {
          escaped = false;
        } else if (ch === '\\') {
          escaped = true;
        } else if (ch === '"') {
          inString = false;
        }
        continue;
      }
      if (ch === '"') {
        inString = true;
        out += ch;
        continue;
      }
      if (ch === '/' && src[i + 1] === '/') {
        while (i < src.length && src[i] !== '\n') i++;
        if (i < src.length) out += '\n';
        continue;
      }
      out += ch;
    }
    return out;
  }

  function interpolate(template, vars) {
    const str = String(template ?? '');
    if (!vars || typeof vars !== 'object') return str;
    return str.replace(/\{([a-zA-Z0-9_]+)\}/g, (match, key) =>
      Object.prototype.hasOwnProperty.call(vars, key) && vars[key] !== undefined && vars[key] !== null
        ? String(vars[key])
        : match
    );
  }

  function createTranslator(messages, fallbackMessages) {
    const primary = messages && typeof messages === 'object' ? messages : {};
    const fallback = fallbackMessages && typeof fallbackMessages === 'object' ? fallbackMessages : {};
    return function t(key, vars) {
      let raw;
      if (typeof primary[key] === 'string') {
        raw = primary[key];
      } else if (typeof fallback[key] === 'string') {
        raw = fallback[key];
      } else {
        raw = key;
      }
      return interpolate(raw, vars);
    };
  }

  function detectPreferredLocale(browserLanguages, availableCodes) {
    const avail = Array.isArray(availableCodes)
      ? availableCodes.map((c) => String(c || '').toLowerCase())
      : ['en'];
    const langs = Array.isArray(browserLanguages)
      ? browserLanguages
      : browserLanguages
        ? [browserLanguages]
        : [];
    for (const raw of langs) {
      const norm = String(raw || '').trim().toLowerCase();
      if (!norm) continue;
      if (avail.includes(norm)) return norm;
      const base = norm.split(/[-_]/)[0];
      if (avail.includes(base)) return base;
    }
    return avail.includes('en') ? 'en' : (avail[0] || 'en');
  }

  return {
    stripJsonComments,
    interpolate,
    createTranslator,
    detectPreferredLocale,
  };
});

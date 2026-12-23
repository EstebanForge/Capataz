package recipes

import (
	"encoding/json"
	"strings"
)

// BuildPreloadScript wraps manifest CSS and userscripts in an isolated closure
// receiving the capataz bridge. The bridge is never attached to window.
func (r *Recipe) BuildPreloadScript() string {
	if r == nil || (len(r.Scripts) == 0 && len(r.Styles) == 0) {
		return ""
	}
	stylesJSON, _ := json.Marshal(r.Styles)
	idJSON, _ := json.Marshal(r.Manifest.ID)

	var b strings.Builder
	b.WriteString("(function() {\n")
	b.WriteString("  'use strict';\n")
	b.WriteString("  const call = (m, ...a) => window.mygo.call('capataz.' + m, ...a);\n")
	b.WriteString("  const injectCSS = (css) => {\n")
	b.WriteString("    if (!css) return;\n")
	b.WriteString("    const mount = () => {\n")
	b.WriteString("      const style = document.createElement('style');\n")
	b.WriteString("      style.setAttribute('data-capataz-recipe', ")
	b.Write(idJSON)
	b.WriteString(");\n")
	b.WriteString("      style.textContent = css;\n")
	b.WriteString("      (document.head || document.documentElement).appendChild(style);\n")
	b.WriteString("    };\n")
	b.WriteString("    if (document.documentElement) mount();\n")
	b.WriteString("    else document.addEventListener('DOMContentLoaded', mount, { once: true });\n")
	b.WriteString("  };\n")
	b.WriteString("  const capataz = Object.freeze({\n")
	b.WriteString("    id: ")
	b.Write(idJSON)
	b.WriteString(",\n")
	b.WriteString("    injectCSS,\n")
	b.WriteString("    http: (req) => call('HTTP', req),\n")
	b.WriteString("    badge: (count) => call('SetBadge', Number(count) || 0),\n")
	b.WriteString("    notify: (opts) => call('Notify', opts || {}),\n")
	b.WriteString("    secrets: Object.freeze({\n")
	b.WriteString("      list: () => call('SecretNames'),\n")
	b.WriteString("      has: (name) => call('HasSecret', String(name)),\n")
	b.WriteString("      set: (name, value) => call('SetSecret', String(name), String(value)),\n")
	b.WriteString("      delete: (name) => call('DeleteSecret', String(name)),\n")
	b.WriteString("    }),\n")
	b.WriteString("    storage: Object.freeze({\n")
	b.WriteString("      get: (key) => call('StorageGet', String(key)),\n")
	b.WriteString("      set: (key, value) => call('StorageSet', String(key), String(value)),\n")
	b.WriteString("      delete: (key) => call('StorageDelete', String(key)),\n")
	b.WriteString("      keys: () => call('StorageKeys'),\n")
	b.WriteString("    }),\n")
	b.WriteString("  });\n")
	b.WriteString("  const __capatazStyles = ")
	b.Write(stylesJSON)
	b.WriteString(";\n")
	b.WriteString("  for (const css of __capatazStyles) injectCSS(css);\n")

	for _, script := range r.Scripts {
		b.WriteString("  (function(capataz) {\n")
		b.WriteString(script)
		b.WriteString("\n  })(capataz);\n")
	}
	b.WriteString("})();\n")
	return b.String()
}

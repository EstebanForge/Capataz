package mods

import (
	"encoding/json"
	"strings"
)

// BuildPreloadScript wraps manifest CSS and userscripts in a closure receiving
// the capataz bridge. The bridge is never attached to window.
//
// The closure holds the capability token of the mod. The page shares the JS
// world with this script, so the token alone is not enough: the preload locks
// the globals that MyGo's bridge reads while it sends a call, which page
// scripts could otherwise hook to read the token.
func (r *Mod) BuildPreloadScript() string {
	if r == nil || (len(r.Scripts) == 0 && len(r.Styles) == 0) {
		return ""
	}
	stylesJSON, _ := json.Marshal(r.Styles)
	idJSON, _ := json.Marshal(r.Manifest.ID)
	tokenJSON, _ := json.Marshal(r.token)

	var b strings.Builder
	b.WriteString("(function() {\n")
	b.WriteString("  'use strict';\n")
	b.WriteString("  const __def = Object.defineProperty;\n")
	b.WriteString("  const __lock = (obj, key, value) => {\n")
	b.WriteString("    try {\n")
	b.WriteString("      const d = Object.getOwnPropertyDescriptor(obj, key);\n")
	b.WriteString("      __def(obj, key, { value, writable: false, configurable: false, enumerable: d ? d.enumerable : false });\n")
	b.WriteString("    } catch (e) { console.error('capataz: bridge lock failed', e); }\n")
	b.WriteString("  };\n")
	b.WriteString("  const __lockToJSON = (obj) => {\n")
	b.WriteString("    try {\n")
	b.WriteString("      __def(obj, 'toJSON', {\n")
	b.WriteString("        get: function () { return undefined; },\n")
	b.WriteString("        set: function (value) {\n")
	b.WriteString("          if (this === Object.prototype || this === Array.prototype) return;\n")
	b.WriteString("          __def(this, 'toJSON', { value, writable: true, configurable: true, enumerable: true });\n")
	b.WriteString("        },\n")
	b.WriteString("        configurable: false, enumerable: false,\n")
	b.WriteString("      });\n")
	b.WriteString("    } catch (e) { console.error('capataz: bridge lock failed', e); }\n")
	b.WriteString("  };\n")
	b.WriteString("  const __String = String, __Number = Number;\n")
	b.WriteString("  const __json = JSON, __stringify = JSON.stringify, __iter = Array.prototype[Symbol.iterator];\n")
	b.WriteString("  const __iterProto = Object.getPrototypeOf([][Symbol.iterator]()), __iterNext = __iterProto.next;\n")
	b.WriteString("  __lock(window, 'JSON', __json);\n")
	b.WriteString("  __lock(__json, 'stringify', __stringify);\n")
	b.WriteString("  __lockToJSON(Object.prototype);\n")
	b.WriteString("  __lockToJSON(Array.prototype);\n")
	b.WriteString("  __lock(Array.prototype, Symbol.iterator, __iter);\n")
	b.WriteString("  __lock(__iterProto, 'next', __iterNext);\n")
	b.WriteString("  const mygoCall = window.mygo.call;\n")
	b.WriteString("  const token = ")
	b.Write(tokenJSON)
	b.WriteString(";\n")
	b.WriteString("  const call = (m, ...a) => mygoCall('capataz.' + m, token, ...a);\n")
	b.WriteString("  const injectCSS = (css) => {\n")
	b.WriteString("    if (!css) return;\n")
	b.WriteString("    const mount = () => {\n")
	b.WriteString("      const style = document.createElement('style');\n")
	b.WriteString("      style.setAttribute('data-capataz-mod', ")
	b.Write(idJSON)
	b.WriteString(");\n")
	b.WriteString("      style.textContent = css;\n")
	b.WriteString("      (document.head || document.documentElement).append(style);\n")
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
	b.WriteString("    badge: (count) => call('SetBadge', __Number(count) || 0),\n")
	b.WriteString("    notify: (opts) => call('Notify', opts || {}),\n")
	b.WriteString("    secrets: Object.freeze({\n")
	b.WriteString("      has: (name) => call('HasSecret', __String(name)),\n")
	b.WriteString("    }),\n")
	b.WriteString("    storage: Object.freeze({\n")
	b.WriteString("      get: (key) => call('StorageGet', __String(key)),\n")
	b.WriteString("      set: (key, value) => call('StorageSet', __String(key), __String(value)),\n")
	b.WriteString("      delete: (key) => call('StorageDelete', __String(key)),\n")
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

// BuildGlobalPreloadScript wraps global mods' CSS and userscripts in isolated
// closures receiving only { id, injectCSS }. Global mods never receive Bridge
// RPC methods or capability tokens.
func BuildGlobalPreloadScript(globalMods []*Mod) string {
	var b strings.Builder
	for _, r := range globalMods {
		if r == nil || (len(r.Scripts) == 0 && len(r.Styles) == 0) {
			continue
		}
		stylesJSON, _ := json.Marshal(r.Styles)
		idJSON, _ := json.Marshal(r.Manifest.ID)

		b.WriteString("(function() {\n")
		b.WriteString("  'use strict';\n")
		b.WriteString("  const injectCSS = (css) => {\n")
		b.WriteString("    if (!css) return;\n")
		b.WriteString("    const mount = () => {\n")
		b.WriteString("      const style = document.createElement('style');\n")
		b.WriteString("      style.setAttribute('data-capataz-mod', ")
		b.Write(idJSON)
		b.WriteString(");\n")
		b.WriteString("      style.textContent = css;\n")
		b.WriteString("      (document.head || document.documentElement).append(style);\n")
		b.WriteString("    };\n")
		b.WriteString("    if (document.documentElement) mount();\n")
		b.WriteString("    else document.addEventListener('DOMContentLoaded', mount, { once: true });\n")
		b.WriteString("  };\n")
		b.WriteString("  const capataz = Object.freeze({\n")
		b.WriteString("    id: ")
		b.Write(idJSON)
		b.WriteString(",\n")
		b.WriteString("    injectCSS,\n")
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
	}
	return b.String()
}

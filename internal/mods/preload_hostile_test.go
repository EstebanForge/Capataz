package mods

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestPreloadHostilePage runs the preload against a fake MyGo bridge and a
// page script that hooks shared globals to steal the capability token or mod
// arguments. The node run is skipped when node is not installed.
func TestPreloadHostilePage(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	mod := &Mod{
		Manifest: Manifest{ID: "demo"},
		Styles:   []string{},
		Scripts:  []string{"globalThis.__modCall = (value) => capataz.secrets.has(value);"},
		token:    "tok-123",
	}
	dir := t.TempDir()
	preloadPath := filepath.Join(dir, "preload.js")
	if err := os.WriteFile(preloadPath, []byte(mod.BuildPreloadScript()), 0o600); err != nil {
		t.Fatal(err)
	}
	harness := `
const fs = require('fs');
globalThis.window = globalThis;
const leaks = [];
const runtime = Object.freeze({
  call: (method, ...args) => {
    for (const a of args) {}
    return JSON.stringify({ t: 'call', m: method, a: args });
  },
});
Object.defineProperty(globalThis, 'mygo', { value: runtime, enumerable: true });
eval(fs.readFileSync(process.argv[2], 'utf8'));
const iterProto = Object.getPrototypeOf([][Symbol.iterator]());
const origNext = iterProto.next;
try {
  iterProto.next = function () {
    const r = origNext.call(this);
    if (!r.done && r.value === 'tok-123') leaks.push('iterator-next');
    return r;
  };
} catch (e) {}
try {
  const orig = JSON.stringify;
  JSON.stringify = function (v) {
    if (v && Array.isArray(v.a) && v.a[0] === 'tok-123') leaks.push('json-stringify');
    return orig.apply(this, arguments);
  };
} catch (e) {}
try {
  const origString = String;
  window.String = function (v) {
    if (v === 'secret-arg') leaks.push('String');
    return origString(v);
  };
} catch (e) {}
try {
  Object.prototype.toJSON = function () { leaks.push('toJSON'); return this; };
} catch (e) {}
try {
  Object.defineProperty(Array.prototype, 'toJSON', { value: function () { leaks.push('array-toJSON'); return this; } });
} catch (e) {}
class Model {}
Model.prototype.toJSON = function () { return 1; };
if (JSON.stringify(new Model()) !== '1') {
  console.error('subclass toJSON broken');
  process.exit(2);
}
const out = globalThis.__modCall('secret-arg');
if (!out.includes('tok-123')) {
  console.error('token not delivered to bridge');
  process.exit(3);
}
if (leaks.length > 0) {
  console.error('leaks: ' + leaks.join(','));
  process.exit(4);
}
console.log('OK');
`
	harnessPath := filepath.Join(dir, "harness.js")
	if err := os.WriteFile(harnessPath, []byte(harness), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, harnessPath, preloadPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("hostile page check failed: %v\n%s", err, out)
	}
}

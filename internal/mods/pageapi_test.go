package mods

import (
	"context"
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

// TestPageAPIDeniesCallsWithoutToken checks that a page without the
// capability token of the mod gets nothing: the token is the only way into
// the bridge, and it lives in the closure of the preload script.
func TestPageAPIDeniesCallsWithoutToken(t *testing.T) {
	secrets := NewStore(t.TempDir())
	storage := NewStore(t.TempDir())
	bridge := NewBridge(secrets, storage, nil, nil)
	api := NewPageAPI(bridge)

	mod := &Mod{
		Manifest: Manifest{
			ID:      "demo",
			Secrets: []string{"token"},
		},
		secrets: map[string]struct{}{"token": {}},
		caps:    map[Capability]struct{}{CapabilityHTTP: {}, CapabilitySecrets: {}, CapabilityStorage: {}},
		token:   "demo-token",
	}
	bridge.RegisterToken("demo", mod.Token(), mod)

	ctx := context.Background()
	if _, err := api.HasSecret(ctx, "", "token"); err == nil {
		t.Fatalf("expected a call without a token to be refused")
	}
	if _, err := api.HasSecret(ctx, "not-the-token", "token"); err == nil {
		t.Fatalf("expected a call with an unknown token to be refused")
	}
	if _, err := api.HTTP(ctx, "not-the-token", HTTPRequest{URL: "https://example.com/"}); err == nil {
		t.Fatalf("expected HTTP with an unknown token to be refused")
	}
	if err := api.StorageSet(ctx, "not-the-token", "k", "v"); err == nil {
		t.Fatalf("expected StorageSet with an unknown token to be refused")
	}

	// A refused call leaves no trace in the stores.
	if _, ok, err := secrets.Get("demo", "token"); err != nil || ok {
		t.Fatalf("secret store = %v, err=%v", ok, err)
	}
	if keys, err := storage.Keys("demo"); err != nil || len(keys) != 0 {
		t.Fatalf("storage keys = %v, err=%v", keys, err)
	}
}

// TestPageAPIRefusesTokenOfAnotherMod checks that the token of one mod does
// not drive the capabilities of another: the page of a mod may only act as
// its own mod.
func TestPageAPIRefusesTokenOfAnotherMod(t *testing.T) {
	secrets := NewStore(t.TempDir())
	storage := NewStore(t.TempDir())
	bridge := NewBridge(secrets, storage, nil, nil)

	first := &Mod{Manifest: Manifest{ID: "first", Secrets: []string{"token"}}, secrets: map[string]struct{}{"token": {}}, token: "first-token"}
	second := &Mod{Manifest: Manifest{ID: "second", Secrets: []string{"token"}}, secrets: map[string]struct{}{"token": {}}, token: "second-token"}
	bridge.RegisterToken("first", first.Token(), first)
	bridge.RegisterToken("second", second.Token(), second)

	page := &mygo.Page{}
	bridge.RegisterPage(page, first)

	if _, err := bridge.checkPageOwner(page, second); err == nil {
		t.Fatalf("expected the token of another mod to be refused")
	}
	if _, err := bridge.checkPageOwner(page, first); err != nil {
		t.Fatalf("expected the token of the own mod to be accepted: %v", err)
	}
	if _, err := bridge.checkPageOwner(&mygo.Page{}, first); err == nil {
		t.Fatalf("expected an unregistered page to be refused")
	}
}

// TestPreloadScriptKeepsTokenInClosure checks that the preload script of a
// mod carries its token in the closure, where the scripts of the service page
// cannot read it, and that it does not attach anything to window.
func TestPreloadScriptKeepsTokenInClosure(t *testing.T) {
	mod := &Mod{
		Manifest: Manifest{ID: "demo", Secrets: []string{"token"}},
		Styles:   []string{".demo { color: red; }"},
		token:    "s3cret-token",
	}
	preload := mod.BuildPreloadScript()

	if !strings.Contains(preload, `const token = "s3cret-token";`) {
		t.Fatalf("preload does not hold the token in the closure:\n%s", preload)
	}
	if strings.Contains(preload, "window.capataz") {
		t.Fatalf("preload must not attach capataz to window")
	}
	if !strings.Contains(preload, "const mygoCall = window.mygo.call;") {
		t.Fatalf("preload must capture the bridge call before page scripts run")
	}
	if !strings.Contains(preload, "mygoCall('capataz.' + m, token, ...a)") {
		t.Fatalf("preload must pass the token with every call")
	}
	for _, forbidden := range []string{"SetSecret", "DeleteSecret", "SecretNames", "secrets.set", "secrets.delete", "secrets.list"} {
		if strings.Contains(preload, forbidden) {
			t.Fatalf("preload must not expose %s", forbidden)
		}
	}
	for _, want := range []string{
		`__lock(window, 'JSON', __json);`,
		`__lock(__json, 'stringify', __stringify);`,
		`__lockToJSON(Object.prototype);`,
		`__lockToJSON(Array.prototype);`,
		`__lock(Array.prototype, Symbol.iterator, __iter);`,
		`__lock(__iterProto, 'next', __iterNext);`,
		`const __String = String, __Number = Number;`,
	} {
		if !strings.Contains(preload, want) {
			t.Fatalf("preload does not lock the bridge call path (%s):\n%s", want, preload)
		}
	}
}

// TestTokenLifecycle checks that a reloaded service drops its old token and
// that removing a service drops its token.
func TestTokenLifecycle(t *testing.T) {
	bridge := NewBridge(NewStore(t.TempDir()), NewStore(t.TempDir()), nil, nil)
	first := &Mod{Manifest: Manifest{ID: "demo"}, token: "first-token"}
	second := &Mod{Manifest: Manifest{ID: "demo"}, token: "second-token"}
	other := &Mod{Manifest: Manifest{ID: "other"}, token: "other-token"}
	bridge.RegisterToken("demo", first.Token(), first)
	bridge.RegisterToken("other", other.Token(), other)

	bridge.RegisterToken("demo", second.Token(), second)
	if _, err := bridge.resolveToken("first-token"); err == nil {
		t.Fatalf("expected the token of a reloaded service to be refused")
	}
	if got, err := bridge.resolveToken("second-token"); err != nil || got != second {
		t.Fatalf("resolveToken(second) = %v, %v; want the new mod", got, err)
	}

	bridge.UnregisterToken("demo")
	if _, err := bridge.resolveToken("second-token"); err == nil {
		t.Fatalf("expected the token of a removed service to be refused")
	}
	if got, err := bridge.resolveToken("other-token"); err != nil || got != other {
		t.Fatalf("unregistering one service must keep another token: %v, %v", got, err)
	}
}

// TestLoadedModHasToken checks that every loaded mod gets a token of its
// own, so that a token of one mod never drives another.
func TestLoadedModHasToken(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir+"/manifest.json", `{"id":"demo","name":"Demo"}`)

	first, err := LoadFromDir(dir)
	if err != nil {
		t.Fatalf("LoadFromDir() error: %v", err)
	}
	second, err := LoadFromDir(dir)
	if err != nil {
		t.Fatalf("LoadFromDir() error: %v", err)
	}
	if first.Token() == "" || second.Token() == "" {
		t.Fatalf("loaded mods must carry a token")
	}
	if first.Token() == second.Token() {
		t.Fatalf("two loads of the same mod must not share a token")
	}
}

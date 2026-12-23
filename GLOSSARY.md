# Capataz

Capataz is a desktop container for isolated web **Services**, extended through per-service **Mods** backed by a controlled **Bridge**.

## Language

**Service**:
A configured web application hosted inside Capataz with its own icon tile on the **Rail** and its own isolated **Session**.
_Avoid_: Tab, app, site, station

**Session**:
The persistent browser state (cookies, storage, and cache) owned by one **Service**, completely isolated from every other **Service**.
_Avoid_: Profile, partition, container

**Rail**:
The vertical icon-only sidebar on the left edge of the window that lists **Services**, displays **Badges**, and holds the bottom menu button.
_Avoid_: Sidebar, dock, nav bar

**Badge**:
The unread notification counter shown over a **Service** icon on the **Rail**, updated from the page title or by a **Mod**.
_Avoid_: Pill, dot, bubble, notification counter

**Mod**:
An optional directory of scripts, CSS, and a **Manifest** attached to a single **Service** to customize its behavior or appearance.
_Avoid_: Recipe, plugin, extension, addon, userscript

**Manifest**:
The `manifest.json` file that declares a **Mod**'s identity, assets, allowlisted outbound hosts, and **Secret** names.
_Avoid_: Config, package.json, descriptor

**Bridge**:
The isolated interface passed to a **Mod** so it can perform allowlisted HTTPS requests, manage **Secrets** and **Storage**, update **Badges**, and raise notifications without exposing those capabilities to the page itself.
_Avoid_: API, IPC, preload, SDK

**Secret**:
A sensitive credential value (such as an API token) declared by a **Mod**'s **Manifest**, stored outside the webview, and injected into outbound requests without ever being readable by JavaScript.
_Avoid_: Token, credential, env var, key

**Storage**:
Small per-**Mod** key-value state persisted separately from the **Service**'s browser **Session**.
_Avoid_: LocalStorage, cache, prefs, state

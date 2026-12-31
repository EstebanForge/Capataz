//go:build linux && !android && (amd64 || arm64 || loong64)

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo"
)

// nvidiaDMABUFFloor is a conservative floor for NVIDIA on Wayland, not a
// verified fix for a specific bug: no NVIDIA blank-window or protocol-error
// report has been traced to a GTK4 build below it, and 2.54.3 is the first
// version current NVIDIA Wayland stacks are tested on. A blank window is
// worse than lag, so older versions stay on mygo's default.
var nvidiaDMABUFFloor = [3]int{2, 54, 3}

// setDMABUFRenderer picks the WebKitGTK DMA-BUF renderer for this host.
// mygo turns it off by default, which paints every page on the CPU and makes
// typing and scrolling crawl on a GPU that draws fine.
func setDMABUFRenderer() {
	mygo.App.SetDMABUFRenderer(dmabufRenderer(os.Getenv, "/", webkitGTKVersion))
}

// dmabufRenderer returns the mygo renderer setting for the host. Anything but
// a Wayland desktop on NVIDIA's driver with a new enough WebKitGTK stays on
// mygo's "auto", which keeps the renderer off where it shows blank windows or
// crashes. The user's WEBKIT_DISABLE_DMABUF_RENDERER still wins inside mygo.
func dmabufRenderer(getenv func(string) string, root string, webkitVersion func() ([3]int, bool)) mygo.DMABUFRenderer {
	if !nvidiaWaylandHost(getenv, root) {
		return mygo.DMABUFRendererAuto
	}
	version, ok := webkitVersion()
	if !ok || slices.Compare(version[:], nvidiaDMABUFFloor[:]) < 0 {
		return mygo.DMABUFRendererAuto
	}
	return mygo.DMABUFRendererOn
}

// nvidiaWaylandHost reports a live Wayland session on NVIDIA's driver, with
// the same exclusions mygo's "auto" applies to every host: no containers,
// WSL, virtual machines or software GL.
func nvidiaWaylandHost(getenv func(string) string, root string) bool {
	if b, _, _ := strings.Cut(getenv("GDK_BACKEND"), ","); b != "" && b != "*" && b != "wayland" {
		return false
	}
	// A stale WAYLAND_DISPLAY would have GTK open X11 instead.
	socket := getenv("WAYLAND_DISPLAY")
	if socket == "" {
		return false
	}
	if !filepath.IsAbs(socket) {
		dir := getenv("XDG_RUNTIME_DIR")
		if dir == "" {
			return false
		}
		socket = filepath.Join(dir, socket)
	}
	if fi, err := os.Stat(socket); err != nil || fi.Mode()&os.ModeSocket == 0 {
		return false
	}
	if s := strings.ToLower(getenv("LIBGL_ALWAYS_SOFTWARE")); s != "" && s != "0" && s != "false" {
		return false
	}
	if gallium := getenv("GALLIUM_DRIVER"); gallium == "llvmpipe" || gallium == "softpipe" {
		return false
	}
	for _, p := range []string{".dockerenv", "run/.containerenv", "dev/dxg"} {
		if _, err := os.Stat(filepath.Join(root, p)); err == nil {
			return false
		}
	}
	for _, f := range []string{"product_name", "sys_vendor"} {
		b, _ := os.ReadFile(filepath.Join(root, "sys/class/dmi/id", f))
		s := strings.ToLower(string(b))
		for _, vm := range []string{"virtualbox", "vmware", "qemu", "kvm", "bochs", "parallels", "xen", "hyper-v", "virtual machine", "bhyve"} {
			if strings.Contains(s, vm) {
				return false
			}
		}
	}
	for _, p := range []string{"sys/module/nvidia", "proc/driver/nvidia/version", "dev/nvidiactl"} {
		if _, err := os.Stat(filepath.Join(root, p)); err == nil {
			return true
		}
	}
	return false
}

// webkitGTKVersion reads the runtime WebKitGTK version, the library mygo
// loads, without touching GTK. The library stays loaded for mygo.
func webkitGTKVersion() ([3]int, bool) {
	lib, err := purego.Dlopen("libwebkitgtk-6.0.so.4", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil {
		return [3]int{}, false
	}
	var major, minor, micro func() uint32
	for name, fn := range map[string]any{
		"webkit_get_major_version": &major,
		"webkit_get_minor_version": &minor,
		"webkit_get_micro_version": &micro,
	} {
		sym, err := purego.Dlsym(lib, name)
		if err != nil || sym == 0 {
			return [3]int{}, false
		}
		purego.RegisterFunc(fn, sym)
	}
	return [3]int{int(major()), int(minor()), int(micro())}, true
}

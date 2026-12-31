//go:build linux && !android && (amd64 || arm64 || loong64)

package main

import (
	"maps"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo"
)

func TestDMABUFRenderer(t *testing.T) {
	runtimeDir := t.TempDir()
	l, err := net.Listen("unix", filepath.Join(runtimeDir, "wayland-1"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	os.WriteFile(filepath.Join(runtimeDir, "wayland-stale"), nil, 0o644)

	host := func(t *testing.T, files map[string]string) string {
		root := t.TempDir()
		for name, content := range files {
			p := filepath.Join(root, name)
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, []byte(content), 0o644)
		}
		return root
	}
	wayland := map[string]string{"WAYLAND_DISPLAY": "wayland-1", "XDG_RUNTIME_DIR": runtimeDir}
	with := func(env map[string]string, more ...string) map[string]string {
		e := map[string]string{}
		maps.Copy(e, env)
		for i := 0; i < len(more); i += 2 {
			e[more[i]] = more[i+1]
		}
		return e
	}
	nvidia := map[string]string{"sys/module/nvidia/version": "620.85.02"}
	version := func(v [3]int, ok bool) func() ([3]int, bool) {
		return func() ([3]int, bool) { return v, ok }
	}
	for _, c := range []struct {
		name    string
		env     map[string]string
		files   map[string]string
		version func() ([3]int, bool)
		want    mygo.DMABUFRenderer
	}{
		{"Mesa on Wayland stays auto", wayland, nil, version([3]int{2, 54, 6}, true), mygo.DMABUFRendererAuto},
		{"NVIDIA on Wayland with a newer WebKitGTK", wayland, nvidia, version([3]int{2, 56, 0}, true), mygo.DMABUFRendererOn},
		{"NVIDIA on Wayland with the floor WebKitGTK", wayland, nvidia, version([3]int{2, 54, 3}, true), mygo.DMABUFRendererOn},
		{"NVIDIA on Wayland with an older minor WebKitGTK", wayland, nvidia, version([3]int{2, 52, 9}, true), mygo.DMABUFRendererAuto},
		{"NVIDIA on Wayland with a just-older WebKitGTK", wayland, nvidia, version([3]int{2, 54, 2}, true), mygo.DMABUFRendererAuto},
		{"NVIDIA on Wayland with an unknown WebKitGTK", wayland, nvidia, version([3]int{}, false), mygo.DMABUFRendererAuto},
		{"NVIDIA on Wayland with GDK_BACKEND=wayland,x11", with(wayland, "GDK_BACKEND", "wayland,x11"), nvidia, version([3]int{2, 54, 6}, true), mygo.DMABUFRendererOn},
		{"NVIDIA with GDK_BACKEND=x11", with(wayland, "GDK_BACKEND", "x11"), nvidia, version([3]int{2, 54, 6}, true), mygo.DMABUFRendererAuto},
		{"NVIDIA on X11", map[string]string{"DISPLAY": ":0"}, nvidia, version([3]int{2, 54, 6}, true), mygo.DMABUFRendererAuto},
		{"NVIDIA with a stale Wayland socket", with(wayland, "WAYLAND_DISPLAY", "wayland-stale"), nvidia, version([3]int{2, 54, 6}, true), mygo.DMABUFRendererAuto},
		{"NVIDIA with software GL", with(wayland, "LIBGL_ALWAYS_SOFTWARE", "1"), nvidia, version([3]int{2, 54, 6}, true), mygo.DMABUFRendererAuto},
		{"NVIDIA with llvmpipe", with(wayland, "GALLIUM_DRIVER", "llvmpipe"), nvidia, version([3]int{2, 54, 6}, true), mygo.DMABUFRendererAuto},
		{"NVIDIA in Docker", wayland, map[string]string{"sys/module/nvidia/version": "620.85.02", ".dockerenv": ""}, version([3]int{2, 54, 6}, true), mygo.DMABUFRendererAuto},
		{"NVIDIA in Podman", wayland, map[string]string{"sys/module/nvidia/version": "620.85.02", "run/.containerenv": ""}, version([3]int{2, 54, 6}, true), mygo.DMABUFRendererAuto},
		{"NVIDIA in WSL", wayland, map[string]string{"sys/module/nvidia/version": "620.85.02", "dev/dxg": ""}, version([3]int{2, 54, 6}, true), mygo.DMABUFRendererAuto},
		{"NVIDIA in a QEMU virtual machine", wayland, map[string]string{"sys/module/nvidia/version": "620.85.02", "sys/class/dmi/id/sys_vendor": "QEMU\n"}, version([3]int{2, 54, 6}, true), mygo.DMABUFRendererAuto},
		{"NVIDIA on a laptop", wayland, map[string]string{"sys/module/nvidia/version": "620.85.02", "sys/class/dmi/id/sys_vendor": "Dell Inc.\n"}, version([3]int{2, 54, 6}, true), mygo.DMABUFRendererOn},
	} {
		t.Run(c.name, func(t *testing.T) {
			root := host(t, c.files)
			getenv := func(k string) string { return c.env[k] }
			if got := dmabufRenderer(getenv, root, c.version); got != c.want {
				t.Errorf("dmabufRenderer = %q, want %q", got, c.want)
			}
		})
	}
}

func TestWebkitGTKVersionSmoke(t *testing.T) {
	v, ok := webkitGTKVersion()
	if !ok {
		t.Skip("WebKitGTK 6.0 unavailable")
	}
	if v[0] < 2 || v[1] < 0 || v[2] < 0 {
		t.Fatalf("webkitGTKVersion = %v", v)
	}
	t.Logf("WebKitGTK %d.%d.%d", v[0], v[1], v[2])
}

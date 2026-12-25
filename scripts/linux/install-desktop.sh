#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
bin_src="${repo_root}/bin/capataz"
icon_src="${repo_root}/resources/icon.png"

if [[ ! -x "${bin_src}" ]]; then
    echo "Binary not found at ${bin_src}. Build it first with: GOTOOLCHAIN=auto just build" >&2
    exit 1
fi

data_home="${XDG_DATA_HOME:-${HOME}/.local/share}"
bin_dir="${XDG_BIN_HOME:-${HOME}/.local/bin}"
apps_dir="${data_home}/applications"
icon_dir="${data_home}/icons/hicolor/256x256/apps"

mkdir -p "${bin_dir}" "${apps_dir}" "${icon_dir}"
install -m 0755 "${bin_src}" "${bin_dir}/capataz"
if command -v magick >/dev/null 2>&1; then
    magick "${icon_src}" -resize 256x256 "${icon_dir}/capataz.png"
elif command -v convert >/dev/null 2>&1; then
    convert "${icon_src}" -resize 256x256 "${icon_dir}/capataz.png"
else
    install -m 0644 "${icon_src}" "${icon_dir}/capataz.png"
fi
chmod 0644 "${icon_dir}/capataz.png"

cat > "${apps_dir}/capataz.desktop" <<EOF
[Desktop Entry]
Type=Application
Name=Capataz
Comment=Desktop container for isolated web Services
Exec="${bin_dir}/capataz"
Icon=capataz
Terminal=false
Categories=Network;WebBrowser;Office;
StartupWMClass=capataz
EOF

if command -v update-desktop-database >/dev/null 2>&1; then
    update-desktop-database "${apps_dir}" >/dev/null 2>&1 || true
fi
if command -v gtk-update-icon-cache >/dev/null 2>&1; then
    gtk-update-icon-cache -f -t "${data_home}/icons/hicolor" >/dev/null 2>&1 || true
fi

echo "Installed Capataz to ${bin_dir}/capataz and ${apps_dir}/capataz.desktop"

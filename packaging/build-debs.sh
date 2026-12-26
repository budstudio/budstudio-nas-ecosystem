#!/usr/bin/env bash
# Build the NAS .deb packages without root.
#
# Produces one package per unit/module under dist/debs/:
#   nas-auth-helper, nas-core, nas-web, nas-module-runtime,
#   nas-network, nas-storage, nas-activity, nas-files, nas-transfers,
#   nas-integrations, nas-migrate
#
# Metadata, maintainer scripts and conffile lists come from the debhelper
# skeletons in packaging/debian/<pkg>/debian/. This script assembles the
# binary packages with dpkg-deb so it also works on hosts without debhelper.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

VERSION="${VERSION:-1.0.0}"
REVISION="${REVISION:-1}"
FULL_VERSION="${VERSION}-${REVISION}"
ARCH="${ARCH:-$(dpkg --print-architecture)}"
DIST_DIR="${DIST_DIR:-$ROOT/dist/debs}"
WORK_DIR="${WORK_DIR:-$ROOT/packaging/build/pkgs}"
BIN_DIR="$WORK_DIR/bin"
PKG_ROOT="$WORK_DIR/pkg"
SKEL_ROOT="$ROOT/packaging/debian"

# Use the repository toolchain when go is not on PATH.
if ! command -v go >/dev/null 2>&1 && [ -x "$ROOT/.toolchain/go/bin/go" ]; then
  export PATH="$ROOT/.toolchain/go/bin:$PATH"
fi
GO="${GO:-go}"
if ! command -v "$GO" >/dev/null 2>&1; then
  echo "build-debs: go toolchain not found (install Go 1.23+)" >&2
  exit 1
fi
if ! command -v dpkg-deb >/dev/null 2>&1; then
  echo "build-debs: dpkg-deb not found (install dpkg-dev)" >&2
  exit 1
fi

rm -rf "$WORK_DIR"
mkdir -p "$BIN_DIR" "$PKG_ROOT" "$DIST_DIR"
find "$DIST_DIR" -maxdepth 1 -type f -name 'nas-*.deb' -delete

echo "==> building Go binaries"
(
  cd "$ROOT"
  CGO_ENABLED=1 "$GO" build -trimpath -o "$BIN_DIR/nas-core" ./cmd/nas-core
  CGO_ENABLED=1 "$GO" build -trimpath -o "$BIN_DIR/nas-module" ./cmd/nas-module
  CGO_ENABLED=1 "$GO" build -trimpath -o "$BIN_DIR/nas-migrate" ./cmd/nas-migrate
)

echo "==> building nas-auth-helper (libpam0g-dev required)"
make -C "$ROOT/cmd/nas-auth-helper" BIN="$BIN_DIR/nas-auth-helper"

if [ "${SKIP_WEB_BUILD:-0}" != "1" ]; then
  echo "==> building web bundle"
  if ! command -v pnpm >/dev/null 2>&1; then
    echo "build-debs: pnpm not found (or set SKIP_WEB_BUILD=1 with a prebuilt web/dist)" >&2
    exit 1
  fi
  (cd "$ROOT/web" && pnpm build)
fi
if [ ! -f "$ROOT/web/dist/index.html" ]; then
  echo "build-debs: web/dist/index.html missing; run pnpm build in web/" >&2
  exit 1
fi

# ---------------------------------------------------------------------------
# staging helpers
# ---------------------------------------------------------------------------

NEW_PKGS=()

new_pkg() {
  local name="$1"
  local pkgdir="$PKG_ROOT/$name"
  local skel="$SKEL_ROOT/$name/debian"
  if [ ! -d "$skel" ]; then
    echo "build-debs: missing skeleton $skel" >&2
    exit 1
  fi
  rm -rf "$pkgdir"
  mkdir -p "$pkgdir/DEBIAN" "$pkgdir/usr/share/doc/$name"

  # Binary control = binary stanza from the skeleton plus source metadata
  # (Section/Priority/Maintainer), generated Version and concrete arch.
  awk -v ver="$FULL_VERSION" -v arch="$ARCH" '
    /^Package: / && !in_bin {
      in_bin = 1
      print src["Section"]
      print src["Priority"]
      print src["Maintainer"]
      print
      print "Version: " ver
      next
    }
    !in_bin && /^[A-Za-z0-9-]+:/ {
      key = $0
      sub(/:.*/, "", key)
      src[key] = $0
      next
    }
    in_bin && /^Architecture: any$/ { print "Architecture: " arch; next }
    in_bin { print }
  ' "$skel/control" > "$pkgdir/DEBIAN/control"
  chmod 0644 "$pkgdir/DEBIAN/control"

  local script
  for script in preinst postinst prerm postrm; do
    if [ -f "$skel/$script" ]; then
      sed -e '/^#DEBHELPER#$/d' "$skel/$script" > "$pkgdir/DEBIAN/$script"
      chmod 0755 "$pkgdir/DEBIAN/$script"
    fi
  done
  if [ -f "$skel/conffiles" ]; then
    cp "$skel/conffiles" "$pkgdir/DEBIAN/conffiles"
    chmod 0644 "$pkgdir/DEBIAN/conffiles"
  fi

  install -m 0644 "$skel/copyright" "$pkgdir/usr/share/doc/$name/copyright"
  gzip -9n -c "$skel/changelog" > "$pkgdir/usr/share/doc/$name/changelog.Debian.gz"
  chmod 0644 "$pkgdir/usr/share/doc/$name/changelog.Debian.gz"

  NEW_PKGS+=("$name")
}

stage_file() {
  local pkg="$1" src="$2" rel="$3" mode="${4:-0644}"
  install -D -m "$mode" "$src" "$PKG_ROOT/$pkg/$rel"
}

stage_tree() {
  local pkg="$1" src="$2" rel="$3"
  install -d -m 0755 "$PKG_ROOT/$pkg/$rel"
  cp -a "$src/." "$PKG_ROOT/$pkg/$rel/"
  chmod -R u=rwX,go=rX "$PKG_ROOT/$pkg/$rel"
}

finalize_pkg() {
  local name="$1"
  local pkgdir="$PKG_ROOT/$name"
  local pkg_arch out
  pkg_arch="$(awk '/^Architecture: /{print $2}' "$pkgdir/DEBIAN/control")"
  (
    cd "$pkgdir"
    find . -path ./DEBIAN -prune -o -type f -print \
      | sed 's#^\./##' \
      | LC_ALL=C sort \
      | xargs -r md5sum > DEBIAN/md5sums
  )
  chmod 0644 "$pkgdir/DEBIAN/md5sums"
  out="$DIST_DIR/${name}_${FULL_VERSION}_${pkg_arch}.deb"
  dpkg-deb --root-owner-group --build "$pkgdir" "$out" >/dev/null
  echo "    $(basename "$out")"
}

# ---------------------------------------------------------------------------
# nas-auth-helper
# ---------------------------------------------------------------------------
new_pkg nas-auth-helper
stage_file nas-auth-helper "$BIN_DIR/nas-auth-helper" usr/libexec/nas/nas-auth-helper 0755
stage_file nas-auth-helper "$ROOT/deploy/systemd/nas-auth-helper.service" usr/lib/systemd/system/nas-auth-helper.service
stage_file nas-auth-helper "$ROOT/deploy/systemd/nas-auth-helper.socket" usr/lib/systemd/system/nas-auth-helper.socket
stage_file nas-auth-helper "$ROOT/deploy/pam/relieve" etc/pam.d/relieve

# ---------------------------------------------------------------------------
# nas-core (gateway + SPA conffiles + nginx snippet)
# ---------------------------------------------------------------------------
new_pkg nas-core
stage_file nas-core "$BIN_DIR/nas-core" usr/libexec/nas/nas-core 0755
stage_file nas-core "$ROOT/deploy/systemd/nas-core.service" usr/lib/systemd/system/nas-core.service
stage_file nas-core "$ROOT/deploy/nginx/nas-proxy.conf" etc/nginx/openmediavault-webgui.d/nas-proxy.conf
stage_file nas-core "$ROOT/deploy/etc/permissions.json" etc/nas/permissions.json
stage_file nas-core "$ROOT/deploy/etc/branding.json" etc/nas/branding.json 0640
# Sticky group-writable /etc/nas: nas-core replaces branding.json atomically
# while root-owned manifests/policy cannot be unlinked by the service.
chmod 1775 "$PKG_ROOT/nas-core/etc/nas"
install -d -m 0750 "$PKG_ROOT/nas-core/etc/nas/branding"
install -d -m 0755 "$PKG_ROOT/nas-core/etc/nas/modules.d"

# ---------------------------------------------------------------------------
# nas-web (built SPA)
# ---------------------------------------------------------------------------
new_pkg nas-web
stage_tree nas-web "$ROOT/web/dist" usr/lib/nas/web

# ---------------------------------------------------------------------------
# nas-module-runtime
# ---------------------------------------------------------------------------
new_pkg nas-module-runtime
stage_file nas-module-runtime "$BIN_DIR/nas-module" usr/libexec/nas/nas-module 0755

# ---------------------------------------------------------------------------
# data modules
# ---------------------------------------------------------------------------
for id in network storage activity files transfers integrations; do
  pkg="nas-$id"
  new_pkg "$pkg"
  stage_file "$pkg" "$ROOT/deploy/systemd/nas-$id.service" "usr/lib/systemd/system/nas-$id.service"
  stage_file "$pkg" "$ROOT/deploy/etc/modules.d/$id.json" "etc/nas/modules.d/$id.json"
  case "$id" in
    activity|files|storage|transfers|integrations)
      stage_file "$pkg" "$ROOT/deploy/etc/$id.json" "etc/nas/$id.json"
      ;;
  esac
  if [ "$id" = "integrations" ]; then
    stage_file "$pkg" "$ROOT/deploy/etc/rclone.conf" etc/nas/rclone.conf 0640
  fi
done

# ---------------------------------------------------------------------------
# nas-migrate
# ---------------------------------------------------------------------------
new_pkg nas-migrate
stage_file nas-migrate "$BIN_DIR/nas-migrate" usr/bin/nas-migrate 0755

echo "==> packaging .deb files"
for pkg in "${NEW_PKGS[@]}"; do
  finalize_pkg "$pkg"
done

(
  cd "$DIST_DIR"
  sha256sum nas-*.deb > SHA256SUMS
)

echo "==> done: $(find "$DIST_DIR" -maxdepth 1 -name 'nas-*.deb' | wc -l) packages in $DIST_DIR"

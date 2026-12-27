#!/usr/bin/env bash
# WHCMS installer: downloads a release, verifies it and runs `whcms install`.
#
#   curl -fsSL https://raw.githubusercontent.com/tsdlamongan/whcms/main/scripts/install.sh \
#     | sudo bash -s -- --domain billing.example.com --email admin@example.com
#
# Options are passed to `whcms install` (see `whcms install --help`).
# WHCMS_VERSION selects a release tag, the default is the latest release.
# WHCMS_HOME selects the install directory, the default is ~/.whcms.
set -euo pipefail

die() {
	echo "install.sh: $*" >&2
	exit 1
}

main() {
	local arch base tmp archive
	[ "$(uname -s)" = Linux ] || die "only Linux is supported"
	[ "$(id -u)" -eq 0 ] || die "run this as root, for example with sudo"
	for tool in curl tar sha256sum; do
		command -v "$tool" >/dev/null || die "$tool is required"
	done
	case "$(uname -m)" in
	x86_64) arch=amd64 ;;
	aarch64 | arm64) arch=arm64 ;;
	*) die "unsupported architecture $(uname -m)" ;;
	esac

	base="${WHCMS_RELEASES_URL:-https://github.com/tsdlamongan/whcms/releases}"
	case "${WHCMS_VERSION:-latest}" in
	latest) base="$base/latest/download" ;;
	*) base="$base/download/v${WHCMS_VERSION#v}" ;;
	esac
	archive="whcms-linux-$arch.tar.gz"

	tmp="$(mktemp -d)"
	# shellcheck disable=SC2064 # tmp is local, expand it now
	trap "rm -rf '$tmp'" EXIT
	echo "Downloading $base/$archive"
	curl -fsSL "$base/$archive" -o "$tmp/$archive"
	curl -fsSL "$base/checksums.txt" -o "$tmp/checksums.txt"
	(cd "$tmp" && grep " $archive\$" checksums.txt | sha256sum -c --quiet -) || die "checksum verification failed"
	mkdir "$tmp/release"
	tar -xzf "$tmp/$archive" -C "$tmp/release"

	# Under `curl | bash` stdin is this script, so ask the questions on the terminal.
	if (: </dev/tty) 2>/dev/null; then
		"$tmp/release/whcms" install "$@" </dev/tty
	else
		"$tmp/release/whcms" install "$@"
	fi
}

# On the last line, so that a partial download runs nothing.
main "$@"

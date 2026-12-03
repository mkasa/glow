#!/bin/bash
# Print the Homebrew formula for mkasa/homebrew-tap (Formula/glow.rb).
# Usage: scripts/homebrew-formula.sh <tag> <SHA256SUMS file>
set -euo pipefail

tag="$1"
sums="$2"
base="https://github.com/mkasa/glow/releases/download/${tag}"

sha() {
  local s
  s="$(awk -v f="$1" '$2 == f || $2 == "*" f { print $1 }' "$sums")"
  if [ -z "$s" ]; then
    echo "homebrew-formula.sh: no checksum for $1 in $sums" >&2
    exit 1
  fi
  echo "$s"
}

# Fail early: errors inside the heredoc below would not stop the script.
for f in glow-darwin-arm64 glow-darwin-amd64 glow-linux-arm64 glow-linux-amd64; do
  sha "$f.tar.gz" >/dev/null
done

cat <<RUBY
class Glow < Formula
  desc "Render markdown on the CLI, with pizzazz! (mkasa fork)"
  homepage "https://github.com/mkasa/glow"
  version "${tag#v}"
  license "MIT"

  on_macos do
    on_arm do
      url "${base}/glow-darwin-arm64.tar.gz"
      sha256 "$(sha glow-darwin-arm64.tar.gz)"
    end
    on_intel do
      url "${base}/glow-darwin-amd64.tar.gz"
      sha256 "$(sha glow-darwin-amd64.tar.gz)"
    end
  end

  on_linux do
    on_arm do
      url "${base}/glow-linux-arm64.tar.gz"
      sha256 "$(sha glow-linux-arm64.tar.gz)"
    end
    on_intel do
      url "${base}/glow-linux-amd64.tar.gz"
      sha256 "$(sha glow-linux-amd64.tar.gz)"
    end
  end

  def install
    bin.install "glow"
  end

  test do
    assert_match "glow version #{version}", shell_output("#{bin}/glow --version")
  end
end
RUBY

#!/usr/bin/env bash
# Shared dependency checks for kind scripts on macOS.
# Source this file; do not execute directly.

kind_test_path_setup() {
  export PATH="${HOME}/go/bin:${HOME}/.rd/bin:/opt/homebrew/bin:/usr/local/bin:${PATH}"
}

kind_test_require() {
  kind_test_path_setup

  local missing=()
  local bin
  for bin in "$@"; do
    if ! command -v "$bin" >/dev/null 2>&1; then
      missing+=("$bin")
    fi
  done

  if ((${#missing[@]} == 0)); then
    return 0
  fi

  echo "Missing dependencies: ${missing[*]}" >&2
  echo "" >&2
  for bin in "${missing[@]}"; do
    case "$bin" in
      kind)
        echo "  kind (v0.32.0+ recommended for Kubernetes 1.36):" >&2
        echo "    go install sigs.k8s.io/kind@v0.32.0" >&2
        echo "    # or: /opt/homebrew/bin/brew install kind" >&2
        echo "    # ensure ~/go/bin is on PATH" >&2
        ;;
      kubectl)
        echo "  kubectl:" >&2
        echo "    /opt/homebrew/bin/brew install kubectl" >&2
        echo "    # or install via Rancher Desktop / Docker Desktop" >&2
        ;;
      docker)
        echo "  docker:" >&2
        echo "    Install Rancher Desktop or Docker Desktop, then start it." >&2
        ;;
      curl)
        echo "  curl: should be preinstalled on macOS" >&2
        ;;
    esac
  done
  return 1
}

kind_test_require_docker_running() {
  if docker info >/dev/null 2>&1; then
    return 0
  fi
  echo "Docker daemon is not running." >&2
  echo "Start Rancher Desktop or Docker Desktop, wait until 'docker info' works, then retry." >&2
  return 1
}

# kindest/node:v1.36.x uses containerd config version 4.
# kind load fails with older CLIs: "unknown containerd config version: 4".
kind_test_require_kind_version() {
  local min_major=0
  local min_minor=32
  local version
  version="$(kind version 2>/dev/null | awk '{print $2}' | sed 's/^v//')"
  if [[ -z "$version" ]]; then
    echo "Unable to determine kind version." >&2
    return 1
  fi

  local major minor
  major="$(echo "$version" | cut -d. -f1)"
  minor="$(echo "$version" | cut -d. -f2)"
  if (( major < min_major )) || { (( major == min_major )) && (( minor < min_minor )); }; then
    echo "kind v${version} is too old for Kubernetes 1.36 node images." >&2
    echo "kind load fails with: unknown containerd config version: 4" >&2
    echo "Upgrade:" >&2
    echo "  go install sigs.k8s.io/kind@v0.32.0" >&2
    echo "  export PATH=\"\$HOME/go/bin:\$PATH\"" >&2
    echo "  kind version   # expect v0.32.0+" >&2
    return 1
  fi
  return 0
}

kind_test_cluster_exists() {
  local cluster_name="$1"
  kind get clusters 2>/dev/null | grep -Fxq "$cluster_name"
}

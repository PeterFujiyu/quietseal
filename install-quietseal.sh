#!/usr/bin/env bash
set -euo pipefail
umask 077

repo=PeterFujiyu/quietseal
base="$HOME/.local/bin"
dest="$base/quietseal"
config_path=true
action=install
purge=ask

die() { printf 'quietseal installer: %s\n' "$*" >&2; exit 1; }
usage() { printf '%s\n' 'Usage: bash install-quietseal.sh [install|update] [--no-path]' '       quietseal-manager uninstall [--purge|--nopurge]'; }
case "${1:-}" in
  install|update|uninstall) action=$1; shift ;;
  --help|-h) usage; exit 0 ;;
esac
case "${1:-}" in
  --no-path) [ "$action" != uninstall ] || die "--no-path requires install or update"; config_path=false; shift ;;
  --purge) [ "$action" = uninstall ] || die "--purge requires uninstall"; purge=true; shift ;;
  --nopurge) [ "$action" = uninstall ] || die "--nopurge requires uninstall"; purge=false; shift ;;
esac
[ "$#" -eq 0 ] || die 'unknown option; see --help'
case "$HOME" in /) die 'invalid HOME' ;; /*) ;; *) die 'HOME must be absolute' ;; esac
marker="$dest/.installed-by-quietseal"
start_marker='# quietseal installer: PATH'
end_marker='# quietseal installer: END PATH'

exact_link() {
  [ -L "$1" ] && [ "$(readlink "$1")" = "$2" ]
}
remove_path() {
  local file=$1 tmp
  [ -f "$file" ] && grep -Fqx "$start_marker" "$file" && grep -Fqx "$end_marker" "$file" || return 0
  tmp=$(mktemp "$dest/.rc.XXXXXX")
  if ! awk -v b="$start_marker" -v e="$end_marker" '
    !inblock && $0==b {inblock=1; saved=$0 ORS; next}
    inblock && $0==e {inblock=0; saved=""; next}
    inblock {saved=saved $0 ORS; next}
    {print}
    END {if(inblock) printf "%s",saved}
  ' "$file" > "$tmp" || ! cat "$tmp" > "$file"; then
    rm -f -- "$tmp"
    die "could not update shell configuration: $file"
  fi
  rm -f -- "$tmp"
}

purge_user_state() {
  local state_root=${QUIETSEAL_HOME:-}
  if [ -z "$state_root" ]; then
    case "$(uname -s)" in
      Darwin) state_root="$HOME/Library/Application Support/quietseal" ;;
      Linux) state_root="${XDG_CONFIG_HOME:-$HOME/.config}/quietseal" ;;
      *) die 'cannot determine the user state location' ;;
    esac
  fi
  case "$state_root" in /|/*/../*|*/..|*/../) die 'unsafe QuietSeal state path' ;; /*) ;; *) die 'QuietSeal state path must be absolute' ;; esac
  state_root=${state_root%/}
  local dir="$state_root/user"
  [ ! -L "$state_root" ] && [ ! -L "$dir" ] || die 'refusing to purge symlinked state'
  [ ! -e "$state_root" ] || { [ -d "$state_root" ] && [ -O "$state_root" ]; } || die 'state root must be owned by this user'
  [ ! -e "$dir" ] || { [ -d "$dir" ] && [ -O "$dir" ]; } || die 'user state must be owned by this user'
  if [ -e "$dir/pair.json" ] || [ -L "$dir/pair.json" ]; then
    [ -f "$dir/pair.json" ] && [ -O "$dir/pair.json" ] && [ ! -L "$dir/pair.json" ] ||
      die 'refusing to purge an unmanaged state file'
    rm -- "$dir/pair.json"
  fi
  rmdir "$dir" 2>/dev/null || true
  rmdir "$state_root" 2>/dev/null || true
  printf '%s\n' 'Local user pairing state removed. Agent keys and your own files were left in place.'
}

if [ "$action" = uninstall ]; then
  if [ "$purge" = ask ]; then
    purge=false
    if [ -t 0 ]; then
      printf 'Remove all local user pairings and agent settings? [y/N] ' >&2
      answer=
      IFS= read -r answer || true
      case "$answer" in y|Y|yes|Yes|YES) purge=true ;; esac
    else
      printf '%s\n' 'Non-interactive uninstall: keeping user settings (use --purge to remove).' >&2
    fi
  fi
  if "$purge" && [ ! -e "$marker" ] && [ ! -L "$marker" ]; then
    purge_user_state
    exit 0
  fi
  [ -d "$dest" ] && [ ! -L "$dest" ] && [ -f "$marker" ] && [ ! -L "$marker" ] ||
    die 'no managed QuietSeal installation found'
  mkdir "$dest/.install-lock" 2>/dev/null || die 'another install, update or uninstall is in progress'
  trap 'rmdir "$dest/.install-lock" 2>/dev/null || true' EXIT
  for f in "${ZDOTDIR:-$HOME}/.zshrc" "$HOME/.zshrc" "$HOME/.bashrc" "$HOME/.bash_profile" "$HOME/.bash_login" "$HOME/.profile"; do
    remove_path "$f"
  done
  if exact_link "$base/qs" quietseal/quietseal; then rm -- "$base/qs"; fi
  if exact_link "$base/quietseal-manager" quietseal/quietseal-manager; then rm -- "$base/quietseal-manager"; fi
  rm -f -- "$dest/quietseal" "$dest/agent.invite" "$dest/quietseal-manager" "$marker"
  rmdir "$dest/.install-lock"
  rmdir "$dest" 2>/dev/null || true
  if "$purge"; then
    purge_user_state
    printf '%s\n' 'QuietSeal uninstalled. Open a new terminal to refresh PATH.'
    exit 0
  fi
  printf '%s\n' 'QuietSeal uninstalled. Pairing state kept. Open a new terminal to refresh PATH.'
  exit 0
fi

if [ "$action" = update ]; then
  [ -f "$marker" ] && [ ! -L "$marker" ] || die 'run install before update'
fi
self=${BASH_SOURCE[0]}
[ -f "$self" ] && [ -r "$self" ] || die 'save the installer to a file before running it'

for cmd in gh awk shasum mktemp; do
  command -v "$cmd" >/dev/null 2>&1 || die "missing dependency: $cmd"
done

system=$(uname -s)
arch=$(uname -m)
if [ "$system" = Darwin ] && [ "$arch" = x86_64 ] &&
   [ "$(sysctl -in sysctl.proc_translated 2>/dev/null || true)" = 1 ]; then
  arch=arm64
fi
case "$system/$arch" in
  Darwin/arm64) target=darwin-arm64 ;;
  Darwin/x86_64) target=darwin-amd64 ;;
  Linux/x86_64) target=linux-amd64 ;;
  *) die "no release for $system/$arch" ;;
esac

export GH_PROMPT_DISABLED=1
if ! tag=$(gh release view -R "$repo" --json tagName,isDraft,isPrerelease \
  --jq 'select(.isDraft == false and .isPrerelease == false) | .tagName'); then
  die "cannot access $repo; run gh auth login and check repository access"
fi
case "$tag" in v[0-9]*) ;; *) die 'no stable release was found' ;; esac
case "$tag" in *[!A-Za-z0-9._-]*) die 'invalid release tag' ;; esac


[ ! -L "$dest" ] || die "installation directory is a symlink: $dest"
if [ -e "$dest" ] && [ ! -d "$dest" ]; then die "installation path already exists: $dest"; fi
mkdir -p "$dest"
mkdir "$dest/.install-lock" 2>/dev/null || die 'another install, update or uninstall is in progress'
stage=
cleanup() { if [ -n "$stage" ]; then rm -rf -- "$stage"; fi; rmdir "$dest/.install-lock" 2>/dev/null || true; }
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP
[ ! -L "$marker" ] || die 'invalid installation marker'
for f in quietseal agent.invite quietseal-manager; do
  [ ! -L "$dest/$f" ] || die "refusing to replace a symlink: $dest/$f"
  if [ -e "$dest/$f" ] && { [ ! -f "$dest/$f" ] || [ ! -f "$dest/.installed-by-quietseal" ]; }; then
    die "refusing to replace an unmanaged file: $dest/$f"
  fi
done
stage=$(mktemp -d "$dest/.install.XXXXXX")

binary="quietseal-$target"
download_asset() {
  gh release download "$tag" -R "$repo" -p "$1" -O "$2" || die "failed to download $1"
}
verify_asset() {
  local name=$1 path=$2 expected actual
  expected=$(awk -v n="$name" '$2 == n {a=$1; seen++} END {if (seen != 1) exit 1; print a}' "$stage/SHA256SUMS") ||
    die "missing or duplicate SHA-256 for $name"
  [[ "$expected" =~ ^[0-9a-fA-F]{64}$ ]] || die 'invalid SHA-256 manifest'
  actual=$(shasum -a 256 "$path" | awk '{print $1}')
  [ "$actual" = "$(printf '%s' "$expected" | tr '[:upper:]' '[:lower:]')" ] ||
    die 'SHA-256 mismatch; existing installation kept'
}
case "$tag" in
  v0.1.0|v0.1.1)
    download_asset "QuietSeal-$tag.tar.gz" "$stage/release.tar.gz"
    tar -xOzf "$stage/release.tar.gz" SHA256SUMS > "$stage/SHA256SUMS"
    tar -xOzf "$stage/release.tar.gz" "$binary" > "$stage/quietseal"
    tar -xOzf "$stage/release.tar.gz" agent.invite > "$stage/agent.invite"
    cp -- "$self" "$stage/quietseal-manager"
    ;;
  *)
    download_asset SHA256SUMS "$stage/SHA256SUMS"
    download_asset "$binary" "$stage/quietseal"
    download_asset agent.invite "$stage/agent.invite"
    download_asset install-quietseal.sh "$stage/quietseal-manager"
    verify_asset agent.invite "$stage/agent.invite"
    verify_asset install-quietseal.sh "$stage/quietseal-manager"
    ;;
esac
verify_asset "$binary" "$stage/quietseal"
chmod 700 "$stage/quietseal" "$stage/quietseal-manager"
"$stage/quietseal" --help >/dev/null || die 'downloaded executable failed its smoke check'
"$stage/quietseal" token show --in "$stage/agent.invite" >/dev/null 2>"$stage/invite-check" ||
  die 'invalid pairing invite; existing installation kept'
# The marker reserves these two files for later installs. It stores no secrets.
printf '%s\n' "$tag" > "$stage/.installed-by-quietseal"
mv -f "$stage/.installed-by-quietseal" "$dest/.installed-by-quietseal"
mv -f "$stage/quietseal" "$dest/quietseal"
mv -f "$stage/agent.invite" "$dest/agent.invite"
mv -f "$stage/quietseal-manager" "$dest/quietseal-manager"

append_path() {
  local file=$1
  # Respect ordinary symlinked dotfiles, but do not write dangling links or special files.
  if [ -L "$file" ] && [ ! -f "$file" ]; then
    printf 'Skipped unsupported shell configuration: %s\n' "$file" >&2
    return
  fi
  if [ -e "$file" ] && [ ! -f "$file" ]; then
    printf 'Skipped unsupported shell configuration: %s\n' "$file" >&2
    return
  fi
  if [ -f "$file" ] && grep -Fqx '# quietseal installer: PATH' "$file"; then return; fi
  cat >> "$file" <<'PATH_BLOCK'

# quietseal installer: PATH
case ":${PATH:-}:" in
  *":$HOME/.local/bin/quietseal:"*) ;;
  *) export PATH="$HOME/.local/bin/quietseal${PATH:+:$PATH}" ;;
esac
# quietseal installer: END PATH
PATH_BLOCK
}

if "$config_path"; then
  if ! exact_link "$base/quietseal-manager" quietseal/quietseal-manager; then
    if [ ! -e "$base/quietseal-manager" ] && [ ! -L "$base/quietseal-manager" ]; then
      ln -s quietseal/quietseal-manager "$base/quietseal-manager"
    else
      printf '%s\n' 'Existing quietseal-manager shortcut kept.' >&2
    fi
  fi
  case ":${PATH:-}:" in
    *":$base:"*)
      # The name 'quietseal' at this level is the directory, so use 'qs'.
      if [ -L "$base/qs" ] && [ "$(readlink "$base/qs")" = 'quietseal/quietseal' ]; then
        :
      elif [ ! -e "$base/qs" ] && [ ! -L "$base/qs" ]; then
        ln -s quietseal/quietseal "$base/qs" ||
          printf '%s\n' "Could not add qs shortcut; the quietseal command is still installed." >&2
      else
        printf '%s\n' 'Existing qs kept; use the quietseal command.' >&2
      fi ;;
  esac
  case ":${PATH:-}:" in
    *":$dest:"*) ;;
    *)
      local_shell=${SHELL:-}
      case "${local_shell##*/}" in
        zsh) append_path "${ZDOTDIR:-$HOME}/.zshrc" ;;
        bash)
          append_path "$HOME/.bashrc"
          profile="$HOME/.bash_profile"
          for f in "$HOME/.bash_profile" "$HOME/.bash_login" "$HOME/.profile"; do
            if [ -e "$f" ] || [ -L "$f" ]; then profile="$f"; break; fi
          done
          append_path "$profile"
          ;;
        *) printf '%s\n' 'Add $HOME/.local/bin/quietseal to your shell PATH.' >&2 ;;
      esac ;;
  esac
fi

printf 'Installed QuietSeal %s at %s\n' "$tag" "$dest/quietseal"
printf 'Pairing invite: %s\n' "$dest/agent.invite"
printf '%s\n' 'Manage: quietseal-manager update | quietseal-manager uninstall'
if "$config_path"; then
  printf '%s\n' 'Open a new terminal, or run: export PATH="$HOME/.local/bin/quietseal:$PATH"'
fi

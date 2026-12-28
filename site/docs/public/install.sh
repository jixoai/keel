#!/bin/sh
# Keel one-line installer for macOS and Linux.
#
#   curl -fsSL https://keel.jixoai.com/install.sh | sh
#
# The script is versionless: it resolves the latest vX.Y.Z release, downloads
# the matching keel archive and SHA256SUMS.txt through the same optional
# mirror, verifies SHA-256 before extracting, checks the binary's reported
# version, and only then installs to a user-level location:
#
#   macOS:   runs the verified binary with `install --no-open --force`
#            (creates $HOME/Applications/Keel.app and the ~/.local/bin/keel shim)
#   Linux:   atomically places the binary at $HOME/.local/bin/keel
#
# No sudo, no system directories, no interactive prompt. A failure at any step
# leaves an existing install untouched.
#
# Environment (all optional):
#   KEEL_INSTALL_MIRROR/KEEL_UPDATE_MIRROR/KEEL_DOWNLOAD_MIRROR/KEEL_GH_PROXY
#       GitHub acceleration mirror: a prefix (https://mirror.example/) or a
#       {url} template (https://mirror.example/fetch?url={url}). GitHub hosts
#       only; plain HTTP is accepted only for loopback.
#   KEEL_INSTALL_BASE
#       Self-hosted repository base with the GitHub releases layout, e.g.
#       https://mirror.example/jixoai/keel (uses <base>/releases/latest and
#       <base>/releases/download/<tag>/<asset>).
#   KEEL_INSTALL_MANIFEST (or KEEL_UPDATE_MANIFEST)
#       Explicit release page or latest.json manifest URL.
#   KEEL_INSTALL_DRY_RUN=1
#       Run discovery, download, checksum, archive and version checks, print
#       the planned install, and modify nothing.
#   KEEL_INSTALL_OS / KEEL_INSTALL_ARCH
#       Test/CI overrides for uname detection (darwin|linux; amd64|arm64).
set -eu
set -f
LC_ALL=C
export LC_ALL

DEFAULT_MANIFEST='https://github.com/jixoai/keel/releases/latest'
MAX_MANIFEST_BYTES=8388608
MAX_SUMS_BYTES=1048576
MAX_ARCHIVE_BYTES=536870912
MAX_REDIRECTS=5

TMP_DIR=''
STAGE_FILE=''
WORK_DIR=''
HTTP_STATUS=''
HTTP_FINAL_URL=''
TAG=''
VERSION=''
BINARY_SHA=''
OS=''
ARCH=''
EXPECTED_SHA=''
MANIFEST=''
DOWNLOAD_BASE=''
REF_TAG=''
REF_REASON=''

log() { printf '%s\n' "$*"; }
warn() { printf 'keel-install: %s\n' "$*" >&2; }
die() { printf 'keel-install: error: %s\n' "$*" >&2; exit 1; }

cleanup() {
  if [ -n "${STAGE_FILE:-}" ]; then
    rm -f -- "$STAGE_FILE" 2>/dev/null || true
  fi
  if [ -n "${TMP_DIR:-}" ] && [ -d "$TMP_DIR" ]; then
    rm -rf -- "$TMP_DIR" 2>/dev/null || true
  fi
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
trap 'exit 129' HUP

require_cmd() {
  command -v "$1" >/dev/null 2>&1 || die "required command not found: $1"
}

# ---------------------------------------------------------------------------
# URL policy
# ---------------------------------------------------------------------------

# url_host URL -> prints the lowercased host, fails for a malformed URL.
url_host() {
  _uh_url=$1
  case "$_uh_url" in
    *://*) _uh_rest=${_uh_url#*://} ;;
    *) return 1 ;;
  esac
  case "$_uh_rest" in
    ''|/*) return 1 ;;
  esac
  _uh_hostport=${_uh_rest%%[/?#]*}
  _uh_hostport=${_uh_hostport##*@}
  case "$_uh_hostport" in
    \[*\]) _uh_host=${_uh_hostport#\[}; _uh_host=${_uh_host%\]} ;;
    \[*\]:*) _uh_host=${_uh_hostport#\[}; _uh_host=${_uh_host%%\]:*} ;;
    *:*) _uh_host=${_uh_hostport%:*} ;;
    *) _uh_host=$_uh_hostport ;;
  esac
  [ -n "$_uh_host" ] || return 1
  printf '%s' "$_uh_host" | tr '[:upper:]' '[:lower:]'
}

# validate_url URL returns 0 for HTTPS, or loopback HTTP (localhost / 127.0.0.1
# / ::1); every other URL is refused.
validate_url() {
  _vu_url=$1
  [ -n "$_vu_url" ] || return 1
  case "$_vu_url" in
    *\\*) return 1 ;;
    *'
'*) return 1 ;;
  esac
  if printf '%s' "$_vu_url" | grep -q '[[:space:]]'; then
    return 1
  fi
  _vu_scheme=$(printf '%s' "${_vu_url%%://*}" | tr '[:upper:]' '[:lower:]')
  _vu_host=$(url_host "$_vu_url") || return 1
  case "$_vu_scheme" in
    https) return 0 ;;
    http)
      case "$_vu_host" in
        localhost|127.0.0.1|::1) return 0 ;;
      esac
      ;;
  esac
  return 1
}

# redact_url URL keeps the failing request identifiable without echoing query
# tokens or userinfo.
redact_url() {
  _ru_url=$1
  _ru_base=${_ru_url%%\?*}
  _ru_base=${_ru_base%%#*}
  case "$_ru_base" in
    *://*@*)
      _ru_scheme=${_ru_base%%://*}
      _ru_rest=${_ru_base#*://}
      _ru_base="${_ru_scheme}://${_ru_rest##*@}"
      ;;
  esac
  case "$_ru_url" in
    *\?*) printf '%s?redacted' "$_ru_base" ;;
    *) printf '%s' "$_ru_base" ;;
  esac
}

# url_encode STRING percent-encodes every byte except unreserved characters
# (A-Z a-z 0-9 . _ ~ -), matching Go's url.QueryEscape for URLs without spaces.
url_encode() {
  LC_ALL=C awk -v s="$1" 'BEGIN {
    for (i = 1; i < 256; i++) ord[sprintf("%c", i)] = i
    n = length(s)
    out = ""
    for (i = 1; i <= n; i++) {
      c = substr(s, i, 1)
      if (c ~ /^[A-Za-z0-9._~-]$/) {
        out = out c
      } else {
        code = ord[c]
        if (code == "") code = 63
        out = out sprintf("%%%02X", code)
      }
    }
    printf "%s", out
  }'
}

mirror_value() {
  if [ -n "${KEEL_INSTALL_MIRROR:-}" ]; then
    printf '%s' "$KEEL_INSTALL_MIRROR"
    return 0
  fi
  if [ -n "${KEEL_UPDATE_MIRROR:-}" ]; then
    printf '%s' "$KEEL_UPDATE_MIRROR"
    return 0
  fi
  if [ -n "${KEEL_DOWNLOAD_MIRROR:-}" ]; then
    printf '%s' "$KEEL_DOWNLOAD_MIRROR"
    return 0
  fi
  if [ -n "${KEEL_GH_PROXY:-}" ]; then
    printf '%s' "$KEEL_GH_PROXY"
    return 0
  fi
  printf ''
}

is_github_url() {
  _ig_host=$(url_host "$1") || return 1
  case "$_ig_host" in
    github.com|api.github.com|codeload.github.com|objects.githubusercontent.com|raw.githubusercontent.com)
      return 0
      ;;
  esac
  return 1
}

# rewrite_url URL applies the configured mirror to GitHub hosts only. A prefix
# mirror is idempotent; a {url} template URL-escapes the target.
rewrite_url() {
  _rw_url=$1
  _rw_mirror=$(mirror_value)
  if [ -z "$_rw_mirror" ] || ! is_github_url "$_rw_url"; then
    printf '%s' "$_rw_url"
    return 0
  fi
  case "$_rw_mirror" in
    *'{url}'*)
      _rw_enc=$(url_encode "$_rw_url")
      printf '%s%s%s' "${_rw_mirror%%\{url\}*}" "$_rw_enc" "${_rw_mirror#*\{url\}}"
      return 0
      ;;
  esac
  _rw_prefix=$_rw_mirror
  while :; do
    case "$_rw_prefix" in
      */) _rw_prefix=${_rw_prefix%/} ;;
      *) break ;;
    esac
  done
  [ -n "$_rw_prefix" ] || {
    printf '%s' "$_rw_url"
    return 0
  }
  case "$_rw_url" in
    "$_rw_prefix"|"$_rw_prefix"/*) printf '%s' "$_rw_url" ;;
    *) printf '%s/%s' "$_rw_prefix" "$_rw_url" ;;
  esac
}

# resolve_url BASE REF resolves a redirect Location against the request URL.
resolve_url() {
  _rs_base=$1
  _rs_ref=$2
  case "$_rs_ref" in
    https://*|http://*) printf '%s' "$_rs_ref"; return 0 ;;
  esac
  _rs_scheme=${_rs_base%%://*}
  _rs_rest=${_rs_base#*://}
  _rs_hostport=${_rs_rest%%[/?#]*}
  case "$_rs_ref" in
    //*) printf '%s://%s' "$_rs_scheme" "${_rs_ref#//}"; return 0 ;;
    /*) printf '%s://%s%s' "$_rs_scheme" "$_rs_hostport" "$_rs_ref"; return 0 ;;
    \?*)
      _rs_qpath=${_rs_rest#"$_rs_hostport"}
      _rs_qpath=${_rs_qpath%%#*}
      case "$_rs_qpath" in
        ''|/*) ;;
        *) _rs_qpath=/$_rs_qpath ;;
      esac
      printf '%s://%s%s%s' "$_rs_scheme" "$_rs_hostport" "$_rs_qpath" "$_rs_ref"
      return 0
      ;;
    \#*)
      _rs_qpath=${_rs_rest#"$_rs_hostport"}
      printf '%s://%s%s%s' "$_rs_scheme" "$_rs_hostport" "$_rs_qpath" "$_rs_ref"
      return 0
      ;;
  esac
  _rs_path=${_rs_rest#"$_rs_hostport"}
  _rs_path=${_rs_path%%\?*}
  _rs_path=${_rs_path%%#*}
  case "$_rs_path" in
    */*) _rs_dir=${_rs_path%/*}/ ;;
    *) _rs_dir=/ ;;
  esac
  printf '%s://%s%s%s' "$_rs_scheme" "$_rs_hostport" "$_rs_dir" "$_rs_ref"
}

# ---------------------------------------------------------------------------
# HTTP
# ---------------------------------------------------------------------------

# http_fetch LOGICAL_URL OUT_FILE MAX_BYTES follows at most MAX_REDIRECTS
# redirects manually so every hop is URL-validated and rewritten through the
# mirror. Sets HTTP_STATUS and HTTP_FINAL_URL. Dies on transport failure.
http_fetch() {
  _hf_url=$1
  _hf_out=$2
  _hf_max=$3
  _hf_headers="$_hf_out.headers"
  _hf_curlerr="$_hf_out.curlerr"
  _hf_hops=0
  while :; do
    _hf_request=$(rewrite_url "$_hf_url")
    validate_url "$_hf_request" || die "refusing insecure or invalid URL: $(redact_url "$_hf_request")"
    : > "$_hf_out"
    : > "$_hf_headers"
    _hf_code=$(curl -sS --proto '=https,http' --connect-timeout 20 --max-time 1800 \
      --max-filesize "$_hf_max" -D "$_hf_headers" -o "$_hf_out" -w '%{http_code}' \
      "$_hf_request" 2>"$_hf_curlerr") || {
      _hf_err=$(tr '\n' ' ' < "$_hf_curlerr" 2>/dev/null || true)
      die "download failed: $(redact_url "$_hf_request"): $_hf_err"
    }
    case "$_hf_code" in
      301|302|303|307|308)
        [ "$_hf_hops" -lt "$MAX_REDIRECTS" ] || die "too many redirects for $(redact_url "$_hf_request")"
        _hf_loc=$(sed -n 's/^[Ll][Oo][Cc][Aa][Tt][Ii][Oo][Nn]:[[:space:]]*//p' "$_hf_headers" | tr -d '\r' | tail -n 1)
        _hf_loc=$(printf '%s' "$_hf_loc" | sed 's/^[[:space:]]*//; s/[[:space:]]*$//')
        [ -n "$_hf_loc" ] || die "redirect without Location header from $(redact_url "$_hf_request")"
        _hf_url=$(resolve_url "$_hf_request" "$_hf_loc")
        _hf_hops=$((_hf_hops + 1))
        ;;
      *)
        HTTP_STATUS=$_hf_code
        HTTP_FINAL_URL=$_hf_request
        break
        ;;
    esac
  done
  if [ "$HTTP_STATUS" = 200 ]; then
    _hf_size=$(wc -c < "$_hf_out" | tr -d ' ')
    [ "$_hf_size" -le "$_hf_max" ] || die "response from $(redact_url "$_hf_request") exceeds $_hf_max bytes"
  fi
  return 0
}

# http_try_get LOGICAL_URL OUT_FILE MAX_BYTES is one GET without following
# redirects; a transport failure or non-200 status is not fatal (the release
# page still answers). An invalid URL or an oversized body is fatal.
http_try_get() {
  _tg_url=$1
  _tg_out=$2
  _tg_max=$3
  _tg_request=$(rewrite_url "$_tg_url")
  validate_url "$_tg_request" || die "refusing insecure or invalid URL: $(redact_url "$_tg_request")"
  HTTP_STATUS=000
  HTTP_FINAL_URL=$_tg_request
  : > "$_tg_out"
  _tg_rc=0
  _tg_code=$(curl -sS --proto '=https,http' --connect-timeout 20 --max-time 120 \
    --max-filesize "$_tg_max" -D "$_tg_out.headers" -o "$_tg_out" -w '%{http_code}' \
    "$_tg_request" 2>"$_tg_out.curlerr") || _tg_rc=$?
  if [ "$_tg_rc" -ne 0 ]; then
    if [ "$_tg_rc" -eq 63 ]; then
      die "response from $(redact_url "$_tg_request") exceeds $_tg_max bytes"
    fi
    return 0
  fi
  HTTP_STATUS=$_tg_code
  if [ "$_tg_code" = 200 ]; then
    _tg_size=$(wc -c < "$_tg_out" | tr -d ' ')
    [ "$_tg_size" -le "$_tg_max" ] || die "response from $(redact_url "$_tg_request") exceeds $_tg_max bytes"
  fi
  return 0
}

# ---------------------------------------------------------------------------
# Release discovery
# ---------------------------------------------------------------------------

valid_tag() {
  _vt_tag=$1
  [ -n "$_vt_tag" ] || return 1
  [ "${#_vt_tag}" -le 64 ] || return 1
  case "$_vt_tag" in
    *[!0-9A-Za-z.]*) return 1 ;;
  esac
  _vt_digits=${_vt_tag#v}
  _vt_rest=$_vt_digits
  case "$_vt_rest" in
    *.*.*) ;;
    *) return 1 ;;
  esac
  _vt_p1=${_vt_rest%%.*}
  _vt_rest=${_vt_rest#*.}
  _vt_p2=${_vt_rest%%.*}
  _vt_rest=${_vt_rest#*.}
  case "$_vt_rest" in
    *.*) return 1 ;;
  esac
  _vt_p3=$_vt_rest
  for _vt_part in "$_vt_p1" "$_vt_p2" "$_vt_p3"; do
    case "$_vt_part" in
      ''|*[!0-9]*) return 1 ;;
    esac
  done
  return 0
}

latest_json_candidate() {
  _lj_manifest=$1
  _lj_stripped=$_lj_manifest
  case "$_lj_stripped" in
    */) _lj_stripped=${_lj_stripped%/} ;;
  esac
  case "$_lj_stripped" in
    */releases/latest) printf '%s.json' "$_lj_stripped"; return 0 ;;
  esac
  return 1
}

repo_from_url() {
  _rr_url=$1
  case "$_rr_url" in
    *://*) ;;
    *) return 0 ;;
  esac
  _rr_rest=${_rr_url#*://}
  _rr_hostport=${_rr_rest%%[/?#]*}
  _rr_path=${_rr_rest#"$_rr_hostport"}
  _rr_path=${_rr_path%%\?*}
  _rr_path=${_rr_path%%#*}
  case "$_rr_path" in
    */releases/*) _rr_prefix=${_rr_path%%/releases/*} ;;
    *) return 0 ;;
  esac
  _rr_prefix=${_rr_prefix#/}
  _rr_prefix=${_rr_prefix%/}
  case "$_rr_prefix" in
    */*)
      _rr_owner=${_rr_prefix%/*}
      printf '%s/%s' "${_rr_owner##*/}" "${_rr_prefix##*/}"
      ;;
  esac
  return 0
}

# tag_from_url URL prints a validated tag when the URL path carries
# /releases/tag/<tag>; dies on a malformed tag segment. Prints nothing when
# the path has no tag marker.
tag_from_url() {
  _tu_url=$1
  _tu_path=${_tu_url%%\?*}
  _tu_path=${_tu_path%%#*}
  case "$_tu_path" in
    */releases/tag/*) _tu_tag=${_tu_path#*/releases/tag/} ;;
    *) return 0 ;;
  esac
  _tu_tag=${_tu_tag%/}
  [ -n "$_tu_tag" ] || return 0
  case "$_tu_tag" in
    */*) die "unexpected release tag in $(redact_url "$_tu_url")" ;;
  esac
  valid_tag "$_tu_tag" || die "unexpected release tag '$_tu_tag' in $(redact_url "$_tu_url")"
  printf '%s' "$_tu_tag"
}

# json_manifest_tag FILE prints "tag <value>" when the JSON object carries a
# tag member, "tag <non-string>" for a non-string non-null tag, or "absent"
# when the body is not a JSON object or has no tag member.
json_manifest_tag() {
  LC_ALL=C awk '
    BEGIN { bom = sprintf("%c%c%c", 239, 187, 191) }
    { buf = buf $0 "\n" }
    END {
      if (substr(buf, 1, 3) == bom) buf = substr(buf, 4)
      sub(/^[[:space:]]+/, "", buf)
      sub(/[[:space:]]+$/, "", buf)
      if (substr(buf, 1, 1) != "{") { print "absent"; exit }
      if (!match(buf, /"tag"[[:space:]]*:/)) { print "absent"; exit }
      rest = substr(buf, RSTART + RLENGTH)
      sub(/^[[:space:]]+/, "", rest)
      if (substr(rest, 1, 4) == "null") { print "absent"; exit }
      if (substr(rest, 1, 1) != "\"") { print "tag <non-string>"; exit }
      rest = substr(rest, 2)
      val = ""
      esc = 0
      for (i = 1; i <= length(rest); i++) {
        c = substr(rest, i, 1)
        if (esc) { val = val c; esc = 0; continue }
        if (c == "\\") { esc = 1; val = val c; continue }
        if (c == "\"") break
        val = val c
      }
      print "tag " val
    }' "$1"
}

# page_refs FILE prints "canonical <url>" / "og <url>" for every canonical
# link and og:url meta in the document head, using a quote-aware tag scanner.
page_refs() {
  LC_ALL=C awk '
    function trim(s) { sub(/^[[:space:]]+/, "", s); sub(/[[:space:]]+$/, "", s); return s }
    function decode(s) { gsub(/&amp;/, "\\&", s); return s }
    { buf = buf $0 "\n" }
    END {
      low = tolower(buf)
      e = index(low, "</head")
      if (e > 0) buf = substr(buf, 1, e - 1)
      n = length(buf)
      i = 1
      while (i <= n) {
        p = index(substr(buf, i), "<")
        if (p == 0) break
        i = i + p - 1
        j = i + 1
        while (j <= n && substr(buf, j, 1) ~ /[[:space:]]/) j++
        if (j > n) break
        c = substr(buf, j, 1)
        if (c == "/" || c == "!" || c == "?") { i = j + 1; continue }
        ts = j
        while (j <= n && substr(buf, j, 1) !~ /[[:space:]]/ && substr(buf, j, 1) != ">" && substr(buf, j, 1) != "/") j++
        tag = tolower(substr(buf, ts, j - ts))
        for (k in attrs) delete attrs[k]
        ended = 0
        while (j <= n) {
          while (j <= n && substr(buf, j, 1) ~ /[[:space:]]/) j++
          if (j > n) break
          ch = substr(buf, j, 1)
          if (ch == ">") { j++; ended = 1; break }
          if (ch == "/") { j++; continue }
          as = j
          while (j <= n) {
            ch = substr(buf, j, 1)
            if (ch ~ /[[:space:]=>]/) break
            j++
          }
          aname = tolower(substr(buf, as, j - as))
          while (j <= n && substr(buf, j, 1) ~ /[[:space:]]/) j++
          if (j > n) break
          if (substr(buf, j, 1) != "=") {
            if (aname != "") attrs[aname] = ""
            continue
          }
          j++
          while (j <= n && substr(buf, j, 1) ~ /[[:space:]]/) j++
          if (j > n) break
          q = substr(buf, j, 1)
          val = ""
          if (q == "\"" || q == "\047") {
            j++
            vs = j
            while (j <= n && substr(buf, j, 1) != q) j++
            val = substr(buf, vs, j - vs)
            if (j <= n) j++
          } else {
            vs = j
            while (j <= n) {
              ch = substr(buf, j, 1)
              if (ch ~ /[[:space:]>]/) break
              j++
            }
            val = substr(buf, vs, j - vs)
          }
          attrs[aname] = val
        }
        if (tag == "meta") {
          if (tolower(attrs["property"]) == "og:url" && attrs["content"] != "")
            print "og " trim(decode(attrs["content"]))
        } else if (tag == "link") {
          rel = " " tolower(attrs["rel"]) " "
          if (rel ~ / canonical / && attrs["href"] != "")
            print "canonical " trim(decode(attrs["href"]))
        }
        if (ended) i = j
        else i = ts
      }
    }' "$1"
}

# check_tag_ref REF WANT_REPO validates one canonical/og:url reference and sets
# REF_TAG (on success) or REF_REASON (on failure).
check_tag_ref() {
  _cr_ref=$1
  _cr_want_repo=$2
  REF_TAG=''
  REF_REASON=''
  case "$_cr_ref" in
    //*)
      REF_REASON='protocol-relative canonical reference'
      return 1
      ;;
    /*)
      _cr_path=$_cr_ref
      ;;
    https://*)
      _cr_host=$(url_host "$_cr_ref") || {
        REF_REASON='canonical URL is invalid'
        return 1
      }
      case "$_cr_host" in
        github.com|api.github.com) ;;
        *)
          REF_REASON="canonical URL host $_cr_host is not a GitHub host"
          return 1
          ;;
      esac
      _cr_rest=${_cr_ref#https://}
      _cr_hostport=${_cr_rest%%[/?#]*}
      _cr_path=${_cr_rest#"$_cr_hostport"}
      ;;
    *)
      REF_REASON='canonical reference is neither an absolute GitHub URL nor an absolute path'
      return 1
      ;;
  esac
  _cr_path=${_cr_path%%\?*}
  _cr_path=${_cr_path%%#*}
  case "$_cr_path" in
    */releases/tag/*) ;;
    *)
      REF_REASON='canonical path carries no /releases/tag/<tag> segment'
      return 1
      ;;
  esac
  _cr_tag=${_cr_path#*/releases/tag/}
  _cr_tag=${_cr_tag%/}
  case "$_cr_tag" in
    ''|*/*)
      REF_REASON='canonical path carries no single /releases/tag/<tag> segment'
      return 1
      ;;
  esac
  if ! valid_tag "$_cr_tag"; then
    REF_REASON="canonical tag '$_cr_tag' is not vX.Y.Z"
    return 1
  fi
  _cr_prefix=${_cr_path%%/releases/tag/*}
  _cr_prefix=${_cr_prefix#/}
  _cr_prefix=${_cr_prefix%/}
  _cr_repo=''
  case "$_cr_prefix" in
    */*)
      _cr_owner=${_cr_prefix%/*}
      _cr_repo="${_cr_owner##*/}/${_cr_prefix##*/}"
      ;;
  esac
  if [ -z "$_cr_want_repo" ]; then
    REF_REASON='configured manifest does not name a repository to match'
    return 1
  fi
  if [ -z "$_cr_repo" ]; then
    REF_REASON='canonical path does not name a repository'
    return 1
  fi
  if [ "$_cr_repo" != "$_cr_want_repo" ]; then
    REF_REASON="canonical repository '$_cr_repo' is not the configured '$_cr_want_repo'"
    return 1
  fi
  REF_TAG=$_cr_tag
  return 0
}

# discover_tag MANIFEST sets TAG to the latest validated vX.Y.Z release tag.
discover_tag() {
  _dt_manifest=$1
  _dt_want_repo=$(repo_from_url "$_dt_manifest")
  _dt_tag=''

  # 1. JSON manifest beside the release page (authoritative tag when present).
  if _dt_candidate=$(latest_json_candidate "$_dt_manifest"); then
    http_try_get "$_dt_candidate" "$WORK_DIR/latest.json" "$MAX_MANIFEST_BYTES"
    if [ "$HTTP_STATUS" = 200 ]; then
      _dt_manifest_result=$(json_manifest_tag "$WORK_DIR/latest.json")
      case "$_dt_manifest_result" in
        absent)
          : # not a manifest object; the release page answers below
          ;;
        'tag '*)
          _dt_tag=${_dt_manifest_result#tag }
          if ! valid_tag "$_dt_tag"; then
            die "release manifest at $(redact_url "$HTTP_FINAL_URL") has invalid tag '$_dt_tag'"
          fi
          TAG=$_dt_tag
          return 0
          ;;
        *)
          die "release manifest at $(redact_url "$HTTP_FINAL_URL") has an invalid tag"
          ;;
      esac
    fi
  fi

  # 2. The release page: a redirect to /releases/tag/<tag>, or (3.) a proxy's
  # inline page carrying a canonical link / og:url under the strict tag form.
  _dt_page_req=$(rewrite_url "$_dt_manifest")
  validate_url "$_dt_page_req" || die "refusing insecure or invalid URL: $(redact_url "$_dt_page_req")"
  http_fetch "$_dt_manifest" "$WORK_DIR/release-page" "$MAX_MANIFEST_BYTES"
  case "$HTTP_STATUS" in
    200) ;;
    *) die "release page $(redact_url "$HTTP_FINAL_URL") answered HTTP $HTTP_STATUS" ;;
  esac
  _dt_from_url=$(tag_from_url "$HTTP_FINAL_URL")
  if [ -n "$_dt_from_url" ]; then
    TAG=$_dt_from_url
    return 0
  fi

  # An explicit manifest override may itself answer the JSON manifest.
  _dt_body_manifest=$(json_manifest_tag "$WORK_DIR/release-page")
  case "$_dt_body_manifest" in
    'tag '*)
      _dt_tag=${_dt_body_manifest#tag }
      if ! valid_tag "$_dt_tag"; then
        die "release manifest at $(redact_url "$HTTP_FINAL_URL") has invalid tag '$_dt_tag'"
      fi
      TAG=$_dt_tag
      return 0
      ;;
    'tag <non-string>'|'tag ')
      die "release manifest at $(redact_url "$HTTP_FINAL_URL") has an invalid tag"
      ;;
  esac

  _dt_refs=$(page_refs "$WORK_DIR/release-page")
  _dt_seen=''
  _dt_reasons=''
  if [ -n "$_dt_refs" ]; then
    while IFS= read -r _dt_line; do
      [ -n "$_dt_line" ] || continue
      _dt_val=${_dt_line#* }
      if check_tag_ref "$_dt_val" "$_dt_want_repo"; then
        _dt_seen="${_dt_seen}${REF_TAG}
"
      else
        _dt_reasons="${_dt_reasons}${REF_REASON}; "
      fi
    done <<EOF
$_dt_refs
EOF
  fi
  _dt_pick=''
  _dt_count=0
  while IFS= read -r _dt_t; do
    [ -n "$_dt_t" ] || continue
    if [ "$_dt_count" -eq 0 ]; then
      _dt_pick=$_dt_t
      _dt_count=1
    elif [ "$_dt_t" != "$_dt_pick" ]; then
      die "release page $(redact_url "$HTTP_FINAL_URL") advertises more than one release tag"
    fi
  done <<EOF
$_dt_seen
EOF
  if [ "$_dt_count" -eq 0 ]; then
    die "cannot read a release tag from $(redact_url "$HTTP_FINAL_URL"): ${_dt_reasons:-no /releases/tag/<vX.Y.Z> canonical link or og:url}"
  fi
  TAG=$_dt_pick
  return 0
}

download_base_for_tag() {
  _dbt_tag=$1
  case "$_dbt_tag" in
    v*) ;;
    *) _dbt_tag="v$_dbt_tag" ;;
  esac
  if [ -n "${KEEL_INSTALL_BASE:-}" ]; then
    _dbt_base=${KEEL_INSTALL_BASE%/}
    if [ -n "$_dbt_base" ]; then
      printf '%s/releases/download/%s' "$_dbt_base" "$_dbt_tag"
      return 0
    fi
  fi
  case "$MANIFEST" in
    */releases/*)
      _dbt_prefix=${MANIFEST%%/releases/*}
      printf '%s/releases/download/%s' "$_dbt_prefix" "$_dbt_tag"
      return 0
      ;;
  esac
  die "cannot derive a download base from $(redact_url "$MANIFEST"); set KEEL_INSTALL_BASE or use a /releases/ manifest URL"
}

# ---------------------------------------------------------------------------
# Checksums and archive handling
# ---------------------------------------------------------------------------

select_sha256_tool() {
  if command -v sha256sum >/dev/null 2>&1; then
    SHA256_TOOL=sha256sum
  elif command -v shasum >/dev/null 2>&1; then
    SHA256_TOOL=shasum
  elif command -v openssl >/dev/null 2>&1; then
    SHA256_TOOL=openssl
  else
    die "need sha256sum, shasum or openssl to verify the download"
  fi
}

# file_sha256 FILE prints the lowercase hex SHA-256 or returns 1.
file_sha256() {
  _fs_file=$1
  _fs_out=''
  case "$SHA256_TOOL" in
    sha256sum)
      _fs_out=$(sha256sum "$_fs_file" 2>/dev/null) || return 1
      printf '%s' "${_fs_out%% *}"
      ;;
    shasum)
      _fs_out=$(shasum -a 256 "$_fs_file" 2>/dev/null) || return 1
      printf '%s' "${_fs_out%% *}"
      ;;
    openssl)
      _fs_out=$(openssl dgst -sha256 "$_fs_file" 2>/dev/null) || return 1
      printf '%s' "${_fs_out##* }"
      ;;
    *)
      return 1
      ;;
  esac
  return 0
}

# checksum_from_sums FILE ASSET prints the checksum for the exact asset name.
checksum_from_sums() {
  _cs_file=$1
  _cs_want=$2
  _cs_found=''
  while IFS= read -r _cs_line || [ -n "${_cs_line:-}" ]; do
    _cs_line=$(printf '%s\n' "$_cs_line" | tr -d '\r')
    set -- $_cs_line
    if [ "$#" -ge 2 ]; then
      _cs_hash=$1
      _cs_name=$2
      _cs_name=${_cs_name#\*}
      if [ "$_cs_name" = "$_cs_want" ]; then
        case "$_cs_hash" in
          *[!0-9a-fA-F]*) continue ;;
        esac
        if [ "${#_cs_hash}" -eq 64 ]; then
          _cs_found=$(printf '%s' "$_cs_hash" | tr '[:upper:]' '[:lower:]')
          break
        fi
      fi
    fi
  done < "$_cs_file"
  [ -n "$_cs_found" ] || return 1
  printf '%s' "$_cs_found"
  return 0
}

verify_archive_members() {
  _vam_archive=$1
  _vam_members=$(tar -tzf "$_vam_archive" 2>"$TMP_DIR/tar.err") || {
    _vam_err=$(tr '\n' ' ' < "$TMP_DIR/tar.err" 2>/dev/null || true)
    die "cannot list archive: $_vam_err"
  }
  _vam_types=$(tar -tvzf "$_vam_archive" 2>"$TMP_DIR/tar.err") || {
    _vam_err=$(tr '\n' ' ' < "$TMP_DIR/tar.err" 2>/dev/null || true)
    die "cannot inspect archive: $_vam_err"
  }
  _vam_seen_keel=0
  _vam_seen_readme=0
  _vam_count=0
  while IFS= read -r _vam_member; do
    [ -n "$_vam_member" ] || continue
    case "$_vam_member" in
      keel)
        [ "$_vam_seen_keel" -eq 0 ] || die "archive lists keel twice"
        _vam_seen_keel=1
        ;;
      README.md)
        [ "$_vam_seen_readme" -eq 0 ] || die "archive lists README.md twice"
        _vam_seen_readme=1
        ;;
      *)
        die "unexpected archive member: $_vam_member"
        ;;
    esac
    _vam_count=$((_vam_count + 1))
  done <<EOF
$_vam_members
EOF
  _vam_type_count=0
  while IFS= read -r _vam_line; do
    [ -n "$_vam_line" ] || continue
    _vam_type_count=$((_vam_type_count + 1))
    case "$_vam_line" in
      -*) ;;
      *) die "archive member is not a regular file: $_vam_line" ;;
    esac
  done <<EOF
$_vam_types
EOF
  [ "$_vam_count" -eq "$_vam_type_count" ] || die "archive member listing is inconsistent"
  [ "$_vam_seen_keel" -eq 1 ] || die "archive does not contain keel"
}

# ---------------------------------------------------------------------------
# Platform detection and install
# ---------------------------------------------------------------------------

detect_platform() {
  _dp_raw_os=${KEEL_INSTALL_OS:-$(uname -s 2>/dev/null || true)}
  _dp_raw_arch=${KEEL_INSTALL_ARCH:-$(uname -m 2>/dev/null || true)}
  _dp_os=$(printf '%s' "$_dp_raw_os" | tr '[:upper:]' '[:lower:]')
  _dp_arch=$(printf '%s' "$_dp_raw_arch" | tr '[:upper:]' '[:lower:]')
  case "$_dp_os" in
    darwin) OS=darwin ;;
    linux) OS=linux ;;
    mingw*|msys*|cygwin*)
      die "Windows detected: use PowerShell instead: irm https://raw.githubusercontent.com/jixoai/keel/main/site/docs/public/install.ps1 | iex"
      ;;
    *)
      die "unsupported operating system: ${_dp_raw_os:-<empty>} (supported: macOS, Linux)"
      ;;
  esac
  case "$_dp_arch" in
    x86_64|amd64) ARCH=amd64 ;;
    arm64|aarch64) ARCH=arm64 ;;
    *)
      die "unsupported CPU architecture: ${_dp_raw_arch:-<empty>} (supported: x86_64/amd64, arm64/aarch64)"
      ;;
  esac
}

path_has_dir() {
  case ":$PATH:" in
    *":$1:"*) return 0 ;;
  esac
  return 1
}

install_macos() {
  _im_bin=$1
  log "installing Keel $VERSION desktop app (keel install --no-open --force)"
  if ! "$_im_bin" install --no-open --force </dev/null; then
    die "keel install --no-open --force failed; any previous app was left in place"
  fi
  _im_cli="$HOME/.local/bin/keel"
  log "installed: Keel $VERSION"
  log "  app: $HOME/Applications/Keel.app"
  log "  cli: $_im_cli"
  if path_has_dir "$HOME/.local/bin"; then
    _im_cmd=keel
  else
    log "  note: $HOME/.local/bin is not on PATH"
    log "        add it to your shell profile, e.g.: export PATH=\"\$HOME/.local/bin:\$PATH\""
    _im_cmd=$_im_cli
  fi
  log "next steps:"
  log "  $_im_cmd start       # start Keel (or double-click Keel.app)"
  log "  $_im_cmd update      # update to the latest release"
  log "  $_im_cmd uninstall   # remove the app (keeps data; --purge deletes data)"
}

install_linux() {
  _il_bin=$1
  _il_dir="$HOME/.local/bin"
  _il_dest="$_il_dir/keel"
  if [ -L "$_il_dest" ]; then
    die "refusing to replace symlink $_il_dest; remove it and rerun"
  fi
  if [ -e "$_il_dest" ] && [ ! -f "$_il_dest" ]; then
    die "refusing to replace non-regular file $_il_dest; remove it and rerun"
  fi
  mkdir -p "$_il_dir" || die "cannot create $_il_dir"
  STAGE_FILE=$(mktemp "$_il_dir/.keel-install.XXXXXX") || die "cannot create a staging file in $_il_dir"
  cp "$_il_bin" "$STAGE_FILE" || die "cannot copy keel into $_il_dir"
  _il_staged_sha=$(file_sha256 "$STAGE_FILE") || die "cannot hash staged file"
  [ "$_il_staged_sha" = "$BINARY_SHA" ] || die "staged copy checksum mismatch"
  chmod 0755 "$STAGE_FILE" || die "cannot chmod staged file"
  mv -f "$STAGE_FILE" "$_il_dest" || die "cannot move keel into place at $_il_dest"
  STAGE_FILE=''
  log "installed: $_il_dest (keel $VERSION)"
  if path_has_dir "$_il_dir"; then
    _il_cmd=keel
  else
    log "note: $_il_dir is not on PATH"
    log "      add it to your shell profile, e.g.: export PATH=\"\$HOME/.local/bin:\$PATH\""
    _il_cmd=$_il_dest
  fi
  log "next steps:"
  log "  $_il_cmd start     # start Keel (serves http://127.0.0.1:13750)"
  log "  $_il_cmd update    # update to the latest release"
  log "  rm $_il_dest      # uninstall the binary (data stays in \$KEEL_HOME, default ~/.keel)"
}

main() {
  require_cmd curl
  require_cmd uname
  require_cmd mktemp
  require_cmd tar
  require_cmd awk
  require_cmd sed
  require_cmd grep
  require_cmd tr
  require_cmd wc
  require_cmd chmod
  require_cmd mkdir
  require_cmd cp
  require_cmd mv
  require_cmd rm
  select_sha256_tool

  detect_platform
  log "keel-install: detected $OS/$ARCH"

  if [ -n "${KEEL_INSTALL_MANIFEST:-}" ]; then
    MANIFEST=$KEEL_INSTALL_MANIFEST
  elif [ -n "${KEEL_UPDATE_MANIFEST:-}" ]; then
    MANIFEST=$KEEL_UPDATE_MANIFEST
  elif [ -n "${KEEL_INSTALL_BASE:-}" ]; then
    _main_base=${KEEL_INSTALL_BASE%/}
    [ -n "$_main_base" ] || die "KEEL_INSTALL_BASE is empty"
    validate_url "$_main_base" || die "KEEL_INSTALL_BASE must be an HTTPS URL (loopback HTTP allowed): $(redact_url "$_main_base")"
    MANIFEST="$_main_base/releases/latest"
  else
    MANIFEST=$DEFAULT_MANIFEST
  fi
  validate_url "$MANIFEST" || die "release manifest URL must be an HTTPS URL (loopback HTTP allowed): $(redact_url "$MANIFEST")"

  TMP_DIR=$(mktemp -d "${TMPDIR:-/tmp}/keel-install.XXXXXX") || die "cannot create a temporary directory"
  WORK_DIR=$TMP_DIR/work
  mkdir -p "$WORK_DIR"

  discover_tag "$MANIFEST"
  case "$TAG" in
    v*) ;;
    *) TAG="v$TAG" ;;
  esac
  VERSION=${TAG#v}
  warn "resolved latest release: $TAG"

  ASSET="keel-$VERSION-$OS-$ARCH.tar.gz"
  DOWNLOAD_BASE=$(download_base_for_tag "$TAG")
  _main_sums="$DOWNLOAD_BASE/SHA256SUMS.txt"
  _main_archive="$DOWNLOAD_BASE/$ASSET"

  log "keel-install: downloading $ASSET and SHA256SUMS.txt"
  http_fetch "$_main_sums" "$WORK_DIR/SHA256SUMS.txt" "$MAX_SUMS_BYTES"
  [ "$HTTP_STATUS" = 200 ] || die "fetch $(redact_url "$HTTP_FINAL_URL"): HTTP $HTTP_STATUS"
  if ! EXPECTED_SHA=$(checksum_from_sums "$WORK_DIR/SHA256SUMS.txt" "$ASSET"); then
    die "SHA256SUMS.txt has no valid SHA-256 entry for $ASSET"
  fi

  http_fetch "$_main_archive" "$WORK_DIR/$ASSET" "$MAX_ARCHIVE_BYTES"
  [ "$HTTP_STATUS" = 200 ] || die "fetch $(redact_url "$HTTP_FINAL_URL"): HTTP $HTTP_STATUS"
  _main_actual_sha=$(file_sha256 "$WORK_DIR/$ASSET") || die "cannot compute SHA-256 of the archive"
  if [ "$_main_actual_sha" != "$EXPECTED_SHA" ]; then
    die "SHA-256 mismatch for $ASSET: expected $EXPECTED_SHA, got $_main_actual_sha"
  fi

  verify_archive_members "$WORK_DIR/$ASSET"
  _main_extract="$WORK_DIR/extract"
  mkdir -p "$_main_extract"
  chmod 0700 "$_main_extract"
  if ! tar -xzf "$WORK_DIR/$ASSET" -C "$_main_extract" keel 2>"$TMP_DIR/tar.err"; then
    _main_err=$(tr '\n' ' ' < "$TMP_DIR/tar.err" 2>/dev/null || true)
    die "cannot extract archive: $_main_err"
  fi
  _main_bin="$_main_extract/keel"
  if [ ! -f "$_main_bin" ] || [ -L "$_main_bin" ]; then
    die "extracted keel is not a regular file"
  fi
  chmod 0755 "$_main_bin" || die "cannot chmod extracted keel"
  if [ "$OS" = darwin ] && command -v xattr >/dev/null 2>&1; then
    xattr -dr com.apple.quarantine "$_main_extract" 2>/dev/null || true
  fi
  BINARY_SHA=$(file_sha256 "$_main_bin") || die "cannot hash extracted keel"

  _main_version_out=$("$_main_bin" version 2>"$TMP_DIR/version.err" </dev/null) || {
    _main_err=$(tr '\n' ' ' < "$TMP_DIR/version.err" 2>/dev/null || true)
    die "downloaded keel did not run: $_main_err"
  }
  set -- $_main_version_out
  if [ "$#" -lt 2 ] || [ "$1" != keel ]; then
    die "downloaded binary printed unexpected version output"
  fi
  _main_got=${2#v}
  if [ "$_main_got" != "$VERSION" ]; then
    die "downloaded binary reports $_main_got, release is $VERSION"
  fi

  if [ "${KEEL_INSTALL_DRY_RUN:-}" = "1" ]; then
    if [ "$OS" = darwin ]; then
      log "dry-run: verified keel $VERSION; would install $HOME/Applications/Keel.app and $HOME/.local/bin/keel via keel install --no-open --force"
    else
      log "dry-run: verified keel $VERSION; would install $HOME/.local/bin/keel"
    fi
    return 0
  fi

  if [ "$OS" = darwin ]; then
    install_macos "$_main_bin"
  else
    install_linux "$_main_bin"
  fi
  return 0
}

main "$@"

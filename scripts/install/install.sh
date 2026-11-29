#!/usr/bin/env bash
set -Eeuo pipefail

# Guided interactive installer that finds or starts a Linger server and
# installs and connects this computer's Linger Computer on macOS and Linux.

SCRIPT_PATH="${BASH_SOURCE[0]:-}"
SCRIPT_DIR=""
REPO_ROOT=""
SELF_CMD="./scripts/install/install.sh"
if [[ -n "$SCRIPT_PATH" && -e "$SCRIPT_PATH" ]]; then
  SCRIPT_DIR="$(cd -- "$(dirname -- "$SCRIPT_PATH")" && pwd -P)"
  if [[ -f "$SCRIPT_DIR/../../docker-compose.yml" ]]; then
    REPO_ROOT="$(cd -- "$SCRIPT_DIR/../.." && pwd -P)"
  else
    SELF_CMD="./$(basename -- "$SCRIPT_PATH")"
  fi
fi

WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/linger-install.XXXXXX")"
chmod 0700 "$WORK_DIR"
cleanup() {
  rm -rf "$WORK_DIR"
}
trap cleanup EXIT

MODE="guide"
EXPLICIT_WEB_URL=""
WEB_URL=""
CONNECT_LINGER=1

PROMPT_VALUE=""

usage() {
  cat <<EOF
Usage: $SELF_CMD [options]

Guided setup that finds or starts a Linger server and installs and connects
this computer's Linger Computer.

Options:
  --web-url <origin>   Linger server URL (default: http://localhost:3000)
  --connect            Install and connect linger-computer only
  --status             Show linger-computer status
  -h, --help           Show this help message
EOF
}

die() {
  printf 'install.sh: %s\n' "$1" >&2
  exit 1
}

lowercase() {
  printf '%s' "$1" | tr '[:upper:]' '[:lower:]'
}

trim_whitespace() {
  local value="$1"
  value="${value#"${value%%[![:space:]]*}"}"
  value="${value%"${value##*[![:space:]]}"}"
  printf '%s' "$value"
}

normalize_origin() {
  local raw
  raw="$(trim_whitespace "$1")"
  while [[ "$raw" == */ ]]; do
    raw="${raw%/}"
  done
  local origin_pattern='^https?://([a-zA-Z0-9.-]+|\[[0-9a-fA-F:.]+\])(:[0-9]+)?$'
  if [[ ! "$raw" =~ $origin_pattern ]]; then
    return 1
  fi
  lowercase "$raw"
}

prompt_line() {
  local prompt_text="$1"
  local reply=""
  printf '%s' "$prompt_text"
  if [[ -n "$SCRIPT_PATH" ]]; then
    IFS= read -r reply || reply=""
  else
    IFS= read -r reply < /dev/tty || reply=""
  fi
  PROMPT_VALUE="$(trim_whitespace "$reply")"
}

prompt_secret() {
  local prompt_text="$1"
  local reply=""
  printf '%s' "$prompt_text"
  if [[ -n "$SCRIPT_PATH" ]]; then
    if [[ -t 0 ]]; then
      IFS= read -r -s reply || reply=""
      printf '\n'
    else
      IFS= read -r reply || reply=""
    fi
  elif [[ -r /dev/tty ]]; then
    IFS= read -r -s reply < /dev/tty || reply=""
    printf '\n' > /dev/tty 2>/dev/null || printf '\n'
  else
    IFS= read -r reply || reply=""
  fi
  PROMPT_VALUE="$reply"
}

read_env_value() {
  local env_file="$1"
  local key="$2"
  [[ -f "$env_file" ]] || return 1
  awk -v k="$key" '
    /^[[:space:]]*#/ || /^[[:space:]]*$/ { next }
    {
      line = $0
      sub(/^[[:space:]]*(export[[:space:]]+)?/, "", line)
      eq = index(line, "=")
      if (eq <= 0) next
      var = substr(line, 1, eq - 1)
      sub(/[[:space:]]+$/, "", var)
      if (var != k) next
      val = substr(line, eq + 1)
      sub(/^[[:space:]]+/, "", val)
      sub(/[[:space:]]+$/, "", val)
      if ((substr(val, 1, 1) == "\"" && substr(val, length(val), 1) == "\"") ||
          (substr(val, 1, 1) == "\x27" && substr(val, length(val), 1) == "\x27")) {
        val = substr(val, 2, length(val) - 2)
      }
      found = val
    }
    END {
      if (found != "") {
        print found
        exit 0
      }
      exit 1
    }
  ' "$env_file"
}

set_env_value() {
  local env_file="$1"
  local key="$2"
  local val="$3"
  local tmp_file="$WORK_DIR/env.tmp.$$"
  awk -v k="$key" -v v="$val" '
    BEGIN { replaced = 0 }
    {
      if ($0 ~ "^[[:space:]]*(#[[:space:]]*)?" k "=") {
        if (!replaced) {
          print k "=" v
          replaced = 1
        }
        next
      }
      print $0
    }
    END {
      if (!replaced) {
        print k "=" v
      }
    }
  ' "$env_file" > "$tmp_file"
  cat "$tmp_file" > "$env_file"
  rm -f "$tmp_file"
}

computer_environment_name() {
  local rest="${1#*://}" host port name
  if [[ "$rest" == \[* ]]; then host="${rest%%]*}]"; else host="${rest%%:*}"; fi
  port="${rest#"$host"}"
  port="${port#:}"
  if [[ "$1" == http://* && "$port" == 80 ]] || [[ "$1" == https://* && "$port" == 443 ]]; then
    port=""
  fi
  case "$host" in
    localhost | *.localhost | 127.0.0.1 | '[::1]') name=local ;;
    \[*)
      name="${host#[}"
      name="ip-${name%]}"
      name="${name//[:.]/-}"
      ;;
    *)
      if [[ "$host" =~ ^[0-9.]+$ ]]; then
        name="ip-${host//./-}"
      else
        name="${host%%.*}"
        [[ "$name" == linger ]] || name="${name%-linger}"
      fi
      ;;
  esac
  [[ -z "$port" ]] || name="$name-$port"
  printf '%s\n' "$name"
}

check_supported_platform() {
  local sys
  sys="$(uname -s)"
  case "$sys" in
    Linux) ;;
    Darwin) ;;
    *)
      die "Unsupported operating system ($sys). On Windows, use install.ps1 or the Linger desktop app."
      ;;
  esac
  command -v curl >/dev/null 2>&1 || die "curl is required."
}

default_web_url() {
  local candidate=""
  if [[ -n "$EXPLICIT_WEB_URL" ]]; then
    candidate="$EXPLICIT_WEB_URL"
  elif [[ -n "${LINGER_WEB_URL:-}" ]]; then
    candidate="$LINGER_WEB_URL"
  elif [[ -n "$REPO_ROOT" && -f "$REPO_ROOT/.env" ]]; then
    candidate="$(read_env_value "$REPO_ROOT/.env" "WEB_PUBLIC_ORIGIN" || true)"
  fi
  if [[ -z "$candidate" ]]; then
    candidate="http://localhost:3000"
  fi
  normalize_origin "$candidate" || die "Invalid Linger server URL: $candidate"
}

probe_linger_origin() {
  local origin="$1"
  local probe_file="$WORK_DIR/probe-linger.sh"
  if curl -fsS --max-time 5 "$origin/install/linger-computer.sh" -o "$probe_file" 2>/dev/null; then
    grep -Fq '# linger-computer-launcher-v2' "$probe_file"
    return $?
  fi
  return 1
}

compose_available() {
  [[ -n "$REPO_ROOT" && -f "$REPO_ROOT/docker-compose.yml" ]] &&
    command -v docker >/dev/null 2>&1 &&
    docker compose version >/dev/null 2>&1
}

collect_docker_host_ports() {
  tr ', ' '\n' | sed -nE 's/.*:([0-9]+)->[0-9]+\/(tcp|udp).*/\1\/\2/p' | sort -u
}

read_livekit_override_port() {
  local file="$1"
  local key="$2"
  local fallback="$3"
  local port=""
  if [[ -f "$file" ]]; then
    if [[ "$key" == "http" ]]; then
      port="$(sed -nE 's/.*:([0-9]+):7880"[[:space:]]*$/\1/p' "$file")"
    else
      port="$(sed -nE "s/.*--${key}[[:space:]]+([0-9]+).*/\1/p" "$file")"
    fi
  fi
  printf '%s\n' "${port:-$fallback}"
}

is_port_busy() {
  local port="$1"
  local proto="$2"
  local own_ports="$3"
  local docker_ports="$4"

  if [[ -n "$own_ports" ]] && printf '%s\n' "$own_ports" | grep -Fxq "$port/$proto"; then
    return 1
  fi

  if [[ -n "${LINGER_INSTALL_BUSY_PORTS+set}" ]]; then
    local spec=",${LINGER_INSTALL_BUSY_PORTS// /},"
    if [[ "$spec" == *",$port,"* || "$spec" == *",$port/$proto,"* ]]; then
      return 0
    fi
    return 1
  fi

  if [[ -n "$docker_ports" ]] && printf '%s\n' "$docker_ports" | grep -Fxq "$port/$proto"; then
    return 0
  fi

  if command -v ss >/dev/null 2>&1; then
    if [[ "$proto" == "udp" ]]; then
      ss -Huan "sport = :$port" 2>/dev/null | grep -q . && return 0
    else
      ss -Htan "sport = :$port" 2>/dev/null | grep -q . && return 0
    fi
    return 1
  fi

  if command -v lsof >/dev/null 2>&1; then
    if [[ "$proto" == "udp" ]]; then
      lsof -nP -iUDP:"$port" >/dev/null 2>&1 && return 0
    else
      lsof -nP -iTCP:"$port" -sTCP:LISTEN >/dev/null 2>&1 && return 0
    fi
  fi

  return 1
}

pick_free_port() {
  local candidate=$(( $1 + 1 ))
  local proto="$2"
  local own_ports="$3"
  local reserved="$4"
  local docker_ports="$5"
  local tries=0
  while (( tries < 200 )); do
    if [[ " $reserved " != *" $candidate "* ]] &&
       ! is_port_busy "$candidate" "$proto" "$own_ports" "$docker_ports"; then
      printf '%s\n' "$candidate"
      return 0
    fi
    candidate=$((candidate + 1))
    tries=$((tries + 1))
  done
  return 1
}

ensure_compose_ports() {
  local env_file="$REPO_ROOT/.env"
  local override_file="$REPO_ROOT/.local/compose.ports.yml"

  local own_raw=""
  own_raw="$(cd "$REPO_ROOT" && docker compose ps --format '{{.Ports}}' 2>/dev/null || true)"
  local own_ports=""
  if [[ -n "$own_raw" ]]; then
    own_ports="$(printf '%s\n' "$own_raw" | collect_docker_host_ports)"
  fi

  local docker_ports=""
  if [[ -z "${LINGER_INSTALL_BUSY_PORTS+set}" ]]; then
    local all_raw=""
    all_raw="$(docker ps --format '{{.Ports}}' 2>/dev/null || true)"
    if [[ -n "$all_raw" ]]; then
      docker_ports="$(printf '%s\n' "$all_raw" | collect_docker_host_ports)"
    fi
  fi

  local cur_pg cur_th cur_web cur_node cur_doc cur_lk_url cur_lk_http cur_lk_tcp cur_lk_udp
  cur_pg="$(read_env_value "$env_file" "POSTGRES_PORT" || printf '5432')"
  cur_th="$(read_env_value "$env_file" "TEAMHUB_HTTP_PORT" || printf '8080')"
  cur_web="$(read_env_value "$env_file" "WEB_HTTP_PORT" || printf '3000')"
  cur_node="$(read_env_value "$env_file" "NODE_SERVICES_HTTP_PORT" || printf '4319')"
  cur_doc="$(read_env_value "$env_file" "DOCUMENT_RUNTIME_HTTP_PORT" || printf '4321')"
  cur_lk_url="$(read_env_value "$env_file" "LIVEKIT_URL" || printf 'ws://127.0.0.1:17880')"
  cur_lk_http="$(read_livekit_override_port "$override_file" "http" "17880")"
  cur_lk_tcp="$(read_livekit_override_port "$override_file" "rtc[.]tcp_port" "7881")"
  cur_lk_udp="$(read_livekit_override_port "$override_file" "udp-port" "7882")"

  local reserved=" $cur_pg $cur_th $cur_web $cur_node $cur_doc $cur_lk_http $cur_lk_tcp $cur_lk_udp "
  local new_pg="$cur_pg"
  local new_th="$cur_th"
  local new_web="$cur_web"
  local new_node="$cur_node"
  local new_doc="$cur_doc"
  local new_lk_http="$cur_lk_http"
  local new_lk_tcp="$cur_lk_tcp"
  local new_lk_udp="$cur_lk_udp"

  local conflicts=()
  local changes=()

  if is_port_busy "$cur_pg" "tcp" "$own_ports" "$docker_ports"; then
    conflicts+=("$cur_pg")
    new_pg="$(pick_free_port "$cur_pg" "tcp" "$own_ports" "$reserved" "$docker_ports")" ||
      die "Could not find a free port for Postgres."
    reserved="$reserved$new_pg "
    changes+=("Postgres $cur_pg -> $new_pg")
  fi
  if is_port_busy "$cur_th" "tcp" "$own_ports" "$docker_ports"; then
    conflicts+=("$cur_th")
    new_th="$(pick_free_port "$cur_th" "tcp" "$own_ports" "$reserved" "$docker_ports")" ||
      die "Could not find a free port for TeamHub."
    reserved="$reserved$new_th "
    changes+=("TeamHub $cur_th -> $new_th")
  fi
  if is_port_busy "$cur_web" "tcp" "$own_ports" "$docker_ports"; then
    conflicts+=("$cur_web")
    new_web="$(pick_free_port "$cur_web" "tcp" "$own_ports" "$reserved" "$docker_ports")" ||
      die "Could not find a free port for Web."
    reserved="$reserved$new_web "
    changes+=("Web $cur_web -> $new_web")
  fi
  if is_port_busy "$cur_node" "tcp" "$own_ports" "$docker_ports"; then
    conflicts+=("$cur_node")
    new_node="$(pick_free_port "$cur_node" "tcp" "$own_ports" "$reserved" "$docker_ports")" ||
      die "Could not find a free port for Node Services."
    reserved="$reserved$new_node "
    changes+=("Node Services $cur_node -> $new_node")
  fi
  if is_port_busy "$cur_doc" "tcp" "$own_ports" "$docker_ports"; then
    conflicts+=("$cur_doc")
    new_doc="$(pick_free_port "$cur_doc" "tcp" "$own_ports" "$reserved" "$docker_ports")" ||
      die "Could not find a free port for Document Runtime."
    reserved="$reserved$new_doc "
    changes+=("Document Runtime $cur_doc -> $new_doc")
  fi
  if is_port_busy "$cur_lk_http" "tcp" "$own_ports" "$docker_ports"; then
    conflicts+=("$cur_lk_http")
    new_lk_http="$(pick_free_port "$cur_lk_http" "tcp" "$own_ports" "$reserved" "$docker_ports")" ||
      die "Could not find a free port for LiveKit HTTP."
    reserved="$reserved$new_lk_http "
    changes+=("LiveKit HTTP $cur_lk_http -> $new_lk_http")
  fi
  if is_port_busy "$cur_lk_tcp" "tcp" "$own_ports" "$docker_ports"; then
    conflicts+=("$cur_lk_tcp")
    new_lk_tcp="$(pick_free_port "$cur_lk_tcp" "tcp" "$own_ports" "$reserved" "$docker_ports")" ||
      die "Could not find a free port for LiveKit RTC TCP."
    reserved="$reserved$new_lk_tcp "
    changes+=("LiveKit RTC TCP $cur_lk_tcp -> $new_lk_tcp")
  fi
  if is_port_busy "$cur_lk_udp" "udp" "$own_ports" "$docker_ports"; then
    conflicts+=("$cur_lk_udp")
    new_lk_udp="$(pick_free_port "$cur_lk_udp" "udp" "$own_ports" "$reserved" "$docker_ports")" ||
      die "Could not find a free port for LiveKit RTC UDP."
    reserved="$reserved$new_lk_udp "
    changes+=("LiveKit RTC UDP $cur_lk_udp -> $new_lk_udp")
  fi

  if (( ${#conflicts[@]} == 0 )); then
    return 0
  fi

  local conflict_list=""
  local idx=0
  while (( idx < ${#conflicts[@]} )); do
    if (( idx > 0 )); then
      conflict_list="$conflict_list, "
    fi
    conflict_list="$conflict_list${conflicts[$idx]}"
    idx=$((idx + 1))
  done

  printf '  Port(s) already in use: %s\n' "$conflict_list"
  idx=0
  while (( idx < ${#changes[@]} )); do
    printf '    %s\n' "${changes[$idx]}"
    idx=$((idx + 1))
  done
  prompt_line "  Port(s) $conflict_list are already in use. Reassign to free local ports automatically (Web -> http://localhost:$new_web)? [Y/n]: "
  local port_ans=""
  port_ans="$(lowercase "$PROMPT_VALUE")"
  if [[ -n "$port_ans" && "$port_ans" != "y" && "$port_ans" != "yes" ]]; then
    die "Free those ports or update $env_file, then rerun $SELF_CMD."
  fi

  if [[ "$new_lk_http" != "$cur_lk_http" || "$new_lk_tcp" != "$cur_lk_tcp" || "$new_lk_udp" != "$cur_lk_udp" ]]; then
    local compose_version=""
    compose_version="$(docker compose version --short 2>/dev/null || true)"
    if [[ ! "$compose_version" =~ ^v?([0-9]+)\.([0-9]+)\.([0-9]+) ]] ||
       ! (( BASH_REMATCH[1] > 2 ||
            (BASH_REMATCH[1] == 2 && (BASH_REMATCH[2] > 24 ||
             (BASH_REMATCH[2] == 24 && BASH_REMATCH[3] >= 4))) )); then
      die "Automatic LiveKit port reassignment requires Docker Compose 2.24.4 or later. Update Docker Compose and rerun $SELF_CMD."
    fi
  fi

  if [[ "$new_pg" != "$cur_pg" ]]; then
    set_env_value "$env_file" "POSTGRES_PORT" "$new_pg"
  fi
  if [[ "$new_th" != "$cur_th" ]]; then
    set_env_value "$env_file" "TEAMHUB_HTTP_PORT" "$new_th"
  fi
  if [[ "$new_web" != "$cur_web" ]]; then
    set_env_value "$env_file" "WEB_HTTP_PORT" "$new_web"
    local cur_origin=""
    cur_origin="$(read_env_value "$env_file" "WEB_PUBLIC_ORIGIN" || true)"
    if [[ -z "$EXPLICIT_WEB_URL" || "$EXPLICIT_WEB_URL" =~ ^http://(localhost|127\.0\.0\.1):${cur_web}$ ]] &&
       [[ -z "$cur_origin" || "$cur_origin" =~ ^http://(localhost|127\.0\.0\.1)(:[0-9]+)?$ ]]; then
      set_env_value "$env_file" "WEB_PUBLIC_ORIGIN" "http://localhost:$new_web"
      EXPLICIT_WEB_URL=""
      WEB_URL="http://localhost:$new_web"
    fi
  fi
  if [[ "$new_node" != "$cur_node" ]]; then
    set_env_value "$env_file" "NODE_SERVICES_HTTP_PORT" "$new_node"
    local cur_gw=""
    cur_gw="$(read_env_value "$env_file" "AGENT_RUNNER_PUBLIC_GATEWAY_URL" || true)"
    if [[ -z "$cur_gw" || "$cur_gw" =~ ^ws://(127\.0\.0\.1|localhost): ]]; then
      set_env_value "$env_file" "AGENT_RUNNER_PUBLIC_GATEWAY_URL" "ws://127.0.0.1:$new_node/v1/runner-gateway"
    fi
  fi
  if [[ "$new_doc" != "$cur_doc" ]]; then
    set_env_value "$env_file" "DOCUMENT_RUNTIME_HTTP_PORT" "$new_doc"
  fi

  if [[ "$new_lk_http" != "$cur_lk_http" ]]; then
    if [[ -z "$cur_lk_url" || "$cur_lk_url" =~ ^ws://(127\.0\.0\.1|localhost): ]]; then
      set_env_value "$env_file" "LIVEKIT_URL" "ws://127.0.0.1:$new_lk_http"
    fi
  fi
  if [[ "$new_lk_http" != "$cur_lk_http" || "$new_lk_tcp" != "$cur_lk_tcp" || "$new_lk_udp" != "$cur_lk_udp" ]]; then
    mkdir -p "$(dirname "$override_file")"
    cat > "$override_file" <<EOF
services:
  livekit:
    entrypoint: /livekit-server --rtc.tcp_port $new_lk_tcp --udp-port $new_lk_udp
    ports: !override
      - "127.0.0.1:$new_lk_http:7880"
      - "\${LIVEKIT_RTC_BIND_ADDRESS:-127.0.0.1}:$new_lk_tcp:$new_lk_tcp"
      - "\${LIVEKIT_RTC_BIND_ADDRESS:-127.0.0.1}:$new_lk_udp:$new_lk_udp/udp"
EOF
    local compose_files=""
    compose_files="$(read_env_value "$env_file" "COMPOSE_FILE" || printf 'docker-compose.yml')"
    if [[ ":$compose_files:" != *":.local/compose.ports.yml:"* ]]; then
      set_env_value "$env_file" "COMPOSE_FILE" "$compose_files:.local/compose.ports.yml"
    fi
  fi
}

start_compose_server() {
  if [[ ! -f "$REPO_ROOT/.env" ]]; then
    [[ -f "$REPO_ROOT/.env.example" ]] || die "Missing $REPO_ROOT/.env.example."
    cp "$REPO_ROOT/.env.example" "$REPO_ROOT/.env"
    printf '  Created .env from .env.example.\n'
  fi

  mkdir -p "$REPO_ROOT/.linger-runtime/postgres-logs/stack" 2>/dev/null || true
  ensure_compose_ports

  printf '  Starting Linger with Docker Compose...\n'
  (cd "$REPO_ROOT" && docker compose up --build --detach --wait) || die "Docker Compose failed to start Linger."

  local env_origin=""
  env_origin="$(read_env_value "$REPO_ROOT/.env" "WEB_PUBLIC_ORIGIN" || true)"
  if [[ -z "$env_origin" ]]; then
    local env_web_port=""
    env_web_port="$(read_env_value "$REPO_ROOT/.env" "WEB_HTTP_PORT" || printf '3000')"
    env_origin="http://localhost:$env_web_port"
  fi
  WEB_URL="$(normalize_origin "$env_origin" || printf '%s' "$WEB_URL")"
  EXPLICIT_WEB_URL=""

  local waited=0
  while (( waited < 15 )); do
    if probe_linger_origin "$WEB_URL"; then
      break
    fi
    sleep 1
    waited=$((waited + 1))
  done

  if ! probe_linger_origin "$WEB_URL"; then
    die "Linger did not respond at $WEB_URL after Docker Compose started."
  fi
  printf '  Linger server is ready at %s\n' "$WEB_URL"

  prompt_line "  Create the initial owner account now? [Y/n]: "
  local create_owner=""
  create_owner="$(lowercase "$PROMPT_VALUE")"
  if [[ -z "$create_owner" || "$create_owner" == "y" || "$create_owner" == "yes" ]]; then
    local owner_email="owner@linger.local"
    prompt_line "  Owner email [owner@linger.local]: "
    if [[ -n "$PROMPT_VALUE" ]]; then
      owner_email="$PROMPT_VALUE"
    fi

    local owner_pw=""
    while :; do
      prompt_secret "  Owner password (min 8 chars, Enter for 'test1234'): "
      owner_pw="$PROMPT_VALUE"
      if [[ -z "$owner_pw" ]]; then
        owner_pw="test1234"
        printf '  Reminder: change the default password in Settings -> Security.\n'
        break
      fi
      if (( ${#owner_pw} >= 8 )); then
        break
      fi
      printf '  Password must be at least 8 characters.\n'
    done

    local owner_rc=0
    set +e
    printf '%s\n' "$owner_pw" | (
      cd "$REPO_ROOT" &&
      docker compose exec -T teamhub teamhub-account create-owner --email "$owner_email" --password-stdin
    )
    owner_rc=$?
    set -e
    unset owner_pw
    if (( owner_rc != 0 )); then
      printf '  Could not create owner account (an owner may already exist). You can sign in in your browser.\n'
    fi
  fi
}

prompt_custom_url() {
  while :; do
    prompt_line "  Enter Linger server URL (or 'skip' to connect later): "
    local raw="$PROMPT_VALUE"
    if [[ "$(lowercase "$raw")" == "skip" || -z "$raw" ]]; then
      CONNECT_LINGER=0
      return 0
    fi
    local normalized=""
    if ! normalized="$(normalize_origin "$raw")"; then
      printf '  Invalid URL. Use an origin like http://localhost:3000 or https://linger.example.com.\n'
      continue
    fi
    if probe_linger_origin "$normalized"; then
      WEB_URL="$normalized"
      CONNECT_LINGER=1
      printf '  Found Linger server at %s\n' "$WEB_URL"
      return 0
    fi
    printf '  Could not reach a Linger server at %s.\n' "$normalized"
    prompt_line "  Use this URL anyway? [y/N]: "
    local force=""
    force="$(lowercase "$PROMPT_VALUE")"
    if [[ "$force" == "y" || "$force" == "yes" ]]; then
      WEB_URL="$normalized"
      CONNECT_LINGER=1
      return 0
    fi
  done
}

resolve_computer_env() {
  local bin_dir="${LINGER_COMPUTER_BIN_DIR:-$HOME/.local/bin}"
  local runtime_path="$bin_dir:$HOME/.local/bin:$PATH"
  COMPUTER_ENV=("PATH=$runtime_path")
  RESOLVED_PI_BIN=""
  if [[ -x "$HOME/.local/bin/pi" ]]; then
    RESOLVED_PI_BIN="$HOME/.local/bin/pi"
  else
    RESOLVED_PI_BIN="$(PATH="$runtime_path" command -v pi 2>/dev/null || true)"
  fi
}

run_connect_step() {
  local downloader_file="$WORK_DIR/install-linger-computer.sh"
  printf '  Downloading Linger Computer installer from %s...\n' "$WEB_URL"
  curl -fsSL "$WEB_URL/install/linger-computer.sh" -o "$downloader_file" ||
    die "Failed to download the Linger Computer installer from $WEB_URL."
  grep -Fq '# linger-computer-launcher-v2' "$downloader_file" ||
    die "$WEB_URL did not return a valid Linger Computer installer."

  LINGER_WEB_URL="$WEB_URL" bash "$downloader_file" ||
    die "Linger Computer installation failed."

  local env_name
  env_name="$(computer_environment_name "$WEB_URL")"
  local bin_dir="${LINGER_COMPUTER_BIN_DIR:-$HOME/.local/bin}"
  local computer_cli="$bin_dir/linger-computer-$env_name"
  [[ -x "$computer_cli" ]] || die "Expected command was not installed: $computer_cli"

  resolve_computer_env

  local auth_json=""
  auth_json="$("$computer_cli" auth status --json 2>/dev/null || true)"
  if printf '%s' "$auth_json" | grep -Eq '"authorized"[[:space:]]*:[[:space:]]*true'; then
    printf '  This computer is already linked to %s; restarting background daemon...\n' "$WEB_URL"
    env "${COMPUTER_ENV[@]+"${COMPUTER_ENV[@]}"}" "$computer_cli" daemon restart ||
      die "Failed to restart linger-computer-$env_name."
  else
    printf '  Sign in to link this computer to Linger (%s)...\n' "$WEB_URL"
    if [[ -n "$RESOLVED_PI_BIN" ]]; then
      env "${COMPUTER_ENV[@]+"${COMPUTER_ENV[@]}"}" "$computer_cli" login --web-url "$WEB_URL" --pi-path "$RESOLVED_PI_BIN" ||
        die "Could not sign in linger-computer-$env_name."
    else
      env "${COMPUTER_ENV[@]+"${COMPUTER_ENV[@]}"}" "$computer_cli" login --web-url "$WEB_URL" ||
        die "Could not sign in linger-computer-$env_name."
    fi
  fi

  printf '\nDone.\n'
  printf '  Linger server: %s\n' "$WEB_URL"
  printf '  Computer CLI:  linger-computer-%s\n' "$env_name"
  if [[ ":${PATH}:" != *":${bin_dir}:"* ]]; then
    printf '  Note: add %s to PATH if you want to invoke linger-computer-%s directly.\n' "$bin_dir" "$env_name"
  fi
  printf '  Status: %s --status\n' "$SELF_CMD"
}

step_check_server() {
  printf '\n[1/2] Checking Linger server\n'
  WEB_URL="$(default_web_url)"
  if probe_linger_origin "$WEB_URL"; then
    CONNECT_LINGER=1
    printf '  Found Linger server at %s\n' "$WEB_URL"
    return 0
  fi

  printf '  Could not reach a Linger server at %s.\n' "$WEB_URL"
  if compose_available; then
    printf '  Choose how to proceed:\n'
    printf '    1) Start Linger on this computer with Docker Compose (recommended)\n'
    printf '    2) Enter the URL of an existing Linger server\n'
    printf '    3) Skip (connect this computer to Linger later)\n'
    prompt_line "  Choice [1-3] (default: 1): "
    case "${PROMPT_VALUE:-1}" in
      1)
        start_compose_server
        CONNECT_LINGER=1
        ;;
      2)
        prompt_custom_url
        ;;
      3)
        CONNECT_LINGER=0
        ;;
      *)
        die "Invalid choice: $PROMPT_VALUE"
        ;;
    esac
  else
    printf '  Choose how to proceed:\n'
    printf '    1) Enter the URL of an existing Linger server\n'
    printf '    2) Skip (connect this computer to Linger later)\n'
    prompt_line "  Choice [1-2] (default: 1): "
    case "${PROMPT_VALUE:-1}" in
      1)
        prompt_custom_url
        ;;
      2)
        CONNECT_LINGER=0
        ;;
      *)
        die "Invalid choice: $PROMPT_VALUE"
        ;;
    esac
  fi
}

step_connect_linger() {
  printf '\n[2/2] Connecting this computer to Linger\n'
  if (( CONNECT_LINGER == 0 )); then
    printf '  When your Linger server is running, connect with:\n'
    printf '    %s --connect --web-url %s\n' "$SELF_CMD" "$WEB_URL"
    return 0
  fi
  run_connect_step
}

run_connect_mode() {
  check_supported_platform
  WEB_URL="$(default_web_url)"
  if ! probe_linger_origin "$WEB_URL"; then
    printf 'Could not reach a Linger server at %s.\n' "$WEB_URL"
    prompt_custom_url
    if (( CONNECT_LINGER == 0 )); then
      return 0
    fi
  fi
  run_connect_step
}

run_status_mode() {
  local candidate_url=""
  candidate_url="$(default_web_url)"
  local env_name
  env_name="$(computer_environment_name "$candidate_url")"
  local bin_dir="${LINGER_COMPUTER_BIN_DIR:-$HOME/.local/bin}"
  local computer_cli="$bin_dir/linger-computer-$env_name"
  [[ -x "$computer_cli" ]] ||
    die "linger-computer-$env_name is not installed; run $SELF_CMD --connect first."
  printf 'Computer (%s):\n' "linger-computer-$env_name"
  "$computer_cli" daemon status
}

set_mode() {
  local requested="$1"
  if [[ "$MODE" != "guide" && "$MODE" != "$requested" ]]; then
    die "Options --$MODE and --$requested cannot be combined."
  fi
  MODE="$requested"
}

while (( $# > 0 )); do
  case "$1" in
    --web-url)
      (( $# >= 2 )) || die "--web-url requires an origin URL."
      EXPLICIT_WEB_URL="$2"
      shift 2
      ;;
    --web-url=*)
      EXPLICIT_WEB_URL="${1#--web-url=}"
      shift
      ;;
    --connect)
      set_mode "connect"
      shift
      ;;
    --status)
      set_mode "status"
      shift
      ;;
    -h | --help)
      usage
      exit 0
      ;;
    *)
      die "Unknown option: $1 (run $SELF_CMD --help for usage)."
      ;;
  esac
done

case "$MODE" in
  connect) run_connect_mode ;;
  status) run_status_mode ;;
  guide)
    check_supported_platform
    step_check_server
    step_connect_linger
    ;;
esac

#!/usr/bin/env bash
set -Eeuo pipefail

readonly BASE_DIR=/home/ci2p/.local/share/ekdbot/open-webui
readonly COMPOSE_FILE="$BASE_DIR/compose.yaml"
readonly ENV_FILE="$BASE_DIR/.env"
readonly GHCR_TOKEN_FILE="$BASE_DIR/ghcr-read-token"
readonly DOCKER_CONFIG_DIR="$BASE_DIR/docker-auth"
readonly GHCR_USERNAME=enochdongbo
readonly IMAGE_REPO=ghcr.io/enochdongbo/ekdbot-open-webui
readonly TRACKED_IMAGE="$IMAGE_REPO:main"
readonly ACTIVE_FILE="$BASE_DIR/active-release"
readonly PREVIOUS_FILE="$BASE_DIR/previous-release"
readonly HISTORY_FILE="$BASE_DIR/release-history"
readonly HEALTH_TIMEOUT_SECONDS=360
readonly RELEASE_RETENTION_SECONDS=604800

log() {
  printf '[%s] %s\n' "$(date --iso-8601=seconds)" "$*"
}

compose() {
  docker compose --env-file "$ENV_FILE" -f "$COMPOSE_FILE" "$@"
}

write_state() {
  local file=$1 project=$2 image=$3 digest=$4 timestamp=$5
  local temporary
  temporary="$(mktemp "$BASE_DIR/.release-state.XXXXXX")"
  chmod 600 "$temporary"
  printf 'project=%s\nimage=%s\ndigest=%s\npromoted_at=%s\n' \
    "$project" "$image" "$digest" "$timestamp" > "$temporary"
  mv -f "$temporary" "$file"
}

read_state() {
  local file=$1 key value
  STATE_PROJECT=
  STATE_IMAGE=
  STATE_DIGEST=
  STATE_PROMOTED_AT=
  while IFS='=' read -r key value; do
    case "$key" in
      project) STATE_PROJECT=$value ;;
      image) STATE_IMAGE=$value ;;
      digest) STATE_DIGEST=$value ;;
      promoted_at) STATE_PROMOTED_AT=$value ;;
    esac
  done < "$file"
  [[ "$STATE_PROJECT" =~ ^ekdbot-(open-webui|release-[a-f0-9]{12})$ ]]
  [[ "$STATE_IMAGE" =~ ^(ghcr\.io/enochdongbo/ekdbot-open-webui@sha256:[a-f0-9]{64}|ghcr\.io/open-webui/open-webui:[a-zA-Z0-9._-]+)$ ]]
}

wait_healthy() {
  local container_id=$1
  local elapsed=0 status running
  while (( elapsed < HEALTH_TIMEOUT_SECONDS )); do
    status="$(docker inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}missing{{end}}' "$container_id" 2>/dev/null || true)"
    running="$(docker inspect --format '{{.State.Running}}' "$container_id" 2>/dev/null || true)"
    if [[ "$status" == healthy ]]; then
      return 0
    fi
    if [[ "$status" == unhealthy || "$status" == missing || "$running" != true ]]; then
      return 1
    fi
    sleep 10
    elapsed=$((elapsed + 10))
  done
  return 1
}

migration_error_status() {
  local container_id=$1 log_file status=1
  log_file="$(mktemp)"
  if ! docker logs --tail 5000 "$container_id" > "$log_file" 2>&1; then
    rm -f -- "$log_file"
    return 2
  fi
  if grep -F 'Error running migrations:' "$log_file" >/dev/null; then
    status=0
  fi
  rm -f -- "$log_file"
  return "$status"
}

cleanup_test_data() {
  local path=$1
  if [[ "$path" == "$BASE_DIR"/candidate-data/* && ! -L "$path" ]]; then
    rm -rf -- "$path"
  fi
}

prune_old_releases() {
  [[ -f "$HISTORY_FILE" ]] || return 0
  local now index=0 timestamp project image digest age keep
  local temporary
  now="$(date +%s)"
  temporary="$(mktemp "$BASE_DIR/.release-history.XXXXXX")"
  chmod 600 "$temporary"

  while IFS='|' read -r timestamp project image digest; do
    [[ "$timestamp" =~ ^[0-9]+$ ]] || continue
    [[ "$project" =~ ^ekdbot-release-[a-f0-9]{12}$ ]] || continue
    [[ "$digest" =~ ^sha256:[a-f0-9]{64}$ ]] || continue
    [[ "$image" == "$IMAGE_REPO@$digest" ]] || continue
    index=$((index + 1))
    age=$((now - timestamp))
    keep=false
    if (( index <= 2 || age < RELEASE_RETENTION_SECONDS )); then
      keep=true
    fi
    if [[ "$project" == "$ACTIVE_PROJECT" || "$project" == "$PREVIOUS_PROJECT" ]]; then
      keep=true
    fi

    if [[ "$keep" == true ]]; then
      printf '%s|%s|%s|%s\n' "$timestamp" "$project" "$image" "$digest" >> "$temporary"
      continue
    fi

    log "Cleaning expired release $project"
    if compose --project-name "$project" down --remove-orphans &&
      docker image rm "$image" >/dev/null 2>&1; then
      cleanup_test_data "$BASE_DIR/candidate-data/${digest#sha256:}"
    else
      log "Could not fully remove $project; retaining its history for retry"
      printf '%s|%s|%s|%s\n' "$timestamp" "$project" "$image" "$digest" >> "$temporary"
    fi
  done < <(sort -t '|' -k1,1nr "$HISTORY_FILE")

  mv -f "$temporary" "$HISTORY_FILE"
}

[[ -f "$COMPOSE_FILE" ]] || { log "Compose file missing: $COMPOSE_FILE"; exit 1; }
[[ -f "$ENV_FILE" ]] || { log "Private environment file missing: $ENV_FILE"; exit 1; }
[[ -f "$GHCR_TOKEN_FILE" && ! -L "$GHCR_TOKEN_FILE" ]] ||
  { log "Private GHCR read token missing: $GHCR_TOKEN_FILE"; exit 1; }
[[ "$(stat -c '%a' "$GHCR_TOKEN_FILE")" == 600 ]] ||
  { log "GHCR read token must have mode 0600"; exit 1; }
[[ "$(stat -c '%u' "$GHCR_TOKEN_FILE")" == "$(id -u)" ]] ||
  { log "GHCR read token must be owned by the deployment user"; exit 1; }
command -v flock >/dev/null || { log "flock is required"; exit 1; }
exec 9>"$BASE_DIR/deploy.lock"
if ! flock -n 9; then
  log "Another deployment check is still running"
  exit 0
fi
if [[ -L "$DOCKER_CONFIG_DIR" ]]; then
  log "Docker credential directory must not be a symlink"
  exit 1
fi
install -d -m 700 "$DOCKER_CONFIG_DIR"
chmod 700 "$DOCKER_CONFIG_DIR"
[[ "$(stat -c '%u' "$DOCKER_CONFIG_DIR")" == "$(id -u)" ]] ||
  { log "Docker credential directory must be owned by the deployment user"; exit 1; }
if [[ -L "$DOCKER_CONFIG_DIR/config.json" ]]; then
  log "Docker credential file must not be a symlink"
  exit 1
fi
export DOCKER_CONFIG="$DOCKER_CONFIG_DIR"
docker login ghcr.io --username "$GHCR_USERNAME" --password-stdin < "$GHCR_TOKEN_FILE"
chmod 600 "$DOCKER_CONFIG_DIR/config.json"

docker pull "$TRACKED_IMAGE"
candidate_digest="$(docker image inspect "$TRACKED_IMAGE" --format '{{range .RepoDigests}}{{println .}}{{end}}' |
  grep -Eo 'sha256:[a-f0-9]{64}' | head -n 1 || true)"
if [[ ! "$candidate_digest" =~ ^sha256:[a-f0-9]{64}$ ]]; then
  log "Could not resolve the tracked image to an immutable digest"
  exit 1
fi
candidate_image="$IMAGE_REPO@$candidate_digest"
candidate_revision="$(docker image inspect "$candidate_image" --format '{{ index .Config.Labels "org.opencontainers.image.revision" }}')"
if [[ ! "$candidate_revision" =~ ^[0-9a-f]{40,64}$ ]]; then
  log "Tracked image is missing a valid source revision label"
  exit 1
fi

if [[ -f "$ACTIVE_FILE" ]]; then
  read_state "$ACTIVE_FILE" || { log "Active release state is invalid"; exit 1; }
  ACTIVE_PROJECT=$STATE_PROJECT
  ACTIVE_IMAGE=$STATE_IMAGE
  ACTIVE_DIGEST=$STATE_DIGEST
  ACTIVE_PROMOTED_AT=$STATE_PROMOTED_AT
else
  ACTIVE_PROJECT=ekdbot-open-webui
  ACTIVE_CONTAINER="$(compose --project-name "$ACTIVE_PROJECT" ps -q open-webui)"
  if [[ -z "$ACTIVE_CONTAINER" ]]; then
    log "No active service found; start the initial Compose release before enabling automatic promotion"
    exit 0
  fi
  ACTIVE_IMAGE="$(docker inspect --format '{{.Config.Image}}' "$ACTIVE_CONTAINER")"
  ACTIVE_HEALTH="$(docker inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}missing{{end}}' "$ACTIVE_CONTAINER")"
  if [[ "$ACTIVE_HEALTH" != healthy ]] ||
    ! docker port "$ACTIVE_CONTAINER" 8080/tcp | grep -Fxq '127.0.0.1:8080'; then
    log "Initial service is not healthy on loopback port 8080; refusing promotion"
    exit 1
  fi
  ACTIVE_DIGEST=none
  ACTIVE_PROMOTED_AT="$(date +%s)"
  write_state "$ACTIVE_FILE" "$ACTIVE_PROJECT" "$ACTIVE_IMAGE" "$ACTIVE_DIGEST" "$ACTIVE_PROMOTED_AT"
  log "Registered the existing healthy Compose service as the active release"
fi

if [[ "$ACTIVE_IMAGE" == "$candidate_image" ]]; then
  log "Tracked image digest is already active"
  exit 0
fi

ACTIVE_CONTAINER="$(compose --project-name "$ACTIVE_PROJECT" ps -q open-webui)"
if [[ -z "$ACTIVE_CONTAINER" ]]; then
  log "Active release container is missing; refusing promotion"
  exit 1
fi
ACTIVE_HEALTH="$(docker inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}missing{{end}}' "$ACTIVE_CONTAINER")"
if [[ "$ACTIVE_HEALTH" != healthy ]]; then
  log "Active release is not healthy; refusing promotion"
  exit 1
fi

candidate_short="${candidate_digest#sha256:}"
candidate_project="ekdbot-release-${candidate_short:0:12}"
candidate_data_dir="$BASE_DIR/candidate-data/$candidate_short"
install -d -m 700 "$candidate_data_dir"
log "Starting candidate $candidate_revision on loopback port 8081"
if ! OPEN_WEBUI_IMAGE="$candidate_image" DATABASE_URL=sqlite:////app/backend/data/candidate.db \
  WEBUI_HOST_PORT=8081 WEBUI_DATA_DIR="$candidate_data_dir" \
  compose --project-name "$candidate_project" up -d --no-deps open-webui; then
  cleanup_test_data "$candidate_data_dir"
  log "Candidate container could not be started"
  exit 1
fi

candidate_container="$(compose --project-name "$candidate_project" ps -q open-webui)"
if [[ -z "$candidate_container" ]]; then
  compose --project-name "$candidate_project" down --remove-orphans || log "Could not remove failed candidate container"
  cleanup_test_data "$candidate_data_dir"
  log "Candidate container was not created"
  exit 1
fi
if ! candidate_database_url="$(docker inspect --format '{{range .Config.Env}}{{println .}}{{end}}' "$candidate_container" |
  sed -n 's/^DATABASE_URL=//p')"; then
  compose --project-name "$candidate_project" down --remove-orphans || log "Could not remove candidate with unreadable configuration"
  cleanup_test_data "$candidate_data_dir"
  log "Could not verify candidate database configuration; active release remains unchanged"
  exit 1
fi
if [[ "$candidate_database_url" != sqlite:////app/backend/data/candidate.db ]]; then
  compose --project-name "$candidate_project" down --remove-orphans || log "Could not remove candidate with unexpected database configuration"
  cleanup_test_data "$candidate_data_dir"
  log "Candidate database is not isolated SQLite; active release remains unchanged"
  exit 1
fi
if ! wait_healthy "$candidate_container"; then
  compose --project-name "$candidate_project" down --remove-orphans || log "Could not remove failed candidate container"
  cleanup_test_data "$candidate_data_dir"
  log "Candidate did not become ready; active release remains unchanged"
  exit 1
fi
if migration_error_status "$candidate_container"; then
  compose --project-name "$candidate_project" down --remove-orphans || log "Could not remove migration-failed candidate"
  cleanup_test_data "$candidate_data_dir"
  log "Candidate logged a migration error; active release remains unchanged"
  exit 1
else
  migration_status=$?
  if (( migration_status != 1 )); then
    compose --project-name "$candidate_project" down --remove-orphans || log "Could not remove candidate with unreadable logs"
    cleanup_test_data "$candidate_data_dir"
    log "Could not verify candidate migration logs; active release remains unchanged"
    exit 1
  fi
fi

read_state "$ACTIVE_FILE" || { log "Active release state became invalid"; exit 1; }
ACTIVE_PROJECT=$STATE_PROJECT
ACTIVE_IMAGE=$STATE_IMAGE
ACTIVE_DIGEST=$STATE_DIGEST
ACTIVE_PROMOTED_AT=$STATE_PROMOTED_AT
PREVIOUS_PROJECT=$ACTIVE_PROJECT

log "Candidate passed readiness; switching loopback port 8080"
if ! compose --project-name "$ACTIVE_PROJECT" stop open-webui ||
  ! compose --project-name "$candidate_project" stop open-webui ||
  ! OPEN_WEBUI_IMAGE="$candidate_image" WEBUI_HOST_PORT=8080 WEBUI_DATA_DIR="$BASE_DIR/data" \
    compose --project-name "$candidate_project" up -d --no-deps open-webui; then
  log "Promotion failed; restoring the previous release"
  compose --project-name "$candidate_project" stop open-webui || log "Could not stop the candidate"
  compose --project-name "$ACTIVE_PROJECT" start open-webui || {
    log "CRITICAL: previous release could not be restarted"
    exit 1
  }
  if ! wait_healthy "$ACTIVE_CONTAINER"; then
    log "CRITICAL: previous release did not recover its health"
  fi
  cleanup_test_data "$candidate_data_dir"
  exit 1
fi

candidate_container="$(compose --project-name "$candidate_project" ps -q open-webui)"
if [[ -z "$candidate_container" ]] || ! wait_healthy "$candidate_container"; then
  log "Promoted container failed readiness; restoring the previous release"
  compose --project-name "$candidate_project" stop open-webui || log "Could not stop the candidate"
  compose --project-name "$ACTIVE_PROJECT" start open-webui || {
    log "CRITICAL: previous release could not be restarted"
    exit 1
  }
  if ! wait_healthy "$ACTIVE_CONTAINER"; then
    log "CRITICAL: previous release did not recover its health"
  fi
  cleanup_test_data "$candidate_data_dir"
  exit 1
fi
if migration_error_status "$candidate_container"; then
  log "Promoted container logged a migration error; restoring the previous release"
  compose --project-name "$candidate_project" stop open-webui || log "Could not stop the candidate"
  compose --project-name "$ACTIVE_PROJECT" start open-webui || {
    log "CRITICAL: previous release could not be restarted"
    exit 1
  }
  if ! wait_healthy "$ACTIVE_CONTAINER"; then
    log "CRITICAL: previous release did not recover its health"
  fi
  cleanup_test_data "$candidate_data_dir"
  exit 1
else
  migration_status=$?
  if (( migration_status != 1 )); then
    log "Could not verify promoted migration logs; restoring the previous release"
    compose --project-name "$candidate_project" stop open-webui || log "Could not stop the candidate"
    compose --project-name "$ACTIVE_PROJECT" start open-webui || {
      log "CRITICAL: previous release could not be restarted"
      exit 1
    }
    if ! wait_healthy "$ACTIVE_CONTAINER"; then
      log "CRITICAL: previous release did not recover its health"
    fi
    cleanup_test_data "$candidate_data_dir"
    exit 1
  fi
fi

now="$(date +%s)"
write_state "$PREVIOUS_FILE" "$ACTIVE_PROJECT" "$ACTIVE_IMAGE" "$ACTIVE_DIGEST" "$ACTIVE_PROMOTED_AT"
write_state "$ACTIVE_FILE" "$candidate_project" "$candidate_image" "$candidate_digest" "$now"
ACTIVE_PROJECT=$candidate_project
if [[ -f "$HISTORY_FILE" ]]; then
  awk -F '|' -v digest="$candidate_digest" '$4 != digest' "$HISTORY_FILE" > "$HISTORY_FILE.tmp"
  mv -f "$HISTORY_FILE.tmp" "$HISTORY_FILE"
fi
printf '%s|%s|%s|%s\n' "$now" "$candidate_project" "$candidate_image" "$candidate_digest" >> "$HISTORY_FILE"
chmod 600 "$HISTORY_FILE"
cleanup_test_data "$candidate_data_dir"
log "Release $candidate_revision is healthy and active"
prune_old_releases

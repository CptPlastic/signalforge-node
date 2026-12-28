#!/bin/sh
set -eu

# Restore keys that compose left empty. A blank `environment:` pass-through
# overrides service env_file values, which silently disabled password login
# when stacks were started without --env-file.
load_missing_env_file() {
  file="$1"
  if [ ! -f "$file" ]; then
    return 0
  fi
  while IFS= read -r line || [ -n "$line" ]; do
    line=$(printf '%s' "$line" | tr -d '\r')
    case "$line" in
      ''|\#*) continue ;;
    esac
    key=${line%%=*}
    value=${line#*=}
    case "$key" in
      ''|*[!A-Za-z0-9_]*|[0-9]*) continue ;;
    esac
    case "$value" in
      \"*\") value=${value#\"}; value=${value%\"} ;;
      \'*\') value=${value#\'}; value=${value%\'} ;;
    esac
    current=$(eval "printf '%s' \"\${$key-}\"")
    if [ -z "$current" ]; then
      export "$key=$value"
    fi
  done < "$file"
}

for env_file in /stack/.env.production /stack/.env.peer /stack/.env; do
  load_missing_env_file "$env_file"
done

mkdir -p /data /data/call-archive /etc/signalforge

# Generate s3cmd config for DigitalOcean Spaces when credentials are provided.
# https://docs.digitalocean.com/products/spaces/reference/s3cmd/
if [ -n "${SPACES_ACCESS_KEY:-}" ] && [ -n "${SPACES_SECRET_KEY:-}" ] && [ -n "${SPACES_ENDPOINT:-}" ]; then
  s3cfg_path="${CALL_ARCHIVE_S3CFG:-/etc/signalforge/s3cfg}"
  mkdir -p "$(dirname "$s3cfg_path")"
  cat >"$s3cfg_path" <<EOF
[default]
access_key = ${SPACES_ACCESS_KEY}
secret_key = ${SPACES_SECRET_KEY}
host_base = ${SPACES_ENDPOINT}
host_bucket = %(bucket)s.${SPACES_ENDPOINT}
use_https = True
signature_v2 = False
EOF
  chmod 600 "$s3cfg_path"
fi

if [ "$(id -u)" = "0" ]; then
  # Keep database and archive volumes writable for the app user, then drop privileges.
  chown -R app:app /data /etc/signalforge
  exec su-exec app "$@"
fi

exec "$@"

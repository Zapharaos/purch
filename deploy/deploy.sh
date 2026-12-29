#!/usr/bin/env bash
# Usage: ./deploy.sh <tag>                e.g. ./deploy.sh v0.4.2  or  ./deploy.sh sha-abc1234
#        ./deploy.sh rollback             puts back the tag of the previous deployment (code only)
#        ./deploy.sh restore <dump-file>  replaces the database by a dump (after a bad migration)
# Every deployment first dumps the database into ./backups and records the tag it replaces.
set -euo pipefail
cd "$(dirname "$0")"

KEEP_BACKUPS=${KEEP_BACKUPS:-20}
umask 077   # dumps hold password hashes
mkdir -p backups

current_tag() { sed -n 's/^PURCH_TAG=//p' .env | tail -n1; }
set_tag() {
  sed -i '/^PURCH_TAG=/d' .env
  echo "PURCH_TAG=$1" >> .env
}

# in_postgres SCRIPT: runs a shell script in the postgres container, with its POSTGRES_* variables
in_postgres() { docker compose exec -T postgres sh -euc "$1"; }

dump() {
  local file
  file="backups/purch-$(date +%Y%m%d-%H%M%S)-$(current_tag).sql.gz"
  echo "==> Dump of the database to $file"
  in_postgres 'pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" --no-owner' | gzip > "$file.tmp"
  mv "$file.tmp" "$file"
  ls -1t backups/*.sql.gz | tail -n +"$((KEEP_BACKUPS + 1))" | xargs -r rm --
}

# Runs before anything changes: a wrong tag stops the script here
pull() {
  echo "==> Pull $1"
  PURCH_TAG=$1 docker compose pull purch purch-ui
}

up() {
  echo "==> Restart (waits for the healthchecks)"
  docker compose up -d --wait --wait-timeout 180
  docker compose ps
}

case "${1:-}" in
  rollback)
    [ -f .previous-tag ] || { echo "No previous deployment recorded"; exit 1; }
    tag=$(cat .previous-tag)
    echo "==> Rollback to $tag"
    echo "    (if the bad version migrated the database, then restore the dump taken before it: ./deploy.sh restore backups/<file>)"
    pull "$tag"
    set_tag "$tag"
    up
    ;;
  restore)
    file=${2:?dump file}
    gzip -t "$file"
    docker compose up -d --wait postgres
    # The dump goes to a side database first: if it is broken, the live one is untouched
    echo "==> Load $file"
    in_postgres 'dropdb -U "$POSTGRES_USER" --if-exists purch_restore; createdb -U "$POSTGRES_USER" purch_restore'
    gunzip -c "$file" | in_postgres 'psql -q -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d purch_restore > /dev/null'
    docker compose stop purch-ui purch
    dump
    echo "==> Replace the database"
    in_postgres 'dropdb -U "$POSTGRES_USER" --force "$POSTGRES_DB"
      psql -q -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d postgres -c "ALTER DATABASE purch_restore RENAME TO \"$POSTGRES_DB\""'
    up
    ;;
  ""|-*)
    sed -n 2,5p "$0"; exit 1 ;;
  *)
    pull "$1"
    docker compose up -d --wait postgres
    dump
    previous=$(current_tag)
    # Deploying the same tag again must not lose the version to roll back to
    if [ "$previous" != "$1" ]; then echo "$previous" > .previous-tag; fi
    set_tag "$1"
    up
    ;;
esac

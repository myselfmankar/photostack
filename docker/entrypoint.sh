#!/bin/sh
# Container entrypoint.
#
# Normally it just starts PhotoStack against DATABASE_URL. When DATABASE_URL is
# unset and the image was built with WITH_POSTGRES=true (the public demo), it
# first starts a throwaway Postgres inside the container. The demo is read-only
# and indexed from demo-photos/ on every start, so nothing needs to persist.
set -e

if [ -z "$DATABASE_URL" ] && [ -d /usr/lib/postgresql ]; then
  PATH="$(echo /usr/lib/postgresql/*/bin):$PATH"
  export PGDATA=/tmp/pgdata PGHOST=/tmp PGUSER=photostack
  rm -rf "$PGDATA"
  initdb --auth=trust --no-sync >/dev/null
  # Unix socket only, small memory footprint, no durability needed.
  pg_ctl --wait --log=/tmp/postgres.log start \
    --options="-c listen_addresses='' -c unix_socket_directories=/tmp -c shared_buffers=32MB -c fsync=off" >/dev/null
  createdb photostack
  export DATABASE_URL="postgres://photostack@/photostack?host=/tmp"
  echo "embedded Postgres started (temporary; rebuilt on every start)"
fi

exec photostack

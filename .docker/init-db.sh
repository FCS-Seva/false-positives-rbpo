#!/bin/sh
set -eu

case "$DB_PASSWORD" in
  *[!a-zA-Z0-9]*|'')
    echo "DB_PASSWORD must contain only ASCII letters or digits" >&2
    exit 1
    ;;
esac

psql --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" \
  --set=ON_ERROR_STOP=1 --set=app_password="$DB_PASSWORD" <<'SQL'
CREATE ROLE helpdesk LOGIN PASSWORD :'app_password';
ALTER DATABASE helpdesk_ek3 OWNER TO helpdesk;
SQL

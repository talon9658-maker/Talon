#!/bin/sh
(
set -eu

# The official PostgreSQL entrypoint invokes this file only for an empty data volume.
plan=$(mktemp)
trap 'rm -f "$plan"' EXIT

export TALON_APP_PASSWORD="$(cat /run/secrets/talon_postgres_app_password)"
export TALON_READER_PASSWORD="$(cat /run/secrets/talon_postgres_reader_password)"
test -n "$TALON_APP_PASSWORD"
test -n "$TALON_READER_PASSWORD"

cat > "$plan" <<'SQL'
\getenv app_password TALON_APP_PASSWORD
\getenv reader_password TALON_READER_PASSWORD
REVOKE ALL ON DATABASE talon FROM PUBLIC;
REVOKE ALL ON SCHEMA public FROM PUBLIC;
CREATE ROLE talon_app LOGIN PASSWORD :'app_password';
CREATE ROLE talon_reader LOGIN PASSWORD :'reader_password';
ALTER ROLE talon_reader SET default_transaction_read_only = on;
GRANT CONNECT ON DATABASE talon TO talon_app, talon_reader;
GRANT USAGE ON SCHEMA public TO talon_app, talon_reader;
CREATE TABLE postgres_schema_migration (
    version TEXT PRIMARY KEY,
    sha256 TEXT NOT NULL,
    applied_at BIGINT NOT NULL
);
SQL

export LC_ALL=C
for migration in /etc/talon/postgres_migrations/*.sql; do
    digest=$(sed 's/\r$//' "$migration" | sha256sum)
    printf "\\\\i '%s'\n" "$migration" >> "$plan"
    printf "INSERT INTO postgres_schema_migration VALUES ('postgres_migrations/%s','%s',(EXTRACT(EPOCH FROM clock_timestamp())*1000)::bigint);\n" \
        "${migration##*/}" "${digest%% *}" >> "$plan"
done

cat >> "$plan" <<'SQL'
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO talon_app;
REVOKE INSERT, UPDATE, DELETE ON postgres_schema_migration FROM talon_app;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO talon_app;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO talon_reader;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT ON TABLES TO talon_reader;
SQL

psql -X --no-password --single-transaction --set=ON_ERROR_STOP=1 \
    --username="$POSTGRES_USER" --dbname="$POSTGRES_DB" --file="$plan"
)

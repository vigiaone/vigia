#!/bin/sh
# Runs once, as the PostgreSQL superuser, on an empty data directory (docker-entrypoint-initdb.d).
# vigia_one owns the database vigia_one and is not a superuser; vigia creates and migrates its
# own tables at start.
set -eu
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" -v vp="$VIGIA_DB_PASSWORD" <<'SQL'
CREATE ROLE vigia_one LOGIN PASSWORD :'vp';
CREATE DATABASE vigia_one OWNER vigia_one;
SQL

#!/bin/sh
# Two databases, each owned by its own role, no superuser.
set -eu
psql -v ON_ERROR_STOP=1 -U postgres \
  -v zp="$ZITADEL_DB_PASSWORD" -v vp="$VIGIA_DB_PASSWORD" <<'SQL'
CREATE ROLE zitadel LOGIN PASSWORD :'zp';
CREATE DATABASE zitadel OWNER zitadel;
CREATE ROLE vigia_one LOGIN PASSWORD :'vp';
CREATE DATABASE vigia_one OWNER vigia_one;
SQL

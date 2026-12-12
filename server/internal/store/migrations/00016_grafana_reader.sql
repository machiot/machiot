-- +goose Up

-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'iotd_reader') THEN
        CREATE ROLE iotd_reader NOLOGIN;
    END IF;
EXCEPTION WHEN insufficient_privilege THEN
    RAISE EXCEPTION 'iotd_reader: % cannot create roles. As an administrator run: CREATE ROLE iotd_reader NOLOGIN; GRANT iotd_reader TO % WITH ADMIN OPTION;', current_user, current_user;
END
$$;
-- +goose StatementEnd
GRANT SELECT ON telemetry, pins, devices TO iotd_reader;

-- +goose StatementBegin
CREATE FUNCTION iotd_reader_org() RETURNS text LANGUAGE sql STABLE AS $$ SELECT NULL::text $$;
-- +goose StatementEnd

CREATE POLICY reader_org ON telemetry AS RESTRICTIVE FOR SELECT TO iotd_reader USING (org_id = iotd_reader_org());
CREATE POLICY reader_org ON pins AS RESTRICTIVE FOR SELECT TO iotd_reader USING (org_id = iotd_reader_org());
CREATE POLICY reader_org ON devices AS RESTRICTIVE FOR SELECT TO iotd_reader USING (org_id = iotd_reader_org());

-- +goose StatementBegin
CREATE PROCEDURE iotd_bind_reader(org text) LANGUAGE plpgsql AS $$
BEGIN
    EXECUTE format('CREATE OR REPLACE FUNCTION iotd_reader_org() RETURNS text LANGUAGE sql STABLE AS %L',
                   'SELECT ' || quote_literal(org) || '::text');
    EXECUTE format('ALTER ROLE iotd_reader IN DATABASE %I SET app.org_id = %L', current_database(), org);
    EXECUTE format('ALTER ROLE iotd_reader IN DATABASE %I SET statement_timeout = %L', current_database(), '30s');
END
$$;
-- +goose StatementEnd
REVOKE ALL ON PROCEDURE iotd_bind_reader(text) FROM PUBLIC;

-- +goose Down
DROP PROCEDURE iotd_bind_reader(text);
DROP POLICY reader_org ON devices;
DROP POLICY reader_org ON pins;
DROP POLICY reader_org ON telemetry;
DROP FUNCTION iotd_reader_org();
REVOKE SELECT ON telemetry, pins, devices FROM iotd_reader;

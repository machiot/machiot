-- +goose Up
-- FORCE makes the table owner obey RLS too. The owner keeps full access
-- only through system_access, i.e. inside store.System, which sets
-- app.system. InOrg runs as iotd_rls, which system_access does not name.
-- Superusers and BYPASSRLS roles still ignore RLS (docs/server/deployment.md).
-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOR t IN
    SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
    WHERE n.nspname = current_schema() AND c.relkind IN ('r', 'p') AND NOT c.relispartition
      AND (c.relname = 'orgs' OR EXISTS (SELECT 1 FROM pg_attribute a
           WHERE a.attrelid = c.oid AND a.attname = 'org_id' AND NOT a.attisdropped))
  LOOP
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY system_access ON %I TO CURRENT_USER
      USING (current_setting('app.system', true) = 'on')
      WITH CHECK (current_setting('app.system', true) = 'on')$p$, t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOR t IN
    SELECT c.relname FROM pg_policy p JOIN pg_class c ON c.oid = p.polrelid
    JOIN pg_namespace n ON n.oid = c.relnamespace
    WHERE n.nspname = current_schema() AND p.polname = 'system_access'
  LOOP
    EXECUTE format('DROP POLICY system_access ON %I', t);
    EXECUTE format('ALTER TABLE %I NO FORCE ROW LEVEL SECURITY', t);
  END LOOP;
END $$;
-- +goose StatementEnd

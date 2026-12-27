-- The group logins, as Cypher's own setup.sql makes them.
do $$
declare v_role text;
begin
  foreach v_role in array array['cypher_owner', 'cypher_app', 'cypher_gate', 'cypher_worker'] loop
    if not exists (select 1 from pg_roles where rolname = v_role) then
      execute format('create role %I nologin', v_role);
    end if;
  end loop;
end $$;
create schema if not exists cypher authorization cypher_owner;

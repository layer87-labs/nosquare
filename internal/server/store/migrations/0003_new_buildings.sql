-- An AI client may create buildings if the person has allowed that apart from everything else. A new building belongs to
-- the person, counts against their limit, and is ticked for the connection that has made it.
alter table grants add column may_create boolean not null default false check (may_write or not may_create);

create function app_may_create() returns boolean language sql stable security definer set search_path = public, pg_temp
  return app_kind() = 'account' or exists (select from grants g where g.id = app_grant() and g.account_id = app_person()
    and g.may_create and g.revoked_at is null);

create or replace function may_own_more(default_limit integer) returns boolean language sql stable security definer
  set search_path = public, pg_temp
  return app_may_create() and exists (select from accounts a where a.id = app_person() and a.status = 'active' and not has_enough(a, default_limit));

create or replace function create_building(new_id uuid, new_name text, default_limit integer) returns boolean
  language plpgsql security definer set search_path = public, pg_temp as $$
declare
  me accounts;
begin
  select * into me from accounts where id = app_person() and status = 'active' for update;
  if not found or not app_may_create() then
    raise exception 'no active account' using errcode = '42501';
  end if;
  if has_enough(me, default_limit) then
    return false;
  end if;
  insert into buildings (id, name, created_by) values (new_id, new_name, me.id);
  insert into building_members (building_id, account_id, role, added_by) values (new_id, me.id, 'owner', me.id);
  if app_grant() is not null then
    insert into grant_buildings (grant_id, building_id) values (app_grant(), new_id);
  end if;
  return true;
end $$;

revoke execute on all functions in schema public from public;

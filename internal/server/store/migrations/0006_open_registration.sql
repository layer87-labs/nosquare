-- For an instance that everybody may join: limits that one stranger cannot use up for all others, and an administration
-- that sees how much an account takes up, never what it holds.

-- Browsers in which somebody has signed in before. Their mails have places of their own, so that nobody who only knows the
-- address can use those up. The hash is one of the address and a secret that only the browser has.
create table known_browsers (
  hash         bytea primary key check (length(hash) = 32),
  account_id   uuid not null references accounts on delete cascade,
  last_used_at timestamptz not null default now()
);
create index known_browsers_account on known_browsers (account_id);
alter table known_browsers enable row level security;
create policy auth_only on known_browsers using (app_kind() in ('auth', 'system'));

alter table mail_outbox
  add column known boolean not null default false, -- asked for in a browser that has signed in before
  add column urgent boolean not null default false, -- goes out before all others
  add column only_from text not null default '',   -- a network: goes out only to somebody who has signed in from there
  add column network text not null default '';     -- that somebody has asked from; the row is deleted after a day

-- When an administrator has chosen the limit of an account. Any other limit is from an invitation and falls when everybody
-- may have buildings.
alter table accounts add column limit_chosen_at timestamptz;
update accounts a set limit_chosen_at = now() where building_limit is not null
  and exists (select from audit_log l where l.action = 'account.administer' and l.target = a.id::text);

create index audit_log_instance on audit_log (at desc) where building_id is null;

create function lift_invited_limits() returns void language plpgsql security definer set search_path = public, pg_temp as $$
begin
  if coalesce(app_kind(), '') <> 'system' then
    raise exception 'only the server itself' using errcode = '42501';
  end if;
  update accounts set building_limit = null where building_limit is not null and limit_chosen_at is null;
end $$;

-- Whether somebody has signed in to an address from a network within the time the log is kept.
create function signed_in_from(address text, place text) returns boolean language sql stable security definer
  set search_path = public, pg_temp
  return app_kind() in ('auth', 'system') and exists (select from accounts a join audit_log l on l.actor_id = a.id
    where a.email = address and l.action = 'session.create' and l.network = place);

-- What a building takes up in the database: what counts for its owner, and the results that are kept for speed.
create function taken_up(target uuid) returns bigint language sql stable security definer set search_path = public, pg_temp
  return (select b.stored_bytes + coalesce((select sum(length(g.data) + length(g.report)) from geometries g where g.building_id = b.id), 0)
          from buildings b where b.id = target)::bigint;

create function instance_bytes() returns bigint language sql stable security definer set search_path = public, pg_temp
  return ((select coalesce(sum(stored_bytes), 0) from buildings) + (select coalesce(sum(length(data) + length(report)), 0) from geometries))::bigint;

-- Which limit of the instance keeps a building from growing; null when there is room. For the first 30 days an account may
-- take up a fifth of new_bytes, more every day, and it has to stop when four fifths of the instance are full; the rest is for those who were
-- there before. An account whose limit an administrator has chosen is not new. new_bytes 0: nobody is new.
create function lacks_room(target uuid, new_bytes bigint, all_bytes bigint) returns text
  language plpgsql security definer set search_path = public, pg_temp as $$
declare
  taken bigint := instance_bytes();
  newcomer accounts;
begin
  if app_role(target) is null then
    raise exception 'not a member' using errcode = '42501';
  end if;
  if taken > all_bytes then
    return 'instance_bytes';
  end if;
  if new_bytes = 0 then
    return null;
  end if;
  for newcomer in select a.* from accounts a join building_members m on m.account_id = a.id
      where m.building_id = target and m.role = 'owner' and a.created_at > now() - interval '30 days' and a.limit_chosen_at is null and not a.is_admin loop
    if taken > all_bytes / 5 * 4 then
      return 'instance_bytes';
    end if;
    if new_bytes * (0.2 + 0.8 * extract(epoch from now() - newcomer.created_at) / (30 * 86400)) < (select sum(taken_up(m.building_id)) from building_members m where m.account_id = newcomer.id and m.role = 'owner') then
      return 'new_account_bytes';
    end if;
  end loop;
  return null;
end $$;

-- Administration ------------------------------------------------------------------------------------------------------------

-- Accounts as an administrator sees them: numbers, no names or contents of buildings.
create function administered(search text, which text, one uuid, how_many integer, skip integer)
  returns table (id uuid, email text, name text, status text, closed_at timestamptz, is_admin boolean, building_limit integer,
    created_at timestamptz, last_sign_in timestamptz, buildings bigint, bytes bigint, sessions bigint, found bigint)
  language sql stable security definer set search_path = public, pg_temp as $$
  with chosen as (
    select a.*, count(*) over () as found from accounts a
    where app_is_admin() and (search = '' or strpos(a.email, lower(search)) > 0 or strpos(lower(a.name), lower(search)) > 0)
      and (which = '' or a.status = which) and (one is null or a.id = one)
    order by a.created_at desc, a.id desc limit how_many offset skip)
  select c.id, c.email, c.name, c.status, c.closed_at, c.is_admin, c.building_limit, c.created_at,
    (select max(l.at) from audit_log l where l.actor_id = c.id and l.action = 'session.create'),
    (select count(*) from building_members m join buildings b on b.id = m.building_id
      where m.account_id = c.id and m.role = 'owner' and b.deleted_at is null),
    (select coalesce(sum(taken_up(m.building_id)), 0)::bigint from building_members m where m.account_id = c.id and m.role = 'owner'),
    (select count(*) from sessions s where s.account_id = c.id and s.revoked_at is null and s.expires_at > now()
      and s.last_used_at > now() - interval '30 days'),
    c.found
  from chosen c order by c.created_at desc, c.id desc
$$;

-- What happens to the buildings of an account that is deleted: how many go, how many other people lose them, how many stay.
create function administered_farewell(target uuid) returns table (gone bigint, losing bigint, stays bigint)
  language sql stable security definer set search_path = public, pg_temp as $$
  with mine as (
    select m.building_id, m.role = 'owner' and not exists (select from building_members o
      where o.building_id = m.building_id and o.account_id <> target and o.role = 'owner') as alone
    from building_members m join buildings b on b.id = m.building_id
    where app_is_admin() and m.account_id = target and b.deleted_at is null)
  select (select count(*) from mine where alone),
    (select count(distinct o.account_id) from building_members o join mine using (building_id) where mine.alone and o.account_id <> target),
    (select count(*) from mine where not alone)
$$;

-- An administrator is not locked out or deleted by another one: the configuration makes administrators, so it has to
-- unmake them first.
create or replace function administer_account(target uuid, new_status text, new_limit integer) returns boolean
  language plpgsql security definer set search_path = public, pg_temp as $$
begin
  if not app_is_admin() or new_status = 'disabled' and exists (select from accounts where id = target and is_admin) then
    return false;
  end if;
  -- whether its owner has closed it is something else and stays as it is: it is erased in time, and enabling does not reopen it
  update accounts set disabled = coalesce(new_status = 'disabled', disabled), building_limit = new_limit,
    limit_chosen_at = case when new_limit is null then null when new_limit is distinct from building_limit then now() else limit_chosen_at end where id = target;
  if not found then
    return false;
  end if;
  if new_status = 'disabled' then
    update sessions set revoked_at = now() where account_id = target and revoked_at is null;
    update grants set revoked_at = now() where account_id = target and revoked_at is null;
  end if;
  return true;
end $$;

-- Signs an account out everywhere, AI clients included.
create function administer_sessions(target uuid) returns boolean
  language plpgsql security definer set search_path = public, pg_temp as $$
begin
  if not app_is_admin() or not exists (select from accounts where id = target) then
    return false;
  end if;
  update sessions set revoked_at = now() where account_id = target and revoked_at is null;
  update grants set revoked_at = now() where account_id = target and revoked_at is null;
  delete from known_browsers where account_id = target;
  return true;
end $$;

-- Locks or unlocks and leaves the limit alone, so that two administrators do not undo what the other one does.
create function lock_account(target uuid, locked boolean) returns boolean
  language plpgsql security definer set search_path = public, pg_temp as $$
begin
  perform from accounts where id = target for update;
  return administer_account(target, case when locked then 'disabled' else 'active' end, (select building_limit from accounts where id = target));
end $$;

-- Erases an account and the buildings that only it owns at once; nobody can take it back. For an administrator, when
-- somebody abuses the instance, but not on another administrator. Buildings with other owners stay.
create function erase_account(target uuid) returns boolean
  language plpgsql security definer set search_path = public, pg_temp as $$
declare
  one accounts;
begin
  if not app_is_admin() then
    return false;
  end if;
  perform close_account_of(target); -- false when that has happened before
  select * into one from accounts where id = target and closed_at is not null and not is_admin for update;
  if not found then
    return false;
  end if;
  delete from buildings b where b.deleted_at is not null
    and exists (select from building_members m where m.building_id = b.id and m.account_id = one.id and m.role = 'owner')
    and not exists (select from building_members m where m.building_id = b.id and m.account_id <> one.id and m.role = 'owner');
  delete from access_requests where email = one.email;
  delete from invitations where email = one.email;
  delete from accounts where id = one.id;
  return true;
end $$;

-- Closes an account: what nobody else owns is deleted with it, everything else is left. Both can be taken back for 30
-- days, the first one by the person who signs in again. An administrator may do it to others, also to a locked account.
create function close_account_of(target uuid) returns boolean language plpgsql security definer set search_path = public, pg_temp as $$
declare
  one accounts;
begin
  select * into one from accounts where id = target and closed_at is null for update;
  if not found or not (one.id is not distinct from app_account() and one.status = 'active' or app_is_admin() and not one.is_admin) then
    return false;
  end if;
  perform from buildings where id in (select building_id from building_members where account_id = one.id) order by id for update;
  update buildings b set deleted_at = now() where b.deleted_at is null
    and exists (select from building_members m where m.building_id = b.id and m.account_id = one.id and m.role = 'owner')
    and not exists (select from building_members m where m.building_id = b.id and m.account_id <> one.id and m.role = 'owner');
  delete from building_members mine where mine.account_id = one.id
    and exists (select from building_members m where m.building_id = mine.building_id and m.account_id <> one.id and m.role = 'owner');
  update invitations set revoked_at = now() where invited_by = one.id and accepted_at is null and revoked_at is null;
  update sessions set revoked_at = now() where account_id = one.id and revoked_at is null;
  update grants set revoked_at = now() where account_id = one.id and revoked_at is null;
  update accounts set closed_at = now() where id = one.id;
  return true;
end $$;

create or replace function close_account() returns boolean language sql security definer set search_path = public, pg_temp
  return close_account_of(app_account());

revoke execute on all functions in schema public from public;

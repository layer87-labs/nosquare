-- How much an instance is used: counts, and nothing about whom or what they are. The server role has no right to look at
-- buildings and invitations of others, so the owner counts. Nothing new is stored: these moments are kept anyway.
create function instance_usage()
  returns table (active bigint, disabled bigint, closed bigint, used_1 bigint, used_7 bigint, used_30 bigint, with_ai bigint,
    changed_7 bigint, changed_30 bigint, shared bigint, invitations bigint)
  language sql stable security definer set search_path = public, pg_temp as $$
  with moments as (
    select account_id, last_used_at as at from sessions
    union all select account_id, last_used_at from grants
    -- a session goes a day after signing out, the entry about signing in stays
    union all select actor_id, at from audit_log where building_id is null and action = 'session.create' and at > now() - interval '30 days'
  ), people as (
    select a.status, m.at from accounts a left join (select account_id, max(at) as at from moments group by account_id) m on m.account_id = a.id
  ), accounts_now as (
    select count(*) filter (where status = 'active') as active, count(*) filter (where status = 'disabled') as disabled,
      count(*) filter (where status = 'closed') as closed,
      count(*) filter (where status = 'active' and at > now() - interval '1 day') as used_1,
      count(*) filter (where status = 'active' and at > now() - interval '7 days') as used_7,
      count(*) filter (where status = 'active' and at > now() - interval '30 days') as used_30
    from people
  ), buildings_now as (
    select count(*) filter (where updated_at > now() - interval '7 days') as changed_7,
      count(*) filter (where updated_at > now() - interval '30 days') as changed_30,
      count(*) filter (where (select count(*) from building_members m where m.building_id = b.id) > 1) as shared
    from buildings b where deleted_at is null
  )
  select a.active, a.disabled, a.closed, a.used_1, a.used_7, a.used_30,
    (select count(distinct g.account_id) from grants g join accounts o on o.id = g.account_id
      where g.activated_at is not null and g.revoked_at is null and o.status = 'active'),
    b.changed_7, b.changed_30, b.shared, (select count(*) from invitations i where is_open(i))
  from accounts_now a, buildings_now b
  where app_kind() = 'system' or app_is_admin()
$$;

revoke execute on all functions in schema public from public;

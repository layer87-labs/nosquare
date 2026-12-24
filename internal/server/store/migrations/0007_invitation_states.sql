-- What has become of an invitation, for whoever invited, the people who may invite, and administrators.

-- What is known about the mail: null (from before this), waiting, sent (the mail server has taken it, which says nothing
-- about reading), refused (it has not, for good), held (it never left this server).
alter table invitations
  add column mail_state text check (mail_state in ('waiting', 'sent', 'refused', 'held')),
  add column mail_reason text,
  add column mail_at timestamptz,
  add column opened_at timestamptz,
  add column declined_at timestamptz;

alter table mail_outbox
  add column invitation uuid,
  add column reason text not null default '';

-- Addresses that want no invitations, as hashes: nothing else about them is kept.
create table no_invitations (
  hash  bytea primary key,
  since timestamptz not null default now()
);
create function address_hash(address text) returns bytea language sql immutable set search_path = pg_catalog as $$
  select sha256(convert_to('no invitations' || chr(10) || address, 'UTF8'))
$$;
alter table no_invitations enable row level security; -- only the functions below get to it

-- Whoever is invited withdraws an invitation by declining it.
create function note_declined() returns trigger language plpgsql security definer set search_path = public, pg_temp as $$
begin
  if exists (select from accounts where id = app_account() and email = new.email and id <> new.invited_by) then
    new.declined_at := now();
  end if;
  return new;
end $$;
create trigger declined before update of revoked_at on invitations for each row
  when (old.revoked_at is null and new.revoked_at is not null) execute function note_declined();

-- The end of a mail. Its text goes, and an invitation keeps the result.
create function finish_mail(mail uuid, outcome text, why text) returns boolean
  language plpgsql security definer set search_path = public, pg_temp as $$
declare
  about uuid;
begin
  if app_kind() <> 'system' then
    return false;
  end if;
  update mail_outbox set done_at = now(), result = outcome, reason = why, body = '', html = ''
    where id = mail and not (why = 'late' and done_at is not null) -- another replica may have sent it meanwhile
    returning invitation into about;
  if not found then
    return false;
  end if;
  update invitations set mail_at = now(), mail_reason = why,
    mail_state = case when outcome = 'sent' then 'sent' when outcome = 'dropped' and why <> 'late' and why <> 'relay' then 'refused' else 'held' end
    where id = about;
  return true;
end $$;

-- Somebody has done something on the page of an invitation.
create function invitation_opened(token bytea) returns void
  language sql security definer set search_path = public, pg_temp as $$
  update invitations i set opened_at = now() where i.token_hash = token and i.opened_at is null and is_open(i)
$$;

-- The holder of a link wants no more invitations. The link is in the mail only, so nobody else can ask for this.
create function stop_invitations(token bytea) returns void
  language sql security definer set search_path = public, pg_temp as $$
  insert into no_invitations (hash) select address_hash(email) from invitations where token_hash = token on conflict do nothing
$$;

-- Whether there is an invitation with this link, open or not: whoever holds the link can still say that they want no more.
create function was_invited(token bytea) returns boolean
  language sql stable security definer set search_path = public, pg_temp as $$
  select exists (select from invitations where token_hash = token)
$$;

-- The same for somebody who is signed in, both ways.
create function want_invitations(wanted boolean) returns void
  language plpgsql security definer set search_path = public, pg_temp as $$
declare
  mine bytea;
begin
  select address_hash(email) into mine from accounts where id = app_account() and app_kind() = 'account';
  if mine is null then
    return;
  elsif wanted then
    delete from no_invitations where hash = mine;
  else
    insert into no_invitations (hash) values (mine) on conflict do nothing;
  end if;
end $$;

-- For the outbox, and for the account itself.
create function wants_no_invitations(address text) returns boolean
  language sql stable security definer set search_path = public, pg_temp as $$
  select (app_kind() = 'system' or exists (select from accounts where id = app_account() and email = address))
    and exists (select from no_invitations where hash = address_hash(address))
$$;

-- Mails as an administrator sees them. The address is shown only where an administrator has written to it; of all others
-- the part behind the "@".
create function administered_mails(how_many integer, skip integer)
  returns table (kind text, recipient text, queued_at timestamptz, done_at timestamptz, result text, reason text, attempts integer,
    signed_in boolean, found bigint)
  language sql stable security definer set search_path = public, pg_temp as $$
  select o.kind, case when o.kind in ('approval', 'removed') then o.recipient else split_part(o.recipient, '@', 2) end,
    o.created_at, o.done_at, o.result, o.reason, o.attempts,
    o.kind = 'approval' and exists (select from accounts a join audit_log l on l.actor_id = a.id and l.action = 'session.create'
      where a.email = o.recipient and l.at > o.created_at),
    count(*) over ()
  from mail_outbox o where app_is_admin()
  order by o.created_at desc, o.id desc limit how_many offset skip
$$;

-- As before, and with them the mails to the address.
create or replace function erase_account(target uuid) returns boolean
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
  delete from mail_outbox where recipient = one.email; -- their states are kept for longer than a day since this version
  delete from accounts where id = one.id;
  return true;
end $$;

create or replace function erase_old() returns void language plpgsql security definer set search_path = public, pg_temp as $$
begin
  if coalesce(app_kind(), '') <> 'system' then
    raise exception 'only the server itself' using errcode = '42501';
  end if;
  delete from buildings where deleted_at < now() - interval '30 days';
  delete from access_requests where email in (select email from accounts where closed_at < now() - interval '30 days');
  delete from invitations where email in (select email from accounts where closed_at < now() - interval '30 days');
  delete from mail_outbox where recipient in (select email from accounts where closed_at < now() - interval '30 days');
  delete from accounts where closed_at < now() - interval '30 days';
  delete from audit_log where at < now() - interval '12 months';
end $$;

revoke execute on all functions in schema public from public;

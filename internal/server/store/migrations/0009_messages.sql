-- Messages of the administration to the users. Service messages go to every active account, news only to people who
-- agreed. A message has a list of its recipients; a few of them at a time move into the outbox.

-- Who agreed to news, when and to which words, and when that ended. At most one is in force.
create table news_consents (
  id           uuid primary key,
  account_id   uuid not null references accounts on delete cascade,
  wording      text not null,
  agreed_at    timestamptz not null default now(),
  withdrawn_at timestamptz,
  withdrawn_by text check (withdrawn_by in ('account', 'link', 'request')), -- request: the person wrote to the operator
  check ((withdrawn_at is null) = (withdrawn_by is null))
);
create unique index news_consents_open on news_consents (account_id) where withdrawn_at is null;
create index news_consents_account on news_consents (account_id);
alter table news_consents enable row level security;
create policy own on news_consents for select using (account_id = app_account());

alter table accounts add column news_offered_at timestamptz; -- the question is asked once

create table messages (
  id          uuid primary key,
  kind        text not null check (kind in ('service', 'news')),
  subject_en  text not null,
  text_en     text not null,
  subject_de  text not null,
  text_de     text not null,
  state       text not null default 'draft' check (state in ('draft', 'sending', 'stopped', 'done')),
  created_by  uuid references accounts on delete set null,
  created_at  timestamptz not null default now(),
  started_at  timestamptz,
  finished_at timestamptz, -- nothing is on its way any more; the numbers below hold from then on
  sent        integer not null default 0,
  failed      integer not null default 0,
  left_out    integer not null default 0
);
alter table messages enable row level security;
create policy read on messages for select using (app_is_admin());
create policy draft on messages for insert with check (app_is_admin() and state = 'draft' and created_by = app_account());
create policy edit on messages for update using (app_is_admin() and state = 'draft') with check (state = 'draft');
create policy discard on messages for delete using (app_is_admin() and state = 'draft');

-- One row for each account, so nobody gets a message twice. Only the functions below get to it.
create table message_recipients (
  id         uuid primary key default gen_random_uuid(),
  message_id uuid not null references messages on delete cascade,
  account_id uuid not null references accounts on delete cascade,
  state      text not null default 'waiting' check (state in ('waiting', 'queued', 'sent', 'failed', 'left_out')),
  token_hash bytea unique, -- of the link that ends the news
  unique (message_id, account_id)
);
create index message_recipients_open on message_recipients (message_id, state) where state in ('waiting', 'queued');
create index message_recipients_account on message_recipients (account_id);
alter table message_recipients enable row level security;

alter table mail_outbox
  add column recipient_id uuid,                       -- of a message; null for all other mails and for a test
  add column unsubscribe text not null default '',    -- link for the header; holds a secret and is emptied like the text
  add column deferred boolean not null default false, -- of a message: the relay did not take it for this address yet
  add column sending boolean not null default false;  -- a mail of a message was given to the relay, and nobody knows the outcome yet
alter table mail_outbox drop constraint mail_outbox_kind_check;
alter table mail_outbox add constraint mail_outbox_kind_check
  check (kind in ('sign_in', 'invitation', 'approval', 'closed', 'accepted', 'removed', 'service', 'news', 'administration'));
create index mail_outbox_messages on mail_outbox (recipient_id) where recipient_id is not null and done_at is null;

-- What somebody says about news in their account. Without words nothing is agreed to.
create function set_news(wanted boolean, words text) returns void
  language plpgsql security definer set search_path = public, pg_temp as $$
declare
  me uuid;
begin
  select id into me from accounts where id = app_account() and status = 'active' for update;
  if me is null then
    raise exception 'no active account' using errcode = '42501';
  end if;
  update accounts set news_offered_at = coalesce(news_offered_at, now()) where id = me;
  if wanted then
    if coalesce(words, '') = '' then
      raise exception 'consent to what?';
    end if;
    insert into news_consents (id, account_id, wording) values (gen_random_uuid(), me, words)
      on conflict (account_id) where withdrawn_at is null do nothing;
  else
    update news_consents set withdrawn_at = now(), withdrawn_by = 'account' where account_id = me and withdrawn_at is null;
  end if;
end $$;

-- The holder of the link in a news mail wants no more. Says nothing about whether the link was right.
create function unsubscribe(token bytea) returns void
  language sql security definer set search_path = public, pg_temp as $$
  update news_consents set withdrawn_at = now(), withdrawn_by = 'link'
    where withdrawn_at is null and account_id = (select account_id from message_recipients where token_hash = token)
$$;

-- People may also write to the operator to end it. An administrator can only end news, never agree for somebody.
create function news_since(target uuid) returns timestamptz
  language sql stable security definer set search_path = public, pg_temp as $$
  select agreed_at from news_consents where app_is_admin() and account_id = target and withdrawn_at is null
$$;

create function end_news(target uuid) returns boolean
  language plpgsql security definer set search_path = public, pg_temp as $$
begin
  if not app_is_admin() then
    return false;
  end if;
  update news_consents set withdrawn_at = now(), withdrawn_by = 'request' where account_id = target and withdrawn_at is null;
  return found;
end $$;

-- Who a message of this kind goes to; nobody for whoever is neither an administrator nor the server itself.
create function message_audience(which text) returns setof uuid
  language sql stable security definer set search_path = public, pg_temp as $$
  select a.id from accounts a where (app_is_admin() or app_kind() = 'system') and a.status = 'active'
    and (which = 'service' or which = 'news' and exists (select from news_consents c where c.account_id = a.id and c.withdrawn_at is null))
$$;

create function message_reach(which text) returns bigint
  language sql stable security definer set search_path = public, pg_temp as $$
  select count(*) from message_audience(which)
$$;

-- What a message says, in all languages, and to whom it goes, as one value to compare.
create function message_content(m messages) returns text language sql immutable as $$
  select encode(sha256(convert_to(jsonb_build_array(m.kind, m.subject_en, m.text_en, m.subject_de, m.text_de)::text, 'UTF8')), 'hex')
$$;

-- The code that an administrator got by mail to start a message. It counts for this message with these texts, for this
-- number of people, and for the one who asked. A new one replaces it.
create table message_codes (
  message_id uuid primary key references messages on delete cascade,
  account_id uuid not null references accounts on delete cascade,
  code_hash  bytea not null,
  content    text not null,
  people     bigint not null,
  expires_at timestamptz not null,
  attempts   integer not null default 0
);
alter table message_codes enable row level security;

-- Keeps the code when the administrator has seen the message as it is now and knows how many people get it. Null: there is
-- no such draft.
create function ask_message_code(target uuid, seen text, confirmed bigint, code bytea, valid interval) returns text
  language plpgsql security definer set search_path = public, pg_temp as $$
declare
  one messages;
begin
  if not app_is_admin() then
    return null;
  end if;
  select * into one from messages where id = target and state = 'draft' for update;
  if not found then
    return null;
  elsif message_content(one) is distinct from seen then
    return 'changed';
  elsif confirmed = 0 or message_reach(one.kind) is distinct from confirmed then
    return 'people';
  end if;
  insert into message_codes (message_id, account_id, code_hash, content, people, expires_at)
    values (one.id, app_account(), code, seen, confirmed, now() + valid)
    on conflict (message_id) do update set account_id = excluded.account_id, code_hash = excluded.code_hash, content = excluded.content,
      people = excluded.people, expires_at = excluded.expires_at, attempts = 0;
  return 'asked';
end $$;

-- Starts a draft, once, with the code. A wrong one is counted, so the caller has to commit whatever comes back. Null: there
-- is no such draft.
create function start_message(target uuid, code bytea) returns text
  language plpgsql security definer set search_path = public, pg_temp as $$
declare
  one messages;
  asked message_codes;
  people bigint;
begin
  if not app_is_admin() then
    return null;
  end if;
  select * into one from messages where id = target and state = 'draft' for update;
  if not found then
    return null;
  end if;
  update message_codes set attempts = attempts + 1
    where message_id = one.id and account_id = app_account() and attempts < 5 and expires_at > now() returning * into asked;
  if not found or asked.code_hash is distinct from code then
    return 'code';
  end if;
  delete from message_codes where message_id = one.id;
  if message_content(one) <> asked.content then
    return 'changed';
  end if;
  insert into message_recipients (message_id, account_id) select one.id, who from message_audience(one.kind) who;
  get diagnostics people = row_count;
  if people <> asked.people then
    delete from message_recipients where message_id = one.id;
    return 'people';
  end if;
  update messages set state = 'sending', started_at = now() where id = one.id;
  return 'started';
end $$;

-- What has not gone out stays here. A mail that is just being handed over cannot be called back.
create function stop_message(target uuid) returns boolean
  language plpgsql security definer set search_path = public, pg_temp as $$
begin
  if not app_is_admin() then
    return false;
  end if;
  update messages set state = 'stopped' where id = target and state = 'sending';
  if not found then
    return false;
  end if;
  update message_recipients set state = 'left_out' where message_id = target and state = 'waiting';
  return true;
end $$;

-- Whether a mail of a message may still leave: the message was not stopped, and the account is still there and wants it.
create function message_due(target uuid) returns boolean
  language sql stable security definer set search_path = public, pg_temp as $$
  select app_kind() = 'system' and exists (select from message_recipients r join messages m on m.id = r.message_id
      join accounts a on a.id = r.account_id
    where r.id = target and m.state = 'sending' and a.status = 'active' and (m.kind = 'service'
      or exists (select from news_consents c where c.account_id = a.id and c.withdrawn_at is null)))
$$;

-- Moves the next recipient out of the list, service messages first. Recipients who are no longer meant are passed over.
create function next_recipient(token bytea)
  returns table (id uuid, kind text, email text, locale text, subject_en text, text_en text, subject_de text, text_de text)
  language plpgsql security definer set search_path = public, pg_temp as $$
declare
  one message_recipients;
begin
  if app_kind() <> 'system' then
    return;
  end if;
  loop
    select r.* into one from message_recipients r join messages m on m.id = r.message_id
      where r.state = 'waiting' and m.state = 'sending'
      order by m.kind = 'news', m.started_at, r.id limit 1 for update of r skip locked;
    if not found then
      return;
    end if;
    if message_due(one.id) then
      update message_recipients r set state = 'queued', token_hash = token where r.id = one.id;
      return query select one.id, m.kind, a.email, a.locale, m.subject_en, m.text_en, m.subject_de, m.text_de
        from messages m, accounts a where m.id = one.message_id and a.id = one.account_id;
      return;
    end if;
    update message_recipients r set state = 'left_out' where r.id = one.id;
  end loop;
end $$;

-- The messages an account was meant for, for the export of its own data.
create function own_messages() returns table (kind text, subject text, started_at timestamptz, state text)
  language sql stable security definer set search_path = public, pg_temp as $$
  select m.kind, case when a.locale = 'de' then m.subject_de else m.subject_en end, m.started_at, r.state
  from message_recipients r join messages m on m.id = r.message_id join accounts a on a.id = r.account_id
  where r.account_id = app_account() and app_kind() = 'account' order by m.started_at desc
$$;

-- Counts and closes messages of which nothing is on its way any more.
create function finish_messages() returns void
  language plpgsql security definer set search_path = public, pg_temp as $$
begin
  if app_kind() <> 'system' then
    return;
  end if;
  update messages m set finished_at = now(), state = case when m.state = 'sending' then 'done' else m.state end,
      sent = n.sent, failed = n.failed, left_out = n.left_out
    from (select t.id, count(*) filter (where r.state = 'sent') as sent, count(*) filter (where r.state = 'failed') as failed,
        count(*) filter (where r.state = 'left_out') as left_out, count(*) filter (where r.state in ('waiting', 'queued')) as open
      from messages t left join message_recipients r on r.message_id = t.id
      where t.state in ('sending', 'stopped') and t.finished_at is null group by t.id) n
    where n.id = m.id and n.open = 0;
end $$;

-- Messages as an administrator sees them, with numbers and without anybody's name.
create function administered_messages(one uuid, how_many integer, skip integer)
  returns table (id uuid, kind text, subject_en text, text_en text, subject_de text, text_de text, state text, author text,
    created_at timestamptz, started_at timestamptz, finished_at timestamptz, sent bigint, failed bigint, left_out bigint, open bigint, found bigint, content text)
  language sql stable security definer set search_path = public, pg_temp as $$
  with chosen as (
    select m.*, message_content(m) as content, count(*) over () as found from messages m where app_is_admin() and (one is null or m.id = one)
    order by m.created_at desc, m.id desc limit how_many offset skip)
  select c.id, c.kind, c.subject_en, c.text_en, c.subject_de, c.text_de, c.state, coalesce(nullif(a.name, ''), a.email, ''),
    c.created_at, c.started_at, c.finished_at,
    case when c.finished_at is null then n.sent else c.sent end, case when c.finished_at is null then n.failed else c.failed end,
    case when c.finished_at is null then n.left_out else c.left_out end, n.open, c.found, c.content
  from chosen c left join accounts a on a.id = c.created_by,
    lateral (select count(*) filter (where r.state = 'sent') as sent, count(*) filter (where r.state = 'failed') as failed,
      count(*) filter (where r.state = 'left_out') as left_out, count(*) filter (where r.state in ('waiting', 'queued')) as open
      from message_recipients r where r.message_id = c.id) n
  order by c.created_at desc, c.id desc
$$;

-- As before, and a mail of a message leaves its outcome with the recipient.
create or replace function finish_mail(mail uuid, outcome text, why text) returns boolean
  language plpgsql security definer set search_path = public, pg_temp as $$
declare
  about uuid;
  person uuid;
begin
  if app_kind() <> 'system' then
    return false;
  end if;
  update mail_outbox set done_at = now(), result = outcome, reason = why, body = '', html = '', unsubscribe = '', sending = false
    where id = mail and not (why = 'late' and done_at is not null) -- another replica may have sent it meanwhile
    returning invitation, recipient_id into about, person;
  if not found then
    return false;
  end if;
  update invitations set mail_at = now(), mail_reason = why,
    mail_state = case when outcome = 'sent' then 'sent' when outcome = 'dropped' and why <> 'late' and why <> 'relay' then 'refused' else 'held' end
    where id = about;
  update message_recipients set state = case when outcome = 'sent' then 'sent' when outcome = 'refused' then 'left_out' else 'failed' end
    where id = person;
  return true;
end $$;

-- As before, without the mails of messages: their numbers stand at the message.
create or replace function administered_mails(how_many integer, skip integer)
  returns table (kind text, recipient text, queued_at timestamptz, done_at timestamptz, result text, reason text, attempts integer,
    signed_in boolean, found bigint)
  language sql stable security definer set search_path = public, pg_temp as $$
  select o.kind, case when o.kind in ('approval', 'removed') then o.recipient else split_part(o.recipient, '@', 2) end,
    o.created_at, o.done_at, o.result, o.reason, o.attempts,
    o.kind = 'approval' and exists (select from accounts a join audit_log l on l.actor_id = a.id and l.action = 'session.create'
      where a.email = o.recipient and l.at > o.created_at),
    count(*) over ()
  from mail_outbox o where app_is_admin() and o.recipient_id is null
  order by o.created_at desc, o.id desc limit how_many offset skip
$$;

-- The record of a consent that has ended is kept until the end of the third calendar year after the year in which it ended.
create function consent_over(ended timestamptz, today timestamptz) returns boolean language sql immutable as $$
  select extract(year from today at time zone 'UTC') > extract(year from ended at time zone 'UTC') + 3
$$;

-- As before, and with it what is old of messages and consents. Who got a message is kept for as long as the link in it
-- has to work; the numbers stay with the message.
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
  delete from message_recipients r using messages m where m.id = r.message_id and m.finished_at < now() - interval '12 months';
  delete from message_codes where expires_at < now();
  delete from messages where finished_at < now() - interval '3 years';
  delete from news_consents where consent_over(withdrawn_at, now());
end $$;

revoke execute on all functions in schema public from public;

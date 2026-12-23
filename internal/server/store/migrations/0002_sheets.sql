-- What the numbers on a printed measuring sheet stand for. A sheet is on its way for days, so this is kept apart from
-- the versions: printing one changes nothing about the building, and people who only look at it may print one too. The
-- record of a sheet that is entered goes into the files of the new version.
create table sheets (
  building_id uuid not null references buildings on delete cascade,
  id          text not null check (id ~ '^[0-9a-f]{8}$'),
  account_id  uuid not null references accounts on delete cascade,
  created_at  timestamptz not null default now(), -- when it was made last
  record      bytea not null check (length(record) < 1000000), -- gzip
  raw_size    integer not null,
  primary key (building_id, id, account_id)
);
create index sheets_account on sheets (account_id);
alter table sheets alter column record set storage external;

alter table sheets enable row level security;
create policy read on sheets for select using (app_role(building_id) is not null);
create policy make on sheets for insert with check (app_role(building_id) is not null and account_id = app_person());
create policy again on sheets for update using (app_role(building_id) is not null and account_id = app_person());
create policy drop_own on sheets for delete using (app_role(building_id) is not null and account_id = app_person());

-- The records count towards the storage of the building. People who may only look at it may print too, but not change its
-- row, so the database keeps count itself.
create function count_sheet() returns trigger language plpgsql security definer set search_path = public, pg_temp as $$
begin
  if tg_op = 'INSERT' then
    update buildings set stored_bytes = stored_bytes + length(new.record) where id = new.building_id;
  else
    update buildings set stored_bytes = greatest(stored_bytes - length(old.record), 0) where id = old.building_id;
  end if;
  return null;
end $$;
revoke execute on function count_sheet() from public;
create trigger count_sheet after insert or delete on sheets for each row execute function count_sheet();

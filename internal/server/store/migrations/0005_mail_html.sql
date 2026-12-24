-- The designed part of a mail, beside its plain text. Like the text it holds the secret link and is emptied once the
-- mail is handled.
alter table mail_outbox add column html text not null default '';
alter table mail_outbox add column language text not null default '';

-- whoever invited hears that it was accepted, and somebody whose account an administrator deletes hears that
alter table mail_outbox drop constraint mail_outbox_kind_check;
alter table mail_outbox add constraint mail_outbox_kind_check
  check (kind in ('sign_in', 'invitation', 'approval', 'closed', 'accepted', 'removed'));

-- What the mail to the inviter needs, and only for the account that has just accepted: a viewer can read neither the
-- invitation nor, before this, the building.
create function accepted_invitation(invitation uuid)
  returns table (inviter_email text, inviter_locale text, building_name text, guest_email text)
  language sql stable security definer set search_path = public, pg_temp as $$
  select a.email, a.locale, b.name, me.email
  from invitations i
    join accounts me on me.id = app_account() and me.email = i.email
    join accounts a on a.id = i.invited_by and a.status = 'active' and a.id <> me.id
    join buildings b on b.id = i.building_id
  where i.id = invitation and i.accepted_at is not null
$$;
revoke execute on function accepted_invitation(uuid) from public;

-- Applied after every migration run; {{role}} is the role the server connects as.
revoke all on all tables in schema public from {{role}};
grant usage on schema public to {{role}};
grant execute on all functions in schema public to {{role}};

grant select on schema_migrations to {{role}};
grant select on accounts to {{role}};
grant insert (id, email, name, company, locale, building_limit) on accounts to {{role}};
grant update (name, company, locale) on accounts to {{role}};
grant select, insert, update, delete on access_requests to {{role}};
grant select, insert, update, delete on login_tokens, sessions, mail_outbox, rate_events, idempotency_keys, known_browsers to {{role}};
grant select on buildings to {{role}};
grant update (name, head_version_id, stored_bytes, updated_at, deleted_at, automatic_day, automatic_count) on buildings to {{role}};
grant select, delete on building_members to {{role}};
grant update (role) on building_members to {{role}};
grant select, insert, delete on invitations to {{role}};
grant update (revoked_at) on invitations to {{role}};
grant select, insert, delete on blobs, geometries, versions to {{role}};
grant update (pinned) on versions to {{role}};
grant select, insert on audit_log to {{role}};
grant select, insert, delete on oauth_clients to {{role}};
grant select, insert, delete on grants to {{role}};
grant update (activated_at, last_used_at, revoked_at) on grants to {{role}};
grant select, insert, delete on grant_buildings, confirmations to {{role}};
grant select, insert, delete on grant_tokens to {{role}};
grant update (used_at) on grant_tokens to {{role}};
grant select, insert, delete on sheets to {{role}};
grant update (created_at) on sheets to {{role}};

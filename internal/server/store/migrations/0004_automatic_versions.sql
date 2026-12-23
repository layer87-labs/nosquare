-- A version is automatic when an AI client has stored it without asking the person. Such versions go first when a building
-- has too many, and they push out no others. How many a day there may be is counted apart from the versions,
-- because those can be gone again.
alter table versions add column automatic boolean not null default false check (via = 'mcp' or not automatic);
alter table buildings add column automatic_day date, add column automatic_count integer not null default 0;

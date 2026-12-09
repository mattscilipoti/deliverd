create table sessions (
    id             uuid primary key,
    started_at     timestamptz not null,
    ended_at       timestamptz,
    start_odometer numeric(9,1),
    end_odometer   numeric(9,1),
    created_at     timestamptz not null default now(),
    check (ended_at is null or ended_at >= started_at)
);

-- Only one open session at a time.
create unique index sessions_one_open on sessions ((true)) where ended_at is null;

create table entries (
    id            uuid primary key,
    session_id    uuid not null references sessions(id) on delete cascade,
    occurred_at   timestamptz not null,
    odometer      numeric(9,1),
    action        text not null check (action in ('pickup', 'deliver', 'break', 'gas', 'home')),
    vendor        text check (vendor in ('roadie', 'doordash', 'other')),
    latitude      double precision,
    longitude     double precision,
    address       text,
    pay_cents     integer not null default 0 check (pay_cents >= 0),
    expense_cents integer not null default 0 check (expense_cents >= 0),
    note          text,
    created_at    timestamptz not null default now()
);

create index entries_session_time on entries (session_id, occurred_at);

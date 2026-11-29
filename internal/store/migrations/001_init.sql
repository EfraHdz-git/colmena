-- Accounts: one per campus or business; the unit of work for every pipeline.
CREATE TABLE accounts (
    id            UNIQUEIDENTIFIER NOT NULL PRIMARY KEY DEFAULT NEWSEQUENTIALID(),
    segment       NVARCHAR(40)  NOT NULL,
    campus_key    NVARCHAR(300) NOT NULL,
    name          NVARCHAR(300) NOT NULL,
    legal_name    NVARCHAR(300) NULL,
    state         NVARCHAR(40)  NOT NULL,
    municipality  NVARCHAR(10)  NOT NULL,
    street        NVARCHAR(300) NULL,
    ext_number    NVARCHAR(40)  NULL,
    colonia       NVARCHAR(200) NULL,
    postal_code   NVARCHAR(10)  NULL,
    latitude      DECIMAL(10,7) NULL,
    longitude     DECIMAL(10,7) NULL,
    phone         NVARCHAR(60)  NULL,
    email         NVARCHAR(200) NULL,
    website       NVARCHAR(300) NULL,
    staff_max     INT           NULL,
    levels        NVARCHAR(200) NULL,
    created_at    DATETIME2     NOT NULL DEFAULT SYSUTCDATETIME(),
    updated_at    DATETIME2     NOT NULL DEFAULT SYSUTCDATETIME(),
    CONSTRAINT uq_accounts_campus UNIQUE (segment, campus_key)
);
CREATE INDEX ix_accounts_segment_state ON accounts (segment, state);

-- Raw records from each source, linked to the account they were merged into.
CREATE TABLE source_records (
    id          BIGINT IDENTITY(1,1) PRIMARY KEY,
    source      NVARCHAR(20)  NOT NULL,
    source_key  NVARCHAR(100) NOT NULL,
    account_id  UNIQUEIDENTIFIER NOT NULL REFERENCES accounts(id),
    class_code  NVARCHAR(20)  NULL,
    name        NVARCHAR(300) NULL,
    raw         NVARCHAR(MAX) NOT NULL,
    fetched_at  DATETIME2     NOT NULL DEFAULT SYSUTCDATETIME(),
    CONSTRAINT uq_source_records UNIQUE (source, source_key)
);
CREATE INDEX ix_source_records_account ON source_records (account_id);

-- Leased job queue. idem_key makes enqueueing and re-running safe.
CREATE TABLE jobs (
    id            BIGINT IDENTITY(1,1) PRIMARY KEY,
    kind          NVARCHAR(60)  NOT NULL,
    idem_key      NVARCHAR(300) NOT NULL,
    payload       NVARCHAR(MAX) NOT NULL,
    status        NVARCHAR(20)  NOT NULL DEFAULT 'queued',
    attempts      INT           NOT NULL DEFAULT 0,
    max_attempts  INT           NOT NULL DEFAULT 5,
    run_after     DATETIME2     NOT NULL DEFAULT SYSUTCDATETIME(),
    lease_until   DATETIME2     NULL,
    leased_by     NVARCHAR(100) NULL,
    last_error    NVARCHAR(2000) NULL,
    created_at    DATETIME2     NOT NULL DEFAULT SYSUTCDATETIME(),
    updated_at    DATETIME2     NOT NULL DEFAULT SYSUTCDATETIME(),
    CONSTRAINT uq_jobs_idem UNIQUE (idem_key)
);
CREATE INDEX ix_jobs_ready ON jobs (status, run_after) INCLUDE (kind);

-- Append-only, hash-chained audit log.
CREATE TABLE audit_events (
    id          BIGINT IDENTITY(1,1) PRIMARY KEY,
    at          DATETIME2     NOT NULL DEFAULT SYSUTCDATETIME(),
    kind        NVARCHAR(60)  NOT NULL,
    account_id  UNIQUEIDENTIFIER NULL,
    data        NVARCHAR(MAX) NOT NULL,
    prev_hash   CHAR(64)      NOT NULL,
    hash        CHAR(64)      NOT NULL
);
CREATE INDEX ix_audit_account ON audit_events (account_id);

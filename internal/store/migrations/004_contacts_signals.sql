-- People and addresses found for an account, each with its source.
CREATE TABLE contacts (
    id              BIGINT IDENTITY(1,1) PRIMARY KEY,
    account_id      UNIQUEIDENTIFIER NOT NULL REFERENCES accounts(id),
    name            NVARCHAR(200) NULL,
    role            NVARCHAR(100) NULL,
    email           NVARCHAR(200) NULL,
    decision_maker  BIT           NOT NULL DEFAULT 0,
    source          NVARCHAR(40)  NOT NULL,
    source_url      NVARCHAR(500) NULL,
    created_at      DATETIME2     NOT NULL DEFAULT SYSUTCDATETIME()
);
CREATE INDEX ix_contacts_account ON contacts (account_id);

-- Facts that feed scoring (payment methods, platform in use, levels...).
CREATE TABLE signals (
    id          BIGINT IDENTITY(1,1) PRIMARY KEY,
    account_id  UNIQUEIDENTIFIER NOT NULL REFERENCES accounts(id),
    kind        NVARCHAR(60)  NOT NULL,
    value       NVARCHAR(400) NOT NULL,
    evidence    NVARCHAR(1000) NULL,
    source      NVARCHAR(40)  NOT NULL,
    created_at  DATETIME2     NOT NULL DEFAULT SYSUTCDATETIME()
);
CREATE INDEX ix_signals_account_kind ON signals (account_id, kind);

ALTER TABLE accounts ADD website_checked_at DATETIME2 NULL, website_error NVARCHAR(300) NULL;

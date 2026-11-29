-- Deterministic qualification score with its explanation.
ALTER TABLE accounts ADD
    score          INT            NULL,
    score_version  NVARCHAR(40)   NULL,
    score_reason   NVARCHAR(500)  NULL,
    score_detail   NVARCHAR(MAX)  NULL,
    build_gap      NVARCHAR(40)   NULL,
    scored_at      DATETIME2      NULL;

-- One brief per account, written by a model step from stored facts.
CREATE TABLE briefs (
    account_id  UNIQUEIDENTIFIER NOT NULL PRIMARY KEY REFERENCES accounts(id),
    step        NVARCHAR(60)   NOT NULL,
    content     NVARCHAR(MAX)  NOT NULL,
    created_at  DATETIME2      NOT NULL DEFAULT SYSUTCDATETIME()
);

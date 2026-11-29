-- Google Places enrichment results on the account.
ALTER TABLE accounts ADD
    place_id          NVARCHAR(200) NULL,
    place_name        NVARCHAR(300) NULL,
    rating            DECIMAL(3,2)  NULL,
    review_count      INT           NULL,
    business_status   NVARCHAR(40)  NULL,
    maps_uri          NVARCHAR(400) NULL,
    places_checked_at DATETIME2     NULL;

-- Ledger of every paid external call; the budget governor reads it before calling.
CREATE TABLE api_usage (
    id          BIGINT IDENTITY(1,1) PRIMARY KEY,
    at          DATETIME2     NOT NULL DEFAULT SYSUTCDATETIME(),
    provider    NVARCHAR(40)  NOT NULL,
    sku         NVARCHAR(80)  NOT NULL,
    account_id  UNIQUEIDENTIFIER NULL,
    ok          BIT           NOT NULL,
    cost_usd    DECIMAL(10,5) NOT NULL
);
CREATE INDEX ix_api_usage_provider_at ON api_usage (provider, at);

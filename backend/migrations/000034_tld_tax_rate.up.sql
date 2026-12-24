-- Tax percent of one TLD: NULL follows billing.tax_rate, 0 is tax-exempt.
ALTER TABLE tld_pricing
    ADD COLUMN IF NOT EXISTS tax_rate NUMERIC(5,2) CHECK (tax_rate BETWEEN 0 AND 100);

-- tax_rate is the percent charged on the line. total is what the client pays
-- for it (after discount and tax); NULL on lines created before this migration.
ALTER TABLE invoice_items
    ADD COLUMN IF NOT EXISTS tax_rate NUMERIC(5,2) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS total BIGINT;

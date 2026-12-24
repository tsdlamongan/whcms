ALTER TABLE invoice_items
    DROP COLUMN IF EXISTS total,
    DROP COLUMN IF EXISTS tax_rate;
ALTER TABLE tld_pricing DROP COLUMN IF EXISTS tax_rate;

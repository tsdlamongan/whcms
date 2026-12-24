-- Tax percent, 0 is tax-exempt. NULL on a product follows billing.tax_rate;
-- NULL on a service follows its product, NULL on a domain follows its TLD.
ALTER TABLE products
    ADD COLUMN IF NOT EXISTS tax_rate NUMERIC(5,2) CHECK (tax_rate BETWEEN 0 AND 100);
ALTER TABLE services
    ADD COLUMN IF NOT EXISTS tax_rate NUMERIC(5,2) CHECK (tax_rate BETWEEN 0 AND 100);
ALTER TABLE domains
    ADD COLUMN IF NOT EXISTS tax_rate NUMERIC(5,2) CHECK (tax_rate BETWEEN 0 AND 100);

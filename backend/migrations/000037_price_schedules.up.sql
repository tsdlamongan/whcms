-- Scheduled prices. A schedule with ends_at is a promotion: the normal price
-- stays as it is and the promotional one is used between starts_at and ends_at.
-- Without ends_at it is a permanent change: the worker writes the prices into
-- product_pricing / tld_pricing once starts_at has passed and sets applied_at.
CREATE TABLE price_schedules (
    id                BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    name              TEXT        NOT NULL,
    starts_at         TIMESTAMPTZ NOT NULL,
    ends_at           TIMESTAMPTZ NULL,
    apply_to_renewals BOOLEAN     NOT NULL DEFAULT FALSE,
    applied_at        TIMESTAMPTZ NULL,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ends_at > starts_at)
);
CREATE TRIGGER price_schedules_updated_at BEFORE UPDATE ON price_schedules
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- One price: a product per billing cycle, or a domain extension's registration
-- price for a number of years.
CREATE TABLE price_schedule_items (
    id             BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    schedule_id    BIGINT  NOT NULL REFERENCES price_schedules(id) ON DELETE CASCADE,
    product_id     BIGINT  NULL REFERENCES products(id) ON DELETE CASCADE,
    cycle          TEXT    NULL CHECK (cycle IN ('one_time','monthly','quarterly','semiannually','annually','biennially')),
    tld_pricing_id BIGINT  NULL REFERENCES tld_pricing(id) ON DELETE CASCADE,
    years          INTEGER NULL CHECK (years BETWEEN 1 AND 10),
    price          BIGINT  NOT NULL CHECK (price >= 0),
    CHECK ((product_id IS NOT NULL AND cycle IS NOT NULL AND tld_pricing_id IS NULL AND years IS NULL)
        OR (product_id IS NULL AND cycle IS NULL AND tld_pricing_id IS NOT NULL AND years IS NOT NULL)),
    UNIQUE (schedule_id, product_id, cycle),
    UNIQUE (schedule_id, tld_pricing_id, years)
);
CREATE INDEX price_schedule_items_product_idx ON price_schedule_items (product_id);
CREATE INDEX price_schedule_items_tld_idx ON price_schedule_items (tld_pricing_id);

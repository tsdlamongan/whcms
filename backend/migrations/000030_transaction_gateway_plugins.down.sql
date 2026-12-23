-- NOT VALID keeps rows of other gateways; only new rows are checked.
ALTER TABLE transactions DROP CONSTRAINT IF EXISTS transactions_gateway_check;
ALTER TABLE transactions ADD CONSTRAINT transactions_gateway_check
    CHECK (gateway IN ('duitku', 'credit', 'manual')) NOT VALID;

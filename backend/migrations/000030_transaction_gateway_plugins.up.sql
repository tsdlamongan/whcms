-- Gateways are plugins now, so the set of names is no longer fixed.
ALTER TABLE transactions DROP CONSTRAINT IF EXISTS transactions_gateway_check;

-- "credited": a confirmed payment that arrived for an invoice that was already
-- paid, refunded or cancelled, booked as client credit.
ALTER TABLE transactions DROP CONSTRAINT IF EXISTS transactions_status_check;
ALTER TABLE transactions ADD CONSTRAINT transactions_status_check
    CHECK (status IN ('pending', 'success', 'failed', 'expired', 'refunded', 'credited'));

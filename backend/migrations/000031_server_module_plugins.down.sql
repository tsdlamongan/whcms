-- NOT VALID keeps rows of other panels; only new rows are checked.
ALTER TABLE products DROP CONSTRAINT IF EXISTS products_module_check;
ALTER TABLE products ADD CONSTRAINT products_module_check
    CHECK (module IN ('cpanel', 'directadmin', 'none')) NOT VALID;
ALTER TABLE servers DROP CONSTRAINT IF EXISTS servers_module_check;
ALTER TABLE servers ADD CONSTRAINT servers_module_check
    CHECK (module IN ('cpanel', 'directadmin', 'none')) NOT VALID;

-- Control panels are plugins now, so the set of names is no longer fixed.
ALTER TABLE products DROP CONSTRAINT IF EXISTS products_module_check;
ALTER TABLE servers DROP CONSTRAINT IF EXISTS servers_module_check;

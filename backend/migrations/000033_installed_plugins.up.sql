-- Plugins are installed from the admin area now. An existing site keeps the four
-- it already had; a new site starts without any.
INSERT INTO settings (key, value)
SELECT 'plugin.' || ref, 'true'::jsonb
FROM (VALUES ('gateway.duitku'), ('gateway.winpay'), ('server.cpanel'), ('server.directadmin')) AS p (ref)
WHERE EXISTS (SELECT 1 FROM users)
ON CONFLICT (key) DO NOTHING;

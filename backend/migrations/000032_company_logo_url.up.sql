-- The logo is a URL now. The old storage key was never shown anywhere.
UPDATE settings
SET key = 'company.logo_url',
    value = CASE WHEN value #>> '{}' ~ '^https?://' THEN value ELSE '""'::jsonb END
WHERE key = 'company.logo_key';

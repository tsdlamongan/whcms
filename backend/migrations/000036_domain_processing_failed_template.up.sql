-- Email to the client when a paid domain could not be registered or transferred
-- and the job has no retries left. Data: Name, Domain, DomainID, Transfer
-- (bool), DataRefused (bool, the registrar refused the contact data or EPP code).
INSERT INTO email_templates (key, locale, subject, body_html, body_text) VALUES
('domain_processing_failed', 'id', 'Domain {{.Domain}} belum berhasil diproses',
 '<h1 class="em-h1" style="margin:0 0 16px;font:600 22px/1.3 -apple-system,BlinkMacSystemFont,Segoe UI,Roboto,Arial,sans-serif;color:#222222;">Domain Anda belum berhasil diproses</h1><p style="margin:0px 0 14px;font:400 15px/1.65 -apple-system,BlinkMacSystemFont,Segoe UI,Roboto,Arial,sans-serif;color:#3c3c3c;">Halo {{.Name}},</p><table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="margin:20px 0;background:#fdf1f0;border-left:4px solid #c43c35;border-radius:3px;"><tr><td style="padding:13px 16px;font:400 14px/1.6 -apple-system,BlinkMacSystemFont,Segoe UI,Roboto,Arial,sans-serif;color:#7b2622;">{{if .Transfer}}Transfer{{else}}Pendaftaran{{end}} domain <strong>{{.Domain}}</strong> belum berhasil di registrar. Tim kami sudah menerima pemberitahuan ini dan akan memprosesnya lagi. Anda tidak perlu memesan ulang.</td></tr></table>{{if .DataRefused}}<p style="margin:0px 0 14px;font:400 15px/1.65 -apple-system,BlinkMacSystemFont,Segoe UI,Roboto,Arial,sans-serif;color:#3c3c3c;">Registrar menolak data yang kami kirim. Periksa nomor telepon, email, dan alamat di profil Anda (<a href="{{.FrontendURL}}/account" style="color:#336699;">buka profil</a>).{{if .Transfer}} Jika kode EPP sudah berubah, kirimkan kode yang baru kepada kami.{{end}}</p>{{end}}<table role="presentation" class="em-btn" cellpadding="0" cellspacing="0" border="0" style="margin:24px 0 6px;"><tr><td align="center" style="border-radius:4px;background:#336699;"><a href="{{.FrontendURL}}/domains/{{.DomainID}}" style="display:inline-block;padding:13px 30px;font:600 15px/1 -apple-system,BlinkMacSystemFont,Segoe UI,Roboto,Arial,sans-serif;color:#ffffff;text-decoration:none;border-radius:4px;">Lihat Status Domain</a></td></tr></table>',
 'Halo {{.Name}},

{{if .Transfer}}Transfer{{else}}Pendaftaran{{end}} domain {{.Domain}} belum berhasil di registrar. Tim kami sudah menerima pemberitahuan ini dan akan memprosesnya lagi. Anda tidak perlu memesan ulang.
{{if .DataRefused}}
Registrar menolak data yang kami kirim. Periksa nomor telepon, email, dan alamat di profil Anda: {{.FrontendURL}}/account.{{if .Transfer}} Jika kode EPP sudah berubah, kirimkan kode yang baru kepada kami.{{end}}
{{end}}
Status domain: {{.FrontendURL}}/domains/{{.DomainID}}

-- {{.CompanyName}}'),
('domain_processing_failed', 'en', 'We could not process {{.Domain}} yet',
 '<h1 class="em-h1" style="margin:0 0 16px;font:600 22px/1.3 -apple-system,BlinkMacSystemFont,Segoe UI,Roboto,Arial,sans-serif;color:#222222;">Your domain is not ready yet</h1><p style="margin:0px 0 14px;font:400 15px/1.65 -apple-system,BlinkMacSystemFont,Segoe UI,Roboto,Arial,sans-serif;color:#3c3c3c;">Hello {{.Name}},</p><table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="margin:20px 0;background:#fdf1f0;border-left:4px solid #c43c35;border-radius:3px;"><tr><td style="padding:13px 16px;font:400 14px/1.6 -apple-system,BlinkMacSystemFont,Segoe UI,Roboto,Arial,sans-serif;color:#7b2622;">We could not {{if .Transfer}}transfer{{else}}register{{end}} the domain <strong>{{.Domain}}</strong> at the registrar yet. Our team has been notified and will process it again. You do not need to order again.</td></tr></table>{{if .DataRefused}}<p style="margin:0px 0 14px;font:400 15px/1.65 -apple-system,BlinkMacSystemFont,Segoe UI,Roboto,Arial,sans-serif;color:#3c3c3c;">The registrar refused the data we sent. Check the phone number, email and address in your profile (<a href="{{.FrontendURL}}/account" style="color:#336699;">open your profile</a>).{{if .Transfer}} If the EPP code has changed, send us the new one.{{end}}</p>{{end}}<table role="presentation" class="em-btn" cellpadding="0" cellspacing="0" border="0" style="margin:24px 0 6px;"><tr><td align="center" style="border-radius:4px;background:#336699;"><a href="{{.FrontendURL}}/domains/{{.DomainID}}" style="display:inline-block;padding:13px 30px;font:600 15px/1 -apple-system,BlinkMacSystemFont,Segoe UI,Roboto,Arial,sans-serif;color:#ffffff;text-decoration:none;border-radius:4px;">View Domain Status</a></td></tr></table>',
 'Hello {{.Name}},

We could not {{if .Transfer}}transfer{{else}}register{{end}} the domain {{.Domain}} at the registrar yet. Our team has been notified and will process it again. You do not need to order again.
{{if .DataRefused}}
The registrar refused the data we sent. Check the phone number, email and address in your profile: {{.FrontendURL}}/account.{{if .Transfer}} If the EPP code has changed, send us the new one.{{end}}
{{end}}
Domain status: {{.FrontendURL}}/domains/{{.DomainID}}

-- {{.CompanyName}}')
ON CONFLICT (key, locale) DO NOTHING;

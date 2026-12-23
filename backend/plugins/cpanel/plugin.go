package cpanel

import "github.com/tsdlamongan/whcms/backend/pkg/plugin"

// Plugin describes cPanel/WHM to the core.
func Plugin() plugin.ServerPlugin {
	return plugin.ServerPlugin{
		ID:        providerName,
		Name:      "cPanel/WHM",
		Port:      defaultHTTPSPort,
		ClientURL: func(hostname string) string { return "https://" + hostname + ":2083" },
		New: func(h plugin.Host) plugin.ServerModule {
			return New(Config{TLSInsecureSkipVerify: h.SkipTLSVerify}, nil, h.Log, h.Clock)
		},
	}
}
